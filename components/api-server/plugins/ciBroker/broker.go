package ciBroker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

// Audiences of PLAT-CITR-17 and the client scopes of PLAT-PSA-25.
const (
	AudienceManagement = "hypershell-api"
	AudienceTelemetry  = "hypershell-sdlc-telemetry"

	scopeManagement = "hypershell-api-access"
	scopeTelemetry  = "hypershell-sdlc-telemetry"
	gatewayScopePfx = "hs-gw-"

	grantTokenExchange      = "urn:ietf:params:oauth:grant-type:token-exchange"
	grantClientCredentials  = "client_credentials"
	tokenTypeJWT            = "urn:ietf:params:oauth:token-type:jwt"
	clientAssertionTypeJWT  = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	serviceAccountPrefix    = "hs-psa-"
	serviceAccountTokenSecs = 600
)

// Fact values of PLAT-CITR-18.
const (
	outcomeAllowed     = "allowed"
	outcomeDenied      = "denied"
	outcomeInvalid     = "invalid"
	outcomeFailed      = "failed"
	outcomeUnavailable = "unavailable"

	pathServiceAccount = "service_account"
	pathCITrust        = "citrust"
	pathNone           = "none"

	kindManagement = "management"
	kindGateway    = "gateway"
	kindTelemetry  = "telemetry"

	matchedCITrust = "CITrust"
	matchedAccount = "PlatformServiceAccount"

	reasonUnknownProvider     = "unknown_provider"
	reasonAccountUnknown      = "account_unknown"
	reasonAccountNotImported  = "account_not_imported"
	reasonAccountDisabled     = "account_disabled"
	reasonIdentityNotReady    = "identity_not_ready"
	reasonTrustNotReady       = "trust_not_ready"
	reasonSubjectIDsMissing   = "subject_ids_missing"
	reasonImmutableIDMismatch = "immutable_id_mismatch"
	reasonNoMatch             = "no_match"
	reasonAudienceNotAllowed  = "audience_not_allowed"
	reasonNoGatewayRole       = "no_gateway_role"
	reasonTelemetryNotAllowed = "telemetry_not_allowed"
	reasonRequestInvalid      = "request_invalid"
	reasonKeycloakError       = "keycloak_error"
	reasonSATokenError        = "service_account_token_error"
	reasonBrokerDisabled      = "broker_disabled"
	reasonAccountPathDisabled = "account_path_disabled"
	reasonStoreError          = "store_error"
	reasonJWKSUnavailable     = "jwks_unavailable"
)

// Request is a valid broker request body (PLAT-CITR-17).
type Request struct {
	Provider       string
	SubjectToken   string
	Audience       string
	ServiceAccount string
}

// Result is the broker's answer to one request. Token fields are set only on
// Outcome allowed.
type Result struct {
	Fact        Fact
	AccessToken string
	ExpiresIn   int64
	// Err is the underlying error of a failed or unavailable request. It
	// never carries a token; the handler logs it once with the decision.
	Err error
}

// Broker is the application core of the CI token broker. It depends only on
// its ports.
type Broker struct {
	Config   Config
	Store    Store
	Verifier interface {
		Verify(ctx context.Context, p *Provider, raw string) (map[string]any, error)
	}
	Keycloak TokenEndpoint
	// ServiceAccounts is nil when the account path is disabled.
	ServiceAccounts ServiceAccountTokens
	// ReadFile reads the assertion token file for each Keycloak request on
	// the federation client. Nil uses os.ReadFile.
	ReadFile func(string) ([]byte, error)
}

func audienceKind(audience string) (kind, gatewayID string) {
	switch audience {
	case AudienceManagement:
		return kindManagement, ""
	case AudienceTelemetry:
		return kindTelemetry, ""
	}
	return kindGateway, audience
}

// Exchange decides one valid request. The broker must be enabled.
func (b *Broker) Exchange(ctx context.Context, req Request) Result {
	fact := Fact{Path: pathCITrust, Provider: req.Provider}
	if req.ServiceAccount != "" {
		fact.Path = pathServiceAccount
	}
	fact.AudienceKind, fact.GatewayID = audienceKind(req.Audience)

	// PLAT-CITR-19: the account path is refused before the token is verified
	// or the account is read.
	if fact.Path == pathServiceAccount && !b.Config.AccountPathEnabled() {
		return finish(fact, outcomeUnavailable, reasonAccountPathDisabled)
	}

	provider, err := b.Store.ProviderByName(ctx, req.Provider)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, err)
	}
	if provider == nil {
		return finish(fact, outcomeDenied, reasonUnknownProvider)
	}
	fact.ProviderKnown = true

	claims, err := b.Verifier.Verify(ctx, provider, req.SubjectToken)
	if err != nil {
		var ve *verificationError
		if errors.As(err, &ve) {
			return finish(fact, outcomeDenied, ve.reason)
		}
		var je *JWKSError
		if errors.As(err, &je) {
			return fail(fact, outcomeFailed, reasonJWKSUnavailable, err)
		}
		// A denial is not logged with its cause: any caller can cause one,
		// and the fact's reason is enough.
		return finish(fact, outcomeDenied, reasonSignature)
	}
	fact.Repository = repositoryClaim(provider.Forge, claims)

	if fact.Path == pathServiceAccount {
		return b.exchangeAccount(ctx, req, provider, claims, fact)
	}
	return b.exchangeCITrust(ctx, req, provider, claims, fact)
}

func finish(fact Fact, outcome, reason string) Result {
	fact.Outcome = outcome
	fact.Reason = reason
	return Result{Fact: fact}
}

// fail is finish with the underlying error, which is never discarded.
func fail(fact Fact, outcome, reason string, err error) Result {
	r := finish(fact, outcome, reason)
	r.Err = err
	return r
}

func repositoryClaim(forge string, claims map[string]any) string {
	key := "repository"
	if strings.EqualFold(forge, cisubject.ForgeGitLab) {
		key = "project_path"
	}
	s, _ := claims[key].(string)
	return s
}

// matchReason folds per-matcher results into the first PLAT-CITR-18 reason.
type matchReason struct {
	notReady, idsMissing, idMismatch bool
}

func (m *matchReason) add(r cisubject.Result, ready bool) {
	switch {
	case r == cisubject.Match && !ready:
		m.notReady = true
	case r == cisubject.IDsMissing:
		m.idsMissing = true
	case r == cisubject.IDMismatch:
		m.idMismatch = true
	}
}

func (m matchReason) reason() string {
	switch {
	case m.notReady:
		return reasonTrustNotReady
	case m.idsMissing:
		return reasonSubjectIDsMissing
	case m.idMismatch:
		return reasonImmutableIDMismatch
	}
	return reasonNoMatch
}

func (b *Broker) exchangeCITrust(ctx context.Context, req Request, p *Provider, claims map[string]any, fact Fact) Result {
	trusts, err := b.Store.CITrusts(ctx, p.ID, fact.GatewayID)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, err)
	}
	var matched *Trust
	var why matchReason
	for i := range trusts {
		t := &trusts[i]
		ready := t.Realized && p.IdpAlias != ""
		r := cisubject.Evaluate(p.Forge, t.Subject, t.IDs, claims)
		if r == cisubject.Match && ready {
			matched = t
			break
		}
		why.add(r, ready)
	}
	if matched == nil {
		return finish(fact, outcomeDenied, why.reason())
	}
	// A CITrust gives only a gateway token (PLAT-CITR-17.04).
	if fact.AudienceKind != kindGateway {
		return finish(fact, outcomeDenied, reasonAudienceNotAllowed)
	}
	exists, err := b.Store.GatewayExists(ctx, fact.GatewayID)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, err)
	}
	if !exists {
		return finish(fact, outcomeDenied, reasonAudienceNotAllowed)
	}

	fact.MatchedKind, fact.MatchedID = matchedCITrust, matched.ID
	form := url.Values{
		"grant_type":         {grantTokenExchange},
		"client_id":          {b.Config.ClientID},
		"subject_token":      {req.SubjectToken},
		"subject_token_type": {tokenTypeJWT},
		"subject_issuer":     {p.IdpAlias},
		"audience":           {fact.GatewayID},
	}
	token, err := b.federationExchange(ctx, form)
	if err != nil {
		return fail(fact, outcomeFailed, reasonKeycloakError, err)
	}
	fact.Outcome = outcomeAllowed
	return Result{Fact: fact, AccessToken: token.AccessToken, ExpiresIn: token.ExpiresIn}
}

// federationExchange sends form as the federation client with the client
// authentication of PLAT-CITR-19, or the public-client detection of
// PLAT-CITT-02: at most two requests.
func (b *Broker) federationExchange(ctx context.Context, form url.Values) (TokenResponse, error) {
	if b.Config.PublicClient {
		token, err := b.Keycloak.Token(ctx, form)
		var oe *OAuthError
		if err == nil || !errors.As(err, &oe) || oe.Code != "invalid_client" ||
			(oe.Status != http.StatusBadRequest && oe.Status != http.StatusUnauthorized) ||
			b.Config.AssertionTokenFile == "" {
			return token, err
		}
	}
	assertion, err := b.readAssertion()
	if err != nil {
		return TokenResponse{}, err
	}
	withAuth := url.Values{}
	for k, v := range form {
		withAuth[k] = append([]string(nil), v...)
	}
	withAuth.Set("client_assertion_type", clientAssertionTypeJWT)
	withAuth.Set("client_assertion", assertion)
	return b.Keycloak.Token(ctx, withAuth)
}

func (b *Broker) readAssertion() (string, error) {
	if b.Config.AssertionTokenFile == "" {
		return "", errors.New("no client assertion is configured")
	}
	read := b.ReadFile
	if read == nil {
		read = os.ReadFile
	}
	content, err := read(b.Config.AssertionTokenFile)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", EnvAssertionTokenFile, err)
	}
	assertion := strings.TrimSpace(string(content))
	if assertion == "" {
		return "", fmt.Errorf("%s: the token file is empty", EnvAssertionTokenFile)
	}
	return assertion, nil
}

func (b *Broker) exchangeAccount(ctx context.Context, req Request, p *Provider, claims map[string]any, fact Fact) Result {
	account, err := b.Store.AccountByName(ctx, req.ServiceAccount)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, err)
	}
	switch {
	case account == nil:
		return finish(fact, outcomeDenied, reasonAccountUnknown)
	case !account.Imported:
		return finish(fact, outcomeDenied, reasonAccountNotImported)
	case account.Disabled || (account.Status != "ready" && account.Status != "degraded"):
		return finish(fact, outcomeDenied, reasonAccountDisabled)
	case !account.IdentityReady:
		return finish(fact, outcomeDenied, reasonIdentityNotReady)
	}

	matched := false
	var why matchReason
	for _, c := range account.Credentials {
		if c.CIProviderID != p.ID {
			continue
		}
		r := cisubject.Evaluate(p.Forge, c.Subject, c.IDs, claims)
		if r == cisubject.Match {
			matched = true
			break
		}
		why.add(r, true)
	}
	if !matched {
		return finish(fact, outcomeDenied, why.reason())
	}

	var scope string
	switch fact.AudienceKind {
	case kindManagement:
		scope = scopeManagement
	case kindTelemetry:
		if !b.Config.telemetryAllowed(account.RepositoryURL) {
			return finish(fact, outcomeDenied, reasonTelemetryNotAllowed)
		}
		scope = scopeTelemetry
	default:
		exists, err := b.Store.GatewayExists(ctx, fact.GatewayID)
		if err != nil {
			return fail(fact, outcomeFailed, reasonStoreError, err)
		}
		if !exists {
			return finish(fact, outcomeDenied, reasonAudienceNotAllowed)
		}
		hasRole := false
		if account.UserID != "" {
			if hasRole, err = b.Store.UserHasGatewayRole(ctx, account.UserID, fact.GatewayID); err != nil {
				return fail(fact, outcomeFailed, reasonStoreError, err)
			}
		}
		if !hasRole {
			return finish(fact, outcomeDenied, reasonNoGatewayRole)
		}
		scope = gatewayScopePfx + fact.GatewayID
	}

	fact.MatchedKind, fact.MatchedID = matchedAccount, account.ID
	if b.ServiceAccounts == nil {
		return fail(fact, outcomeFailed, reasonSATokenError,
			errors.New("the Kubernetes TokenRequest client is not configured (the API server is not running in a cluster)"))
	}
	saToken, err := b.ServiceAccounts.CreateToken(ctx, b.Config.AccountNamespace,
		ServiceAccountName(account.ID), []string{b.Config.Issuer}, serviceAccountTokenSecs)
	if err == nil && saToken == "" {
		err = errors.New("TokenRequest returned an empty token")
	}
	if err != nil {
		return fail(fact, outcomeFailed, reasonSATokenError, err)
	}
	token, err := b.Keycloak.Token(ctx, url.Values{
		"grant_type":            {grantClientCredentials},
		"client_id":             {account.KeycloakClientID},
		"client_assertion_type": {clientAssertionTypeJWT},
		"client_assertion":      {saToken},
		"scope":                 {scope},
	})
	if err != nil {
		return fail(fact, outcomeFailed, reasonKeycloakError, err)
	}
	// PLAT-PSA-25: a telemetry token must carry exactly the requested audience.
	if fact.AudienceKind == kindTelemetry && !exactAudience(token.AccessToken, AudienceTelemetry) {
		fact.MatchedKind, fact.MatchedID = "", ""
		return finish(fact, outcomeDenied, reasonTelemetryNotAllowed)
	}
	fact.Outcome = outcomeAllowed
	return Result{Fact: fact, AccessToken: token.AccessToken, ExpiresIn: token.ExpiresIn}
}

// ServiceAccountName is the account ServiceAccount name (PLAT-PSA-25).
func ServiceAccountName(accountID string) string {
	return serviceAccountPrefix + strings.ToLower(accountID)
}

// exactAudience reports whether the payload of the JWT token has want as its
// only audience. The token comes from Keycloak, so it is not verified here.
func exactAudience(token, want string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return false
	}
	var claims struct {
		Aud json.RawMessage `json:"aud"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return false
	}
	var single string
	if json.Unmarshal(claims.Aud, &single) == nil {
		return single == want
	}
	var list []string
	if json.Unmarshal(claims.Aud, &list) == nil {
		return len(list) == 1 && list[0] == want
	}
	return false
}
