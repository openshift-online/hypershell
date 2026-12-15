package serviceaccountkeycloak

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	clientcmdv1 "k8s.io/client-go/tools/clientcmd/api/v1"
	"sigs.k8s.io/yaml"
)

// psaIdentityITRequireVar makes the integration test fail instead of skip when
// its environment is missing. CI sets it (scripts/kind/psa-identity-it.sh, run
// by `make kind-realm-it` in the Kind E2E job), so a broken setup cannot pass
// as a skip.
const psaIdentityITRequireVar = "HYPERSHELL_REQUIRE_PSA_IDENTITY_IT"

// TestIntegrationImportedClientsAuthenticateOnlyWithTheirOwnServiceAccount
// shows PLAT-PSA-29.02 and PLAT-PSA-29.03 against a real Keycloak and a real
// cluster. Run it only against a disposable realm whose "kubernetes" identity
// provider trusts the service-account issuer of the cluster in
// HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG. The test creates and removes its own
// ServiceAccounts in HYPERSHELL_PSA_IDENTITY_IT_NAMESPACE and its own clients.
// HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT (<namespace>/<name>),
// when set, names the API server's ServiceAccount, whose token must be refused.
// `make kind-psa-identity-it` prepares a Kind cluster and runs it; the Kind
// E2E job runs it through `make kind-realm-it` before the e2e suites start
// (E2E-CORE-25.20).
//
// KEYCLOAK_INTEGRATION_URL only has to reach Keycloak (for example a
// port-forward). The test reads the realm issuer from the discovery document
// and uses it as the audience of the ServiceAccount tokens, so a Keycloak with
// a fixed frontend hostname works through any backchannel URL.
//
// The realm has Keycloak's built-in client scopes service_account, basic, and
// organization (PLAT-PSA-18.02), and the test shows PLAT-PSA-29.22 on it.
//
// Verifies: PLAT-PSA-29.02, PLAT-PSA-29.03, PLAT-PSA-29.22, PLAT-PSA-29.26
func TestIntegrationImportedClientsAuthenticateOnlyWithTheirOwnServiceAccount(t *testing.T) {
	base := strings.TrimRight(os.Getenv("KEYCLOAK_INTEGRATION_URL"), "/")
	kubeconfig := os.Getenv("HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG")
	if base == "" || kubeconfig == "" {
		const missing = "set KEYCLOAK_INTEGRATION_URL, provisioner credentials, HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG, and HYPERSHELL_PSA_IDENTITY_IT_NAMESPACE"
		if os.Getenv(psaIdentityITRequireVar) == "1" {
			t.Fatal(missing + " (" + psaIdentityITRequireVar + "=1)")
		}
		t.Skip(missing)
	}
	realm := os.Getenv("KEYCLOAK_INTEGRATION_REALM")
	clientID := os.Getenv("KEYCLOAK_INTEGRATION_CLIENT_ID")
	secret := os.Getenv("KEYCLOAK_INTEGRATION_CLIENT_SECRET")
	namespace := os.Getenv("HYPERSHELL_PSA_IDENTITY_IT_NAMESPACE")
	if realm == "" || clientID == "" || secret == "" || namespace == "" {
		t.Fatal("integration realm, provisioner credentials, and the ServiceAccount namespace are required")
	}
	config, err := restConfigFromKubeconfig(kubeconfig)
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}
	kube, err := kubernetes.NewForConfig(config)
	if err != nil {
		t.Fatalf("build Kubernetes client: %v", err)
	}
	keycloak := NewClient(base, realm, clientID, secret)
	httpClient := &http.Client{Timeout: 30 * time.Second}
	issuer := discoverIssuer(t, httpClient, base+"/realms/"+realm)
	tokenEndpoint := base + "/realms/" + realm + "/protocol/openid-connect/token"

	type account struct {
		id, serviceAccount string
		result             *ImportedClientResult
	}
	suffix := time.Now().UnixNano()
	accounts := []*account{
		{id: fmt.Sprintf("ItFullsend%d", suffix)},
		{id: fmt.Sprintf("ItAcmeCi%d", suffix)},
	}
	for _, acct := range accounts {
		acct.serviceAccount = PlatformServiceAccountClientIDPrefix + strings.ToLower(acct.id)
		_, err := kube.CoreV1().ServiceAccounts(namespace).Create(t.Context(), &corev1.ServiceAccount{
			ObjectMeta: metav1.ObjectMeta{Name: acct.serviceAccount, Labels: map[string]string{
				"app.kubernetes.io/managed-by":                     "hypershell-control-plane",
				"hypershell.redhat.io/platform-service-account-id": acct.id,
			}},
			AutomountServiceAccountToken: new(bool),
		}, metav1.CreateOptions{})
		if err != nil {
			t.Fatalf("create ServiceAccount %s: %v", acct.serviceAccount, err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := keycloak.DeleteImportedClient(ctx, acct.id); err != nil {
				t.Errorf("delete integration client: %v", err)
			}
			err := kube.CoreV1().ServiceAccounts(namespace).Delete(ctx, acct.serviceAccount, metav1.DeleteOptions{})
			if err != nil && !apierrors.IsNotFound(err) {
				t.Errorf("delete integration ServiceAccount: %v", err)
			}
		})
		acct.result, err = keycloak.ConvergeImportedClient(t.Context(), ImportedClientSpec{
			AccountID: acct.id, DisplayName: "integration " + acct.id, Enabled: true, ExpectedIssuer: issuer,
			Subject: "system:serviceaccount:" + namespace + ":" + acct.serviceAccount,
		})
		if err != nil {
			t.Fatalf("converge imported client: %v", err)
		}
	}

	// PLAT-PSA-29.22: the realm has Keycloak's built-in service_account scope
	// (PLAT-PSA-18.02), which Keycloak links as a default client scope on each
	// write of a client with service accounts enabled. Each client is enabled,
	// has no default client scope, and has the management and telemetry scopes
	// as optional client scopes, also after a disable and an enable.
	for _, name := range []string{builtInServiceAccountScope, "basic", "organization"} {
		scope, err := keycloak.findClientScope(t.Context(), name)
		if err != nil {
			t.Fatalf("read realm client scope %s: %v", name, err)
		}
		if scope == nil {
			t.Fatalf("the realm has no client scope %s; PLAT-PSA-29.22 needs the built-in scopes of a deployed realm (PLAT-PSA-18.02)", name)
		}
	}
	assertImportedClientScopes := func(acct *account, step string) {
		t.Helper()
		client, err := keycloak.getClient(t.Context(), acct.result.ClientUUID)
		if err != nil {
			t.Fatalf("%s: read client of %s: %v", step, acct.id, err)
		}
		if !client.Enabled {
			t.Fatalf("%s: client of %s is not enabled", step, acct.id)
		}
		defaults, err := keycloak.clientScopeLinks(t.Context(), acct.result.ClientUUID, "default")
		if err != nil {
			t.Fatalf("%s: read default client scopes of %s: %v", step, acct.id, err)
		}
		if len(defaults) != 0 {
			t.Fatalf("%s: client of %s: %v", step, acct.id, remainingDefaultScopesError(defaults))
		}
		optional, err := keycloak.clientScopeLinks(t.Context(), acct.result.ClientUUID, "optional")
		if err != nil {
			t.Fatalf("%s: read optional client scopes of %s: %v", step, acct.id, err)
		}
		names := map[string]bool{}
		for _, scope := range optional {
			names[scope.Name] = true
		}
		if !names[ManagementScopeName] || !names[TelemetryScopeName] {
			t.Fatalf("%s: client of %s lacks the management or telemetry optional scope", step, acct.id)
		}
	}
	for _, acct := range accounts {
		assertImportedClientScopes(acct, "provision")
	}
	toggled := accounts[0]
	for _, enabled := range []bool{false, true} {
		if err := keycloak.SetPlatformServiceAccountEnabled(t.Context(), toggled.result.ClientUUID, toggled.id, enabled); err != nil {
			t.Fatalf("set enabled %v on the client of %s: %v", enabled, toggled.id, err)
		}
	}
	pass, err := keycloak.ConvergeImportedClient(t.Context(), ImportedClientSpec{
		AccountID: toggled.id, DisplayName: "integration " + toggled.id, Enabled: true, ExpectedIssuer: issuer,
		Subject: "system:serviceaccount:" + namespace + ":" + toggled.serviceAccount,
	})
	if err != nil {
		t.Fatalf("pass after disable and enable: %v", err)
	}
	if pass.Changed {
		t.Fatalf("the pass after disable and enable of %s changed the client; SetEnabled left drift", toggled.id)
	}
	assertImportedClientScopes(toggled, "disable and enable")

	token := func(namespace, name string) string {
		t.Helper()
		expiration := int64(600)
		response, err := kube.CoreV1().ServiceAccounts(namespace).CreateToken(t.Context(), name, &authenticationv1.TokenRequest{
			Spec: authenticationv1.TokenRequestSpec{Audiences: []string{issuer}, ExpirationSeconds: &expiration},
		}, metav1.CreateOptions{})
		if err != nil || response.Status.Token == "" {
			t.Fatalf("request ServiceAccount token for %s/%s: %v", namespace, name, err)
		}
		return response.Status.Token
	}
	grant := func(form url.Values) (int, string, jwt.MapClaims) {
		t.Helper()
		form.Set("grant_type", "client_credentials")
		form.Set("scope", TelemetryScopeName)
		response, err := httpClient.PostForm(tokenEndpoint, form)
		if err != nil {
			t.Fatal("token request failed")
		}
		defer func() {
			if err := response.Body.Close(); err != nil {
				t.Error("close token response body failed")
			}
		}()
		if response.StatusCode != http.StatusOK {
			// An error response carries no token. Its error code and text say
			// why Keycloak refused the grant, which a failure message needs.
			var refusal struct {
				Error       string `json:"error"`
				Description string `json:"error_description"`
			}
			_ = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&refusal)
			return response.StatusCode, strings.TrimSpace(refusal.Error + " " + refusal.Description), nil
		}
		var result struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil || result.AccessToken == "" {
			t.Fatal("invalid token response")
		}
		claims := jwt.MapClaims{}
		if _, _, err := jwt.NewParser().ParseUnverified(result.AccessToken, claims); err != nil {
			t.Fatal("invalid token payload")
		}
		return response.StatusCode, "", claims
	}
	// Federated client authentication selects the client by the assertion
	// issuer and subject. A grant that names a client sends client_id too;
	// Keycloak 26.6 and later refuse a client_id that differs from the
	// assertion subject, so the grants that must succeed send none
	// (outside-prober.spec.md, OBS-PRB-06).
	assertion := func(client, assertion string) url.Values {
		form := url.Values{
			"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
			"client_assertion":      {assertion},
		}
		if client != "" {
			form.Set("client_id", client)
		}
		return form
	}
	importedClients := map[string]bool{}
	for _, acct := range accounts {
		importedClients[acct.result.ClientID] = true
	}
	authorizedParty := func(claims jwt.MapClaims) string {
		azp, _ := claims["azp"].(string)
		return azp
	}

	first, second := accounts[0], accounts[1]
	// PLAT-PSA-29.02: a client secret never authenticates the client, not even
	// a value that Keycloak stores for it.
	secrets := []string{"not-the-secret"}
	if stored, err := keycloak.getClientSecret(t.Context(), first.result.ClientUUID); err == nil && stored != "" {
		secrets = append(secrets, stored)
	}
	for _, value := range secrets {
		if status, _, _ := grant(url.Values{"client_id": {first.result.ClientID}, "client_secret": {value}}); status == http.StatusOK {
			t.Fatal("a Client Credentials grant with a client secret succeeded")
		}
	}

	// PLAT-PSA-29.03: a grant for the client of the first account with the
	// token of the second account's ServiceAccount is refused, and that token
	// alone never yields a token of the first account.
	secondToken := token(namespace, second.serviceAccount)
	if status, _, _ := grant(assertion(first.result.ClientID, secondToken)); status == http.StatusOK {
		t.Fatal("the client accepted the token of another account's ServiceAccount")
	}
	if status, _, claims := grant(assertion("", secondToken)); status == http.StatusOK &&
		(authorizedParty(claims) == first.result.ClientID || claims["sub"] == first.result.ServiceAccountUserID) {
		t.Fatal("the token of another account's ServiceAccount authenticated as the first account")
	}
	if apiServer := os.Getenv("HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT"); apiServer != "" {
		apiNamespace, apiName, ok := strings.Cut(apiServer, "/")
		if !ok || apiNamespace == "" || apiName == "" {
			t.Fatal("HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT must be <namespace>/<name>")
		}
		apiToken := token(apiNamespace, apiName)
		if status, _, _ := grant(assertion(first.result.ClientID, apiToken)); status == http.StatusOK {
			t.Fatal("the client accepted the token of the API server's ServiceAccount")
		}
		if status, _, claims := grant(assertion("", apiToken)); status == http.StatusOK && importedClients[authorizedParty(claims)] {
			t.Fatal("the token of the API server's ServiceAccount authenticated as an imported account")
		}
	}

	// PLAT-PSA-29.26: a token of the account's own ServiceAccount with the
	// default audience of the Kubernetes API server, as a TokenRequest without
	// an audience returns (and as the OpenShift registry pull secret holds),
	// never authenticates as the account. This part runs in every run of the
	// test, so it fails, not skips, in `make kind-realm-it`.
	defaultAudience := defaultAudienceToken(t, kube, namespace, first.serviceAccount, issuer)
	// The grant that names the client is a supplementary check; the grant
	// without client_id below is the one that shows the audience refusal.
	if status, _, _ := grant(assertion(first.result.ClientID, defaultAudience)); status == http.StatusOK {
		t.Fatal("the client accepted a token of its own ServiceAccount with the default API server audience")
	}
	if status, _, claims := grant(assertion("", defaultAudience)); status == http.StatusOK &&
		(authorizedParty(claims) == first.result.ClientID || claims["sub"] == first.result.ServiceAccountUserID) {
		t.Fatal("a token of the account's ServiceAccount with the default API server audience authenticated as the account")
	}

	// Each account authenticates as its own client with its own ServiceAccount.
	for _, acct := range accounts {
		status, refusal, claims := grant(assertion("", token(namespace, acct.serviceAccount)))
		if status != http.StatusOK {
			t.Fatalf("account %s could not authenticate with its own ServiceAccount (HTTP %d: %s)", acct.id, status, refusal)
		}
		if claims["sub"] != acct.result.ServiceAccountUserID {
			t.Fatalf("account %s token subject does not match its service-account user", acct.id)
		}
		if azp := authorizedParty(claims); azp != "" && azp != acct.result.ClientID {
			t.Fatalf("account %s token authorized party does not match its client", acct.id)
		}
		if !equalStrings(audienceClaim(claims["aud"]), []string{TelemetryAudience}) {
			t.Fatalf("account %s telemetry token audience must be exactly %s", acct.id, TelemetryAudience)
		}
		if roles := tokenRealmRoles(claims); len(roles) != 0 {
			t.Fatalf("account %s telemetry token carries realm roles", acct.id)
		}
	}
}

// defaultAudienceToken requests a token of the ServiceAccount namespace/name
// with no audience, so it has the default audience of the Kubernetes API
// server. It fails the test when that audience includes the realm issuer,
// because then the token would not show that Keycloak refuses another
// audience (PLAT-PSA-29.26).
func defaultAudienceToken(t *testing.T, kube kubernetes.Interface, namespace, name, issuer string) string {
	t.Helper()
	expiration := int64(600)
	response, err := kube.CoreV1().ServiceAccounts(namespace).CreateToken(t.Context(), name, &authenticationv1.TokenRequest{
		Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: &expiration},
	}, metav1.CreateOptions{})
	if err != nil || response.Status.Token == "" {
		t.Fatalf("request ServiceAccount token without audience for %s/%s: %v", namespace, name, err)
	}
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(response.Status.Token, claims); err != nil {
		t.Fatal("invalid ServiceAccount token payload")
	}
	audiences := audienceClaim(claims["aud"])
	if len(audiences) == 0 || slices.Contains(audiences, issuer) {
		t.Fatalf("the default API server audience %v must be set and must not include the realm issuer %s", audiences, issuer)
	}
	return response.Status.Token
}

// discoverIssuer reads the realm issuer from the OpenID discovery document at
// realmURL. With a fixed frontend hostname the issuer differs from realmURL.
func discoverIssuer(t *testing.T, httpClient *http.Client, realmURL string) string {
	t.Helper()
	response, err := httpClient.Get(realmURL + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatalf("read the realm discovery document: %v", err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error("close discovery response body failed")
		}
	}()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read the realm discovery document: HTTP %d", response.StatusCode)
	}
	var discovery struct {
		Issuer string `json:"issuer"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&discovery); err != nil || discovery.Issuer == "" {
		t.Fatal("the realm discovery document has no issuer")
	}
	return discovery.Issuer
}

// restConfigFromKubeconfig builds a client configuration from the current
// context of a kubeconfig file. It supports a token, a token file, or a client
// certificate, which covers the kubeconfig files of test clusters.
func restConfigFromKubeconfig(path string) (*rest.Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read kubeconfig: %w", err)
	}
	var kubeconfig clientcmdv1.Config
	if err := yaml.Unmarshal(raw, &kubeconfig); err != nil {
		return nil, fmt.Errorf("parse kubeconfig: %w", err)
	}
	var current *clientcmdv1.Context
	for i := range kubeconfig.Contexts {
		if kubeconfig.Contexts[i].Name == kubeconfig.CurrentContext {
			current = &kubeconfig.Contexts[i].Context
		}
	}
	if current == nil {
		return nil, fmt.Errorf("kubeconfig has no current context %q", kubeconfig.CurrentContext)
	}
	config := &rest.Config{}
	clusterFound, userFound := false, false
	for _, cluster := range kubeconfig.Clusters {
		if cluster.Name == current.Cluster {
			clusterFound = true
			config.Host = cluster.Cluster.Server
			config.CAData = cluster.Cluster.CertificateAuthorityData
			config.CAFile = cluster.Cluster.CertificateAuthority
			config.Insecure = cluster.Cluster.InsecureSkipTLSVerify
		}
	}
	for _, user := range kubeconfig.AuthInfos {
		if user.Name == current.AuthInfo {
			userFound = true
			config.BearerToken = user.AuthInfo.Token
			config.BearerTokenFile = user.AuthInfo.TokenFile
			config.CertData = user.AuthInfo.ClientCertificateData
			config.CertFile = user.AuthInfo.ClientCertificate
			config.KeyData = user.AuthInfo.ClientKeyData
			config.KeyFile = user.AuthInfo.ClientKey
		}
	}
	if !clusterFound || !userFound || config.Host == "" {
		return nil, fmt.Errorf("kubeconfig context %q names no usable cluster and user", kubeconfig.CurrentContext)
	}
	return config, nil
}
