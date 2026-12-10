package serviceaccountprovisioner

import (
	"context"
	"errors"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/psaidentity"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// PlatformProvider is the Keycloak side of a PlatformServiceAccount
// (specs/platform/platform-service-accounts.spec.md).
type PlatformProvider interface {
	Configured() bool
	ProvisionPlatformServiceAccount(context.Context, serviceaccountkeycloak.PlatformServiceAccountSpec) (*serviceaccountkeycloak.ProvisionedPlatformServiceAccount, error)
	RegeneratePlatformServiceAccountSecret(ctx context.Context, clientUUID, serviceAccountID string) (string, error)
	SetPlatformServiceAccountEnabled(ctx context.Context, clientUUID, serviceAccountID string, enabled bool) error
	DeletePlatformServiceAccount(ctx context.Context, clientUUID, serviceAccountID string) error
}

// PlatformServer serves PlatformServiceAccountProvisionerService on the same
// private in-cluster channel as Server.
type PlatformServer struct {
	pb.UnimplementedPlatformServiceAccountProvisionerServiceServer
	provider PlatformProvider
	// identity runs the per-account steps of imported accounts that the
	// identity reconciler shares (PLAT-PSA-29). Nil when
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE is unset.
	identity *psaidentity.Identity
	// imported detects the client of an imported account for RegenerateSecret
	// and Delete. It is set even when identity is nil.
	imported serviceaccountkeycloak.ImportedIdentityKeycloak
}

// PlatformOption configures optional dependencies of a PlatformServer.
type PlatformOption func(*PlatformServer)

// WithImportedIdentity enables the imported provision path. identity also
// provides the Keycloak port that detects imported clients.
func WithImportedIdentity(identity *psaidentity.Identity) PlatformOption {
	return func(s *PlatformServer) {
		s.identity = identity
		if identity != nil && identity.Keycloak != nil {
			s.imported = identity.Keycloak
		}
	}
}

// WithImportedKeycloak sets the Keycloak port that detects the client of an
// imported account, without enabling the imported provision path.
func WithImportedKeycloak(keycloak serviceaccountkeycloak.ImportedIdentityKeycloak) PlatformOption {
	return func(s *PlatformServer) {
		if s.imported == nil {
			s.imported = keycloak
		}
	}
}

func NewPlatformServer(provider PlatformProvider, opts ...PlatformOption) *PlatformServer {
	s := &PlatformServer{provider: provider}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *PlatformServer) Provision(ctx context.Context, request *pb.PlatformServiceAccountProvisionRequest) (*pb.PlatformServiceAccountProvisionResponse, error) {
	if problem := s.available(); problem != nil {
		return nil, problem
	}
	spec := request.GetSpec()
	if spec == nil {
		return nil, status.Error(codes.InvalidArgument, "platform service-account specification is required")
	}
	if spec.GetClientId() == "" || spec.GetServiceAccountId() == "" || spec.GetExpectedIssuer() == "" {
		return nil, status.Error(codes.InvalidArgument, "client ID, service-account ID, and expected issuer are required")
	}
	if spec.GetAccessTokenLifetimeSeconds() < 0 || spec.GetAccessTokenLifetimeSeconds() > 900 {
		return nil, status.Error(codes.InvalidArgument, "access-token lifetime must not exceed 900 seconds")
	}
	if request.GetImported() {
		return s.provisionImported(ctx, spec)
	}
	provisioned, err := s.provider.ProvisionPlatformServiceAccount(ctx, serviceaccountkeycloak.PlatformServiceAccountSpec{
		ClientID: spec.GetClientId(), DisplayName: spec.GetDisplayName(),
		ServiceAccountID: spec.GetServiceAccountId(), CreatorUserID: spec.GetCreatorUserId(),
		ExpectedIssuer:             spec.GetExpectedIssuer(),
		AccessTokenLifetimeSeconds: int(spec.GetAccessTokenLifetimeSeconds()),
	})
	if err != nil {
		return nil, platformProviderError(ctx, "provision", spec.GetServiceAccountId(), err)
	}
	// ClientSecret is deliberately returned only by this synchronous method. Do
	// not log, persist, trace, or attach this response to a retryable queue.
	return &pb.PlatformServiceAccountProvisionResponse{
		ClientUuid: provisioned.ClientUUID, ClientId: provisioned.ClientID,
		ClientSecret: provisioned.ClientSecret, Subject: provisioned.Subject,
		Username: provisioned.Username,
	}, nil
}

func (s *PlatformServer) RegenerateSecret(ctx context.Context, request *pb.PlatformServiceAccountRegenerateSecretRequest) (*pb.PlatformServiceAccountRegenerateSecretResponse, error) {
	if problem := s.available(); problem != nil {
		return nil, problem
	}
	if request.GetClientUuid() == "" || request.GetServiceAccountId() == "" {
		return nil, status.Error(codes.InvalidArgument, "client UUID and service-account ID are required")
	}
	if s.imported != nil {
		imported, _, err := s.imported.IsImportedClient(ctx, request.GetClientUuid(), request.GetServiceAccountId())
		if err != nil {
			return nil, platformProviderError(ctx, "regenerate secret", request.GetServiceAccountId(), err)
		}
		if imported {
			return nil, status.Error(codes.FailedPrecondition, "the client of an imported platform service account has no client secret")
		}
	}
	secret, err := s.provider.RegeneratePlatformServiceAccountSecret(ctx, request.GetClientUuid(), request.GetServiceAccountId())
	if err != nil {
		return nil, platformProviderError(ctx, "regenerate secret", request.GetServiceAccountId(), err)
	}
	// Same one-time delivery rule as Provision.
	return &pb.PlatformServiceAccountRegenerateSecretResponse{ClientSecret: secret}, nil
}

// SetEnabled accepts an empty client UUID: the provider then finds the client
// by its clientId hs-psa-{service-account ID}.
func (s *PlatformServer) SetEnabled(ctx context.Context, request *pb.PlatformServiceAccountSetEnabledRequest) (*pb.PlatformServiceAccountSetEnabledResponse, error) {
	if problem := s.available(); problem != nil {
		return nil, problem
	}
	if request.GetServiceAccountId() == "" {
		return nil, status.Error(codes.InvalidArgument, "service-account ID is required")
	}
	if err := s.provider.SetPlatformServiceAccountEnabled(ctx, request.GetClientUuid(), request.GetServiceAccountId(), request.GetEnabled()); err != nil {
		return nil, platformProviderError(ctx, "set enabled", request.GetServiceAccountId(), err)
	}
	return &pb.PlatformServiceAccountSetEnabledResponse{}, nil
}

// Delete accepts an empty client UUID, like SetEnabled. A client that does not
// exist is success.
func (s *PlatformServer) Delete(ctx context.Context, request *pb.PlatformServiceAccountDeleteRequest) (*pb.PlatformServiceAccountDeleteResponse, error) {
	if problem := s.available(); problem != nil {
		return nil, problem
	}
	if request.GetServiceAccountId() == "" {
		return nil, status.Error(codes.InvalidArgument, "service-account ID is required")
	}
	if s.imported != nil {
		imported, found, err := s.imported.IsImportedClient(ctx, request.GetClientUuid(), request.GetServiceAccountId())
		if err != nil {
			return nil, platformProviderError(ctx, "delete", request.GetServiceAccountId(), err)
		}
		if imported {
			return s.deleteImported(ctx, request.GetServiceAccountId())
		}
		// A second Delete of an imported account finds no client: make sure the
		// ServiceAccount is absent too. Only an object labelled with this
		// account ID is deleted.
		if !found && s.identity != nil && s.identity.ServiceAccounts != nil {
			if err := s.identity.ServiceAccounts.Delete(ctx, request.GetServiceAccountId()); err != nil {
				slog.WarnContext(ctx, "Imported platform service-account ServiceAccount delete failed",
					"service_account_id", request.GetServiceAccountId(), "error", err)
				return nil, status.Error(codes.Unavailable, "deleting the imported platform service-account identity failed")
			}
		}
	}
	if err := s.provider.DeletePlatformServiceAccount(ctx, request.GetClientUuid(), request.GetServiceAccountId()); err != nil {
		return nil, platformProviderError(ctx, "delete", request.GetServiceAccountId(), err)
	}
	return &pb.PlatformServiceAccountDeleteResponse{}, nil
}

func (s *PlatformServer) available() error {
	if s == nil || s.provider == nil || !s.provider.Configured() {
		return status.Error(codes.Unavailable, "Keycloak service-account provisioning is unavailable")
	}
	return nil
}

// platformProviderError logs the cause for the operator and returns the
// generic status. The caller only sees the generic status. Provider errors
// never carry a client secret or a token.
func platformProviderError(ctx context.Context, operation, serviceAccountID string, err error) error {
	slog.WarnContext(ctx, "Platform service-account Keycloak operation failed",
		"operation", operation, "service_account_id", serviceAccountID, "error", err)
	if errors.Is(err, serviceaccountkeycloak.ErrOriginMismatch) {
		return status.Error(codes.FailedPrecondition, "the existing client has the other platform service-account origin")
	}
	if errors.Is(err, serviceaccountkeycloak.ErrImportedNoSecret) {
		return status.Error(codes.FailedPrecondition, "the client of an imported platform service account has no client secret")
	}
	if errors.Is(err, serviceaccountkeycloak.ErrInvalidPlatformSpec) {
		return status.Error(codes.InvalidArgument, "platform service-account specification is invalid")
	}
	return providerError(err)
}

// provisionImported runs the per-account steps of PLAT-PSA-29 that the
// identity reconciler shares: read the kubernetes identity provider, apply the
// ServiceAccount, then create or converge the client, which the Keycloak layer
// reads back. The response carries no client secret.
func (s *PlatformServer) provisionImported(ctx context.Context, spec *pb.PlatformServiceAccountSpec) (*pb.PlatformServiceAccountProvisionResponse, error) {
	if s.identity == nil || s.identity.ServiceAccounts == nil || s.identity.Keycloak == nil {
		return nil, status.Errorf(codes.FailedPrecondition,
			"imported platform service accounts need %s on the control plane", psaidentity.NamespaceSetting)
	}
	if !s.identity.Keycloak.Configured() {
		return nil, status.Error(codes.Unavailable, "Keycloak service-account provisioning is unavailable")
	}
	accountID := spec.GetServiceAccountId()
	// Step 1: read the kubernetes identity provider before any write.
	exists, err := s.identity.Keycloak.KubernetesIdentityProviderExists(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Imported platform service-account provision: identity provider read failed",
			"service_account_id", accountID, "error", err)
		return nil, status.Error(codes.Unavailable, "read of the realm kubernetes identity provider failed")
	}
	if !exists {
		return nil, status.Error(codes.FailedPrecondition, "the realm has no kubernetes identity provider")
	}
	result, err := s.identity.Ensure(ctx, psaidentity.Account{
		ID: accountID, Enabled: true, ExpectedIssuer: spec.GetExpectedIssuer(),
	})
	if err != nil {
		return nil, importedStepError(ctx, accountID, err)
	}
	return &pb.PlatformServiceAccountProvisionResponse{
		ClientUuid: result.ClientUUID, ClientId: result.ClientID,
		Subject: result.ServiceAccountUserID, Username: result.Username,
	}, nil
}

// deleteImported deletes the client, confirms it is absent, and then deletes
// the ServiceAccount. It succeeds only when both are absent.
func (s *PlatformServer) deleteImported(ctx context.Context, accountID string) (*pb.PlatformServiceAccountDeleteResponse, error) {
	if s.identity == nil || s.identity.ServiceAccounts == nil {
		return nil, status.Errorf(codes.FailedPrecondition,
			"deleting an imported platform service account needs %s on the control plane", psaidentity.NamespaceSetting)
	}
	if err := s.identity.Remove(ctx, accountID); err != nil {
		slog.WarnContext(ctx, "Imported platform service-account delete failed",
			"service_account_id", accountID, "error", err)
		return nil, status.Error(codes.Unavailable, "deleting the imported platform service-account identity failed")
	}
	return &pb.PlatformServiceAccountDeleteResponse{}, nil
}

func importedStepError(ctx context.Context, accountID string, err error) error {
	slog.WarnContext(ctx, "Imported platform service-account provision failed",
		"service_account_id", accountID, "error", err)
	var step *psaidentity.StepError
	if !errors.As(err, &step) {
		return status.Error(codes.Unavailable, "imported platform service-account provisioning failed")
	}
	switch step.Reason {
	case psaidentity.ReasonIdentityProviderMissing:
		return status.Error(codes.FailedPrecondition, "the realm has no kubernetes identity provider")
	case psaidentity.ReasonNamespaceMissing, psaidentity.ReasonServiceAccountConflict:
		return status.Error(codes.FailedPrecondition, step.Message)
	case psaidentity.ReasonKeycloakClientPending:
		if errors.Is(err, serviceaccountkeycloak.ErrOriginMismatch) {
			return status.Error(codes.FailedPrecondition, "the existing client has the other platform service-account origin")
		}
	}
	return status.Error(codes.Unavailable, "imported platform service-account provisioning failed: "+step.Message)
}
