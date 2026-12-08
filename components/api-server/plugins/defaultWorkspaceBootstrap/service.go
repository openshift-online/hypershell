package defaultWorkspaceBootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
)

type Input struct {
	GatewayID        string
	GatewayNamespace string
	GatewayEndpoint  string
	// GatewayClusterID names the managed cluster that hosts the gateway. The
	// control plane uses it to choose in-cluster or public-route access.
	GatewayClusterID string
	Issuer           string
	GatewayClientID  string
	Subject          string
	SubjectType      string
	Role             string
}

type WorkspaceMembership struct {
	Workspace string
	Subject   string
}

type WorkspaceVisibility struct {
	Workspaces  []string
	Memberships []WorkspaceMembership
}

type Provisioner interface {
	Configured() bool
	BootstrapDefaultWorkspace(context.Context, Input) error
	ListWorkspaceMemberships(context.Context, Input) ([]WorkspaceMembership, error)
	ListWorkspaceVisibility(context.Context, Input) (WorkspaceVisibility, error)
	// EnsureOwnedWorkspace creates the workspace on the gateway and adds the
	// input subject to it with workspace role admin (GTW-ACC-17). It reports
	// whether the workspace already existed, in which case it writes nothing and
	// the caller fails the request closed.
	EnsureOwnedWorkspace(context.Context, Input, string) (bool, error)
}

type Service interface {
	Bootstrap(context.Context, Input) *APIError
	ListWorkspaceMemberships(context.Context, Input) ([]WorkspaceMembership, *APIError)
	ListWorkspaceVisibility(context.Context, Input) (WorkspaceVisibility, *APIError)
	// EnsureOwnedWorkspace realizes an automation identity's own workspace
	// through the control plane's gateway bootstrap admin (GTW-ACC-17).
	EnsureOwnedWorkspace(context.Context, Input, string) *APIError
}

type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

type service struct {
	dao         Dao
	provisioner Provisioner
	now         func() time.Time
}

const auditPersistenceTimeout = 5 * time.Second

func NewService(dao Dao, provisioner Provisioner) Service {
	return &service{dao: dao, provisioner: provisioner, now: time.Now}
}

func (s *service) Bootstrap(ctx context.Context, input Input) *APIError {
	if err := validate(input); err != nil {
		return &APIError{Status: http.StatusBadRequest, Code: "default_workspace_bootstrap_invalid", Message: err.Error()}
	}
	if s.provisioner == nil || !s.provisioner.Configured() {
		return &APIError{Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_unavailable", Message: "Default-workspace bootstrap is unavailable"}
	}
	bootstrapErr := s.provisioner.BootstrapDefaultWorkspace(ctx, input)
	if errors.Is(bootstrapErr, errUnsupportedControlPlane) {
		return &APIError{Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_unavailable", Message: "Default-workspace bootstrap is unavailable because the control plane does not support it"}
	}
	attempt := &Attempt{
		GatewayID: input.GatewayID, Subject: input.Subject, SubjectType: input.SubjectType,
		Role: input.Role, CorrelationID: logger.GetOperationID(ctx), AttemptedAt: s.now().UTC(),
	}
	if bootstrapErr != nil {
		reason := "default_workspace_bootstrap_failed"
		attempt.Outcome = OutcomeFailed
		attempt.LastError = &reason
	} else {
		attempt.Outcome = OutcomeSucceeded
	}
	auditCtx, cancelAudit := context.WithTimeout(context.Background(), auditPersistenceTimeout)
	defer cancelAudit()
	if auditErr := s.dao.Create(auditCtx, attempt); auditErr != nil {
		if bootstrapErr == nil {
			slog.WarnContext(ctx, "Default-workspace bootstrap succeeded but its audit record could not be persisted",
				"gateway_id", input.GatewayID,
				"subject_type", input.SubjectType,
				"error", auditErr,
			)
			return nil
		}
		return &APIError{Status: http.StatusInternalServerError, Code: "default_workspace_bootstrap_audit_failed", Message: "Default-workspace bootstrap could not be recorded"}
	}
	if bootstrapErr != nil {
		slog.WarnContext(ctx, "Default-workspace bootstrap failed",
			"gateway_id", input.GatewayID,
			"gateway_cluster_id", input.GatewayClusterID,
			"subject_type", input.SubjectType,
			"reason", pb.BootstrapFailureReason(bootstrapErr),
		)
		return &APIError{Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_failed", Message: pb.BootstrapFailureMessage(bootstrapErr)}
	}
	return nil
}

func (s *service) ListWorkspaceMemberships(ctx context.Context, input Input) ([]WorkspaceMembership, *APIError) {
	visibility, problem := s.ListWorkspaceVisibility(ctx, input)
	if problem != nil {
		return nil, problem
	}
	return visibility.Memberships, nil
}

func (s *service) ListWorkspaceVisibility(ctx context.Context, input Input) (WorkspaceVisibility, *APIError) {
	if err := validateWorkspaceVisibilityInput(input); err != nil {
		return WorkspaceVisibility{}, &APIError{Status: http.StatusBadRequest, Code: "default_workspace_bootstrap_invalid", Message: err.Error()}
	}
	if s.provisioner == nil || !s.provisioner.Configured() {
		return WorkspaceVisibility{}, &APIError{Status: http.StatusServiceUnavailable, Code: "default_workspace_bootstrap_unavailable", Message: "Workspace visibility is unavailable"}
	}
	visibility, err := s.provisioner.ListWorkspaceVisibility(ctx, input)
	if err != nil {
		slog.WarnContext(ctx, "Workspace visibility lookup failed",
			"gateway_id", input.GatewayID,
			"gateway_cluster_id", input.GatewayClusterID,
			"reason", pb.BootstrapFailureReason(err),
		)
		return WorkspaceVisibility{}, &APIError{Status: http.StatusServiceUnavailable, Code: "workspace_visibility_unavailable", Message: pb.WorkspaceVisibilityFailureMessage(err)}
	}
	return visibility, nil
}

// EnsureOwnedWorkspace creates one workspace for an automation identity and
// makes that identity the workspace's admin member (GTW-ACC-17). The create and
// the membership are both idempotent, so a retry of an interrupted request
// converges instead of failing.
func (s *service) EnsureOwnedWorkspace(ctx context.Context, input Input, workspace string) *APIError {
	if err := validate(input); err != nil {
		return &APIError{Status: http.StatusBadRequest, Code: "default_workspace_bootstrap_invalid", Message: err.Error()}
	}
	if err := ValidateWorkspaceName(workspace); err != nil {
		return &APIError{Status: http.StatusBadRequest, Code: "workspace_name_invalid", Message: err.Error()}
	}
	if s.provisioner == nil || !s.provisioner.Configured() {
		return &APIError{Status: http.StatusServiceUnavailable, Code: "workspace_creation_unavailable", Message: "Workspace creation is unavailable"}
	}
	alreadyExists, err := s.provisioner.EnsureOwnedWorkspace(ctx, input, workspace)
	if errors.Is(err, errUnsupportedControlPlane) {
		return &APIError{Status: http.StatusServiceUnavailable, Code: "workspace_creation_unavailable", Message: "Workspace creation is unavailable because the control plane does not support it"}
	}
	if err != nil {
		slog.WarnContext(ctx, "Owned workspace creation failed",
			"gateway_id", input.GatewayID,
			"gateway_cluster_id", input.GatewayClusterID,
			"subject_type", input.SubjectType,
			"reason", pb.BootstrapFailureReason(err),
		)
		return &APIError{Status: http.StatusServiceUnavailable, Code: "workspace_creation_failed", Message: pb.BootstrapFailureMessage(err)}
	}
	if alreadyExists {
		return &APIError{
			Status:  http.StatusConflict,
			Code:    "workspace_already_exists",
			Message: fmt.Sprintf("workspace %q already exists on the gateway and is not owned by this identity", workspace),
		}
	}
	return nil
}

func validate(input Input) error {
	if strings.TrimSpace(input.GatewayID) == "" || strings.TrimSpace(input.GatewayNamespace) == "" ||
		strings.TrimSpace(input.GatewayEndpoint) == "" || strings.TrimSpace(input.Issuer) == "" ||
		strings.TrimSpace(input.GatewayClientID) == "" || strings.TrimSpace(input.Subject) == "" {
		return errInvalidInput()
	}
	if input.SubjectType != SubjectTypeUser && input.SubjectType != SubjectTypeServiceAccount {
		return errInvalidInput()
	}
	if input.Role != "user" {
		return errInvalidInput()
	}
	return nil
}

func validateWorkspaceVisibilityInput(input Input) error {
	if strings.TrimSpace(input.GatewayID) == "" || strings.TrimSpace(input.GatewayNamespace) == "" ||
		strings.TrimSpace(input.GatewayEndpoint) == "" || strings.TrimSpace(input.Issuer) == "" ||
		strings.TrimSpace(input.GatewayClientID) == "" {
		return errInvalidInput()
	}
	return nil
}

// Workspace visibility states reported on list responses (GTW-BOOT-08).
const (
	VisibilityAvailable   = "available"
	VisibilityUnavailable = "unavailable"
)

// VisibilityStatus tells a list caller whether the per-item workspaces arrays
// are real data. When Status is VisibilityUnavailable the arrays are empty
// placeholders and Code/Message explain why.
type VisibilityStatus struct {
	Status  string
	Code    string
	Message string
}

// AvailableVisibility reports that workspace memberships were read.
func AvailableVisibility() VisibilityStatus {
	return VisibilityStatus{Status: VisibilityAvailable}
}

// DegradedVisibility converts a workspace lookup problem into an unavailable
// status when the list can still be shown without workspace data. It returns
// false for problems that must fail the whole request, such as a missing
// gateway or an internal error.
func DegradedVisibility(status int, code, message string) (VisibilityStatus, bool) {
	if status != http.StatusServiceUnavailable && status != http.StatusConflict {
		return VisibilityStatus{}, false
	}
	return VisibilityStatus{Status: VisibilityUnavailable, Code: code, Message: message}, true
}
