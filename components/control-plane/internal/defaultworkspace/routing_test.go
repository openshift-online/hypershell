package defaultworkspace

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const publicGatewayEndpoint = "https://gw-1.apps.aws.example.com:443"

func tokenServerFor(t *testing.T, wantSecret string, requests *int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		*requests++
		if err := request.ParseForm(); err != nil {
			t.Errorf("parse token form: %v", err)
		}
		if request.Form.Get("client_id") != "hs-bootstrap-gateway-id" || request.Form.Get("client_secret") != wantSecret {
			t.Errorf("token request form = %#v", request.Form)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"access_token":"remote-token","expires_in":300}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func remoteAdminProvider(issuer string) *fakeProvider {
	return &fakeProvider{
		issuer: issuer,
		clients: []serviceaccountkeycloak.ManagedClient{{
			UUID: "remote-admin-uuid", ClientID: "hs-bootstrap-gateway-id",
			GatewayID: "gateway-id", ServiceAccountID: BootstrapAdminServiceAccountID,
		}},
		secrets: map[string]string{"remote-admin-uuid": "remote-admin-secret"},
	}
}

func remoteMemberRequest(issuer string) MemberRequest {
	return MemberRequest{
		AdminSpec: AdminSpec{
			GatewayID: "gateway-id", GatewayNamespace: "gateway-namespace",
			Issuer: issuer, GatewayClientID: "gateway-client",
		},
		Endpoint: publicGatewayEndpoint, GatewayClusterID: "aws-spoke",
		Subject: "subject-id", SubjectType: "service_account", Role: "user",
	}
}

func TestRemoteGatewayAddMemberUsesPublicRouteAndKeycloakCredential(t *testing.T) {
	tokenRequests := 0
	tokenServer := tokenServerFor(t, "remote-admin-secret", &tokenRequests)
	provider := remoteAdminProvider(tokenServer.URL)
	kube := fake.NewSimpleClientset()
	openShell := &fakeOpenShellClient{}
	manager := NewManager(provider, kube, openShell)
	manager.SetLocalClusterID("hub")

	if err := manager.AddMember(t.Context(), remoteMemberRequest(tokenServer.URL)); err != nil {
		t.Fatalf("AddMember() error = %v", err)
	}
	if openShell.addCalls != 1 || openShell.endpoint != publicGatewayEndpoint || !openShell.public ||
		openShell.accessToken != "remote-token" {
		t.Fatalf("OpenShell calls = %d, endpoint = %q, public = %v, token = %q",
			openShell.addCalls, openShell.endpoint, openShell.public, openShell.accessToken)
	}
	if provider.provisionCalls != 0 {
		t.Fatalf("provision calls = %d, want 0: the gateway's own control plane owns the admin", provider.provisionCalls)
	}
	secrets, err := kube.CoreV1().Secrets("gateway-namespace").List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list secrets: %v", err)
	}
	if len(secrets.Items) != 0 {
		t.Fatalf("secrets written for a remote gateway = %d, want 0", len(secrets.Items))
	}
}

func TestRemoteGatewayReusesCachedTokenWithoutRereadingCredential(t *testing.T) {
	tokenRequests := 0
	tokenServer := tokenServerFor(t, "remote-admin-secret", &tokenRequests)
	provider := remoteAdminProvider(tokenServer.URL)
	manager := NewManager(provider, fake.NewSimpleClientset(), &fakeOpenShellClient{})
	manager.SetLocalClusterID("hub")
	request := VisibilityRequest{AdminSpec: remoteMemberRequest(tokenServer.URL).AdminSpec, Endpoint: publicGatewayEndpoint, GatewayClusterID: "aws-spoke"}

	for range 2 {
		if _, err := manager.ListWorkspaceVisibility(t.Context(), request); err != nil {
			t.Fatalf("ListWorkspaceVisibility() error = %v", err)
		}
	}
	if tokenRequests != 1 || provider.secretReads != 1 {
		t.Fatalf("token requests = %d, secret reads = %d, want 1 and 1", tokenRequests, provider.secretReads)
	}
}

func TestRemoteGatewayWithoutAdminReportsAdminUnavailable(t *testing.T) {
	provider := &fakeProvider{issuer: "https://keycloak.example/realms/hypershell"}
	openShell := &fakeOpenShellClient{}
	manager := NewManager(provider, fake.NewSimpleClientset(), openShell)
	manager.SetLocalClusterID("hub")

	err := manager.AddMember(t.Context(), remoteMemberRequest(provider.issuer))
	assertBootstrapReason(t, err, pb.BootstrapAdminUnavailable)
	if provider.provisionCalls != 0 || openShell.addCalls != 0 {
		t.Fatalf("provision calls = %d, OpenShell calls = %d, want 0 and 0", provider.provisionCalls, openShell.addCalls)
	}
}

func TestRemoteGatewayWithoutHTTPSRouteReportsConnectionFailure(t *testing.T) {
	provider := remoteAdminProvider("https://keycloak.example/realms/hypershell")
	manager := NewManager(provider, fake.NewSimpleClientset(), &fakeOpenShellClient{})
	manager.SetLocalClusterID("hub")
	request := remoteMemberRequest(provider.issuer)
	request.Endpoint = "http://gw-1.apps.aws.example.com:80"

	assertBootstrapReason(t, manager.AddMember(t.Context(), request), pb.BootstrapGatewayConnection)
}

func TestLocalGatewayClusterKeepsInClusterRoute(t *testing.T) {
	tokenRequests := 0
	tokenServer := tokenServerFor(t, "one-time-secret", &tokenRequests)
	openShell := &fakeOpenShellClient{}
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), openShell)
	manager.SetLocalClusterID("hub")
	request := remoteMemberRequest(tokenServer.URL)
	request.GatewayClusterID = "hub"

	if err := manager.AddMember(t.Context(), request); err != nil {
		t.Fatalf("AddMember() error = %v", err)
	}
	if openShell.public || openShell.endpoint != "https://openshell-gateway.gateway-namespace.svc.cluster.local:8080" {
		t.Fatalf("endpoint = %q, public = %v, want in-cluster route", openShell.endpoint, openShell.public)
	}
}

func TestGatewayClusterBeforeRegistrationIsUnavailable(t *testing.T) {
	manager := NewManager(remoteAdminProvider("https://keycloak.example"), fake.NewSimpleClientset(), &fakeOpenShellClient{})

	err := manager.AddMember(t.Context(), remoteMemberRequest("https://keycloak.example"))
	if !errors.Is(err, ErrControlPlaneNotRegistered) {
		t.Fatalf("AddMember() error = %v, want ErrControlPlaneNotRegistered", err)
	}
}

func TestWorkspaceVisibilityClassifiesGatewayDenial(t *testing.T) {
	tokenRequests := 0
	tokenServer := tokenServerFor(t, "remote-admin-secret", &tokenRequests)
	openShell := &fakeOpenShellClient{err: status.Error(codes.PermissionDenied, "denied")}
	manager := NewManager(remoteAdminProvider(tokenServer.URL), fake.NewSimpleClientset(), openShell)
	manager.SetLocalClusterID("hub")
	request := VisibilityRequest{AdminSpec: remoteMemberRequest(tokenServer.URL).AdminSpec, Endpoint: publicGatewayEndpoint, GatewayClusterID: "aws-spoke"}

	_, err := manager.ListWorkspaceVisibility(t.Context(), request)
	assertBootstrapReason(t, err, pb.BootstrapGatewayDenied)
}

func assertBootstrapReason(t *testing.T, err error, want pb.BootstrapFailure) {
	t.Helper()
	var bootstrapErr *BootstrapError
	if !errors.As(err, &bootstrapErr) || bootstrapErr.Reason != want {
		t.Fatalf("error = %v, want BootstrapError with reason %s", err, want)
	}
}
