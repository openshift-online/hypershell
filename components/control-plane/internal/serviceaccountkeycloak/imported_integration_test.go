package serviceaccountkeycloak

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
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

// TestIntegrationImportedClientsAuthenticateOnlyWithTheirOwnServiceAccount
// shows PLAT-PSA-29.02 and PLAT-PSA-29.03 against a real Keycloak and a real
// cluster. Run it only against a disposable realm whose "kubernetes" identity
// provider trusts the service-account issuer of the cluster in
// HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG. The test creates and removes its own
// ServiceAccounts in HYPERSHELL_PSA_IDENTITY_IT_NAMESPACE and its own clients.
// HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT (<namespace>/<name>),
// when set, names the API server's ServiceAccount, whose token must be refused.
//
// Verifies: PLAT-PSA-29.02, PLAT-PSA-29.03
func TestIntegrationImportedClientsAuthenticateOnlyWithTheirOwnServiceAccount(t *testing.T) {
	base := os.Getenv("KEYCLOAK_INTEGRATION_URL")
	kubeconfig := os.Getenv("HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG")
	if base == "" || kubeconfig == "" {
		t.Skip("set KEYCLOAK_INTEGRATION_URL, provisioner credentials, HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG, and HYPERSHELL_PSA_IDENTITY_IT_NAMESPACE")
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
	issuer := keycloak.Issuer()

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
	httpClient := &http.Client{Timeout: 30 * time.Second}
	grant := func(form url.Values) (int, jwt.MapClaims) {
		t.Helper()
		form.Set("grant_type", "client_credentials")
		form.Set("scope", TelemetryScopeName)
		response, err := httpClient.PostForm(issuer+"/protocol/openid-connect/token", form)
		if err != nil {
			t.Fatal("token request failed")
		}
		defer func() {
			if err := response.Body.Close(); err != nil {
				t.Error("close token response body failed")
			}
		}()
		if response.StatusCode != http.StatusOK {
			return response.StatusCode, nil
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
		return response.StatusCode, claims
	}
	assertion := func(client, assertion string) url.Values {
		return url.Values{
			"client_id":             {client},
			"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"},
			"client_assertion":      {assertion},
		}
	}

	first, second := accounts[0], accounts[1]
	// PLAT-PSA-29.02: a client secret never authenticates the client, not even
	// a value that Keycloak stores for it.
	secrets := []string{"not-the-secret"}
	if stored, err := keycloak.getClientSecret(t.Context(), first.result.ClientUUID); err == nil {
		secrets = append(secrets, stored)
	}
	for _, value := range secrets {
		if status, _ := grant(url.Values{"client_id": {first.result.ClientID}, "client_secret": {value}}); status == http.StatusOK {
			t.Fatal("a Client Credentials grant with a client secret succeeded")
		}
	}

	// PLAT-PSA-29.03: the token of another ServiceAccount is refused.
	if status, _ := grant(assertion(first.result.ClientID, token(namespace, second.serviceAccount))); status == http.StatusOK {
		t.Fatal("the client accepted the token of another account's ServiceAccount")
	}
	if apiServer := os.Getenv("HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT"); apiServer != "" {
		apiNamespace, apiName, ok := strings.Cut(apiServer, "/")
		if !ok || apiNamespace == "" || apiName == "" {
			t.Fatal("HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT must be <namespace>/<name>")
		}
		if status, _ := grant(assertion(first.result.ClientID, token(apiNamespace, apiName))); status == http.StatusOK {
			t.Fatal("the client accepted the token of the API server's ServiceAccount")
		}
	}

	// Each account authenticates as its own client with its own ServiceAccount.
	for _, acct := range accounts {
		status, claims := grant(assertion(acct.result.ClientID, token(namespace, acct.serviceAccount)))
		if status != http.StatusOK {
			t.Fatalf("account %s could not authenticate with its own ServiceAccount (HTTP %d)", acct.id, status)
		}
		if claims["sub"] != acct.result.ServiceAccountUserID {
			t.Fatalf("account %s token subject does not match its service-account user", acct.id)
		}
		if azp, _ := claims["azp"].(string); azp != "" && azp != acct.result.ClientID {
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
