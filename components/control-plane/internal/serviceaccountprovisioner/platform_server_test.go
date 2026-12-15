package serviceaccountprovisioner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func platformSpec() *pb.PlatformServiceAccountSpec {
	return &pb.PlatformServiceAccountSpec{
		ClientId: "hs-psa-account-id", DisplayName: "fleet-bot", ServiceAccountId: "account-id",
		CreatorUserId: "user-id", ExpectedIssuer: "https://issuer.example/realms/hypershell",
		AccessTokenLifetimeSeconds: 300,
	}
}

func TestPlatformProvisionReturnsOneTimeCredentialAndMapsDesiredState(t *testing.T) {
	provider := &fakePlatformProvider{configured: true, secret: "one-time-secret"}
	response, err := NewPlatformServer(provider).Provision(t.Context(), &pb.PlatformServiceAccountProvisionRequest{Spec: platformSpec()})
	if err != nil {
		t.Fatalf("Provision() error = %v", err)
	}
	if response.GetClientSecret() != "one-time-secret" || response.GetClientUuid() != "client-uuid" ||
		response.GetClientId() != "hs-psa-account-id" || response.GetSubject() != "subject-id" ||
		response.GetUsername() != "service-account-hs-psa-account-id" {
		t.Fatalf("Provision() response = %#v", response)
	}
	want := serviceaccountkeycloak.PlatformServiceAccountSpec{
		ClientID: "hs-psa-account-id", DisplayName: "fleet-bot", ServiceAccountID: "account-id",
		CreatorUserID: "user-id", ExpectedIssuer: "https://issuer.example/realms/hypershell",
		AccessTokenLifetimeSeconds: 300,
	}
	if provider.lastSpec != want {
		t.Fatalf("provider spec = %#v, want %#v", provider.lastSpec, want)
	}
}

func TestPlatformServerValidatesRequests(t *testing.T) {
	provider := &fakePlatformProvider{configured: true}
	server := NewPlatformServer(provider)
	longLived := platformSpec()
	longLived.AccessTokenLifetimeSeconds = 901
	noIssuer := platformSpec()
	noIssuer.ExpectedIssuer = ""
	for name, call := range map[string]func() error{
		"provision without spec": func() error {
			_, err := server.Provision(t.Context(), &pb.PlatformServiceAccountProvisionRequest{})
			return err
		},
		"provision without issuer": func() error {
			_, err := server.Provision(t.Context(), &pb.PlatformServiceAccountProvisionRequest{Spec: noIssuer})
			return err
		},
		"provision with a lifetime above 900": func() error {
			_, err := server.Provision(t.Context(), &pb.PlatformServiceAccountProvisionRequest{Spec: longLived})
			return err
		},
		"regenerate without client UUID": func() error {
			_, err := server.RegenerateSecret(t.Context(), &pb.PlatformServiceAccountRegenerateSecretRequest{ServiceAccountId: "account-id"})
			return err
		},
		"regenerate without account ID": func() error {
			_, err := server.RegenerateSecret(t.Context(), &pb.PlatformServiceAccountRegenerateSecretRequest{ClientUuid: "client-uuid"})
			return err
		},
		"set enabled without account ID": func() error {
			_, err := server.SetEnabled(t.Context(), &pb.PlatformServiceAccountSetEnabledRequest{ClientUuid: "client-uuid"})
			return err
		},
		"delete without account ID": func() error {
			_, err := server.Delete(t.Context(), &pb.PlatformServiceAccountDeleteRequest{ClientUuid: "client-uuid"})
			return err
		},
	} {
		if err := call(); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: code = %s, want InvalidArgument", name, status.Code(err))
		}
	}
	if provider.calls != 0 {
		t.Errorf("invalid requests reached the provider %d times", provider.calls)
	}
}

func TestPlatformServerFailsClosedWithoutKeycloakConfiguration(t *testing.T) {
	for name, server := range map[string]*PlatformServer{
		"unconfigured provider": NewPlatformServer(&fakePlatformProvider{}),
		"nil provider":          NewPlatformServer(nil),
		"nil keycloak client":   NewPlatformServer((*serviceaccountkeycloak.Client)(nil)),
	} {
		_, err := server.Provision(t.Context(), &pb.PlatformServiceAccountProvisionRequest{Spec: platformSpec()})
		if status.Code(err) != codes.Unavailable {
			t.Errorf("%s: Provision() code = %s, want Unavailable", name, status.Code(err))
		}
	}
}

func TestPlatformServerMapsProviderErrors(t *testing.T) {
	for name, test := range map[string]struct {
		err  error
		want codes.Code
	}{
		"not found":    {serviceaccountkeycloak.ErrNotFound, codes.NotFound},
		"not managed":  {serviceaccountkeycloak.ErrNotManaged, codes.PermissionDenied},
		"invalid spec": {serviceaccountkeycloak.ErrInvalidPlatformSpec, codes.InvalidArgument},
		"canceled":     {context.Canceled, codes.Canceled},
		"other":        {errors.New("provider body contained super-secret"), codes.Internal},
	} {
		server := NewPlatformServer(&fakePlatformProvider{configured: true, err: test.err})
		_, regenerateErr := server.RegenerateSecret(t.Context(), &pb.PlatformServiceAccountRegenerateSecretRequest{
			ClientUuid: "client-uuid", ServiceAccountId: "account-id",
		})
		_, enableErr := server.SetEnabled(t.Context(), &pb.PlatformServiceAccountSetEnabledRequest{
			ClientUuid: "client-uuid", ServiceAccountId: "account-id", Enabled: true,
		})
		for _, err := range []error{regenerateErr, enableErr} {
			if status.Code(err) != test.want {
				t.Errorf("%s: code = %s, want %s", name, status.Code(err), test.want)
			}
			if strings.Contains(err.Error(), "super-secret") {
				t.Errorf("%s: status exposed provider details: %v", name, err)
			}
		}
	}
}

// SetEnabled returns the error that names a default client scope that remains
// on an imported client (PLAT-PSA-29, Default client scopes).
func TestPlatformServerSetEnabledNamesARemainingDefaultScope(t *testing.T) {
	remain := fmt.Errorf("read back client scopes: %w", &serviceaccountkeycloak.DefaultScopesRemainError{Names: []string{"service_account"}})
	server := NewPlatformServer(&fakePlatformProvider{configured: true, err: remain})
	_, err := server.SetEnabled(t.Context(), &pb.PlatformServiceAccountSetEnabledRequest{
		ClientUuid: "client-uuid", ServiceAccountId: "account-id", Enabled: true,
	})
	if status.Code(err) != codes.Internal || !strings.Contains(err.Error(), `still has default client scope "service_account"`) {
		t.Fatalf("SetEnabled() error = %v, want Internal naming the scope", err)
	}
}

func TestPlatformServerForwardsOwnershipAndState(t *testing.T) {
	provider := &fakePlatformProvider{configured: true, secret: "new-secret"}
	server := NewPlatformServer(provider)

	regenerated, err := server.RegenerateSecret(t.Context(), &pb.PlatformServiceAccountRegenerateSecretRequest{
		ClientUuid: "client-uuid", ServiceAccountId: "account-id",
	})
	if err != nil || regenerated.GetClientSecret() != "new-secret" {
		t.Fatalf("RegenerateSecret() = %v, %v", regenerated, err)
	}
	if _, err := server.SetEnabled(t.Context(), &pb.PlatformServiceAccountSetEnabledRequest{
		ClientUuid: "client-uuid", ServiceAccountId: "account-id", Enabled: true,
	}); err != nil {
		t.Fatalf("SetEnabled() error = %v", err)
	}
	if provider.lastUUID != "client-uuid" || provider.lastServiceAccountID != "account-id" || !provider.lastEnabled {
		t.Fatalf("SetEnabled() forwarded %q/%q/%v", provider.lastUUID, provider.lastServiceAccountID, provider.lastEnabled)
	}
	// An empty client UUID is forwarded: the provider resolves the client by clientId.
	if _, err := server.SetEnabled(t.Context(), &pb.PlatformServiceAccountSetEnabledRequest{ServiceAccountId: "account-id"}); err != nil {
		t.Fatalf("SetEnabled() without UUID error = %v", err)
	}
	if provider.lastUUID != "" || provider.lastEnabled {
		t.Fatalf("SetEnabled() without UUID forwarded %q/%v", provider.lastUUID, provider.lastEnabled)
	}
	if _, err := server.Delete(t.Context(), &pb.PlatformServiceAccountDeleteRequest{ServiceAccountId: "other-id"}); err != nil {
		t.Fatalf("Delete() without UUID error = %v", err)
	}
	if provider.lastUUID != "" || provider.lastServiceAccountID != "other-id" {
		t.Fatalf("Delete() forwarded %q/%q", provider.lastUUID, provider.lastServiceAccountID)
	}
}

func TestListenAndServeServesPlatformProvisionerCalls(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for test: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	served := make(chan error, 1)
	go func() {
		served <- ListenAndServe(ctx, TransportConfig{Address: address},
			NewServer(&fakeProvider{configured: true}),
			NewPlatformServer(&fakePlatformProvider{configured: true, secret: "one-time-secret"}), nil)
	}()

	connection, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial provisioner: %v", err)
	}
	defer func() { _ = connection.Close() }()
	callCtx, callCancel := context.WithTimeout(ctx, 5*time.Second)
	defer callCancel()
	response, err := pb.NewPlatformServiceAccountProvisionerServiceClient(connection).Provision(callCtx,
		&pb.PlatformServiceAccountProvisionRequest{Spec: platformSpec()}, grpc.WaitForReady(true))
	if err != nil {
		t.Fatalf("Provision() over gRPC error = %v", err)
	}
	if response.GetClientSecret() != "one-time-secret" {
		t.Fatalf("Provision() client secret = %q", response.GetClientSecret())
	}

	cancel()
	if serveErr := <-served; serveErr != nil {
		t.Fatalf("ListenAndServe() returned error = %v", serveErr)
	}
}

type fakePlatformProvider struct {
	configured           bool
	secret               string
	err                  error
	calls                int
	lastSpec             serviceaccountkeycloak.PlatformServiceAccountSpec
	lastUUID             string
	lastServiceAccountID string
	lastEnabled          bool
}

func (f *fakePlatformProvider) Configured() bool { return f.configured }

func (f *fakePlatformProvider) ProvisionPlatformServiceAccount(_ context.Context, spec serviceaccountkeycloak.PlatformServiceAccountSpec) (*serviceaccountkeycloak.ProvisionedPlatformServiceAccount, error) {
	f.calls++
	f.lastSpec = spec
	if f.err != nil {
		return nil, f.err
	}
	return &serviceaccountkeycloak.ProvisionedPlatformServiceAccount{
		ClientUUID: "client-uuid", ClientID: spec.ClientID, ClientSecret: f.secret,
		Subject: "subject-id", Username: "service-account-" + spec.ClientID,
	}, nil
}

func (f *fakePlatformProvider) RegeneratePlatformServiceAccountSecret(_ context.Context, uuid, serviceAccountID string) (string, error) {
	f.calls++
	f.lastUUID, f.lastServiceAccountID = uuid, serviceAccountID
	return f.secret, f.err
}

func (f *fakePlatformProvider) SetPlatformServiceAccountEnabled(_ context.Context, uuid, serviceAccountID string, enabled bool) error {
	f.calls++
	f.lastUUID, f.lastServiceAccountID, f.lastEnabled = uuid, serviceAccountID, enabled
	return f.err
}

func (f *fakePlatformProvider) DeletePlatformServiceAccount(_ context.Context, uuid, serviceAccountID string) error {
	f.calls++
	f.lastUUID, f.lastServiceAccountID = uuid, serviceAccountID
	return f.err
}
