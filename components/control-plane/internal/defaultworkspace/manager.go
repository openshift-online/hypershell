package defaultworkspace

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

const (
	BootstrapAdminServiceAccountID = "bootstrap-admin"
	BootstrapAdminClientIDPrefix   = "hs-bootstrap-"
	BootstrapAdminDisplayName      = "HyperShell Gateway Bootstrap Admin"
	BootstrapAdminCreatorUserID    = "hypershell-system"
	AccessTokenLifetimeSeconds     = 300

	bootstrapAdminSecretName = "hypershell-bootstrap-admin"
	clientTLSSecretName      = "openshell-client-tls"
	clientIDSecretKey        = "client-id"
	clientUUIDSecretKey      = "client-uuid"
	clientSecretSecretKey    = "client-secret"
	subjectSecretKey         = "subject"
)

var (
	errBootstrapAdminCredentialMissing = errors.New("gateway bootstrap admin exists but its Kubernetes credential is missing")
	errGatewayTLS                      = errors.New("gateway client TLS configuration failed")
	ErrInvalidRequest                  = errors.New("invalid default-workspace bootstrap request")
)

type BootstrapError struct {
	Reason pb.BootstrapFailure
	Cause  error
}

func (e *BootstrapError) Error() string { return e.Cause.Error() }
func (e *BootstrapError) Unwrap() error { return e.Cause }

type Provider interface {
	Configured() bool
	Issuer() string
	ProvisionServiceAccount(context.Context, serviceaccountkeycloak.ServiceAccountSpec) (*serviceaccountkeycloak.ProvisionedServiceAccount, error)
	DeleteManagedServiceAccount(context.Context, string, string) error
	ListManagedClients(context.Context, string) ([]serviceaccountkeycloak.ManagedClient, error)
	GetManagedClient(context.Context, string, string, string) (*serviceaccountkeycloak.ManagedClient, error)
	ClientSecret(ctx context.Context, clientUUID string) (string, error)
}

type OpenShellClient interface {
	AddMember(ctx context.Context, target GatewayTarget, accessToken, workspace, subject, role string) error
	HasWorkspaceMember(ctx context.Context, target GatewayTarget, accessToken, workspace, subject string) (bool, error)
	ListWorkspaceVisibility(ctx context.Context, target GatewayTarget, accessToken string) (WorkspaceVisibility, error)
	WorkspaceExists(ctx context.Context, target GatewayTarget, accessToken, workspace string) (bool, error)
	CreateWorkspace(ctx context.Context, target GatewayTarget, accessToken, workspace string) error
}

type WorkspaceMembership struct {
	Workspace string
	Subject   string
}

type WorkspaceVisibility struct {
	Workspaces  []string
	Memberships []WorkspaceMembership
}

type AdminSpec struct {
	GatewayID        string
	GatewayNamespace string
	Issuer           string
	GatewayClientID  string
}

type MemberRequest struct {
	AdminSpec
	// Endpoint is the gateway's public route, used when the gateway runs on
	// another managed cluster.
	Endpoint string
	// GatewayClusterID is the managed cluster that hosts the gateway.
	GatewayClusterID string
	Subject          string
	SubjectType      string
	Role             string
}

type VisibilityRequest struct {
	AdminSpec
	// Endpoint is the gateway's public route, used when the gateway runs on
	// another managed cluster.
	Endpoint string
	// GatewayClusterID is the managed cluster that hosts the gateway.
	GatewayClusterID string
}

// OwnedWorkspaceResult reports whether the workspace the caller asked for
// already existed on the gateway. The API server fails a request closed when it
// did, so an automation identity never gains admin membership in a workspace it
// did not create.
type OwnedWorkspaceResult struct {
	AlreadyExists bool
}

// OwnedWorkspaceRequest asks the manager to create one workspace with the
// gateway bootstrap admin and make Subject its workspace admin (GTW-ACC-17).
type OwnedWorkspaceRequest struct {
	AdminSpec
	// Endpoint is the gateway's public route, used when the gateway runs on
	// another managed cluster.
	Endpoint string
	// GatewayClusterID is the managed cluster that hosts the gateway.
	GatewayClusterID string
	// Workspace is the validated workspace name to create.
	Workspace string
	// Subject is the OIDC subject that becomes the workspace admin member.
	Subject string
}

type bootstrapAdmin struct {
	ClientID     string
	ClientUUID   string
	ClientSecret string
	Subject      string
}

type Manager struct {
	provider   Provider
	kube       kubernetes.Interface
	openShell  OpenShellClient
	httpClient *http.Client
	locks      sync.Map
	tokenCache sync.Map
	// localClusterID is the cluster this control plane registered as.
	localClusterID atomic.Value
}

func NewManager(provider Provider, kube kubernetes.Interface, openShell OpenShellClient) *Manager {
	return &Manager{
		provider: provider, kube: kube, openShell: openShell,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (m *Manager) Configured() bool {
	return m != nil && m.provider != nil && m.provider.Configured() && m.kube != nil && m.openShell != nil
}

func (m *Manager) AddMember(ctx context.Context, request MemberRequest) error {
	if !m.Configured() {
		return errors.New("default-workspace bootstrap manager is not configured")
	}
	if err := validateMemberRequest(request); err != nil {
		return err
	}
	target, accessToken, err := m.gatewayAccess(ctx, request.AdminSpec, request.GatewayClusterID, request.Endpoint)
	if err != nil {
		return err
	}
	if err := m.openShell.AddMember(ctx, target, accessToken, "default", request.Subject, request.Role); err != nil {
		if status.Code(err) == codes.AlreadyExists {
			return nil
		}
		if status.Code(err) == codes.FailedPrecondition {
			alreadyMember, checkErr := m.openShell.HasWorkspaceMember(
				ctx, target, accessToken, "default", request.Subject,
			)
			if checkErr != nil {
				return gatewayCallError(checkErr)
			}
			if alreadyMember {
				return nil
			}
		}
		return gatewayCallError(err)
	}
	return nil
}

// gatewayCallError classifies a failed OpenShell call into a stable reason.
func gatewayCallError(err error) error {
	reason := pb.BootstrapWorkspaceRejected
	switch status.Code(err) {
	case codes.Unavailable:
		reason = pb.BootstrapGatewayConnection
	case codes.Unimplemented:
		reason = pb.BootstrapGatewayUnsupported
	case codes.PermissionDenied, codes.Unauthenticated:
		reason = pb.BootstrapGatewayDenied
	}
	if errors.Is(err, errGatewayTLS) {
		reason = pb.BootstrapGatewayConnection
	}
	return &BootstrapError{Reason: reason, Cause: err}
}

// EnsureOwnedWorkspace creates a workspace on the gateway with the gateway
// bootstrap admin identity and adds the requesting subject to it with workspace
// role admin, so an automation identity can own workspaces without holding the
// gateway's admin role (GTW-ACC-17). It is idempotent for the membership it
// writes, but it never adopts an existing workspace: a name that already exists
// on the gateway is reported back with AlreadyExists and left untouched.
func (m *Manager) EnsureOwnedWorkspace(ctx context.Context, request OwnedWorkspaceRequest) (OwnedWorkspaceResult, error) {
	if !m.Configured() {
		return OwnedWorkspaceResult{}, errors.New("default-workspace bootstrap manager is not configured")
	}
	if err := validateOwnedWorkspaceRequest(request); err != nil {
		return OwnedWorkspaceResult{}, err
	}
	target, accessToken, err := m.gatewayAccess(ctx, request.AdminSpec, request.GatewayClusterID, request.Endpoint)
	if err != nil {
		return OwnedWorkspaceResult{}, err
	}
	exists, err := m.openShell.WorkspaceExists(ctx, target, accessToken, request.Workspace)
	if err != nil {
		return OwnedWorkspaceResult{}, gatewayCallError(fmt.Errorf("check workspace %q: %w", request.Workspace, err))
	}
	if exists {
		return OwnedWorkspaceResult{AlreadyExists: true}, nil
	}
	if err := m.openShell.CreateWorkspace(ctx, target, accessToken, request.Workspace); err != nil {
		if status.Code(err) == codes.AlreadyExists {
			return OwnedWorkspaceResult{AlreadyExists: true}, nil
		}
		return OwnedWorkspaceResult{}, gatewayCallError(fmt.Errorf("create workspace %q: %w", request.Workspace, err))
	}
	if err := m.openShell.AddMember(ctx, target, accessToken, request.Workspace, request.Subject, "admin"); err != nil {
		if status.Code(err) == codes.FailedPrecondition {
			alreadyMember, checkErr := m.openShell.HasWorkspaceMember(
				ctx, target, accessToken, request.Workspace, request.Subject,
			)
			if checkErr != nil {
				return OwnedWorkspaceResult{}, gatewayCallError(checkErr)
			}
			if alreadyMember {
				return OwnedWorkspaceResult{}, nil
			}
		}
		return OwnedWorkspaceResult{}, gatewayCallError(fmt.Errorf("add workspace admin %q to %q: %w", request.Subject, request.Workspace, err))
	}
	return OwnedWorkspaceResult{}, nil
}

func (m *Manager) ListWorkspaceMemberships(ctx context.Context, request VisibilityRequest) ([]WorkspaceMembership, error) {
	visibility, err := m.ListWorkspaceVisibility(ctx, request)
	if err != nil {
		return nil, err
	}
	return visibility.Memberships, nil
}

func (m *Manager) ListWorkspaceVisibility(ctx context.Context, request VisibilityRequest) (WorkspaceVisibility, error) {
	if !m.Configured() {
		return WorkspaceVisibility{}, errors.New("default-workspace bootstrap manager is not configured")
	}
	if err := validateVisibilityRequest(request); err != nil {
		return WorkspaceVisibility{}, err
	}
	target, accessToken, err := m.gatewayAccess(ctx, request.AdminSpec, request.GatewayClusterID, request.Endpoint)
	if err != nil {
		return WorkspaceVisibility{}, err
	}
	visibility, err := m.openShell.ListWorkspaceVisibility(ctx, target, accessToken)
	if err != nil {
		return WorkspaceVisibility{}, gatewayCallError(fmt.Errorf("list gateway workspace memberships: %w", err))
	}
	return visibility, nil
}

func clusterLocalGatewayEndpoint(namespace string) string {
	return fmt.Sprintf("https://openshell-gateway.%s.svc.cluster.local:8080", namespace)
}

func (m *Manager) EnsureAdmin(ctx context.Context, spec AdminSpec) error {
	_, err := m.ensureAdmin(ctx, spec)
	return err
}

func (m *Manager) ensureAdmin(ctx context.Context, spec AdminSpec) (*bootstrapAdmin, error) {
	if err := validateAdminSpec(spec); err != nil {
		return nil, err
	}
	lock, _ := m.locks.LoadOrStore(spec.GatewayID, &sync.Mutex{})
	mutex := lock.(*sync.Mutex)
	mutex.Lock()
	defer mutex.Unlock()

	admin, err := m.readAdmin(ctx, spec.GatewayNamespace)
	if err != nil {
		return nil, err
	}
	liveClient, err := m.provider.GetManagedClient(
		ctx, BootstrapAdminClientIDPrefix+spec.GatewayID, spec.GatewayID, BootstrapAdminServiceAccountID,
	)
	if err != nil {
		return nil, fmt.Errorf("check existing gateway bootstrap admin: %w", err)
	}
	if admin != nil {
		if liveClient != nil {
			if admin.ClientID == liveClient.ClientID && admin.ClientUUID == liveClient.UUID {
				return admin, nil
			}
			return nil, errBootstrapAdminCredentialMissing
		}
		if err := m.kube.CoreV1().Secrets(spec.GatewayNamespace).Delete(
			ctx, bootstrapAdminSecretName, metav1.DeleteOptions{},
		); err != nil && !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("remove stale gateway bootstrap admin secret: %w", err)
		}
	} else if liveClient != nil {
		return nil, errBootstrapAdminCredentialMissing
	}

	provisioned, err := m.provider.ProvisionServiceAccount(ctx, serviceaccountkeycloak.ServiceAccountSpec{
		ClientID:    BootstrapAdminClientIDPrefix + spec.GatewayID,
		DisplayName: BootstrapAdminDisplayName, GatewayClientID: spec.GatewayClientID,
		GatewayID: spec.GatewayID, ServiceAccountID: BootstrapAdminServiceAccountID,
		CreatorUserID: BootstrapAdminCreatorUserID, Role: serviceaccountkeycloak.RoleAdmin,
		ExpectedIssuer: spec.Issuer, AccessTokenLifetimeSeconds: AccessTokenLifetimeSeconds,
	})
	if err != nil {
		return nil, fmt.Errorf("provision gateway bootstrap admin: %w", err)
	}
	admin = &bootstrapAdmin{
		ClientID: provisioned.ClientID, ClientUUID: provisioned.ClientUUID,
		ClientSecret: provisioned.ClientSecret, Subject: provisioned.Subject,
	}
	if err := m.writeAdmin(ctx, spec.GatewayNamespace, admin); err != nil {
		_ = m.provider.DeleteManagedServiceAccount(ctx, spec.GatewayID, BootstrapAdminServiceAccountID)
		return nil, fmt.Errorf("store gateway bootstrap admin credential: %w", err)
	}
	m.recordAdminEvent(ctx, spec.GatewayNamespace, spec.GatewayID, "BootstrapAdminCreated", corev1.EventTypeNormal, "HyperShell created the gateway bootstrap admin")
	return admin, nil
}

func (m *Manager) recordAdminEvent(ctx context.Context, namespace, gatewayID, reason, eventType, message string) {
	event := &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "bootstrap-admin-",
			Namespace:    namespace,
		},
		InvolvedObject: corev1.ObjectReference{
			Kind:      "Gateway",
			Name:      gatewayID,
			Namespace: namespace,
		},
		Reason:  reason,
		Message: message,
		Type:    eventType,
		Source:  corev1.EventSource{Component: "hypershell-control-plane"},
	}
	if _, err := m.kube.CoreV1().Events(namespace).Create(ctx, event, metav1.CreateOptions{}); err != nil {
		slog.WarnContext(ctx, "Failed to record gateway bootstrap-admin event",
			"gateway_id", gatewayID,
			"namespace", namespace,
			"reason", reason,
			"error", err,
		)
	}
}

func (m *Manager) readAdmin(ctx context.Context, namespace string) (*bootstrapAdmin, error) {
	secret, err := m.kube.CoreV1().Secrets(namespace).Get(ctx, bootstrapAdminSecretName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read gateway bootstrap admin secret: %w", err)
	}
	admin := &bootstrapAdmin{
		ClientID: string(secret.Data[clientIDSecretKey]), ClientUUID: string(secret.Data[clientUUIDSecretKey]),
		ClientSecret: string(secret.Data[clientSecretSecretKey]), Subject: string(secret.Data[subjectSecretKey]),
	}
	if admin.ClientID == "" || admin.ClientUUID == "" || admin.ClientSecret == "" || admin.Subject == "" {
		return nil, errBootstrapAdminCredentialMissing
	}
	return admin, nil
}

func (m *Manager) writeAdmin(ctx context.Context, namespace string, admin *bootstrapAdmin) error {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      bootstrapAdminSecretName,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "hypershell-control-plane",
				"hypershell.io/component":      "default-workspace-bootstrap",
			},
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{
			clientIDSecretKey: []byte(admin.ClientID), clientUUIDSecretKey: []byte(admin.ClientUUID),
			clientSecretSecretKey: []byte(admin.ClientSecret), subjectSecretKey: []byte(admin.Subject),
		},
	}
	_, err := m.kube.CoreV1().Secrets(namespace).Create(ctx, secret, metav1.CreateOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return err
	}
	existing, getErr := m.kube.CoreV1().Secrets(namespace).Get(ctx, secret.Name, metav1.GetOptions{})
	if getErr != nil {
		return getErr
	}
	if existing.Data == nil {
		return errBootstrapAdminCredentialMissing
	}
	if !secretValuesEqual(string(existing.Data[clientIDSecretKey]), admin.ClientID) ||
		!secretValuesEqual(string(existing.Data[clientUUIDSecretKey]), admin.ClientUUID) ||
		!secretValuesEqual(string(existing.Data[clientSecretSecretKey]), admin.ClientSecret) ||
		!secretValuesEqual(string(existing.Data[subjectSecretKey]), admin.Subject) {
		return errBootstrapAdminCredentialMissing
	}
	return nil
}

func secretValuesEqual(actual, expected string) bool {
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1
}

func validateAdminSpec(spec AdminSpec) error {
	if strings.TrimSpace(spec.GatewayID) == "" || strings.TrimSpace(spec.GatewayNamespace) == "" ||
		strings.TrimSpace(spec.Issuer) == "" || strings.TrimSpace(spec.GatewayClientID) == "" {
		return errors.New("gateway ID, namespace, issuer, and gateway client ID are required")
	}
	return nil
}

func validateMemberRequest(request MemberRequest) error {
	if err := validateAdminSpec(request.AdminSpec); err != nil {
		return err
	}
	if strings.TrimSpace(request.Endpoint) == "" || strings.TrimSpace(request.Subject) == "" ||
		request.Role != "user" ||
		(request.SubjectType != "user" && request.SubjectType != "service_account") {
		return fmt.Errorf("%w: gateway endpoint, subject, subject type, and role user are required", ErrInvalidRequest)
	}
	return nil
}

func validateVisibilityRequest(request VisibilityRequest) error {
	if err := validateAdminSpec(request.AdminSpec); err != nil {
		return err
	}
	if strings.TrimSpace(request.Endpoint) == "" {
		return fmt.Errorf("%w: gateway endpoint is required", ErrInvalidRequest)
	}
	return nil
}

func validateOwnedWorkspaceRequest(request OwnedWorkspaceRequest) error {
	if err := validateVisibilityRequest(VisibilityRequest{
		AdminSpec: request.AdminSpec, Endpoint: request.Endpoint, GatewayClusterID: request.GatewayClusterID,
	}); err != nil {
		return err
	}
	if strings.TrimSpace(request.Workspace) == "" || strings.TrimSpace(request.Subject) == "" {
		return fmt.Errorf("%w: workspace and subject are required", ErrInvalidRequest)
	}
	return nil
}
