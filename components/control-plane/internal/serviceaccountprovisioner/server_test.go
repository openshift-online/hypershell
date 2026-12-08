package serviceaccountprovisioner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestProvisionReturnsOneTimeCredentialAndMapsDesiredState(t *testing.T) {
	provider := &fakeProvider{configured: true, secret: "one-time-secret"}
	server := NewServer(provider)
	response, err := server.Provision(t.Context(), &pb.ProvisionRequest{Spec: &pb.ServiceAccountSpec{
		ClientId: "client-id", DisplayName: "build bot", GatewayClientId: "gateway-client",
		GatewayId: "gateway-id", ServiceAccountId: "account-id", CreatorUserId: "user-id",
		Role: "openshell-user", ExpectedIssuer: "https://issuer.example/realms/hypershell",
		AccessTokenLifetimeSeconds: 300,
	}})
	if err != nil {
		t.Fatalf("Provision() error = %v", err)
	}
	if response.GetClientSecret() != "one-time-secret" || response.GetClientUuid() != "client-uuid" || response.GetSubject() != "subject-id" {
		t.Fatalf("Provision() response = %#v", response)
	}
	if provider.lastSpec.ClientID != "client-id" || provider.lastSpec.GatewayID != "gateway-id" ||
		provider.lastSpec.Role != "openshell-user" || provider.lastSpec.AccessTokenLifetimeSeconds != 300 {
		t.Fatalf("provider spec = %#v", provider.lastSpec)
	}
}

func TestBootstrapDefaultWorkspaceForwardsRequestAndMapsErrorsSafely(t *testing.T) {
	bootstrapper := &fakeBootstrapper{err: errors.New("token response contained super-secret")}
	server := NewServerWithDefaultWorkspace(&fakeProvider{configured: true}, bootstrapper)
	_, err := server.BootstrapDefaultWorkspace(t.Context(), &pb.BootstrapDefaultWorkspaceRequest{
		GatewayId: "gateway-id", GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", Issuer: "https://issuer.example/realms/hypershell",
		GatewayClientId: "gateway-client", Subject: "subject-id", SubjectType: "user", Role: "user",
		GatewayClusterId: "aws-spoke",
	})
	if status.Code(err) != codes.Internal {
		t.Fatalf("BootstrapDefaultWorkspace() code = %s, want Internal", status.Code(err))
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Fatalf("BootstrapDefaultWorkspace() exposed details: %v", err)
	}
	want := defaultworkspace.MemberRequest{
		AdminSpec: defaultworkspace.AdminSpec{
			GatewayID: "gateway-id", GatewayNamespace: "gateway-namespace",
			Issuer: "https://issuer.example/realms/hypershell", GatewayClientID: "gateway-client",
		},
		Endpoint: "https://gateway.example:443", GatewayClusterID: "aws-spoke", Subject: "subject-id",
		SubjectType: "user", Role: "user",
	}
	if bootstrapper.request != want {
		t.Fatalf("bootstrapper request = %#v, want %#v", bootstrapper.request, want)
	}
}

func TestListWorkspaceMembershipsForwardsGatewayCluster(t *testing.T) {
	bootstrapper := &fakeBootstrapper{}
	server := NewServerWithDefaultWorkspace(&fakeProvider{configured: true}, bootstrapper)

	if _, err := server.ListWorkspaceMemberships(t.Context(), &pb.ListWorkspaceMembershipsRequest{
		GatewayId: "gateway-id", GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", Issuer: "https://issuer.example/realms/hypershell",
		GatewayClientId: "gateway-client", GatewayClusterId: "aws-spoke",
	}); err != nil {
		t.Fatalf("ListWorkspaceMemberships() error = %v", err)
	}
	if bootstrapper.visibilityRequest.GatewayClusterID != "aws-spoke" ||
		bootstrapper.visibilityRequest.Endpoint != "https://gateway.example:443" {
		t.Fatalf("visibility request = %#v", bootstrapper.visibilityRequest)
	}
}

func TestUnregisteredControlPlaneIsRetryable(t *testing.T) {
	err := defaultWorkspaceError(fmt.Errorf("route: %w", defaultworkspace.ErrControlPlaneNotRegistered))
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("defaultWorkspaceError() code = %s, want Unavailable", status.Code(err))
	}
}

func TestBootstrapDefaultWorkspaceMapsInvalidRequestsToInvalidArgument(t *testing.T) {
	bootstrapper := &fakeBootstrapper{err: defaultworkspace.ErrInvalidRequest}
	server := NewServerWithDefaultWorkspace(&fakeProvider{configured: true}, bootstrapper)

	_, err := server.BootstrapDefaultWorkspace(t.Context(), &pb.BootstrapDefaultWorkspaceRequest{
		GatewayId: "gateway-id", GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", Issuer: "https://issuer.example/realms/hypershell",
		GatewayClientId: "gateway-client", Subject: "subject-id", SubjectType: "robot", Role: "user",
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("BootstrapDefaultWorkspace() code = %s, want InvalidArgument", status.Code(err))
	}
}

func TestDefaultWorkspaceErrorReturnsOnlyRecognizedFailureStage(t *testing.T) {
	err := defaultWorkspaceError(&defaultworkspace.BootstrapError{
		Reason: pb.BootstrapGatewayDenied,
		Cause:  status.Error(codes.PermissionDenied, "upstream returned super-secret"),
	})
	if status.Code(err) != codes.Internal || strings.Contains(err.Error(), "super-secret") ||
		pb.BootstrapFailureMessage(err) != "The OpenShell gateway denied the bootstrap admin's request to add a default workspace member." {
		t.Fatalf("defaultWorkspaceError() = %v", err)
	}
}

func TestProvisionFailsClosedWithoutKeycloakConfiguration(t *testing.T) {
	_, err := NewServer(&fakeProvider{}).Provision(t.Context(), &pb.ProvisionRequest{Spec: &pb.ServiceAccountSpec{}})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("Provision() code = %s, want Unavailable", status.Code(err))
	}
}

func TestProviderErrorsDoNotExposeProviderDetails(t *testing.T) {
	provider := &fakeProvider{configured: true, err: errors.New("provider body contained super-secret")}
	_, err := NewServer(provider).Disable(t.Context(), &pb.DisableRequest{ClientUuid: "client-uuid"})
	if status.Code(err) != codes.Internal {
		t.Fatalf("Disable() code = %s, want Internal", status.Code(err))
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Fatalf("Disable() exposed provider details: %v", err)
	}
}

func TestProviderNotFoundUsesStableGRPCStatus(t *testing.T) {
	provider := &fakeProvider{configured: true, err: serviceaccountkeycloak.ErrNotFound}
	_, err := NewServer(provider).Reconcile(t.Context(), &pb.ReconcileRequest{
		Spec: &pb.ServiceAccountSpec{}, ClientUuid: "client-uuid",
	})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("Reconcile() code = %s, want NotFound", status.Code(err))
	}
}

func TestDisableForwardsOwnershipMetadataToProvider(t *testing.T) {
	provider := &fakeProvider{configured: true}
	if _, err := NewServer(provider).Disable(t.Context(), &pb.DisableRequest{
		ClientUuid: "client-uuid", GatewayId: "gateway-id", ServiceAccountId: "account-id",
	}); err != nil {
		t.Fatalf("Disable() error = %v", err)
	}
	if provider.lastUUID != "client-uuid" || provider.lastGatewayID != "gateway-id" || provider.lastServiceAccountID != "account-id" {
		t.Fatalf("Disable() forwarded ownership = %q/%q/%q", provider.lastUUID, provider.lastGatewayID, provider.lastServiceAccountID)
	}
}

func TestDeleteForwardsOwnershipMetadataToProvider(t *testing.T) {
	provider := &fakeProvider{configured: true}
	if _, err := NewServer(provider).Delete(t.Context(), &pb.DeleteRequest{
		ClientUuid: "client-uuid", GatewayId: "gateway-id", ServiceAccountId: "account-id",
	}); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if provider.lastUUID != "client-uuid" || provider.lastGatewayID != "gateway-id" || provider.lastServiceAccountID != "account-id" {
		t.Fatalf("Delete() forwarded ownership = %q/%q/%q", provider.lastUUID, provider.lastGatewayID, provider.lastServiceAccountID)
	}
}

type fakeProvider struct {
	configured           bool
	secret               string
	err                  error
	lastSpec             serviceaccountkeycloak.ServiceAccountSpec
	lastUUID             string
	lastGatewayID        string
	lastServiceAccountID string
}

type fakeBootstrapper struct {
	request           defaultworkspace.MemberRequest
	visibilityRequest defaultworkspace.VisibilityRequest
	ownedRequest      defaultworkspace.OwnedWorkspaceRequest
	ownedResult       defaultworkspace.OwnedWorkspaceResult
	err               error
}

func (f *fakeBootstrapper) Configured() bool { return true }

func (f *fakeBootstrapper) AddMember(_ context.Context, request defaultworkspace.MemberRequest) error {
	f.request = request
	return f.err
}

func (f *fakeBootstrapper) EnsureOwnedWorkspace(_ context.Context, request defaultworkspace.OwnedWorkspaceRequest) (defaultworkspace.OwnedWorkspaceResult, error) {
	f.ownedRequest = request
	return f.ownedResult, f.err
}

func (f *fakeBootstrapper) ListWorkspaceMemberships(context.Context, defaultworkspace.VisibilityRequest) ([]defaultworkspace.WorkspaceMembership, error) {
	return nil, f.err
}

func (f *fakeBootstrapper) ListWorkspaceVisibility(_ context.Context, request defaultworkspace.VisibilityRequest) (defaultworkspace.WorkspaceVisibility, error) {
	f.visibilityRequest = request
	return defaultworkspace.WorkspaceVisibility{}, f.err
}

func (f *fakeProvider) Configured() bool { return f.configured }

func (f *fakeProvider) ProvisionServiceAccount(_ context.Context, spec serviceaccountkeycloak.ServiceAccountSpec) (*serviceaccountkeycloak.ProvisionedServiceAccount, error) {
	f.lastSpec = spec
	if f.err != nil {
		return nil, f.err
	}
	return &serviceaccountkeycloak.ProvisionedServiceAccount{
		ClientUUID: "client-uuid", ClientID: spec.ClientID, ClientSecret: f.secret, Subject: "subject-id",
	}, nil
}

func (f *fakeProvider) ReconcileServiceAccount(_ context.Context, spec serviceaccountkeycloak.ServiceAccountSpec, _, _ string, _ bool) error {
	f.lastSpec = spec
	return f.err
}

func (f *fakeProvider) DisableServiceAccount(_ context.Context, uuid, gatewayID, serviceAccountID string) error {
	f.lastUUID, f.lastGatewayID, f.lastServiceAccountID = uuid, gatewayID, serviceAccountID
	return f.err
}

func (f *fakeProvider) DeleteServiceAccount(_ context.Context, uuid, gatewayID, serviceAccountID string) error {
	f.lastUUID, f.lastGatewayID, f.lastServiceAccountID = uuid, gatewayID, serviceAccountID
	return f.err
}
func (f *fakeProvider) DeleteManagedServiceAccount(context.Context, string, string) error {
	return f.err
}
func (f *fakeProvider) DeleteGatewayServiceAccounts(context.Context, string) error { return f.err }
func (f *fakeProvider) ListManagedClients(context.Context, string) ([]serviceaccountkeycloak.ManagedClient, error) {
	return nil, f.err
}

// Verifies: GTW-ACC-17.04
func TestEnsureOwnedWorkspaceForwardsRequestAndReportsAnExistingWorkspace(t *testing.T) {
	bootstrapper := &fakeBootstrapper{ownedResult: defaultworkspace.OwnedWorkspaceResult{AlreadyExists: true}}
	server := NewServerWithDefaultWorkspace(&fakeProvider{}, bootstrapper)

	response, err := server.EnsureOwnedWorkspace(t.Context(), &pb.EnsureOwnedWorkspaceRequest{
		GatewayId: "gateway-id", GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", Issuer: "https://issuer.example/realms/hypershell",
		GatewayClientId: "gateway-client", GatewayClusterId: "cluster-id",
		Workspace: "oce-team-a", Subject: "account-subject",
	})
	if err != nil {
		t.Fatalf("EnsureOwnedWorkspace() error = %v", err)
	}
	if !response.GetAlreadyExists() {
		t.Fatal("EnsureOwnedWorkspace() did not report the existing workspace")
	}
	request := bootstrapper.ownedRequest
	if request.GatewayID != "gateway-id" || request.GatewayClusterID != "cluster-id" ||
		request.Workspace != "oce-team-a" || request.Subject != "account-subject" {
		t.Fatalf("forwarded request = %#v", request)
	}
}

func TestEnsureOwnedWorkspaceMapsAFailureToASafeStatus(t *testing.T) {
	bootstrapper := &fakeBootstrapper{err: errors.New("client secret super-secret")}
	server := NewServerWithDefaultWorkspace(&fakeProvider{}, bootstrapper)
	_, err := server.EnsureOwnedWorkspace(t.Context(), &pb.EnsureOwnedWorkspaceRequest{
		GatewayId: "gateway-id", GatewayNamespace: "gateway-namespace",
		GatewayEndpoint: "https://gateway.example:443", Issuer: "https://issuer.example/realms/hypershell",
		GatewayClientId: "gateway-client", Workspace: "oce-team-a", Subject: "account-subject",
	})
	if status.Code(err) != codes.Internal {
		t.Fatalf("EnsureOwnedWorkspace() code = %s, want Internal", status.Code(err))
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Fatalf("EnsureOwnedWorkspace() exposed details: %v", err)
	}
}
