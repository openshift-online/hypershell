package platformServiceAccounts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

const defaultProvisionerCallTimeout = 60 * time.Second

// ErrProvisionerNotFound means that the managed Keycloak client no longer
// exists.
var ErrProvisionerNotFound = errors.New("provisioned platform service account not found")

// ProvisioningSpec is the desired identity sent to the control plane. It
// contains no client secret.
type ProvisioningSpec struct {
	ClientID                   string
	DisplayName                string
	ServiceAccountID           string
	CreatorUserID              string
	ExpectedIssuer             string
	AccessTokenLifetimeSeconds int
	// Imported marks an account that the .hypershell import creates. Its
	// client gets no client secret (PLAT-PSA-23, PLAT-PSA-28).
	Imported bool
}

// Provisioned carries the provider identifiers and the one-time secret.
type Provisioned struct {
	ClientUUID   string
	ClientID     string
	ClientSecret string
	Subject      string
	Username     string
}

type Provisioner interface {
	Configured() bool
	Provision(ctx context.Context, spec ProvisioningSpec) (*Provisioned, error)
	RegenerateSecret(ctx context.Context, clientUUID, serviceAccountID string) (string, error)
	SetEnabled(ctx context.Context, clientUUID, serviceAccountID string, enabled bool) error
	Delete(ctx context.Context, clientUUID, serviceAccountID string) error
}

type controlPlaneProvisioner struct {
	client pb.PlatformServiceAccountProvisionerServiceClient
}

// newControlPlaneProvisionerFromEnvironment dials the same private in-cluster
// provisioner channel as the gateway service-account plugin
// (specs/platform/openshell-gateway-service-accounts.spec.md, Internal
// Provisioner Network Isolation).
func newControlPlaneProvisionerFromEnvironment() (Provisioner, error) {
	address := os.Getenv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_ADDR")
	if address == "" {
		return nil, nil
	}
	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("create control-plane provisioner client: %w", err)
	}
	return &controlPlaneProvisioner{client: pb.NewPlatformServiceAccountProvisionerServiceClient(connection)}, nil
}

func (p *controlPlaneProvisioner) Configured() bool { return p != nil && p.client != nil }

func (p *controlPlaneProvisioner) Provision(ctx context.Context, spec ProvisioningSpec) (*Provisioned, error) {
	callCtx, cancel := provisionerCallContext(ctx)
	defer cancel()
	response, err := p.client.Provision(callCtx, &pb.PlatformServiceAccountProvisionRequest{Spec: &pb.PlatformServiceAccountSpec{
		ClientId: spec.ClientID, DisplayName: spec.DisplayName, ServiceAccountId: spec.ServiceAccountID,
		CreatorUserId: spec.CreatorUserID, ExpectedIssuer: spec.ExpectedIssuer,
		AccessTokenLifetimeSeconds: int32(spec.AccessTokenLifetimeSeconds),
	}, Imported: spec.Imported})
	if err != nil {
		return nil, mapProvisionerError(err)
	}
	return &Provisioned{
		ClientUUID: response.GetClientUuid(), ClientID: response.GetClientId(),
		ClientSecret: response.GetClientSecret(), Subject: response.GetSubject(), Username: response.GetUsername(),
	}, nil
}

func (p *controlPlaneProvisioner) RegenerateSecret(ctx context.Context, clientUUID, serviceAccountID string) (string, error) {
	callCtx, cancel := provisionerCallContext(ctx)
	defer cancel()
	response, err := p.client.RegenerateSecret(callCtx, &pb.PlatformServiceAccountRegenerateSecretRequest{
		ClientUuid: clientUUID, ServiceAccountId: serviceAccountID,
	})
	if err != nil {
		return "", mapProvisionerError(err)
	}
	return response.GetClientSecret(), nil
}

func (p *controlPlaneProvisioner) SetEnabled(ctx context.Context, clientUUID, serviceAccountID string, enabled bool) error {
	callCtx, cancel := provisionerCallContext(ctx)
	defer cancel()
	_, err := p.client.SetEnabled(callCtx, &pb.PlatformServiceAccountSetEnabledRequest{
		ClientUuid: clientUUID, ServiceAccountId: serviceAccountID, Enabled: enabled,
	})
	return mapProvisionerError(err)
}

func (p *controlPlaneProvisioner) Delete(ctx context.Context, clientUUID, serviceAccountID string) error {
	callCtx, cancel := provisionerCallContext(ctx)
	defer cancel()
	_, err := p.client.Delete(callCtx, &pb.PlatformServiceAccountDeleteRequest{
		ClientUuid: clientUUID, ServiceAccountId: serviceAccountID,
	})
	return mapProvisionerError(err)
}

func provisionerCallContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, defaultProvisionerCallTimeout)
}

func mapProvisionerError(err error) error {
	if err == nil {
		return nil
	}
	if status.Code(err) == codes.NotFound {
		return fmt.Errorf("%w: %v", ErrProvisionerNotFound, err)
	}
	return fmt.Errorf("control-plane provisioner request failed: %w", err)
}
