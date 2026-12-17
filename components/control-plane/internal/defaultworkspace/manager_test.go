package defaultworkspace

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

// Verifies: GTW-BOOT-01.06
// Verifies: GTW-BOOT-07
func TestManagerAddMemberRebuildsAdminWhenSecretDoesNotMatchLiveClient(t *testing.T) {
	// A Secret that names a different client (for example one restored from
	// another gateway) is replaced from this gateway's own managed client. The
	// credential is read, not rotated, so nothing is provisioned.
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset(adminSecret("old-client-id", "old-client-uuid", "old-client-secret", "old-subject"))
	provider := newLiveClientProvider(tokenServer.URL)
	manager := NewManager(provider, kube, &fakeOpenShellClient{})

	if err := manager.AddMember(t.Context(), validMemberRequest("https://public-issuer.example/realms/hypershell")); err != nil {
		t.Fatalf("AddMember() error = %v, want recovery", err)
	}
	assertRebuiltFromLiveClient(t, kube, provider)
}

// Verifies: GTW-BOOT-01.05
// Verifies: GTW-BOOT-07
func TestManagerAddMemberRebuildsAdminWhenSecretMissingButClientSurvives(t *testing.T) {
	// The credential Secret is gone (rebuilt gateway namespace) but the Keycloak
	// client survives: rebuild the Secret from the live client, no provision.
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset() // no bootstrap-admin Secret
	provider := newLiveClientProvider(tokenServer.URL)
	manager := NewManager(provider, kube, &fakeOpenShellClient{})

	if err := manager.AddMember(t.Context(), validMemberRequest("https://public-issuer.example/realms/hypershell")); err != nil {
		t.Fatalf("AddMember() error = %v, want recovery", err)
	}
	assertRebuiltFromLiveClient(t, kube, provider)
}

// Verifies: GTW-BOOT-01.07
// Verifies: GTW-BOOT-07
func TestManagerAddMemberRebuildsAdminWhenSecretIsIncomplete(t *testing.T) {
	// A Secret that names the live client but has an empty client secret cannot
	// authenticate. Both the lock-free fast path and the locked repair must
	// treat it as unusable and rebuild it rather than failing on every pass.
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset(adminSecret("hs-bootstrap-gateway-id", "live-client-uuid", "", "live-subject"))
	provider := newLiveClientProvider(tokenServer.URL)
	manager := NewManager(provider, kube, &fakeOpenShellClient{})

	if err := manager.AddMember(t.Context(), validMemberRequest("https://public-issuer.example/realms/hypershell")); err != nil {
		t.Fatalf("AddMember() error = %v, want recovery", err)
	}
	assertRebuiltFromLiveClient(t, kube, provider)
}

// Verifies: GTW-BOOT-01
func TestManagerEnsureAdminReprovisionsWhenSecretIsIncompleteAndNoClientExists(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	kube := fake.NewSimpleClientset(adminSecret("hs-bootstrap-gateway-id", "", "old-client-secret", "old-subject"))
	provider := &fakeProvider{issuer: tokenServer.URL}
	manager := NewManager(provider, kube, &fakeOpenShellClient{})

	if err := manager.EnsureAdmin(t.Context(), validMemberRequest(tokenServer.URL).AdminSpec); err != nil {
		t.Fatalf("EnsureAdmin() error = %v", err)
	}
	if provider.provisionCalls != 1 {
		t.Fatalf("provision calls = %d, want 1", provider.provisionCalls)
	}
	secret, err := kube.CoreV1().Secrets("gateway-namespace").Get(t.Context(), bootstrapAdminSecretName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read provisioned secret: %v", err)
	}
	if string(secret.Data[clientUUIDSecretKey]) != "client-uuid" ||
		string(secret.Data[clientSecretSecretKey]) != "one-time-secret" {
		t.Fatal("provisioned secret does not hold the new client's credential")
	}
	assertOneEvent(t, kube, "BootstrapAdminCreated")
}

// Verifies: GTW-BOOT-01.08
func TestManagerEnsureAdminKeepsSecretWhenKeycloakReadFails(t *testing.T) {
	cases := map[string]func(*fakeProvider){
		"client secret read fails": func(provider *fakeProvider) { delete(provider.secrets, "live-client-uuid") },
		"subject read fails":       func(provider *fakeProvider) { provider.subjectErr = errors.New("keycloak status 503") },
	}
	for name, breakRead := range cases {
		t.Run(name, func(t *testing.T) {
			tokenServer := newTokenServer(t)
			defer tokenServer.Close()
			stale := adminSecret("old-client-id", "old-client-uuid", "old-client-secret", "old-subject")
			kube := fake.NewSimpleClientset(stale)
			provider := newLiveClientProvider(tokenServer.URL)
			breakRead(provider)
			manager := NewManager(provider, kube, &fakeOpenShellClient{})

			err := manager.EnsureAdmin(t.Context(), validMemberRequest(tokenServer.URL).AdminSpec)
			if err == nil {
				t.Fatal("EnsureAdmin() succeeded, want the Keycloak read error")
			}
			for _, value := range []string{"old-client-secret", "live-secret", "live-subject"} {
				if strings.Contains(err.Error(), value) {
					t.Fatal("EnsureAdmin() error contains a credential value")
				}
			}
			secret, getErr := kube.CoreV1().Secrets("gateway-namespace").Get(t.Context(), bootstrapAdminSecretName, metav1.GetOptions{})
			if getErr != nil {
				t.Fatalf("existing secret was removed: %v", getErr)
			}
			for key, value := range stale.Data {
				if string(secret.Data[key]) != string(value) {
					t.Fatalf("existing secret field %q changed", key)
				}
			}
			if provider.provisionCalls != 0 {
				t.Fatalf("provision calls = %d, want 0", provider.provisionCalls)
			}
			assertOneEvent(t, kube, "")
		})
	}
}

func TestReplaceAdminRecreatesASecretOfAnotherType(t *testing.T) {
	existing := adminSecret("old-client-id", "old-client-uuid", "old-client-secret", "old-subject")
	existing.Type = corev1.SecretTypeBasicAuth
	kube := fake.NewSimpleClientset(existing)
	manager := NewManager(&fakeProvider{}, kube, &fakeOpenShellClient{})

	admin := &bootstrapAdmin{ClientID: "client-id", ClientUUID: "client-uuid", ClientSecret: "client-secret", Subject: "subject"}
	if err := manager.replaceAdmin(t.Context(), "gateway-namespace", admin); err != nil {
		t.Fatalf("replaceAdmin() error = %v", err)
	}
	secret, err := kube.CoreV1().Secrets("gateway-namespace").Get(t.Context(), bootstrapAdminSecretName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read secret: %v", err)
	}
	if secret.Type != corev1.SecretTypeOpaque || string(secret.Data[clientUUIDSecretKey]) != "client-uuid" {
		t.Fatalf("secret type = %q, want Opaque with the new client", secret.Type)
	}
}

func newLiveClientProvider(issuer string) *fakeProvider {
	return &fakeProvider{
		issuer: issuer,
		clients: []serviceaccountkeycloak.ManagedClient{{
			UUID: "live-client-uuid", ClientID: "hs-bootstrap-gateway-id",
			GatewayID: "gateway-id", ServiceAccountID: BootstrapAdminServiceAccountID,
		}},
		secrets:  map[string]string{"live-client-uuid": "live-secret"},
		subjects: map[string]string{"live-client-uuid": "live-subject"},
	}
}

// assertRebuiltFromLiveClient checks that the Secret holds the live client's
// credential, that nothing was provisioned, and that the recovery was recorded.
// Failure messages name fields, never their values.
func assertRebuiltFromLiveClient(t *testing.T, kube *fake.Clientset, provider *fakeProvider) {
	t.Helper()
	if provider.provisionCalls != 0 {
		t.Fatalf("provision calls = %d, want 0 (rebuild reads the credential, never rotates)", provider.provisionCalls)
	}
	if provider.secretReads != 1 || provider.subjectReads != 1 {
		t.Fatalf("client secret reads = %d, subject reads = %d, want 1 each", provider.secretReads, provider.subjectReads)
	}
	secret, err := kube.CoreV1().Secrets("gateway-namespace").Get(t.Context(), bootstrapAdminSecretName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("read rebuilt secret: %v", err)
	}
	want := map[string]string{
		clientIDSecretKey: "hs-bootstrap-gateway-id", clientUUIDSecretKey: "live-client-uuid",
		clientSecretSecretKey: "live-secret", subjectSecretKey: "live-subject",
	}
	for key, value := range want {
		if string(secret.Data[key]) != value {
			t.Fatalf("rebuilt secret field %q does not hold the live client's value", key)
		}
	}
	assertOneEvent(t, kube, "BootstrapAdminRecovered")
}

// assertOneEvent checks that exactly one Event with reason was recorded in the
// gateway namespace, or none when reason is empty.
func assertOneEvent(t *testing.T, kube *fake.Clientset, reason string) {
	t.Helper()
	events, err := kube.CoreV1().Events("gateway-namespace").List(t.Context(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	reasons := make([]string, 0, len(events.Items))
	for _, event := range events.Items {
		reasons = append(reasons, event.Reason)
	}
	if reason == "" {
		if len(reasons) != 0 {
			t.Fatalf("event reasons = %v, want none", reasons)
		}
		return
	}
	if len(reasons) != 1 || reasons[0] != reason {
		t.Fatalf("event reasons = %v, want one %s", reasons, reason)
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
	subjectReads   int
	clients        []serviceaccountkeycloak.ManagedClient
	secrets        map[string]string
	subjects       map[string]string
	subjectErr     error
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

func (f *fakeProvider) ServiceAccountSubject(_ context.Context, clientUUID string) (string, error) {
	f.subjectReads++
	if f.subjectErr != nil {
		return "", f.subjectErr
	}
	if subject, ok := f.subjects[clientUUID]; ok {
		return subject, nil
	}
	return "subject-" + clientUUID, nil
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
	err                         error
}

func (f *fakeOpenShellClient) AddMember(_ context.Context, target GatewayTarget, accessToken, subject, _ string) error {
	f.addCalls++
	f.endpoint, f.public, f.accessToken, f.subject = target.Endpoint, target.Public, accessToken, subject
	return f.err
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
