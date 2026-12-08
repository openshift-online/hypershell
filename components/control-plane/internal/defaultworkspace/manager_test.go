package defaultworkspace

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestManagerAddMemberProvisionsAdminAndReusesStoredCredential(t *testing.T) {
	tokenRequests := 0
	tokenServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		tokenRequests++
		if err := request.ParseForm(); err != nil {
			t.Errorf("parse token form: %v", err)
		}
		if request.Form.Get("grant_type") != "client_credentials" ||
			request.Form.Get("client_id") != "hs-bootstrap-gateway-id" ||
			request.Form.Get("client_secret") != "one-time-secret" {
			t.Errorf("token request form = %#v", request.Form)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"access_token":"bootstrap-token","expires_in":300}`))
	}))
	defer tokenServer.Close()

	provider := &fakeProvider{issuer: tokenServer.URL}
	openShell := &fakeOpenShellClient{}
	manager := NewManager(provider, fake.NewSimpleClientset(), openShell)
	request := MemberRequest{
		AdminSpec: AdminSpec{
			GatewayID: "gateway-id", GatewayNamespace: "gateway-namespace",
			Issuer: tokenServer.URL, GatewayClientID: "gateway-client",
		},
		Endpoint: "https://gateway.example:443", Subject: "subject-id",
		SubjectType: "user", Role: "user",
	}

	if err := manager.AddMember(t.Context(), request); err != nil {
		t.Fatalf("first AddMember() error = %v", err)
	}
	if err := manager.AddMember(t.Context(), request); err != nil {
		t.Fatalf("second AddMember() error = %v", err)
	}
	if provider.provisionCalls != 1 {
		t.Fatalf("provision calls = %d, want 1", provider.provisionCalls)
	}
	if tokenRequests != 1 {
		t.Fatalf("token requests = %d, want 1", tokenRequests)
	}
	if openShell.addCalls != 2 || openShell.hasCalls != 0 ||
		openShell.endpoint != "https://openshell-gateway.gateway-namespace.svc.cluster.local:8080" ||
		openShell.accessToken != "bootstrap-token" || openShell.subject != "subject-id" {
		t.Fatalf("OpenShell add calls = %d, has calls = %d, endpoint = %q, token = %q, subject = %q",
			openShell.addCalls, openShell.hasCalls, openShell.endpoint, openShell.accessToken, openShell.subject)
	}
}

func TestManagerRecordsBootstrapAdminCreationEvent(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset()
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, kube, &fakeOpenShellClient{})

	if err := manager.EnsureAdmin(t.Context(), validMemberRequest(tokenServer.URL).AdminSpec); err != nil {
		t.Fatalf("EnsureAdmin() error = %v", err)
	}
	events, err := kube.CoreV1().Events("gateway-namespace").List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(events.Items) != 1 || events.Items[0].Reason != "BootstrapAdminCreated" {
		t.Fatalf("events = %#v, want one BootstrapAdminCreated event", events.Items)
	}
}

func TestManagerAddMemberTreatsOpenShellAlreadyExistsAsSuccess(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), &fakeOpenShellClient{err: status.Error(codes.AlreadyExists, "member exists")})
	request := validMemberRequest("https://public-issuer.example/realms/hypershell")
	if err := manager.AddMember(t.Context(), request); err != nil {
		t.Fatalf("AddMember() error = %v", err)
	}
}

func TestManagerAddMemberTreatsFailedPreconditionAsSuccessWhenMembershipExists(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	openShell := &fakeOpenShellClient{
		err:            status.Error(codes.FailedPrecondition, "member exists"),
		existingMember: true,
	}
	manager := NewManager(
		&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), openShell,
	)

	if err := manager.AddMember(t.Context(), validMemberRequest(tokenServer.URL)); err != nil {
		t.Fatalf("AddMember() error = %v", err)
	}
	if openShell.addCalls != 1 || openShell.hasCalls != 1 {
		t.Fatalf("add calls = %d, has calls = %d; want 1, 1", openShell.addCalls, openShell.hasCalls)
	}
}

func TestManagerAddMemberRejectsUnknownSubjectType(t *testing.T) {
	request := validMemberRequest("https://issuer.example/realms/hypershell")
	request.SubjectType = "robot"
	manager := NewManager(&fakeProvider{}, fake.NewSimpleClientset(), &fakeOpenShellClient{})

	err := manager.AddMember(t.Context(), request)
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("AddMember() error = %v, want ErrInvalidRequest", err)
	}
}

func TestManagerAddMemberReprovisionsAfterBootstrapAdminClientDisappears(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset(adminSecret("old-client-id", "old-client-uuid", "old-client-secret", "old-subject"))
	provider := &fakeProvider{issuer: tokenServer.URL}
	manager := NewManager(provider, kube, &fakeOpenShellClient{})

	if err := manager.AddMember(t.Context(), validMemberRequest("https://public-issuer.example/realms/hypershell")); err != nil {
		t.Fatalf("AddMember() error = %v", err)
	}
	if provider.provisionCalls != 1 {
		t.Fatalf("provision calls = %d, want 1", provider.provisionCalls)
	}
	secret, err := kube.CoreV1().Secrets("gateway-namespace").Get(
		t.Context(), bootstrapAdminSecretName, metav1.GetOptions{},
	)
	if err != nil {
		t.Fatalf("read replaced secret: %v", err)
	}
	if string(secret.Data[clientIDSecretKey]) != "hs-bootstrap-gateway-id" ||
		string(secret.Data[clientUUIDSecretKey]) != "client-uuid" ||
		string(secret.Data[clientSecretSecretKey]) != "one-time-secret" ||
		string(secret.Data[subjectSecretKey]) != "bootstrap-subject" {
		t.Fatalf("replaced secret data = %#v", secret.Data)
	}
}

func TestManagerAddMemberFailsClosedWhenSecretDoesNotMatchLiveClient(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset(adminSecret("old-client-id", "old-client-uuid", "old-client-secret", "old-subject"))
	provider := &fakeProvider{issuer: tokenServer.URL, clients: []serviceaccountkeycloak.ManagedClient{{
		UUID: "live-client-uuid", ClientID: "hs-bootstrap-gateway-id",
		GatewayID: "gateway-id", ServiceAccountID: BootstrapAdminServiceAccountID,
	}}}
	manager := NewManager(provider, kube, &fakeOpenShellClient{})

	err := manager.AddMember(t.Context(), validMemberRequest("https://public-issuer.example/realms/hypershell"))
	if !errors.Is(err, errBootstrapAdminCredentialMissing) {
		t.Fatalf("AddMember() error = %v, want missing credential", err)
	}
	if provider.provisionCalls != 0 {
		t.Fatalf("provision calls = %d, want 0", provider.provisionCalls)
	}
}

func TestWriteAdminReconcilesAnEquivalentExistingSecret(t *testing.T) {
	kube := fake.NewSimpleClientset(adminSecret("client-id", "client-uuid", "client-secret", "subject"))
	manager := NewManager(&fakeProvider{}, kube, &fakeOpenShellClient{})
	if err := manager.writeAdmin(t.Context(), "gateway-namespace", &bootstrapAdmin{
		ClientID: "client-id", ClientUUID: "client-uuid", ClientSecret: "client-secret", Subject: "subject",
	}); err != nil {
		t.Fatalf("writeAdmin() error = %v", err)
	}
}

func TestWriteAdminRejectsConflictingExistingSecret(t *testing.T) {
	kube := fake.NewSimpleClientset(adminSecret("other-client-id", "client-uuid", "client-secret", "subject"))
	manager := NewManager(&fakeProvider{}, kube, &fakeOpenShellClient{})
	err := manager.writeAdmin(t.Context(), "gateway-namespace", &bootstrapAdmin{
		ClientID: "client-id", ClientUUID: "client-uuid", ClientSecret: "client-secret", Subject: "subject",
	})
	if !errors.Is(err, errBootstrapAdminCredentialMissing) {
		t.Fatalf("writeAdmin() error = %v, want missing credential", err)
	}
}

func TestWriteAdminReportsExistingSecretReadFailure(t *testing.T) {
	kube := fake.NewSimpleClientset()
	kube.PrependReactor("create", "secrets", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewAlreadyExists(corev1.Resource("secrets"), bootstrapAdminSecretName)
	})
	kube.PrependReactor("get", "secrets", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("cluster unavailable")
	})
	manager := NewManager(&fakeProvider{}, kube, &fakeOpenShellClient{})
	if err := manager.writeAdmin(t.Context(), "gateway-namespace", &bootstrapAdmin{}); err == nil {
		t.Fatal("writeAdmin() error = nil, want read failure")
	}
}

func newTokenServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"access_token":"bootstrap-token","expires_in":300}`))
	}))
}

func validMemberRequest(issuer string) MemberRequest {
	return MemberRequest{
		AdminSpec: AdminSpec{
			GatewayID: "gateway-id", GatewayNamespace: "gateway-namespace",
			Issuer: issuer, GatewayClientID: "gateway-client",
		},
		Endpoint: "https://gateway.example:443", Subject: "subject-id",
		SubjectType: "user", Role: "user",
	}
}

func adminSecret(clientID, clientUUID, clientSecret, subject string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: bootstrapAdminSecretName, Namespace: "gateway-namespace"},
		Data: map[string][]byte{
			clientIDSecretKey: []byte(clientID), clientUUIDSecretKey: []byte(clientUUID),
			clientSecretSecretKey: []byte(clientSecret), subjectSecretKey: []byte(subject),
		},
	}
}

type fakeProvider struct {
	provisionCalls int
	secretReads    int
	clients        []serviceaccountkeycloak.ManagedClient
	secrets        map[string]string
	issuer         string
}

func (f *fakeProvider) ClientSecret(_ context.Context, clientUUID string) (string, error) {
	f.secretReads++
	secret, ok := f.secrets[clientUUID]
	if !ok {
		return "", errors.New("client secret not found")
	}
	return secret, nil
}

func (f *fakeProvider) Configured() bool { return true }

func (f *fakeProvider) Issuer() string { return f.issuer }

func (f *fakeProvider) ProvisionServiceAccount(_ context.Context, spec serviceaccountkeycloak.ServiceAccountSpec) (*serviceaccountkeycloak.ProvisionedServiceAccount, error) {
	f.provisionCalls++
	f.clients = append(f.clients, serviceaccountkeycloak.ManagedClient{
		UUID: "client-uuid", ClientID: spec.ClientID, GatewayID: spec.GatewayID,
		ServiceAccountID: BootstrapAdminServiceAccountID,
	})
	return &serviceaccountkeycloak.ProvisionedServiceAccount{
		ClientID: spec.ClientID, ClientUUID: "client-uuid",
		ClientSecret: "one-time-secret", Subject: "bootstrap-subject",
	}, nil
}

func (f *fakeProvider) DeleteManagedServiceAccount(context.Context, string, string) error { return nil }

func (f *fakeProvider) ListManagedClients(context.Context, string) ([]serviceaccountkeycloak.ManagedClient, error) {
	return f.clients, nil
}

func (f *fakeProvider) GetManagedClient(
	_ context.Context, clientID, gatewayID, serviceAccountID string,
) (*serviceaccountkeycloak.ManagedClient, error) {
	for index := range f.clients {
		client := f.clients[index]
		if client.ClientID == clientID && client.GatewayID == gatewayID && client.ServiceAccountID == serviceAccountID {
			return &client, nil
		}
	}
	return nil, nil
}

type fakeOpenShellClient struct {
	addCalls                    int
	hasCalls                    int
	existingMember              bool
	membershipAppearsAfterCheck bool
	endpoint                    string
	public                      bool
	accessToken                 string
	subject                     string
	workspace                   string
	createCalls                 int
	existsCalls                 int
	workspaceExists             bool
	createErr                   error
	err                         error
}

func (f *fakeOpenShellClient) AddMember(_ context.Context, target GatewayTarget, accessToken, workspace, subject, _ string) error {
	f.addCalls++
	f.endpoint, f.public, f.accessToken, f.subject, f.workspace = target.Endpoint, target.Public, accessToken, subject, workspace
	return f.err
}

func (f *fakeOpenShellClient) WorkspaceExists(_ context.Context, target GatewayTarget, accessToken, workspace string) (bool, error) {
	f.existsCalls++
	f.endpoint, f.public, f.accessToken, f.workspace = target.Endpoint, target.Public, accessToken, workspace
	return f.workspaceExists, f.err
}

func (f *fakeOpenShellClient) CreateWorkspace(_ context.Context, target GatewayTarget, accessToken, workspace string) error {
	f.createCalls++
	f.endpoint, f.public, f.accessToken, f.workspace = target.Endpoint, target.Public, accessToken, workspace
	return f.createErr
}

func (f *fakeOpenShellClient) HasWorkspaceMember(
	_ context.Context, target GatewayTarget, accessToken, _, subject string,
) (bool, error) {
	f.hasCalls++
	f.endpoint, f.public, f.accessToken, f.subject = target.Endpoint, target.Public, accessToken, subject
	if f.membershipAppearsAfterCheck {
		return f.hasCalls > 1, nil
	}
	return f.existingMember, nil
}

func (f *fakeOpenShellClient) ListWorkspaceVisibility(_ context.Context, target GatewayTarget, accessToken string) (WorkspaceVisibility, error) {
	f.endpoint, f.public, f.accessToken = target.Endpoint, target.Public, accessToken
	return WorkspaceVisibility{}, f.err
}

func validOwnedWorkspaceRequest(issuer string) OwnedWorkspaceRequest {
	member := validMemberRequest(issuer)
	return OwnedWorkspaceRequest{
		AdminSpec: member.AdminSpec, Endpoint: member.Endpoint,
		Workspace: "oce-team-a", Subject: "account-subject",
	}
}

// Verifies: GTW-ACC-17.04
func TestManagerEnsureOwnedWorkspaceCreatesAndMakesTheSubjectAdmin(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	openShell := &fakeOpenShellClient{}
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), openShell)

	result, err := manager.EnsureOwnedWorkspace(t.Context(), validOwnedWorkspaceRequest(tokenServer.URL))
	if err != nil {
		t.Fatalf("EnsureOwnedWorkspace() error = %v", err)
	}
	if result.AlreadyExists {
		t.Fatal("EnsureOwnedWorkspace() reported an existing workspace for a fresh name")
	}
	if openShell.existsCalls != 1 || openShell.createCalls != 1 || openShell.addCalls != 1 {
		t.Fatalf("exists = %d, create = %d, add = %d; want 1, 1, 1",
			openShell.existsCalls, openShell.createCalls, openShell.addCalls)
	}
	if openShell.workspace != "oce-team-a" || openShell.subject != "account-subject" {
		t.Fatalf("workspace = %q, subject = %q", openShell.workspace, openShell.subject)
	}
	if openShell.accessToken != "bootstrap-token" {
		t.Fatalf("access token = %q, want the bootstrap admin token", openShell.accessToken)
	}
}

// Verifies: GTW-ACC-17.07
func TestManagerEnsureOwnedWorkspaceNeverAdoptsAnExistingWorkspace(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	openShell := &fakeOpenShellClient{workspaceExists: true}
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), openShell)

	result, err := manager.EnsureOwnedWorkspace(t.Context(), validOwnedWorkspaceRequest(tokenServer.URL))
	if err != nil {
		t.Fatalf("EnsureOwnedWorkspace() error = %v", err)
	}
	if !result.AlreadyExists {
		t.Fatal("EnsureOwnedWorkspace() did not report the existing workspace")
	}
	if openShell.createCalls != 0 || openShell.addCalls != 0 {
		t.Fatalf("create = %d, add = %d; want 0, 0", openShell.createCalls, openShell.addCalls)
	}
}

func TestManagerEnsureOwnedWorkspaceReportsACreateFailure(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	openShell := &fakeOpenShellClient{createErr: status.Error(codes.PermissionDenied, "denied")}
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), openShell)

	_, err := manager.EnsureOwnedWorkspace(t.Context(), validOwnedWorkspaceRequest(tokenServer.URL))
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("EnsureOwnedWorkspace() error = %v, want PermissionDenied", err)
	}
	var bootstrapErr *BootstrapError
	if !errors.As(err, &bootstrapErr) {
		t.Fatalf("EnsureOwnedWorkspace() error = %#v, want a BootstrapError", err)
	}
}
