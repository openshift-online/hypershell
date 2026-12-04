package serviceaccountprovisioner

import (
	"context"
	"errors"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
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
}

func NewPlatformServer(provider PlatformProvider) *PlatformServer {
	return &PlatformServer{provider: provider}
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
	if errors.Is(err, serviceaccountkeycloak.ErrInvalidPlatformSpec) {
		return status.Error(codes.InvalidArgument, "platform service-account specification is invalid")
	}
	return providerError(err)
}
