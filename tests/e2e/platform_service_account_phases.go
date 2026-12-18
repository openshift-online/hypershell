package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	sdktypes "github.com/openshift-online/hypershell/components/sdk-go/types"
	"github.com/openshift-online/hypershell/tests/e2e/apiclient"
	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

// PlatformServiceAccount (PSA) end-to-end checks (PLAT-PSA-18). The step acts as
// the admin identity (a human-like owner) and as one PlatformServiceAccount,
// against the real Keycloak and real OpenShell gateways:
//
//   - gateway A: created by the account, so the account is its only owner;
//   - gateway B: the shared primary gateway, owned by the admin, to which the
//     admin grants the account access.
//
// Secret handling: the client secret lives only in memory and in a 0600 file in
// a 0700 private directory. It is sent only to the issuer's token endpoint, only
// in an environment variable or a file to hsctl, and it never appears in a log
// line, a command line, or a failure message. Responses that carry it are never
// echoed.
const (
	psaManagementScope   = "hypershell-api-access"
	psaGatewayScopePrefx = "hs-gw-"
	psaManagementAud     = "hypershell-api"
	psaInfoMetric        = "hypershell_platform_service_account_info"
	gatewayBillingMetric = "hypershell_gateway_billing_owner_info"
	apiServerMetricsPort = 4433
)

// psaCredential is the account's client credential. String redacts the secret
// so a stray %v can never print it.
type psaCredential struct {
	clientID      string
	secret        string
	issuer        string
	tokenEndpoint string
}

func (c psaCredential) String() string {
	return fmt.Sprintf("psaCredential{client_id=%s, secret=<redacted>}", c.clientID)
}

func (c psaCredential) GoString() string { return c.String() }

// psaSecretResponse is the create and regenerate response. The typed SDK models
// only the account, so the credential is decoded here.
type psaSecretResponse struct {
	sdktypes.PlatformServiceAccount
	Credential struct {
		Issuer          string `json:"issuer"`
		TokenEndpoint   string `json:"token_endpoint"`
		GrantType       string `json:"grant_type"`
		ClientID        string `json:"client_id"`
		ClientSecret    string `json:"client_secret"`
		ManagementScope string `json:"management_scope"`
	} `json:"credential"`
}

// decodePSASecretResponse parses a create or regenerate body and validates the
// credential destination before the secret is ever used. Errors never quote the
// body.
func decodePSASecretResponse(body []byte, issuer string) (*sdktypes.PlatformServiceAccount, psaCredential, error) {
	var resp psaSecretResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, psaCredential{}, errors.New("decode the credential response (body withheld: it carries a secret)")
	}
	c := resp.Credential
	switch {
	case resp.ID == "":
		return nil, psaCredential{}, errors.New("credential response has no account id")
	case c.ClientSecret == "":
		return nil, psaCredential{}, errors.New("credential response has no client secret")
	case c.ClientID == "" || c.ClientID != resp.ClientID:
		return nil, psaCredential{}, fmt.Errorf("credential client_id %q does not match the account client_id %q", c.ClientID, resp.ClientID)
	case c.GrantType != "client_credentials":
		return nil, psaCredential{}, fmt.Errorf("credential grant_type is %q, want client_credentials", c.GrantType)
	case c.ManagementScope != psaManagementScope:
		return nil, psaCredential{}, fmt.Errorf("credential management_scope is %q, want %q", c.ManagementScope, psaManagementScope)
	case strings.TrimSuffix(c.Issuer, "/") != issuer:
		return nil, psaCredential{}, fmt.Errorf("credential issuer %q is not the expected issuer %q", c.Issuer, issuer)
	case c.TokenEndpoint != issuer+"/protocol/openid-connect/token":
		return nil, psaCredential{}, fmt.Errorf("credential token endpoint %q is not under the expected issuer", c.TokenEndpoint)
	}
	account := resp.PlatformServiceAccount
	return &account, psaCredential{clientID: c.ClientID, secret: c.ClientSecret, issuer: issuer, tokenEndpoint: c.TokenEndpoint}, nil
}

// psaTokenClient never follows a redirect, so the secret goes only to the
// validated token endpoint. The default transport trusts the suite CA.
var psaTokenClient = &http.Client{
	Timeout:       time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// grant performs one client_credentials grant. scope may be empty.
func (c psaCredential) grant(ctx context.Context, scope string) (tokenEndpointResult, error) {
	return postClientCredentialsScope(ctx, psaTokenClient, c.tokenEndpoint, c.clientID, c.secret, scope)
}

// postClientCredentialsScope is postClientCredentials with an optional scope.
// Errors and results never carry the secret.
func postClientCredentialsScope(ctx context.Context, client *http.Client, endpoint, clientID, secret, scope string) (tokenEndpointResult, error) {
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {clientID},
		"client_secret": {secret},
	}
	if scope != "" {
		form.Set("scope", scope)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenEndpointResult{}, fmt.Errorf("build client_credentials request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return tokenEndpointResult{}, errors.New("client_credentials request failed (transport error)")
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	result := tokenEndpointResult{Status: resp.StatusCode}
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &failure)
		result.OAuthError = failure.Error
		return result, nil
	}
	var ok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &ok); err != nil || ok.AccessToken == "" {
		return result, errors.New("token response has no access_token")
	}
	result.AccessToken = ok.AccessToken
	return result, nil
}

// isClientRejection reports whether a token endpoint answer is the OAuth client
// rejection the spec requires (invalid_client or unauthorized_client).
func isClientRejection(r tokenEndpointResult) bool {
	return (r.Status == http.StatusBadRequest || r.Status == http.StatusUnauthorized) &&
		(r.OAuthError == "invalid_client" || r.OAuthError == "unauthorized_client")
}

// tokenAudiences returns the aud claim as a list (it may be a string or a list).
func tokenAudiences(claims map[string]any) []string {
	switch v := claims["aud"].(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// tokenRoles returns the hypershell.roles claim, nested or flat.
func tokenRoles(claims map[string]any) []string {
	var out []string
	collect := func(v any) {
		if list, ok := v.([]any); ok {
			for _, item := range list {
				if s, ok := item.(string); ok {
					out = append(out, s)
				}
			}
		}
	}
	if nested, ok := claims["hypershell"].(map[string]any); ok {
		collect(nested["roles"])
	}
	collect(claims["hypershell.roles"])
	return out
}

// psaSession is the account as the step drives it.
type psaSession struct {
	s       *E2ESuite
	account *sdktypes.PlatformServiceAccount
	mu      sync.Mutex
	cred    psaCredential
	dir     string // 0700 private directory for the secret file and hsctl config
}

func (p *psaSession) credential() psaCredential {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cred
}

func (p *psaSession) setCredential(c psaCredential) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cred = c
}

// managementToken requests a token with the management scope, retrying
// transient failures for a short window.
func (p *psaSession) managementToken(ctx context.Context) (string, error) {
	var tok string
	err := harness.Poll(ctx, 2*time.Second, 60*time.Second, func(ctx context.Context) (bool, error) {
		r, err := p.credential().grant(ctx, psaManagementScope)
		if err != nil || r.Status >= http.StatusInternalServerError {
			return false, nil
		}
		if r.Status != http.StatusOK {
			return false, fmt.Errorf("token endpoint refused the management grant (status %d, error %q)", r.Status, r.OAuthError)
		}
		tok = r.AccessToken
		return true, nil
	})
	return tok, err
}

// api returns a management API client with a fresh management token.
func (p *psaSession) api(ctx context.Context) (*apiclient.Client, error) {
	tok, err := p.managementToken(ctx)
	if err != nil {
		return nil, err
	}
	return p.s.driver.APIClient(ctx, driver.Token{AccessToken: tok})
}

// gatewayToken waits until a grant with the gateway scope of clientID returns a
// token for that gateway carrying role. Gateway scope links converge
// asynchronously in the control plane, so the grant is polled.
func (p *psaSession) gatewayToken(ctx context.Context, clientID, role string) (string, error) {
	var tok string
	var last string
	err := harness.Poll(ctx, 3*time.Second, durationSecondsEnv("E2E_ROLE_GRANT_TIMEOUT", 120*time.Second), func(ctx context.Context) (bool, error) {
		r, err := p.credential().grant(ctx, psaGatewayScopePrefx+clientID)
		if err != nil {
			last = err.Error()
			return false, nil
		}
		if r.Status != http.StatusOK {
			last = fmt.Sprintf("status %d, error %q", r.Status, r.OAuthError)
			return false, nil
		}
		claims, err := decodeJWTClaims(r.AccessToken)
		if err != nil {
			return false, err
		}
		if !slices.Contains(tokenAudiences(claims), clientID) || !slices.Contains(tokenRoles(claims), role) {
			last = fmt.Sprintf("aud=%v roles=%v", tokenAudiences(claims), tokenRoles(claims))
			return false, nil
		}
		tok = r.AccessToken
		return true, nil
	})
	if err != nil {
		return "", fmt.Errorf("gateway token for %s with %s (last: %s): %w", clientID, role, last, err)
	}
	return tok, nil
}

// writeSecretFile writes the current secret to a 0600 file and returns its path.
func (p *psaSession) writeSecretFile(name string) (string, error) {
	path := filepath.Join(p.dir, name)
	if err := writePrivateFile(p.dir, name, []byte(p.credential().secret)); err != nil {
		return "", err
	}
	return path, nil
}

// p2_13PlatformServiceAccounts is the PLAT-PSA-18 end-to-end run.
//
// Verifies: PLAT-PSA-18.01
func (s *E2ESuite) p2_13PlatformServiceAccounts(t *testing.T) {
	s.ensurePrimaryGateway(t)
	ctx := t.Context()
	issuer := gatewayOIDCIssuer()
	suffix := shortRunSuffix(s.runID)
	costCenter1 := "cc-e2e-" + suffix
	costCenter2 := "cc-e2e2-" + suffix

	dir, err := os.MkdirTemp("", "e2e-psa-*")
	s.Require().NoError(err, "create private credential directory")
	s.Require().NoError(os.Chmod(dir, 0o700), "restrict private credential directory")
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	// --- account creation (PLAT-PSA-01, 03) ---
	p := s.createPlatformServiceAccount(t, "e2e-psa-"+suffix, costCenter1, issuer, dir)
	s.registerPSACleanup(t, p)

	// --- management API access (PLAT-PSA-02, 07.03) ---
	mgmtTok, err := p.managementToken(ctx)
	s.Require().NoError(err, "account obtains a management token")
	mgmtClaims, err := decodeJWTClaims(mgmtTok)
	s.Require().NoError(err, "decode management token")
	s.Require().Contains(tokenAudiences(mgmtClaims), psaManagementAud, "management token audience")
	s.Assert().NotContains(tokenAudiences(mgmtClaims), s.primary.ClientID, "management token carries no gateway audience")
	s.Assert().Equal(p.account.Subject, mgmtClaims["sub"], "management token subject is the account subject")
	psaAPI, err := s.driver.APIClient(ctx, driver.Token{AccessToken: mgmtTok})
	s.Require().NoError(err, "account API client")
	s.assertPSACannotSeeGateway(t, psaAPI, s.primary.ID)

	// A token requested without a scope is accepted by neither plane (PLAT-PSA-07.01, first half).
	noScope, err := p.credential().grant(ctx, "")
	s.Require().NoError(err, "grant without a scope")
	s.Require().Equalf(http.StatusOK, noScope.Status, "grant without a scope is issued (error %q)", noScope.OAuthError)
	s.assertManagementRejects(t, noScope.AccessToken, "no-scope token")

	// --- gateway creation by the account (PLAT-PSA-08, 09.03, 14.01) ---
	gwA := s.psaCreateGateway(t, p, "e2e-psa-a-"+suffix)
	refA := driver.GatewayRef{Name: gwA.Name, Namespace: gwA.Namespace, ID: gwA.ID, ClientID: s.requireGatewayClientID(gwA)}
	s.Require().NoError(s.driver.WaitForGatewayRoute(ctx, refA), "wait for account gateway route")
	endpointA, err := s.driver.DiscoverGatewayEndpoint(ctx, refA)
	s.Require().NoError(err, "discover account gateway endpoint")
	s.assertPSAOwnsGateway(t, p, gwA.ID)

	tokA := s.assertPSACreatorGatewayToken(t, p, refA)
	localA := cliLocalName(refA.Namespace) + "-psa"
	s.registerPSAGatewayCLI(t, localA, endpointA, refA.ClientID, tokA)
	out, err := s.cli(t, localA, "sandbox", "list")
	s.Require().NoErrorf(err, "gateway A accepts the account's gateway token (output: %s)", out)

	s.assertGatewayRejectsToken(t, refA, endpointA, mgmtTok, "management token", "mgmt")          // PLAT-PSA-07.03
	s.assertGatewayRejectsToken(t, refA, endpointA, noScope.AccessToken, "no-scope token", "nos") // PLAT-PSA-07.01

	// --- cost-center metric (PLAT-PSA-14.02, 14.03) ---
	s.assertPSACostCenterMetric(t, p, gwA.ID, costCenter1)
	s.assertPSACostCenterChange(t, p, costCenter1, costCenter2)

	// --- hsctl flows that need no grant (PLAT-PSA-16, 17.03) ---
	hs := s.newPSAHsctl(t, p)
	s.assertHsctlRefusesSecretArgument(t, hs)
	s.assertHsctlNoGatewayAccess(t, hs, s.primary.ID)

	// --- a grant to another gateway (PLAT-PSA-09, 10) ---
	grant := s.assertPSAUserTierDefaultWorkspace(t, p)
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := s.admin.GatewayAccesses().Delete(cctx, s.primary.ID, grant.UserID); err != nil && apiStatus(err) != http.StatusNotFound {
			t.Errorf("revoke the account's access to the primary gateway: %v", err)
		}
	})
	s.assertPSAAdminGrant(t, p, grant.UserID)

	// --- gateway token scoping (PLAT-PSA-07.02) ---
	s.assertGatewayTokenScopedToOneGateway(t, p, refA)

	// --- hsctl flows (PLAT-PSA-16.01 to 16.03, 17.01, 17.02, 17.04) ---
	s.assertHsctlSavedLogin(t, hs, gwA.ID)
	s.assertHsctlEnvCreateGateway(t, hs, p)
	s.assertHsctlGatewayTokenFile(t, hs, s.primary.ID, s.primary.ClientID)
	s.assertHsctlConnectGateway(t, hs, p, gwA)

	// --- secret regeneration (PLAT-PSA-04.01) ---
	s.assertPSARegenerate(t, p)

	// --- disable and enable (PLAT-PSA-12) ---
	s.assertPSADisableEnable(t, p)

	// --- sole gateway owner delete refusal (PLAT-PSA-13.01) ---
	s.assertPSASoleOwnerDeleteRefused(t, p, gwA.ID)
}

// shortRunSuffix keeps names and cost centers short and valid.
func shortRunSuffix(runID string) string {
	clean := regexp.MustCompile(`[^a-z0-9-]`).ReplaceAllString(strings.ToLower(runID), "")
	if len(clean) > 12 {
		clean = clean[len(clean)-12:]
	}
	return strings.Trim(clean, "-")
}

// createPlatformServiceAccount creates the account as the admin identity and
// checks the one-time secret delivery.
//
// Verifies: PLAT-PSA-03.01
func (s *E2ESuite) createPlatformServiceAccount(t *testing.T, name, costCenter, issuer, dir string) *psaSession {
	ctx := t.Context()
	s.runner.Show("POST %s/api/hypershell/v1/platform_service_accounts  # name=%s cost_center=%s (response withheld: one-time secret)", s.apiHost, name, costCenter)
	status, body, err := s.admin.RawJSON(ctx, http.MethodPost, "/platform_service_accounts", map[string]any{
		"name":        name,
		"description": "e2e PLAT-PSA-18 run " + s.runID,
		"cost_center": costCenter,
	})
	s.Require().NoError(err, "create platform service account request")
	if status != http.StatusCreated {
		// A non-201 body carries no credential; it is safe and useful to show.
		s.Require().Failf("create platform service account", "status %d (body: %s)", status, string(body))
	}
	account, cred, err := decodePSASecretResponse(body, issuer)
	s.Require().NoError(err, "the 201 response carries a valid one-time credential")
	s.Assert().Equal("hs-psa-"+account.ID, account.ClientID, "account client ID")
	s.Assert().NotEmpty(account.Subject, "account subject")
	s.Require().NotNil(account.UserID, "account user")
	s.Require().NotEmpty(*account.UserID, "account user")
	s.Require().NotNil(account.CostCenter, "cost center stored")
	s.Assert().Equal(costCenter, *account.CostCenter, "cost center stored")

	// A later GET carries no secret.
	getStatus, getBody, err := s.admin.RawJSON(ctx, http.MethodGet, "/platform_service_accounts/"+account.ID, nil)
	s.Require().NoError(err, "get platform service account")
	s.Require().Equal(http.StatusOK, getStatus, "get platform service account status")
	s.Assert().False(bytes.Contains(getBody, []byte(cred.secret)), "a later GET must not contain the client secret")
	s.Assert().NotContains(string(getBody), "client_secret", "a later GET must not contain a client_secret field")

	p := &psaSession{s: s, account: account, cred: cred, dir: dir}
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		got, err := s.admin.PlatformServiceAccounts().Get(ctx, account.ID)
		if err != nil {
			return false, nil
		}
		return got.Status == "ready", nil
	}), "platform service account reaches ready")
	return p
}

// deletePSAGateway retries a busy service-account cleanup barrier (503).
// Once accepted, only observe deletion. Replaying the request after acceptance
// can race with removal of the owner's role binding.
func deletePSAGateway(ctx context.Context, interval time.Duration, remove, observe func(context.Context) error) error {
	accepted := false
	lastStatus := 0
	err := harness.Poll(ctx, interval, 3*time.Minute, func(ctx context.Context) (bool, error) {
		request := remove
		if accepted {
			request = observe
		}
		err := request(ctx)
		lastStatus = apiStatus(err)
		switch {
		case err == nil:
			accepted = true
			return false, nil
		case lastStatus == http.StatusNotFound:
			return true, nil
		case lastStatus == http.StatusServiceUnavailable:
			return false, nil
		default:
			return false, err
		}
	})
	if err != nil {
		return fmt.Errorf("gateway cleanup failed (delete accepted=%t, last error status=%d): %w", accepted, lastStatus, err)
	}
	return nil
}

// registerPSACleanup removes everything the step created, on every exit path:
// the account's gateways (as the account, which owns them) and the account. It
// re-enables a disabled account first so it can authenticate.
func (s *E2ESuite) registerPSACleanup(t *testing.T, p *psaSession) {
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		id := p.account.ID
		if _, _, err := s.admin.RawJSON(ctx, http.MethodPost, "/platform_service_accounts/"+id+"/enable", nil); err != nil {
			t.Logf("cleanup: enable account: %v", err)
		}
		if api, err := p.api(ctx); err == nil {
			if list, err := api.Gateways().List(ctx, &sdktypes.ListOptions{Size: 100}); err == nil {
				suffix := shortRunSuffix(s.runID)
				for _, gw := range list.Items {
					if gw.Name != "e2e-psa-a-"+suffix && gw.Name != "e2e-psa-ci-"+suffix {
						continue
					}
					err := deletePSAGateway(ctx, 5*time.Second, func(ctx context.Context) error {
						return api.Gateways().Delete(ctx, gw.ID)
					}, func(ctx context.Context) error {
						_, err := api.Gateways().Get(ctx, gw.ID)
						return err
					})
					if err != nil {
						t.Errorf("cleanup: account deletes gateway %s: %v", gw.ID, err)
					}
				}
			} else {
				t.Errorf("cleanup: list account gateways: %v", err)
			}
		} else {
			t.Errorf("cleanup: account management token unavailable: %v", err)
		}
		lastStatus := 0
		err := harness.Poll(ctx, 5*time.Second, 2*time.Minute, func(ctx context.Context) (bool, error) {
			status, _, err := s.admin.RawJSON(ctx, http.MethodDelete, "/platform_service_accounts/"+id, nil)
			lastStatus = status
			if err != nil {
				return false, nil
			}
			return status == http.StatusNoContent || status == http.StatusAccepted || status == http.StatusNotFound, nil
		})
		if err != nil {
			t.Errorf("cleanup: delete platform service account %s (last HTTP %d): %v", id, lastStatus, err)
		}
	})
}

// assertPSACannotSeeGateway checks that a new account sees no gateway it has no
// binding on, and is authorized to create gateways (checked by
// psaCreateGateway).
func (s *E2ESuite) assertPSACannotSeeGateway(t *testing.T, api *apiclient.Client, gatewayID string) {
	list, err := api.Gateways().List(t.Context(), &sdktypes.ListOptions{Size: 200})
	s.Require().NoError(err, "account lists gateways with a management token")
	for _, gw := range list.Items {
		s.Assert().NotEqualf(gatewayID, gw.ID, "a new account must not see gateway %s it has no binding on", gatewayID)
	}
}

// assertManagementRejects checks that the management API refuses token.
func (s *E2ESuite) assertManagementRejects(t *testing.T, token, what string) {
	status, _, err := s.rawGet(s.apiHost+apiclient.APIBasePath+"/gateways", token)
	s.Require().NoErrorf(err, "management API request with the %s", what)
	s.Assert().Containsf([]int{http.StatusUnauthorized, http.StatusForbidden}, status, "management API must reject the %s (status %d)", what, status)
}

// psaCreateGateway creates a gateway with the account's management token and
// waits until it runs.
func (s *E2ESuite) psaCreateGateway(t *testing.T, p *psaSession, name string) *sdktypes.Gateway {
	ctx := t.Context()
	api, err := p.api(ctx)
	s.Require().NoError(err, "account API client")
	body := s.gatewayCreateRequestForSuite(name)
	s.runner.Show("POST %s/api/hypershell/v1/gateways  # as the platform service account, name=%s", s.apiHost, name)
	status, resp, err := api.RawJSON(ctx, http.MethodPost, "/gateways", body)
	s.Require().NoError(err, "account create gateway request")
	s.Require().Equalf(http.StatusCreated, status, "account create gateway is authorized (body: %s)", string(resp))
	var created sdktypes.Gateway
	s.Require().NoError(json.Unmarshal(resp, &created), "decode created gateway")
	s.Require().NotEmpty(created.ID, "created gateway id")

	var last *sdktypes.Gateway
	err = harness.Poll(ctx, 5*time.Second, durationSecondsEnv("E2E_PROVISION_TIMEOUT", 180*time.Second), func(ctx context.Context) (bool, error) {
		api, err := p.api(ctx) // management tokens live about five minutes
		if err != nil {
			return false, nil
		}
		gw, err := api.Gateways().Get(ctx, created.ID)
		if err != nil {
			return false, nil
		}
		last = gw
		return gw.Phase == "Running", nil
	})
	if err != nil {
		s.dumpGatewayDiagnostics(t, created.ID, last)
	}
	s.Require().NoErrorf(err, "account gateway %s reaches Running", created.ID)
	return last
}

// assertPSAOwnsGateway checks that the account user holds gateway:owner on the
// gateway it created and can read it.
func (s *E2ESuite) assertPSAOwnsGateway(t *testing.T, p *psaSession, gatewayID string) {
	api, err := p.api(t.Context())
	s.Require().NoError(err, "account API client")
	list, err := api.GatewayAccesses().List(t.Context(), gatewayID, nil)
	s.Require().NoError(err, "account lists access on its gateway")
	s.Assert().Equal(sdktypes.GatewayAccessRoleOwner, list.Capabilities.CallerRole, "account is the owner of the gateway it created")
	found := false
	for _, item := range list.Items {
		if item.UserID == *p.account.UserID {
			found = true
			s.Assert().Equal(sdktypes.GatewayAccessRoleOwner, item.Role, "account user's role on its gateway")
		}
	}
	s.Assert().True(found, "the access list names the account user")
}

// assertPSACreatorGatewayToken checks the gateway token of the gateway the
// account created.
//
// Verifies: PLAT-PSA-09.03
func (s *E2ESuite) assertPSACreatorGatewayToken(t *testing.T, p *psaSession, ref driver.GatewayRef) string {
	tok, err := p.gatewayToken(t.Context(), ref.ClientID, "openshell-admin")
	s.Require().NoError(err, "account obtains a gateway token with openshell-admin for the gateway it created")
	return tok
}

// registerPSAGatewayCLI registers a gateway for the openshell CLI with token and
// removes the registration when the step ends.
func (s *E2ESuite) registerPSAGatewayCLI(t *testing.T, local, endpoint, gatewayClientID, token string) {
	dir := s.registerGatewayCLI(t, cliGatewayMetadata{
		Name:            local,
		GatewayEndpoint: endpoint,
		IsRemote:        true,
		AuthMode:        "oidc",
		OIDCIssuer:      gatewayOIDCIssuer(),
		OIDCClientID:    gatewayClientID,
		GatewayInsecure: gatewayTLSInsecure(s.driver.Name()),
	}, token)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
}

// assertGatewayRejectsToken checks that the gateway refuses token as an
// authorization error.
func (s *E2ESuite) assertGatewayRejectsToken(t *testing.T, ref driver.GatewayRef, endpoint, token, what, tag string) {
	local := cliLocalName(ref.Namespace) + "-psa-" + tag
	s.registerPSAGatewayCLI(t, local, endpoint, ref.ClientID, token)
	out, err := s.cli(t, local, "sandbox", "list")
	s.Require().Errorf(err, "gateway %s must reject the %s (output: %s)", ref.ID, what, out)
	// A gateway refuses a token with the wrong audience as gRPC Unauthenticated.
	// The openshell CLI prints that code as its description, followed by
	// "invalid token: ...".
	s.Assert().Truef(isAuthorizationDenial(out) || containsFold(out, "unauthenticated") ||
		containsFold(out, "valid authentication credentials") || containsFold(out, "invalid token"),
		"gateway %s must refuse the %s as an authentication or authorization error (output: %s)", ref.ID, what, out)
}

// --- metrics ---

// scrapeAPIServerMetrics reads the API server's Prometheus endpoint through a
// pod port-forward.
func (s *E2ESuite) scrapeAPIServerMetrics(t *testing.T) string {
	ctx := t.Context()
	pods, err := s.clients.Kube.CoreV1().Pods(s.driver.PlatformNamespace()).List(ctx, metav1.ListOptions{LabelSelector: "app=hypershell-api-server"})
	s.Require().NoError(err, "list API server pods")
	s.Require().NotEmpty(pods.Items, "an API server pod")
	var text string
	// Every replica reads the database on each scrape, so any pod will do.
	forwardCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	address, closeForward, err := s.clients.PortForwardPod(forwardCtx, s.driver.PlatformNamespace(), pods.Items[0].Name, apiServerMetricsPort)
	s.Require().NoError(err, "port-forward the API server metrics port")
	defer closeForward()
	for _, scheme := range []string{"http", "https"} {
		status, body, err := s.rawGet(scheme+"://"+address+"/metrics", "")
		if err == nil && status == http.StatusOK {
			text = string(body)
			break
		}
	}
	s.Require().NotEmpty(text, "scrape API server /metrics")
	return text
}

var promSampleRE = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)\{(.*)\}\s+(\S+)`)
var promLabelRE = regexp.MustCompile(`([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\]|\\.)*)"`)

// promSeries returns the label sets and values of every sample of metric.
func promSeries(text, metric string) []map[string]string {
	var out []map[string]string
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		m := promSampleRE.FindStringSubmatch(sc.Text())
		if m == nil || m[1] != metric {
			continue
		}
		labels := map[string]string{"__value__": m[3]}
		for _, l := range promLabelRE.FindAllStringSubmatch(m[2], -1) {
			labels[l[1]] = l[2]
		}
		out = append(out, labels)
	}
	return out
}

// Verifies: PLAT-PSA-14.02
func (s *E2ESuite) assertPSACostCenterMetric(t *testing.T, p *psaSession, gatewayID, costCenter string) {
	ownerID := *p.account.UserID
	var info, billing []map[string]string
	err := harness.Poll(t.Context(), 5*time.Second, 2*time.Minute, func(context.Context) (bool, error) {
		text := s.scrapeAPIServerMetrics(t)
		info, billing = nil, nil
		for _, l := range promSeries(text, psaInfoMetric) {
			if l["owner_id"] == ownerID {
				info = append(info, l)
			}
		}
		for _, l := range promSeries(text, gatewayBillingMetric) {
			if l["gateway_id"] == gatewayID {
				billing = append(billing, l)
			}
		}
		return len(info) > 0 && len(billing) > 0, nil
	})
	s.Require().NoErrorf(err, "%s for the account and %s for gateway %s appear (info=%v billing=%v)", psaInfoMetric, gatewayBillingMetric, gatewayID, info, billing)
	s.Require().Len(info, 1, "one cost-center series for the account")
	s.Assert().Equal(costCenter, info[0]["cost_center"], "cost_center label")
	s.Assert().Equal("1", info[0]["__value__"], "cost-center series value")
	s.Assert().NotContains(info[0], "name", "the metric must not carry the account name")
	s.Require().Len(billing, 1, "one billing-owner series for the account's gateway")
	s.Assert().Equal(ownerID, billing[0]["owner_id"], "billing owner of the account's gateway joins the cost-center series on owner_id")
}

// Verifies: PLAT-PSA-14.03
func (s *E2ESuite) assertPSACostCenterChange(t *testing.T, p *psaSession, oldCC, newCC string) {
	updated, err := s.admin.PlatformServiceAccounts().Update(t.Context(), p.account.ID,
		sdktypes.NewPlatformServiceAccountPatchBuilder().CostCenter(newCC).Build())
	s.Require().NoError(err, "owner changes the cost center")
	s.Require().NotNil(updated.CostCenter)
	s.Assert().Equal(newCC, *updated.CostCenter)
	text := s.scrapeAPIServerMetrics(t)
	var got []string
	for _, l := range promSeries(text, psaInfoMetric) {
		if l["owner_id"] == *p.account.UserID {
			got = append(got, l["cost_center"])
		}
	}
	s.Assert().Equal([]string{newCC}, got, "the next scrape reports only the new cost center (old %s)", oldCC)
}

// --- grants ---

// assertPSAUserTierDefaultWorkspace grants the user tier on the primary gateway
// and checks the default-workspace bootstrap.
//
// Verifies: PLAT-PSA-10.01, GTW-ACC-19.01, GTW-ACC-19.03
func (s *E2ESuite) assertPSAUserTierDefaultWorkspace(t *testing.T, p *psaSession) *sdktypes.GatewayAccessGrantResponse {
	ctx := t.Context()
	grant, err := s.admin.GatewayAccesses().Create(ctx, s.primary.ID, &sdktypes.GatewayAccessGrantRequest{
		ServiceAccountID: p.account.ID,
		Role:             sdktypes.GatewayAccessRoleUser,
	})
	s.Require().NoError(err, "owner grants the account the user tier by service_account_id")
	s.Require().Equal(*p.account.UserID, grant.UserID, "grant subject is the account user")
	s.Require().NotNil(grant.DefaultWorkspace, "the user grant reports its default-workspace membership")
	s.Assert().Contains([]string{"pending", "ready"}, grant.DefaultWorkspace.Status, "the grant answers before or after the member is added")
	s.waitDefaultWorkspaceReady(t, s.primary.ID, grant.UserID)

	last := "not listed"
	err = harness.Poll(ctx, 3*time.Second, durationSecondsEnv("E2E_ROLE_GRANT_TIMEOUT", 120*time.Second), func(ctx context.Context) (bool, error) {
		list, err := s.admin.GatewayAccesses().List(ctx, s.primary.ID, nil)
		if err != nil {
			last = fmt.Sprintf("list failed (HTTP status %d)", apiStatus(err))
			return false, nil
		}
		if list.WorkspaceVisibility.Status == "unavailable" {
			last = "workspace visibility unavailable"
			return false, nil
		}
		last = "not listed"
		for _, item := range list.Items {
			if item.UserID == grant.UserID {
				last = "listed without default workspace"
				return slices.Contains(item.Workspaces, "default"), nil
			}
		}
		return false, nil
	})
	s.Require().NoErrorf(err, "the account becomes a member of the primary gateway's default workspace (last: %s)", last)

	tok, err := p.gatewayToken(ctx, s.primary.ClientID, "openshell-user")
	s.Require().NoError(err, "account gateway token for the primary gateway carries openshell-user")
	local := cliLocalName(s.primary.Namespace) + "-psa-user"
	s.registerPSAGatewayCLI(t, local, s.primaryEndpoint, s.primary.ClientID, tok)
	out, err := s.cli(t, local, "sandbox", "list")
	s.Require().NoErrorf(err, "account lists sandboxes in the default workspace with a gateway token (output: %s)", out)
	return grant
}

// assertPSAAdminGrant promotes the account to gateway admin on the primary
// gateway.
//
// Verifies: PLAT-PSA-09.01
func (s *E2ESuite) assertPSAAdminGrant(t *testing.T, p *psaSession, userID string) {
	_, err := s.admin.GatewayAccesses().Update(t.Context(), s.primary.ID, userID,
		&sdktypes.GatewayAccessChangeRoleRequest{Role: sdktypes.GatewayAccessRoleAdmin})
	s.Require().NoError(err, "owner grants gateway:admin to the account")
	tok, err := p.gatewayToken(t.Context(), s.primary.ClientID, "openshell-admin")
	s.Require().NoError(err, "account gateway token gains openshell-admin")
	claims, err := decodeJWTClaims(tok)
	s.Require().NoError(err)
	s.Assert().Contains(tokenRoles(claims), "openshell-user", "gateway admin token also carries openshell-user")
	local := cliLocalName(s.primary.Namespace) + "-psa-admin"
	s.registerPSAGatewayCLI(t, local, s.primaryEndpoint, s.primary.ClientID, tok)
	out, err := s.cli(t, local, "sandbox", "list")
	s.Require().NoErrorf(err, "the primary gateway accepts the account's admin token (output: %s)", out)
}

// assertGatewayTokenScopedToOneGateway checks that a gateway token of gateway A
// carries only A, and that gateway B and the management API reject it, while
// the account holds a role on both.
//
// Verifies: PLAT-PSA-07.02
func (s *E2ESuite) assertGatewayTokenScopedToOneGateway(t *testing.T, p *psaSession, refA driver.GatewayRef) {
	tokA, err := p.gatewayToken(t.Context(), refA.ClientID, "openshell-admin")
	s.Require().NoError(err, "gateway A token")
	claims, err := decodeJWTClaims(tokA)
	s.Require().NoError(err)
	s.Assert().Equal([]string{refA.ClientID}, tokenAudiences(claims), "gateway A token audience is only gateway A")
	for _, role := range tokenRoles(claims) {
		s.Assert().Containsf([]string{"openshell-admin", "openshell-user"}, role, "gateway A token role %q", role)
	}
	s.assertGatewayRejectsToken(t, s.primary, s.primaryEndpoint, tokA, "token of another gateway", "foreign")
	s.assertManagementRejects(t, tokA, "gateway token")
}

// --- regeneration, disable, delete ---

// Verifies: PLAT-PSA-04.01
func (s *E2ESuite) assertPSARegenerate(t *testing.T, p *psaSession) {
	ctx := t.Context()
	old := p.credential()
	s.runner.Show("POST %s/api/hypershell/v1/platform_service_accounts/%s/regenerate_secret  # response withheld", s.apiHost, p.account.ID)
	status, body, err := s.admin.RawJSON(ctx, http.MethodPost, "/platform_service_accounts/"+p.account.ID+"/regenerate_secret", nil)
	s.Require().NoError(err, "regenerate secret request")
	s.Require().Equalf(http.StatusOK, status, "regenerate secret status")
	account, fresh, err := decodePSASecretResponse(body, old.issuer)
	s.Require().NoError(err, "regenerate response carries a valid one-time credential")
	s.Require().Equal(old.clientID, fresh.clientID, "client ID is unchanged")
	s.Require().NotEqual(old.secret, fresh.secret, "the secret changed") // compares only; values are never printed
	s.Assert().Equal(p.account.Subject, account.Subject, "subject is unchanged")

	err = harness.Poll(ctx, 2*time.Second, 60*time.Second, func(ctx context.Context) (bool, error) {
		r, err := old.grant(ctx, psaManagementScope)
		if err != nil {
			return false, nil
		}
		return isClientRejection(r), nil
	})
	s.Require().NoError(err, "a grant with the old secret fails with invalid_client or unauthorized_client")
	p.setCredential(fresh)
	_, err = p.managementToken(ctx)
	s.Require().NoError(err, "a grant with the new secret succeeds")
	_, err = p.gatewayToken(ctx, s.primary.ClientID, "openshell-admin")
	s.Require().NoError(err, "the account's gateway roles are unchanged")
}

// assertPSADisableEnable disables and enables the account.
//
// Verifies: PLAT-PSA-12.01, PLAT-PSA-12.02, PLAT-PSA-12.03
func (s *E2ESuite) assertPSADisableEnable(t *testing.T, p *psaSession) {
	ctx := t.Context()
	earlier, err := p.managementToken(ctx)
	s.Require().NoError(err, "management token issued before disable")

	status, body, err := s.admin.RawJSON(ctx, http.MethodPost, "/platform_service_accounts/"+p.account.ID+"/disable", nil)
	s.Require().NoError(err, "disable request")
	s.Require().Containsf([]int{http.StatusOK, http.StatusAccepted}, status, "disable status (body: %s)", string(body))

	err = harness.Poll(ctx, 2*time.Second, 90*time.Second, func(ctx context.Context) (bool, error) {
		r1, err1 := p.credential().grant(ctx, psaManagementScope)
		r2, err2 := p.credential().grant(ctx, psaGatewayScopePrefx+s.primary.ClientID)
		return err1 == nil && err2 == nil && r1.Status != http.StatusOK && r2.Status != http.StatusOK, nil
	})
	s.Require().NoError(err, "a disabled account obtains no token")

	apiStatusCode, _, err := s.rawGet(s.apiHost+apiclient.APIBasePath+"/gateways", earlier)
	s.Require().NoError(err, "management request with the earlier token")
	s.Assert().Equal(http.StatusForbidden, apiStatusCode, "the earlier management token is refused at once with 403")

	list, err := s.admin.GatewayAccesses().List(ctx, s.primary.ID, nil)
	s.Require().NoError(err, "list primary gateway access while the account is disabled")
	kept := false
	for _, item := range list.Items {
		if item.UserID == *p.account.UserID && item.Role == sdktypes.GatewayAccessRoleAdmin {
			kept = true
		}
	}
	s.Assert().True(kept, "the disabled account's gateway binding is unchanged")

	status, body, err = s.admin.RawJSON(ctx, http.MethodPost, "/platform_service_accounts/"+p.account.ID+"/enable", nil)
	s.Require().NoError(err, "enable request")
	s.Require().Containsf([]int{http.StatusOK, http.StatusAccepted}, status, "enable status (body: %s)", string(body))
	_, err = p.managementToken(ctx)
	s.Require().NoError(err, "the enabled account obtains a token with the unchanged secret")
}

// Verifies: PLAT-PSA-13.01, PLAT-PSA-13.03
func (s *E2ESuite) assertPSASoleOwnerDeleteRefused(t *testing.T, p *psaSession, gatewayID string) {
	// Decide beforehand whether the caller can access the gateway.
	readStatus, _, err := s.admin.RawJSON(t.Context(), http.MethodGet, "/gateways/"+gatewayID, nil)
	s.Require().NoError(err, "read the gateway as the deleting caller")
	canAccess := readStatus == http.StatusOK
	status, body, err := s.admin.RawJSON(t.Context(), http.MethodDelete, "/platform_service_accounts/"+p.account.ID, nil)
	s.Require().NoError(err, "delete request for the sole gateway owner")
	s.Require().Equalf(http.StatusConflict, status, "deleting a sole gateway owner is refused (body: %s)", string(body))
	var apiErr struct {
		Code        string   `json:"code"`
		GatewayIDs  []string `json:"gateway_ids"`
		HiddenCount *int64   `json:"hidden_count"`
	}
	s.Require().NoError(json.Unmarshal(body, &apiErr), "decode the conflict body")
	s.Assert().Equal("service_account_sole_gateway_owner", apiErr.Code, "conflict code")
	s.Require().NotNil(apiErr.HiddenCount, "the conflict body has hidden_count")
	// A caller who can access the gateway sees its ID; any other caller sees
	// it only in hidden_count, and nowhere else in the body (PLAT-PSA-13.03).
	if canAccess {
		s.Assert().Containsf(apiErr.GatewayIDs, gatewayID, "gateway_ids names accessible gateway %s (body: %s)", gatewayID, string(body))
	} else {
		s.Assert().Positivef(*apiErr.HiddenCount, "gateway %s is counted as hidden (body: %s)", gatewayID, string(body))
		s.Assert().NotContainsf(string(body), gatewayID, "the refusal does not disclose hidden gateway %s", gatewayID)
	}
}

// --- hsctl ---

var (
	hsctlBuildOnce sync.Once
	hsctlBuildPath string
	hsctlBuildErr  error
)

// hsctlBinary returns HSCTL (or E2E_HSCTL_BIN) when set, otherwise builds hsctl
// from this checkout once per process. A PATH hsctl is not used: it may predate
// the PlatformServiceAccount commands.
func hsctlBinary() (string, error) {
	for _, key := range []string{"E2E_HSCTL_BIN", "HSCTL"} {
		if bin := os.Getenv(key); bin != "" {
			return bin, nil
		}
	}
	hsctlBuildOnce.Do(func() {
		root := repoRoot()
		if root == "" {
			hsctlBuildErr = errors.New("repository root not found; set HSCTL")
			return
		}
		dir, err := os.MkdirTemp("", "e2e-hsctl-*")
		if err != nil {
			hsctlBuildErr = err
			return
		}
		out := filepath.Join(dir, "hsctl")
		cmd := exec.Command("go", "build", "-o", out, "./cmd/hsctl")
		cmd.Dir = filepath.Join(root, "components", "cli")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			hsctlBuildErr = fmt.Errorf("build hsctl: %w\n%s", err, b)
			return
		}
		hsctlBuildPath = out
	})
	return hsctlBuildPath, hsctlBuildErr
}

// psaHsctl runs hsctl as the account with an isolated configuration file.
type psaHsctl struct {
	s          *E2ESuite
	p          *psaSession
	bin        string
	configPath string
}

func (s *E2ESuite) newPSAHsctl(t *testing.T, p *psaSession) *psaHsctl {
	bin, err := hsctlBinary()
	s.Require().NoError(err, "resolve the hsctl binary")
	return &psaHsctl{s: s, p: p, bin: bin, configPath: filepath.Join(p.dir, "hsctl", "config.json")}
}

// env returns the hsctl environment. With credentials it selects the
// environment login (PLAT-PSA-16 mode 2); the secret is passed only here.
func (h *psaHsctl) env(t *testing.T, withCredentials bool, configPath string) []string {
	env := make([]string, 0, len(os.Environ())+6)
	for _, kv := range h.s.cliEnv(t) {
		if strings.HasPrefix(kv, "HSCTL_") || strings.HasPrefix(kv, "HYPERSHELL_CONFIG=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HYPERSHELL_CONFIG="+configPath)
	if withCredentials {
		c := h.p.credential()
		env = append(env, "HSCTL_URL="+h.s.apiHost, "HSCTL_CLIENT_ID="+c.clientID, "HSCTL_CLIENT_SECRET="+c.secret)
	}
	return env
}

// run runs hsctl. The suite runner logs raw output, so hsctl runs here
// instead: the output is redacted before it is logged or returned, and a leak
// fails the step without naming the value.
func (h *psaHsctl) run(t *testing.T, env []string, args ...string) (string, error) {
	h.s.runner.Show("%s %s", h.bin, strings.Join(args, " "))
	cmd := exec.CommandContext(t.Context(), h.bin, args...)
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	out := buf.String()
	if secret := h.p.credential().secret; secret != "" && strings.Contains(out, secret) {
		out = strings.ReplaceAll(out, secret, "<redacted>")
		h.s.Assert().Failf("secret leak", "hsctl %s printed the client secret", args[0])
	}
	if out != "" {
		h.s.Logf("%s", strings.TrimRight(out, "\n"))
	}
	if err != nil {
		return out, fmt.Errorf("hsctl %s: %w", args[0], err)
	}
	return out, nil
}

// Verifies: PLAT-PSA-16.04
func (s *E2ESuite) assertHsctlRefusesSecretArgument(t *testing.T, h *psaHsctl) {
	// A dummy value: the point is that any value is refused before use.
	out, err := h.run(t, h.env(t, false, h.configPath), "login", "--url", s.apiHost,
		"--client-id", h.p.account.ClientID, "--client-secret", "e2e-dummy-not-a-secret")
	s.Require().Errorf(err, "hsctl login must refuse a secret on the command line (output: %s)", out)
	s.Assert().Contains(out, "--client-secret-file", "the error names --client-secret-file")
	s.Assert().Contains(out, "HSCTL_CLIENT_SECRET", "the error names HSCTL_CLIENT_SECRET")
}

// Verifies: PLAT-PSA-17.03
func (s *E2ESuite) assertHsctlNoGatewayAccess(t *testing.T, h *psaHsctl, gatewayID string) {
	outFile := filepath.Join(h.p.dir, "no-access-token.json")
	out, err := h.run(t, h.env(t, true, filepath.Join(h.p.dir, "env-cfg", "config.json")),
		"create", "gatewayToken", "--gateway-id", gatewayID, "--output-file", outFile)
	s.Require().Errorf(err, "gatewayToken for a gateway without a role must fail (output: %s)", out)
	s.Assert().Truef(containsFold(out, "no access"), "the error states that the account has no access (output: %s)", out)
	_, statErr := os.Stat(outFile)
	s.Assert().True(errors.Is(statErr, os.ErrNotExist), "no token file is written")
}

// assertHsctlSavedLogin logs in from a secret file, checks whoami and list, and
// checks that an expired saved token is renewed.
//
// Verifies: PLAT-PSA-16.01, PLAT-PSA-16.03
func (s *E2ESuite) assertHsctlSavedLogin(t *testing.T, h *psaHsctl, gatewayID string) {
	secretFile, err := h.p.writeSecretFile("secret")
	s.Require().NoError(err, "write the secret file")
	defer func() { _ = os.Remove(secretFile) }()
	env := h.env(t, false, h.configPath)
	out, err := h.run(t, env, "login", "--url", s.apiHost, "--client-id", h.p.account.ClientID, "--client-secret-file", secretFile)
	s.Require().NoErrorf(err, "hsctl login from a secret file (output: %s)", out)
	info, err := os.Stat(h.configPath)
	s.Require().NoError(err, "saved configuration file")
	s.Assert().Equal(os.FileMode(0o600), info.Mode().Perm(), "saved configuration mode")

	out, err = h.run(t, env, "whoami")
	s.Require().NoErrorf(err, "hsctl whoami (output: %s)", out)
	s.Assert().Contains(out, "Identity type: service account", "whoami identifies a service account")
	s.Assert().Contains(out, h.p.account.ClientID, "whoami shows the account client ID")

	out, err = h.run(t, env, "list", "gateways")
	s.Require().NoErrorf(err, "hsctl list gateways (output: %s)", out)
	s.Assert().Contains(out, gatewayID, "the list contains the account's gateway")

	// Expire the saved management token; the next command must renew it.
	raw, err := os.ReadFile(h.configPath)
	s.Require().NoError(err, "read saved configuration")
	var cfg map[string]any
	s.Require().NoError(json.Unmarshal(raw, &cfg), "parse saved configuration")
	cfg["access_token"] = "expired"
	cfg["expires_at"] = time.Now().Add(-time.Hour).Unix()
	edited, err := json.Marshal(cfg)
	s.Require().NoError(err)
	s.Require().NoError(writePrivateFile(filepath.Dir(h.configPath), filepath.Base(h.configPath), edited), "write expired configuration")

	out, err = h.run(t, env, "list", "gateways")
	s.Require().NoErrorf(err, "hsctl renews an expired token without user action (output: %s)", out)
	s.Assert().Contains(out, gatewayID, "the renewed command completes")
	raw, err = os.ReadFile(h.configPath)
	s.Require().NoError(err)
	s.Require().NoError(json.Unmarshal(raw, &cfg))
	s.Assert().NotEqual("expired", cfg["access_token"], "a new token was saved")
}

// Verifies: PLAT-PSA-16.02
func (s *E2ESuite) assertHsctlEnvCreateGateway(t *testing.T, h *psaHsctl, p *psaSession) {
	cfgDir := filepath.Join(p.dir, "ci-cfg")
	cfgPath := filepath.Join(cfgDir, "config.json")
	name := "e2e-psa-ci-" + shortRunSuffix(s.runID)
	args := []string{"create", "gateway", "--name", name}
	if body := s.gatewayCreateRequestForSuite(name); body.Placement != nil {
		for _, sel := range body.Placement.Selector {
			args = append(args, "--placement-selector", sel)
		}
	}
	out, err := h.run(t, h.env(t, true, cfgPath), args...)
	s.Require().NoErrorf(err, "hsctl create gateway in environment mode (output: %s)", out)
	_, statErr := os.Stat(cfgPath)
	s.Assert().True(errors.Is(statErr, os.ErrNotExist), "environment mode creates no configuration file")

	api, err := p.api(t.Context())
	s.Require().NoError(err, "account API client")
	list, err := api.Gateways().List(t.Context(), &sdktypes.ListOptions{Size: 200})
	s.Require().NoError(err, "account lists gateways")
	var id string
	for _, gw := range list.Items {
		if gw.Name == name {
			id = gw.ID
		}
	}
	s.Require().NotEmptyf(id, "the account owns the gateway %s it created through hsctl", name)
	// The gateway is not needed further; the account deletes it at once.
	s.Require().NoError(api.Gateways().Delete(t.Context(), id), "account deletes its CI gateway")
}

// Verifies: PLAT-PSA-17.04
func (s *E2ESuite) assertHsctlGatewayTokenFile(t *testing.T, h *psaHsctl, gatewayID, clientID string) {
	outFile := filepath.Join(h.p.dir, "gateway-token.json")
	start := time.Now()
	out, err := h.run(t, h.env(t, false, h.configPath), "create", "gatewayToken", "--gateway-id", gatewayID, "--output-file", outFile)
	s.Require().NoErrorf(err, "hsctl create gatewayToken (output: %s)", out)
	defer func() { _ = os.Remove(outFile) }()
	info, err := os.Stat(outFile)
	s.Require().NoError(err, "token file")
	s.Assert().Equal(os.FileMode(0o600), info.Mode().Perm(), "token file mode")
	raw, err := os.ReadFile(outFile)
	s.Require().NoError(err)
	var tok struct {
		AccessToken     string `json:"access_token"`
		ExpiresAt       int64  `json:"expires_at"`
		Issuer          string `json:"issuer"`
		Audience        string `json:"audience"`
		GatewayEndpoint string `json:"gateway_endpoint"`
	}
	s.Require().NoError(json.Unmarshal(raw, &tok), "parse token file (content withheld)")
	s.Require().NotEmpty(tok.AccessToken, "access_token")
	s.Assert().Equal(clientID, tok.Audience, "audience field")
	s.Assert().NotEmpty(tok.GatewayEndpoint, "gateway_endpoint")
	s.Assert().Equal(gatewayOIDCIssuer(), strings.TrimSuffix(tok.Issuer, "/"), "issuer")
	s.Assert().LessOrEqual(tok.ExpiresAt, start.Add(900*time.Second+5*time.Second).Unix(), "expires_at is at most 900 seconds ahead")
	claims, err := decodeJWTClaims(tok.AccessToken)
	s.Require().NoError(err, "decode gateway token")
	s.Assert().Equal([]string{clientID}, tokenAudiences(claims), "the token's only audience is the gateway")
}

// assertHsctlConnectGateway registers the account's gateway through hsctl
// connect and runs an OpenShell CLI command through it, then checks that a
// stale token is replaced before the next wrapped command.
//
// Verifies: PLAT-PSA-17.01, PLAT-PSA-17.02
func (s *E2ESuite) assertHsctlConnectGateway(t *testing.T, h *psaHsctl, p *psaSession, gw *sdktypes.Gateway) {
	if usesGatewayMatchedCLIImage(s.driver.Name(), os.Getenv("OPENSHELL_BIN")) {
		s.Logf("hsctl connect check not run: it needs a local openshell binary and this driver runs the CLI in a version-matched image; set OPENSHELL_BIN")
		return
	}
	local := "e2e-psa-" + shortRunSuffix(s.runID)
	dir, err := cliGatewayConfigDir(local)
	s.Require().NoError(err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	env := h.env(t, true, filepath.Join(p.dir, "connect-cfg", "config.json"))
	openshell := s.resolveOpenshellBin()
	// hsctl sets OPENSHELL_GATEWAY; -g is passed as well because the Kind
	// container wrapper does not forward that variable into the container.
	wrapped := []string{"connect", "gateway", gw.ID, "--name", local, "--", openshell, "-g", local, "sandbox", "list"}

	out, err := h.run(t, env, wrapped...)
	s.Require().NoErrorf(err, "hsctl connect gateway -- openshell sandbox list (output: %s)", out)
	for _, name := range []string{"metadata.json", "oidc_token.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		s.Require().NoErrorf(err, "hsctl wrote %s", name)
		s.Assert().Equalf(os.FileMode(0o600), info.Mode().Perm(), "%s mode", name)
	}
	var meta map[string]any
	raw, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	s.Require().NoError(err)
	s.Require().NoError(json.Unmarshal(raw, &meta))
	s.Assert().Equal("oidc", meta["auth_mode"], "registration auth_mode")
	s.Assert().Equal(p.account.ClientID, meta["oidc_client_id"], "registration names the service-account client")
	tok := readCLIToken(t, s, dir)
	claims, err := decodeJWTClaims(tok.AccessToken)
	s.Require().NoError(err, "decode the registered gateway token")
	s.Assert().Equal(p.account.Subject, claims["sub"], "the OpenShell command runs as the account")
	s.Assert().Contains(tokenRoles(claims), "openshell-admin", "the account holds openshell-admin on its gateway")

	// Simulate a registration made long ago: an expired, unusable token.
	stale := cliOIDCToken{AccessToken: "stale", Issuer: tok.Issuer, ClientID: tok.ClientID, ExpiresAt: time.Now().Add(-10 * time.Minute).Unix()}
	s.Require().NoError(writeCLIOIDCToken(dir, stale), "write a stale token")
	out, err = h.run(t, env, wrapped...)
	s.Require().NoErrorf(err, "the wrapped command succeeds after a stale registration (output: %s)", out)
	renewed := readCLIToken(t, s, dir)
	s.Assert().NotEqual("stale", renewed.AccessToken, "hsctl replaced the stale token")
	s.Assert().Greater(renewed.ExpiresAt, time.Now().Unix(), "the new token is not expired")
}

func readCLIToken(t *testing.T, s *E2ESuite, dir string) cliOIDCToken {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "oidc_token.json"))
	s.Require().NoError(err, "read oidc_token.json")
	var tok cliOIDCToken
	s.Require().NoError(json.Unmarshal(raw, &tok), "parse oidc_token.json (content withheld)")
	return tok
}
