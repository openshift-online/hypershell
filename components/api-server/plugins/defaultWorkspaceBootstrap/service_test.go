package defaultWorkspaceBootstrap

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
)

func TestBootstrapRecordsASafeSuccessAttempt(t *testing.T) {
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	dao := &fakeDao{}
	provisioner := &fakeProvisioner{}
	service := NewService(dao, provisioner).(*service)
	service.now = func() time.Time { return now }

	if problem := service.Bootstrap(t.Context(), validInput()); problem != nil {
		t.Fatalf("Bootstrap() problem = %#v", problem)
	}
	if len(dao.attempts) != 1 {
		t.Fatalf("attempts = %#v", dao.attempts)
	}
	attempt := dao.attempts[0]
	if attempt.Outcome != OutcomeSucceeded || attempt.LastError != nil || !attempt.AttemptedAt.Equal(now) {
		t.Fatalf("attempt = %#v", attempt)
	}
}

func TestBootstrapRecordsASafeFailureAttempt(t *testing.T) {
	dao := &fakeDao{}
	provisioner := &fakeProvisioner{err: errors.New("client secret super-secret is invalid")}
	service := NewService(dao, provisioner)

	problem := service.Bootstrap(t.Context(), validInput())
	if problem == nil || problem.Status != 503 || problem.Code != "default_workspace_bootstrap_failed" {
		t.Fatalf("Bootstrap() problem = %#v", problem)
	}
	if problem.Message != "HyperShell could not add this identity to the default workspace." {
		t.Fatalf("Bootstrap() message = %q", problem.Message)
	}
	if len(dao.attempts) != 1 || dao.attempts[0].Outcome != OutcomeFailed ||
		dao.attempts[0].LastError == nil || *dao.attempts[0].LastError != "default_workspace_bootstrap_failed" {
		t.Fatalf("attempts = %#v", dao.attempts)
	}
}

func TestBootstrapReportsRecognizedFailureDetails(t *testing.T) {
	provisioner := &fakeProvisioner{err: pb.BootstrapFailureStatus(pb.BootstrapAdminAuthentication)}
	problem := NewService(&fakeDao{}, provisioner).Bootstrap(t.Context(), validInput())
	if problem == nil || problem.Code != "default_workspace_bootstrap_failed" ||
		problem.Message != "HyperShell could not sign in to Keycloak as the gateway's bootstrap admin." {
		t.Fatalf("Bootstrap() problem = %#v", problem)
	}
}

func TestBootstrapFailsClosedWhenProvisionerIsUnavailable(t *testing.T) {
	dao := &fakeDao{}
	problem := NewService(dao, nil).Bootstrap(t.Context(), validInput())
	if problem == nil || problem.Status != 503 || problem.Code != "default_workspace_bootstrap_unavailable" {
		t.Fatalf("Bootstrap() problem = %#v", problem)
	}
	if len(dao.attempts) != 0 {
		t.Fatalf("attempts = %#v", dao.attempts)
	}
}

func TestBootstrapReportsUnsupportedControlPlaneAsUnavailable(t *testing.T) {
	service := NewService(&fakeDao{}, &fakeProvisioner{err: errUnsupportedControlPlane})

	problem := service.Bootstrap(t.Context(), validInput())
	if problem == nil || problem.Status != http.StatusServiceUnavailable || problem.Code != "default_workspace_bootstrap_unavailable" {
		t.Fatalf("Bootstrap() problem = %#v, want unavailable", problem)
	}
}

func TestBootstrapSucceedsWhenAuditPersistenceFailsAfterOpenShellSuccess(t *testing.T) {
	dao := &fakeDao{err: errors.New("database unavailable")}
	service := NewService(dao, &fakeProvisioner{})

	if problem := service.Bootstrap(t.Context(), validInput()); problem != nil {
		t.Fatalf("Bootstrap() problem = %#v, want nil", problem)
	}
	if len(dao.attempts) != 0 {
		t.Fatalf("attempts = %#v, want no persisted attempt", dao.attempts)
	}
}

func validInput() Input {
	return Input{
		GatewayID: "gateway-id", GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", Issuer: "https://issuer.example/realms/hypershell",
		GatewayClientID: "gateway-client", Subject: "subject-id", SubjectType: SubjectTypeUser, Role: "user",
	}
}

type fakeDao struct {
	attempts []*Attempt
	err      error
}

func (f *fakeDao) Create(_ context.Context, attempt *Attempt) error {
	if f.err != nil {
		return f.err
	}
	f.attempts = append(f.attempts, attempt)
	return nil
}

type fakeProvisioner struct {
	err           error
	workspace     string
	workspaceCall int
	alreadyExists bool
}

func (f *fakeProvisioner) Configured() bool { return true }

func (f *fakeProvisioner) BootstrapDefaultWorkspace(context.Context, Input) error {
	return f.err
}

func (f *fakeProvisioner) ListWorkspaceMemberships(context.Context, Input) ([]WorkspaceMembership, error) {
	return nil, f.err
}

func (f *fakeProvisioner) ListWorkspaceVisibility(context.Context, Input) (WorkspaceVisibility, error) {
	return WorkspaceVisibility{}, f.err
}

func (f *fakeProvisioner) EnsureOwnedWorkspace(_ context.Context, _ Input, workspace string) (bool, error) {
	f.workspaceCall++
	f.workspace = workspace
	return f.alreadyExists, f.err
}

// Verifies: GTW-ACC-17.05
func TestEnsureOwnedWorkspaceIsIdempotentForTheCaller(t *testing.T) {
	provisioner := &fakeProvisioner{}
	service := NewService(&fakeDao{}, provisioner)
	if problem := service.EnsureOwnedWorkspace(t.Context(), validInput(), "oce-team-a"); problem != nil {
		t.Fatalf("EnsureOwnedWorkspace() problem = %#v", problem)
	}
	if provisioner.workspaceCall != 1 || provisioner.workspace != "oce-team-a" {
		t.Fatalf("provisioner calls = %d, workspace = %q", provisioner.workspaceCall, provisioner.workspace)
	}
}

// Verifies: GTW-ACC-17.07
func TestEnsureOwnedWorkspaceFailsClosedWhenTheWorkspaceAlreadyExists(t *testing.T) {
	provisioner := &fakeProvisioner{alreadyExists: true}
	problem := NewService(&fakeDao{}, provisioner).EnsureOwnedWorkspace(t.Context(), validInput(), "oce-team-a")
	if problem == nil || problem.Status != 409 || problem.Code != "workspace_already_exists" {
		t.Fatalf("EnsureOwnedWorkspace() problem = %#v", problem)
	}
}

func TestEnsureOwnedWorkspaceRejectsAnInvalidNameBeforeAnyGatewayCall(t *testing.T) {
	provisioner := &fakeProvisioner{}
	problem := NewService(&fakeDao{}, provisioner).EnsureOwnedWorkspace(t.Context(), validInput(), "Not A Name")
	if problem == nil || problem.Status != 400 || problem.Code != "workspace_name_invalid" {
		t.Fatalf("EnsureOwnedWorkspace() problem = %#v", problem)
	}
	if provisioner.workspaceCall != 0 {
		t.Fatalf("provisioner calls = %d, want 0", provisioner.workspaceCall)
	}
}

func TestEnsureOwnedWorkspaceFailsClosedWhenTheProvisionerIsUnavailable(t *testing.T) {
	problem := NewService(&fakeDao{}, nil).EnsureOwnedWorkspace(t.Context(), validInput(), "oce-team-a")
	if problem == nil || problem.Status != 503 || problem.Code != "workspace_creation_unavailable" {
		t.Fatalf("EnsureOwnedWorkspace() problem = %#v", problem)
	}
}

func TestEnsureOwnedWorkspaceMapsAGatewayFailureTo503(t *testing.T) {
	provisioner := &fakeProvisioner{err: pb.BootstrapFailureStatus(pb.BootstrapGatewayDenied)}
	problem := NewService(&fakeDao{}, provisioner).EnsureOwnedWorkspace(t.Context(), validInput(), "oce-team-a")
	if problem == nil || problem.Status != 503 || problem.Code != "workspace_creation_failed" {
		t.Fatalf("EnsureOwnedWorkspace() problem = %#v", problem)
	}
}

func TestWorkspaceVisibilityReportsRecognizedFailureDetails(t *testing.T) {
	provisioner := &fakeProvisioner{err: pb.BootstrapFailureStatus(pb.BootstrapGatewayConnection)}
	input := validInput()
	input.Subject, input.SubjectType, input.Role = "", "", ""
	_, problem := NewService(&fakeDao{}, provisioner).ListWorkspaceVisibility(t.Context(), input)
	if problem == nil || problem.Code != "workspace_visibility_unavailable" ||
		problem.Message != "HyperShell could not connect to the OpenShell gateway to read workspace memberships." {
		t.Fatalf("ListWorkspaceVisibility() problem = %#v", problem)
	}
}

func TestBootstrapFailureReasonIsSafeToLog(t *testing.T) {
	if got := pb.BootstrapFailureReason(pb.BootstrapFailureStatus(pb.BootstrapAdminUnavailable)); got != "ADMIN_UNAVAILABLE" {
		t.Fatalf("BootstrapFailureReason() = %q", got)
	}
	if got := pb.BootstrapFailureReason(errors.New("private detail")); got != "Unknown" {
		t.Fatalf("BootstrapFailureReason() = %q, want status code name", got)
	}
}
