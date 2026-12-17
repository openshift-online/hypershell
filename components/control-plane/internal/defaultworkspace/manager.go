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
	"github.com/openshift-online/hypershell/components/control-plane/internal/ctxlock"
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
	ServiceAccountSubject(ctx context.Context, clientUUID string) (string, error)
}

type OpenShellClient interface {
	AddMember(ctx context.Context, target GatewayTarget, accessToken, subject, role string) error
	HasWorkspaceMember(ctx context.Context, target GatewayTarget, accessToken, workspace, subject string) (bool, error)
	ListWorkspaceVisibility(ctx context.Context, target GatewayTarget, accessToken string) (WorkspaceVisibility, error)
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

func (m *Manager) AddMember(ctx context.Context, request MemberRequest) (err error) {
	if !m.Configured() {
		return errors.New("default-workspace bootstrap manager is not configured")
	}
	if err := validateMemberRequest(request); err != nil {
		return err
	}
	timing := startCallTiming(ctx, "add_member", request.GatewayID)
	defer func() { timing.log(ctx, err) }()
	target, accessToken, err := m.gatewayAccess(ctx, timing, request.AdminSpec, request.GatewayClusterID, request.Endpoint)
	if err != nil {
		return err
	}
	gatewayStarted := time.Now()
	defer timing.recordGateway(gatewayStarted)
	if err := m.openShell.AddMember(ctx, target, accessToken, request.Subject, request.Role); err != nil {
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

func (m *Manager) ListWorkspaceMemberships(ctx context.Context, request VisibilityRequest) ([]WorkspaceMembership, error) {
	visibility, err := m.ListWorkspaceVisibility(ctx, request)
	if err != nil {
		return nil, err
	}
	return visibility.Memberships, nil
}

func (m *Manager) ListWorkspaceVisibility(ctx context.Context, request VisibilityRequest) (_ WorkspaceVisibility, err error) {
	if !m.Configured() {
		return WorkspaceVisibility{}, errors.New("default-workspace bootstrap manager is not configured")
	}
	if err := validateVisibilityRequest(request); err != nil {
		return WorkspaceVisibility{}, err
	}
	timing := startCallTiming(ctx, "workspace_visibility", request.GatewayID)
	defer func() { timing.log(ctx, err) }()
	target, accessToken, err := m.gatewayAccess(ctx, timing, request.AdminSpec, request.GatewayClusterID, request.Endpoint)
	if err != nil {
		return WorkspaceVisibility{}, err
	}
	gatewayStarted := time.Now()
	visibility, err := m.openShell.ListWorkspaceVisibility(ctx, target, accessToken)
	timing.recordGateway(gatewayStarted)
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
	// Fast path: an existing admin whose credential matches the live client
	// needs no write, so it takes no lock. Calls of the access facade then
	// never wait for another call that holds the gateway's lock while it calls
	// Keycloak (GTW-ACC-18). Only a create or a repair takes the lock.
	if admin, ok, err := m.existingAdmin(ctx, spec); err != nil || ok {
		return admin, err
	}
	// A create or repair holds the lock while it calls Keycloak; a call that
	// waits for it still ends at its own deadline (GTW-ACC-18).
	lock, _ := m.locks.LoadOrStore(spec.GatewayID, &ctxlock.Mutex{})
	mutex := lock.(*ctxlock.Mutex)
	if err := mutex.Lock(ctx); err != nil {
		return nil, fmt.Errorf("wait for the gateway bootstrap admin: %w", err)
	}
	defer mutex.Unlock()

	admin, err := m.readAdmin(ctx, spec.GatewayNamespace)
	// A Secret with an empty field cannot authenticate: treat it like a missing
	// or mismatched Secret and repair it below (GTW-BOOT-01.07).
	unusable := errors.Is(err, errBootstrapAdminCredentialMissing)
	if err != nil && !unusable {
		return nil, err
	}
	liveClient, err := m.provider.GetManagedClient(
		ctx, BootstrapAdminClientIDPrefix+spec.GatewayID, spec.GatewayID, BootstrapAdminServiceAccountID,
	)
	if err != nil {
		return nil, fmt.Errorf("check existing gateway bootstrap admin: %w", err)
	}
	if liveClient != nil {
		if admin != nil && admin.ClientID == liveClient.ClientID && admin.ClientUUID == liveClient.UUID {
			return admin, nil
		}
		// The Secret is missing, incomplete, or names a different client, but
		// this gateway's managed client survives: rebuild the Secret from it
		// (GTW-BOOT-01.05 to GTW-BOOT-01.07).
		return m.rebuildAdminFromLiveClient(ctx, spec, liveClient)
	}
	if admin != nil || unusable {
		if err := m.kube.CoreV1().Secrets(spec.GatewayNamespace).Delete(
			ctx, bootstrapAdminSecretName, metav1.DeleteOptions{},
		); err != nil && !apierrors.IsNotFound(err) {
			return nil, fmt.Errorf("remove stale gateway bootstrap admin secret: %w", err)
		}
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

// rebuildAdminFromLiveClient restores the bootstrap-admin credential Secret from
// the gateway's own managed Keycloak client (already confirmed by
// GetManagedClient) when the Secret is missing, incomplete, or names a
// different client (GTW-BOOT-01). It reads the client secret and subject from
// Keycloak - it never rotates the secret, changes the client's roles, or
// provisions a client - so the restored Secret equals what Keycloak already
// serves. The existing Secret is replaced only after both reads succeed. The
// caller holds the per-gateway lock.
func (m *Manager) rebuildAdminFromLiveClient(ctx context.Context, spec AdminSpec, liveClient *serviceaccountkeycloak.ManagedClient) (*bootstrapAdmin, error) {
	secret, err := m.provider.ClientSecret(ctx, liveClient.UUID)
	if err != nil {
		return nil, fmt.Errorf("read gateway bootstrap admin client secret: %w", err)
	}
	subject, err := m.provider.ServiceAccountSubject(ctx, liveClient.UUID)
	if err != nil {
		return nil, fmt.Errorf("read gateway bootstrap admin subject: %w", err)
	}
	admin := &bootstrapAdmin{
		ClientID: liveClient.ClientID, ClientUUID: liveClient.UUID,
		ClientSecret: secret, Subject: subject,
	}
	if err := m.replaceAdmin(ctx, spec.GatewayNamespace, admin); err != nil {
		return nil, fmt.Errorf("restore gateway bootstrap admin credential: %w", err)
	}
	m.recordAdminEvent(ctx, spec.GatewayNamespace, spec.GatewayID, "BootstrapAdminRecovered", corev1.EventTypeNormal, "HyperShell rebuilt the gateway bootstrap admin credential from the surviving Keycloak client")
	return admin, nil
}

// existingAdmin returns the stored admin when its credential matches the live
// Keycloak client. ok is false when the admin must be created or repaired.
func (m *Manager) existingAdmin(ctx context.Context, spec AdminSpec) (*bootstrapAdmin, bool, error) {
	admin, err := m.readAdmin(ctx, spec.GatewayNamespace)
	if errors.Is(err, errBootstrapAdminCredentialMissing) {
		// An incomplete Secret is repaired under the lock.
		return nil, false, nil
	}
	if err != nil || admin == nil {
		return nil, false, err
	}
	liveClient, err := m.provider.GetManagedClient(
		ctx, BootstrapAdminClientIDPrefix+spec.GatewayID, spec.GatewayID, BootstrapAdminServiceAccountID,
	)
	if err != nil {
		return nil, false, fmt.Errorf("check existing gateway bootstrap admin: %w", err)
	}
	if liveClient == nil || admin.ClientID != liveClient.ClientID || admin.ClientUUID != liveClient.UUID {
		return nil, false, nil
	}
	return admin, true, nil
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

func bootstrapAdminSecret(namespace string, admin *bootstrapAdmin) *corev1.Secret {
	return &corev1.Secret{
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
}

// replaceAdmin writes admin to the credential Secret, updating an existing
// Secret in place or creating a missing one. A Secret of another type cannot
// be updated to Opaque, so it is deleted (only that object, by UID) and
// created again.
func (m *Manager) replaceAdmin(ctx context.Context, namespace string, admin *bootstrapAdmin) error {
	secrets := m.kube.CoreV1().Secrets(namespace)
	desired := bootstrapAdminSecret(namespace, admin)
	existing, err := secrets.Get(ctx, bootstrapAdminSecretName, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err):
		_, err = secrets.Create(ctx, desired, metav1.CreateOptions{})
		return err
	case err != nil:
		return err
	case existing.Type != "" && existing.Type != corev1.SecretTypeOpaque:
		uid := existing.UID
		if err := secrets.Delete(ctx, bootstrapAdminSecretName, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &uid},
		}); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("remove gateway bootstrap admin secret of type %q: %w", existing.Type, err)
		}
		_, err = secrets.Create(ctx, desired, metav1.CreateOptions{})
		return err
	}
	updated := existing.DeepCopy()
	if updated.Labels == nil {
		updated.Labels = map[string]string{}
	}
	for key, value := range desired.Labels {
		updated.Labels[key] = value
	}
	updated.Type = corev1.SecretTypeOpaque
	updated.Data = desired.Data
	updated.StringData = nil
	_, err = secrets.Update(ctx, updated, metav1.UpdateOptions{})
	return err
}

func (m *Manager) writeAdmin(ctx context.Context, namespace string, admin *bootstrapAdmin) error {
	secret := bootstrapAdminSecret(namespace, admin)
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
