package serviceaccountkeycloak

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	_ "github.com/lib/pq"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// ciBrokerITRequireVar makes the broker integration test fail instead of skip
// when its environment is missing. scripts/kind/ci-broker-it.sh sets it, and
// the Kind E2E job runs that script through `make kind-realm-it`, so a broken
// setup cannot pass as a skip.
const ciBrokerITRequireVar = "HYPERSHELL_REQUIRE_CI_BROKER_IT"

// The settings of the broker integration test. scripts/kind/ci-broker-it.sh
// sets every one of them, together with the KEYCLOAK_INTEGRATION_* settings of
// the imported-client integration test.
const (
	// ciBrokerITKubeconfig is a kubeconfig of the Kind cluster administrator.
	ciBrokerITKubeconfig = "HYPERSHELL_CI_BROKER_IT_KUBECONFIG"
	// ciBrokerITNamespace is the broker's account namespace, the value of
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE on the Kind API server.
	ciBrokerITNamespace = "HYPERSHELL_CI_BROKER_IT_NAMESPACE"
	// ciBrokerITAPIURL reaches the Kind API server (a port-forward).
	ciBrokerITAPIURL = "HYPERSHELL_CI_BROKER_IT_API_URL"
	// ciBrokerITDatabaseURL is a PostgreSQL URL of the Kind API server database.
	ciBrokerITDatabaseURL = "HYPERSHELL_CI_BROKER_IT_DATABASE_URL"
	// ciBrokerITJWKSRealm is the disposable realm that publishes the test JWKS.
	ciBrokerITJWKSRealm = "HYPERSHELL_CI_BROKER_IT_JWKS_REALM"
	// ciBrokerITSigningKeyFile is the PKCS #8 PEM private key of the test JWKS.
	ciBrokerITSigningKeyFile = "HYPERSHELL_CI_BROKER_IT_SIGNING_KEY_FILE"
)

const (
	ciBrokerPath = "/api/hypershell/v1/ci/token"
	// ciBrokerManagementAudience is the management audience of the broker
	// (PLAT-PSA-25): the account path asks Keycloak for the management scope.
	ciBrokerManagementAudience = "hypershell-api"
	ciBrokerAudience           = "hypershell-ci-broker-it"
	// ciBrokerReadyTimeout bounds the wait for the account path: the
	// namespace self-check retries an unknown result after a minute
	// (PLAT-CITR-25).
	ciBrokerReadyTimeout = 150 * time.Second
	// ciBrokerExchangeTimeout bounds the retries of a first exchange that
	// fails with 502 while the API server cannot yet reach the JWKS or
	// Keycloak (for example before its trust store has the Kind CA).
	ciBrokerExchangeTimeout = 120 * time.Second
)

// TestIntegrationCIBrokerExchangesForTwoAccountsUnderOneIdentityProvider shows
// PLAT-CITR-23.02 against the Kind Keycloak and the Kind API server: the broker
// endpoint POST /api/hypershell/v1/ci/token runs end to end, with the real
// namespace self-check, the real TokenRequest of each account ServiceAccount,
// and Keycloak's federated client authentication, which selects the client by
// the assertion issuer and subject. Two imported accounts have federated
// credentials for one CIProvider, so one identity provider alias. The CI
// tokens come from a test CI issuer: a disposable realm publishes the test
// JWKS with a key that the test holds, so the test signs any claims it needs.
//
// The test writes its own CIProvider, Repository, and account rows to the API
// server database, as the .hypershell import would, with the IdentityReady
// condition that the hub control plane would report. The Kind control plane
// has no account namespace, so it never converges these accounts, and its
// NotConfigured reporter leaves a condition with another reason alone. The
// test creates the account ServiceAccounts and the imported clients itself,
// with the control plane's converge code, and removes everything it created.
//
// Verifies: PLAT-CITR-23.02
func TestIntegrationCIBrokerExchangesForTwoAccountsUnderOneIdentityProvider(t *testing.T) {
	settings := map[string]string{}
	var missing []string
	for _, name := range []string{
		"KEYCLOAK_INTEGRATION_URL", "KEYCLOAK_INTEGRATION_REALM", "KEYCLOAK_INTEGRATION_CLIENT_ID",
		"KEYCLOAK_INTEGRATION_CLIENT_SECRET", ciBrokerITKubeconfig, ciBrokerITNamespace,
		ciBrokerITAPIURL, ciBrokerITDatabaseURL, ciBrokerITJWKSRealm, ciBrokerITSigningKeyFile,
	} {
		settings[name] = strings.TrimSpace(os.Getenv(name))
		if settings[name] == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		message := "set " + strings.Join(missing, ", ") + " (scripts/kind/ci-broker-it.sh sets them)"
		if os.Getenv(ciBrokerITRequireVar) == "1" {
			t.Fatal(message + " (" + ciBrokerITRequireVar + "=1)")
		}
		t.Skip(message)
	}
	base := strings.TrimRight(settings["KEYCLOAK_INTEGRATION_URL"], "/")
	realm := settings["KEYCLOAK_INTEGRATION_REALM"]
	namespace := settings[ciBrokerITNamespace]
	apiURL := strings.TrimRight(settings[ciBrokerITAPIURL], "/")
	httpClient := &http.Client{Timeout: 30 * time.Second}

	signingKey := readSigningKey(t, settings[ciBrokerITSigningKeyFile])
	jwksRealm := settings[ciBrokerITJWKSRealm]
	kid := findKeyID(t, httpClient, base+"/realms/"+jwksRealm+"/protocol/openid-connect/certs", &signingKey.PublicKey)
	// The test CI issuer is the public issuer of the disposable realm, so the
	// API server fetches the JWKS over https through the Kind gateway, with its
	// default trust store.
	ciIssuer := discoverIssuer(t, httpClient, base+"/realms/"+jwksRealm)
	issuer := discoverIssuer(t, httpClient, base+"/realms/"+realm)

	config, err := restConfigFromKubeconfig(settings[ciBrokerITKubeconfig])
	if err != nil {
		t.Fatalf("load kubeconfig: %v", err)
	}
	kube, err := kubernetes.NewForConfig(config)
	if err != nil {
		t.Fatalf("build Kubernetes client: %v", err)
	}
	keycloak := NewClient(base, realm, settings["KEYCLOAK_INTEGRATION_CLIENT_ID"], settings["KEYCLOAK_INTEGRATION_CLIENT_SECRET"])

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	type account struct {
		id, name, serviceAccount string
		result                   *ImportedClientResult
	}
	accounts := []*account{
		{id: "ItBrokerA" + suffix, name: "ci-broker-it-a-" + suffix},
		{id: "ItBrokerB" + suffix, name: "ci-broker-it-b-" + suffix},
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
			t.Fatalf("create ServiceAccount %s/%s: %v", namespace, acct.serviceAccount, err)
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
			AccountID: acct.id, DisplayName: "broker integration " + acct.id, Enabled: true, ExpectedIssuer: issuer,
			Subject: "system:serviceaccount:" + namespace + ":" + acct.serviceAccount,
		})
		if err != nil {
			t.Fatalf("converge imported client: %v", err)
		}
	}

	// The fixture rows. The forge identity is a pair of decimal IDs that no
	// real repository of the run uses.
	fixture := brokerFixture{
		providerID:   "itprov" + suffix,
		providerName: "ci-broker-it-" + suffix,
		issuer:       ciIssuer,
		jwksURL:      ciIssuer + "/protocol/openid-connect/certs",
		repositoryID: "itrepo" + suffix,
		repository:   "ci-broker-it/repo-" + suffix,
		forgeRepoID:  "9" + suffix[len(suffix)-9:],
		forgeOwnerID: "8" + suffix[len(suffix)-9:],
	}
	for _, acct := range accounts {
		fixture.accounts = append(fixture.accounts, fixtureAccount{
			id: acct.id, name: acct.name, clientID: acct.result.ClientID, clientUUID: acct.result.ClientUUID,
			subject: "system:serviceaccount:" + namespace + ":" + acct.serviceAccount,
		})
	}
	database, err := sql.Open("postgres", settings[ciBrokerITDatabaseURL])
	if err != nil {
		t.Fatalf("open the API server database: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close the API server database: %v", err)
		}
	})
	if err := database.PingContext(t.Context()); err != nil {
		t.Fatalf("reach the API server database: %v", err)
	}
	if err := fixture.insert(t.Context(), database); err != nil {
		t.Fatalf("write the broker fixture rows: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := fixture.remove(ctx, database); err != nil {
			t.Errorf("remove the broker fixture rows: %v", err)
		}
	})

	broker := brokerCaller{t: t, client: httpClient, url: apiURL + ciBrokerPath}
	broker.waitForAccountPath(fixture.accounts[0].name)

	ciToken := func(repositoryID, ownerID string) string {
		t.Helper()
		now := time.Now()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss":                 ciIssuer,
			"aud":                 ciBrokerAudience,
			"sub":                 "repo:" + fixture.repository + ":ref:refs/heads/main",
			"iat":                 now.Unix(),
			"nbf":                 now.Add(-5 * time.Second).Unix(),
			"exp":                 now.Add(5 * time.Minute).Unix(),
			"jti":                 randomID(t),
			"repository":          fixture.repository,
			"repository_owner":    "ci-broker-it",
			"repository_id":       repositoryID,
			"repository_owner_id": ownerID,
			"ref":                 "refs/heads/main",
			"event_name":          "push",
		})
		token.Header["kid"] = kid
		signed, err := token.SignedString(signingKey)
		if err != nil {
			t.Fatalf("sign the CI token: %v", err)
		}
		return signed
	}
	request := func(accountName, subjectToken string) brokerRequest {
		return brokerRequest{
			Provider: fixture.providerName, SubjectToken: subjectToken,
			Audience: ciBrokerManagementAudience, ServiceAccount: accountName,
		}
	}

	// Each account gets a token of its own client and its own
	// service-account user, although both credentials use the same provider,
	// so the same identity provider alias. The first exchange may get a 502
	// while the API server cannot yet fetch the JWKS; each retry uses a new
	// CI token, because a 502 releases the token anyway.
	var firstToken string
	for i, acct := range accounts {
		var response brokerResponse
		token := ciToken(fixture.forgeRepoID, fixture.forgeOwnerID)
		if i == 0 {
			token, response = broker.exchangeWithRetry(func() string {
				return ciToken(fixture.forgeRepoID, fixture.forgeOwnerID)
			}, func(subjectToken string) brokerRequest { return request(acct.name, subjectToken) })
			firstToken = token
		} else {
			response = broker.call(request(acct.name, token))
		}
		if response.status != http.StatusOK {
			t.Fatalf("account %s: broker status %d, code %q; want 200", acct.name, response.status, response.code)
		}
		if response.expiresIn <= 0 || response.expiresIn > 180 {
			t.Fatalf("account %s: expires_in %d; want 1 to 180 (PLAT-CITR-24)", acct.name, response.expiresIn)
		}
		if response.audience != ciBrokerManagementAudience {
			t.Fatalf("account %s: audience %q; want %q", acct.name, response.audience, ciBrokerManagementAudience)
		}
		claims := jwt.MapClaims{}
		if _, _, err := jwt.NewParser().ParseUnverified(response.accessToken, claims); err != nil {
			t.Fatalf("account %s: the broker token is not a JWT", acct.name)
		}
		if azp, _ := claims["azp"].(string); azp != acct.result.ClientID {
			t.Fatalf("account %s: token azp %q; want its own client %q", acct.name, azp, acct.result.ClientID)
		}
		if sub, _ := claims["sub"].(string); sub != acct.result.ServiceAccountUserID {
			t.Fatalf("account %s: token sub %q; want its own service-account user %q", acct.name, sub, acct.result.ServiceAccountUserID)
		}
		if lifetime := claimInt(claims["exp"]) - claimInt(claims["iat"]); lifetime <= 0 || lifetime > 180 {
			t.Fatalf("account %s: token lifetime %d seconds; want 180 or less (PLAT-CITR-24)", acct.name, lifetime)
		}
	}

	// A replayed CI token is refused (PLAT-CITR-24).
	if response := broker.call(request(accounts[0].name, firstToken)); response.status != http.StatusForbidden || response.code != "ci_token_rejected" {
		t.Fatalf("replayed CI token: status %d, code %q; want 403 ci_token_rejected", response.status, response.code)
	}

	// A token whose repository claim matches the credential, with another
	// repository ID or owner ID, is refused (PLAT-DATA-25, forge identity
	// binding).
	for _, c := range []struct {
		name, repositoryID, ownerID string
	}{
		{"another repository_id", fixture.forgeRepoID + "1", fixture.forgeOwnerID},
		{"another repository_owner_id", fixture.forgeRepoID, fixture.forgeOwnerID + "1"},
	} {
		response := broker.call(request(accounts[0].name, ciToken(c.repositoryID, c.ownerID)))
		if response.status != http.StatusForbidden || response.code != "ci_token_rejected" {
			t.Fatalf("CI token with %s: status %d, code %q; want 403 ci_token_rejected", c.name, response.status, response.code)
		}
	}

	// A new CI token with the recorded forge identity still succeeds, so the
	// refusals above come from the replay and the forge identity, not from the
	// provider, the signature, or the credential.
	if response := broker.call(request(accounts[0].name, ciToken(fixture.forgeRepoID, fixture.forgeOwnerID))); response.status != http.StatusOK {
		t.Fatalf("new CI token after the refusals: status %d, code %q; want 200", response.status, response.code)
	}
}

// readSigningKey reads the PKCS #8 PEM RSA private key of the test JWKS.
func readSigningKey(t *testing.T, path string) *rsa.PrivateKey {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the signing key: %v", err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		t.Fatal("the signing key file holds no PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatalf("parse the signing key: %v", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		t.Fatal("the signing key is not an RSA key")
	}
	return key
}

// findKeyID reads the key ID that Keycloak gave the imported signing key, by
// its modulus, from the disposable realm's JWKS.
func findKeyID(t *testing.T, httpClient *http.Client, jwksURL string, public *rsa.PublicKey) string {
	t.Helper()
	response, err := httpClient.Get(jwksURL)
	if err != nil {
		t.Fatalf("read the test JWKS: %v", err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error("close JWKS response body failed")
		}
	}()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read the test JWKS: HTTP %d", response.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			N   string `json:"n"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&set); err != nil {
		t.Fatalf("decode the test JWKS: %v", err)
	}
	modulus := base64.RawURLEncoding.EncodeToString(public.N.Bytes())
	for _, k := range set.Keys {
		if k.Kty == "RSA" && k.N == modulus && (k.Use == "" || k.Use == "sig") && (k.Alg == "" || k.Alg == "RS256") {
			return k.Kid
		}
	}
	t.Fatal("the test JWKS does not publish the imported signing key")
	return ""
}

func randomID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("random jti: %v", err)
	}
	return hex.EncodeToString(b)
}

func claimInt(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	}
	return 0
}

type fixtureAccount struct {
	id, name, clientID, clientUUID, subject string
}

// brokerFixture is the API server state of the test: one CIProvider, one
// Verified Repository with a recorded forge identity, and the imported
// accounts, each with one federated credential for the provider.
type brokerFixture struct {
	providerID, providerName, issuer, jwksURL string
	repositoryID, repository                  string
	forgeRepoID, forgeOwnerID                 string
	accounts                                  []fixtureAccount
}

func (f brokerFixture) insert(ctx context.Context, database *sql.DB) (err error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	now := time.Now().UTC()
	if _, err = tx.ExecContext(ctx, `INSERT INTO ci_providers
		(id, created_at, updated_at, name, forge, issuer, jwks_url, audience, idp_alias)
		VALUES ($1, $2, $2, $3, 'github', $4, $5, $6, '')`,
		f.providerID, now, f.providerName, f.issuer, f.jwksURL, ciBrokerAudience); err != nil {
		return fmt.Errorf("insert the CIProvider: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO repositories
		(id, created_at, updated_at, name, url, provider, secret_source_id,
		 verification_state, verification_reason, challenge, verified_at,
		 forge_repository_id, forge_owner_id, forge_full_name)
		VALUES ($1, $2, $2, $3, $4, 'github', '', 'Verified', 'Verified', 'ci-broker-it', $2, $5, $6, $7)`,
		f.repositoryID, now, "ci-broker-it-"+f.repositoryID, "https://github.com/"+f.repository,
		f.forgeRepoID, f.forgeOwnerID, f.repository); err != nil {
		return fmt.Errorf("insert the Repository: %w", err)
	}
	conditions, err := json.Marshal([]map[string]any{{
		"type": "IdentityReady", "status": "True", "reason": "Ready",
		"message":              "the broker integration test converged the account identity",
		"last_transition_time": now.Format(time.RFC3339), "observed_generation": 1,
	}})
	if err != nil {
		return fmt.Errorf("encode the IdentityReady condition: %w", err)
	}
	for _, a := range f.accounts {
		if _, err = tx.ExecContext(ctx, `INSERT INTO platform_service_accounts
			(id, created_at, updated_at, name, status, repository_id, keycloak_client_id,
			 keycloak_client_uuid, subject, generation, conditions)
			VALUES ($1, $2, $2, $3, 'ready', $4, $5, $6, $7, 1, $8)`,
			a.id, now, a.name, f.repositoryID, a.clientID, a.clientUUID, a.subject, string(conditions)); err != nil {
			return fmt.Errorf("insert the account %s: %w", a.name, err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO platform_service_account_federated_credentials
			(id, service_account_id, name, ci_provider_id, subject_repository, created_at, updated_at)
			VALUES ($1, $2, 'ci', $3, $4, $5, $5)`,
			a.id+"cred", a.id, f.providerID, f.repository, now); err != nil {
			return fmt.Errorf("insert the credential of %s: %w", a.name, err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// remove deletes every row of the fixture, and the single-use records of its
// provider, so that the test leaves the API server database as it found it.
func (f brokerFixture) remove(ctx context.Context, database *sql.DB) error {
	var errs []error
	ids := make([]string, 0, len(f.accounts))
	for _, a := range f.accounts {
		ids = append(ids, a.id)
	}
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`DELETE FROM platform_service_account_federated_credentials WHERE ci_provider_id = $1`, []any{f.providerID}},
		{`DELETE FROM platform_service_accounts WHERE id = ANY(string_to_array($1, ','))`, []any{strings.Join(ids, ",")}},
		{`DELETE FROM repositories WHERE id = $1`, []any{f.repositoryID}},
		{`DELETE FROM ci_broker_used_tokens WHERE ci_provider_id = $1`, []any{f.providerID}},
		{`DELETE FROM ci_providers WHERE id = $1`, []any{f.providerID}},
	} {
		if _, err := database.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

type brokerRequest struct {
	Provider       string `json:"provider"`
	SubjectToken   string `json:"subject_token"`
	Audience       string `json:"audience"`
	ServiceAccount string `json:"service_account"`
}

type brokerResponse struct {
	status      int
	code        string
	accessToken string
	expiresIn   int64
	audience    string
}

type brokerCaller struct {
	t      *testing.T
	client *http.Client
	url    string
}

// call sends one broker request. A transport error fails the test.
func (b brokerCaller) call(req brokerRequest) brokerResponse {
	b.t.Helper()
	response, err := b.try(req)
	if err != nil {
		b.t.Fatalf("broker request failed: %v", err)
	}
	return response
}

func (b brokerCaller) try(req brokerRequest) (brokerResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return brokerResponse{}, fmt.Errorf("encode the request: %w", err)
	}
	ctx, cancel := context.WithTimeout(b.t.Context(), 30*time.Second)
	defer cancel()
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url, bytes.NewReader(body))
	if err != nil {
		return brokerResponse{}, fmt.Errorf("build the request: %w", err)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	response, err := b.client.Do(httpRequest)
	if err != nil {
		return brokerResponse{}, err
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return brokerResponse{}, fmt.Errorf("read the HTTP %d response: %w", response.StatusCode, err)
	}
	var decoded struct {
		Code        string `json:"code"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		Audience    string `json:"audience"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		// A broker body is JSON; anything else (a proxy or port-forward
		// error) is shown, cut short. A broker body never holds a token
		// unless it is a 200, which is always JSON.
		return brokerResponse{}, fmt.Errorf("decode the HTTP %d response %q: %w",
			response.StatusCode, string(raw[:min(len(raw), 512)]), err)
	}
	return brokerResponse{
		status: response.StatusCode, code: decoded.Code, accessToken: decoded.AccessToken,
		expiresIn: decoded.ExpiresIn, audience: decoded.Audience,
	}, nil
}

// waitForAccountPath waits until the account path answers. A request for a
// provider that does not exist gets 403 once the path is on and the
// namespace self-check passes, and 503 before (PLAT-CITR-19, PLAT-CITR-25).
func (b brokerCaller) waitForAccountPath(accountName string) {
	b.t.Helper()
	probe := brokerRequest{
		Provider: "ci-broker-it-no-such-provider", SubjectToken: "not-a-token",
		Audience: ciBrokerManagementAudience, ServiceAccount: accountName,
	}
	deadline := time.Now().Add(ciBrokerReadyTimeout)
	var last string
	for {
		response, err := b.try(probe)
		switch {
		case err != nil:
			last = err.Error()
		case response.status == http.StatusForbidden:
			return
		default:
			last = fmt.Sprintf("HTTP %d %s", response.status, response.code)
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("the broker's PlatformServiceAccount path is not available after %s (last: %s); "+
				"check HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE, HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE, "+
				"and the API server's Role in the account namespace (deploy/kind/ci-broker.yaml)", ciBrokerReadyTimeout, last)
		}
		time.Sleep(5 * time.Second)
	}
}

// exchangeWithRetry retries a first exchange that gets 502 with a new CI
// token each time, and returns the CI token of the last attempt with its
// response.
func (b brokerCaller) exchangeWithRetry(newToken func() string, request func(string) brokerRequest) (string, brokerResponse) {
	b.t.Helper()
	deadline := time.Now().Add(ciBrokerExchangeTimeout)
	for {
		token := newToken()
		response := b.call(request(token))
		if response.status != http.StatusBadGateway || time.Now().After(deadline) {
			return token, response
		}
		time.Sleep(5 * time.Second)
	}
}
