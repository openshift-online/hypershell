package ciBroker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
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

	reasonUnknownProvider       = "unknown_provider"
	reasonEventNotAllowed       = "event_not_allowed"
	reasonAccountUnknown        = "account_unknown"
	reasonAccountNotImported    = "account_not_imported"
	reasonAccountDisabled       = "account_disabled"
	reasonIdentityNotReady      = "identity_not_ready"
	reasonRepositoryNotVerified = "repository_not_verified"
	reasonTrustNotReady         = "trust_not_ready"
	reasonForgeIdentityMismatch = "forge_identity_mismatch"
	reasonEventNotListed        = "event_not_listed"
	reasonNoMatch               = "no_match"
	reasonAudienceNotAllowed    = "audience_not_allowed"
	reasonNoGatewayRole         = "no_gateway_role"
	reasonTelemetryNotAllowed   = "telemetry_not_allowed"
	reasonTokenReplayed         = "token_replayed"
	reasonRequestInvalid        = "request_invalid"
	reasonKeycloakError         = "keycloak_error"
	reasonSATokenError          = "service_account_token_error"
	reasonTokenLifetimeExceeded = "token_lifetime_exceeded"
	reasonJWKSUnavailable       = "jwks_unavailable"
	reasonStoreError            = "store_error"
	reasonBrokerDisabled        = "broker_disabled"
	reasonAccountPathDisabled   = "account_path_disabled"
	reasonAccountRightsDrift    = "account_rights_drift"
)

// MaxTokenLifetimeSeconds is the longest life of a token that the broker
// returns (PLAT-CITR-24).
const MaxTokenLifetimeSeconds = 180

// eventPullRequestTarget is the event_name that the broker always refuses
// (PLAT-CITR-17, step 2).
const eventPullRequestTarget = "pull_request_target"

// subjectDenials are the denied reasons that a matched subject can still
// get, in the order of the PLAT-CITR-18 table. The fact carries the first
// that applies. event_not_listed is a subject that matches in every key but
// the event rule (PLAT-DATA-25), so any denial of a fully matched subject
// comes before it, and it replaces no_match.
var subjectDenials = []string{reasonRepositoryNotVerified, reasonTrustNotReady, reasonForgeIdentityMismatch, reasonEventNotListed}

// maxEventNameBytes is the most bytes of the event_name claim that a
// decision fact carries (PLAT-CITR-18).
const maxEventNameBytes = 64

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
	// Refusal is set when Keycloak refused the client assertion of the
	// account path (PLAT-PSA-25); the handler publishes it as a fact.
	Refusal *AssertionRefusal
}

// Broker is the application core of the CI token broker. It depends only on
// its ports.
type Broker struct {
	Config   Config
	Store    Store
	Used     UsedTokens
	Verifier interface {
		Verify(ctx context.Context, p *Provider, raw string) (map[string]any, error)
	}
	Keycloak TokenEndpoint
	// ServiceAccounts is nil when the account path is disabled.
	ServiceAccounts ServiceAccountTokens
	// Rights is the namespace self-check (PLAT-CITR-25). Nil means that no
	// check has completed, so the account path is unavailable.
	Rights AccountRights
	// Enforce reports whether the verification mode is enforce
	// (PLAT-DATA-44). Nil reads the running API server's mode.
	Enforce func() bool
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

func (b *Broker) enforce() bool {
	if b.Enforce != nil {
		return b.Enforce()
	}
	return repoverify.Current().Enforce()
}

// Exchange decides one valid request. The broker must be enabled.
func (b *Broker) Exchange(ctx context.Context, req Request) Result {
	fact := Fact{Path: pathCITrust, Provider: req.Provider}
	if req.ServiceAccount != "" {
		fact.Path = pathServiceAccount
	}
	fact.AudienceKind, fact.GatewayID = audienceKind(req.Audience)

	// PLAT-CITR-19 and PLAT-CITR-25: the account path is refused before the
	// token is verified or the account is read.
	if fact.Path == pathServiceAccount {
		if !b.Config.AccountPathEnabled() {
			return finish(fact, outcomeUnavailable, reasonAccountPathDisabled)
		}
		if b.Rights == nil || !b.Rights.Passing() {
			return finish(fact, outcomeUnavailable, reasonAccountRightsDrift)
		}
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
	fact.EventName = eventNameClaim(claims)

	// PLAT-CITR-17 step 2: no setting or trust allows a pull_request_target run.
	if event, _ := claims["event_name"].(string); event == eventPullRequestTarget {
		return finish(fact, outcomeDenied, reasonEventNotAllowed)
	}
	accepted := acceptedToken{providerID: provider.ID}
	accepted.jti, _ = claims["jti"].(string)
	accepted.exp, _ = numericDate(claims["exp"])

	if fact.Path == pathServiceAccount {
		return b.exchangeAccount(ctx, req, provider, claims, accepted, fact)
	}
	return b.exchangeCITrust(ctx, req, provider, claims, accepted, fact)
}

func finish(fact Fact, outcome, reason string) Result {
	fact.Outcome = outcome
	fact.Reason = reason
	if outcome != outcomeAllowed && outcome != outcomeFailed {
		fact.MatchedKind, fact.MatchedID = "", ""
	}
	return Result{Fact: fact}
}

// fail is finish with the underlying error, which is never discarded.
func fail(fact Fact, outcome, reason string, err error) Result {
	r := finish(fact, outcome, reason)
	r.Err = err
	return r
}

// eventNameClaim returns at most the first 64 bytes of a verified token's
// string event_name claim, or "" when it has none (PLAT-CITR-18). The cut is on
// a rune boundary, so the decision fact never holds a split UTF-8 character.
func eventNameClaim(claims map[string]any) string {
	s, _ := claims["event_name"].(string)
	if len(s) <= maxEventNameBytes {
		return s
	}
	end := maxEventNameBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

func repositoryClaim(forge string, claims map[string]any) string {
	key := "repository"
	if strings.EqualFold(forge, cisubject.ForgeGitLab) {
		key = "project_path"
	}
	s, _ := claims[key].(string)
	return s
}

// acceptedToken is the single-use key of a verified CI token (PLAT-CITR-24).
// The jti never enters a log, a fact, or a metric label.
type acceptedToken struct {
	providerID string
	jti        string
	exp        time.Time
}

// claimDecimal returns a claim as a decimal string: a JSON string of digits
// or an integral JSON number. ok is false for a missing or other claim.
func claimDecimal(claims map[string]any, key string) (string, bool) {
	switch v := claims[key].(type) {
	case string:
		if v == "" {
			return "", false
		}
		for _, r := range v {
			if r < '0' || r > '9' {
				return "", false
			}
		}
		return v, true
	case json.Number:
		if _, err := strconv.ParseUint(v.String(), 10, 64); err != nil {
			return "", false
		}
		return v.String(), true
	case float64:
		if v < 0 || v != math.Trunc(v) || v > 1<<53 {
			return "", false
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	}
	return "", false
}

// forgeIdentityClaims are the claims that carry the immutable forge identity
// of PLAT-DATA-25: the repository (project) ID and the owner (namespace) ID.
func forgeIdentityClaims(forge string) (repositoryKey, ownerKey string) {
	if strings.EqualFold(forge, cisubject.ForgeGitLab) {
		return "project_id", "namespace_id"
	}
	return "repository_id", "repository_owner_id"
}

// sameDecimal compares two decimal strings, ignoring leading zeros.
func sameDecimal(a, b string) bool {
	return strings.TrimLeft(a, "0") == strings.TrimLeft(b, "0")
}

// repositoryDenial applies the verification mode and the forge identity
// binding to a matched subject whose Repository is repo (PLAT-DATA-25,
// PLAT-DATA-42, PLAT-PSA-25). It returns "" when they allow the match, and
// otherwise repository_not_verified or forge_identity_mismatch. ready is the
// readiness of a CITrust; a credential is always ready.
func repositoryDenial(enforce bool, forge string, repo *RepositoryRef, ready bool, claims map[string]any) string {
	if enforce && (repo == nil || repo.State != repoverify.StateVerified) {
		return reasonRepositoryNotVerified
	}
	if !ready {
		return reasonTrustNotReady
	}
	recorded := repo != nil && (repo.ForgeRepositoryID != "" || repo.ForgeOwnerID != "")
	if !recorded {
		if enforce {
			// A Verified Repository has a recorded forge identity; without
			// one, nothing can bind the token.
			return reasonForgeIdentityMismatch
		}
		// observe: match by the subject alone, as before verification.
		return ""
	}
	repoKey, ownerKey := forgeIdentityClaims(forge)
	repoID, okRepo := claimDecimal(claims, repoKey)
	ownerID, okOwner := claimDecimal(claims, ownerKey)
	if !okRepo || !okOwner || repo.ForgeRepositoryID == "" || repo.ForgeOwnerID == "" ||
		!sameDecimal(repoID, repo.ForgeRepositoryID) || !sameDecimal(ownerID, repo.ForgeOwnerID) {
		return reasonForgeIdentityMismatch
	}
	return ""
}

// firstDenial keeps the first denied reason of the PLAT-CITR-18 table among
// the matched subjects.
type firstDenial struct{ index int }

func newFirstDenial() firstDenial { return firstDenial{index: len(subjectDenials)} }

func (f *firstDenial) add(reason string) {
	for i, r := range subjectDenials {
		if r == reason && i < f.index {
			f.index = i
		}
	}
}

func (f firstDenial) reason() string {
	if f.index < len(subjectDenials) {
		return subjectDenials[f.index]
	}
	return reasonNoMatch
}

func (b *Broker) exchangeCITrust(ctx context.Context, req Request, p *Provider, claims map[string]any, accepted acceptedToken, fact Fact) Result {
	// A CITrust gives only a gateway token (PLAT-CITR-17 step 3,
	// PLAT-CITR-17.04). Refuse any other audience before reading trusts, so
	// that an unauthenticated caller cannot make the broker read every trust
	// of a provider (PLAT-CITR-18).
	if fact.AudienceKind != kindGateway {
		return finish(fact, outcomeDenied, reasonAudienceNotAllowed)
	}
	trusts, err := b.Store.CITrusts(ctx, p.ID, fact.GatewayID)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, err)
	}
	enforce := b.enforce()
	var matched *Trust
	why := newFirstDenial()
	for i := range trusts {
		t := &trusts[i]
		switch cisubject.Match(p.Forge, t.Subject, claims) {
		case cisubject.NoMatch:
			continue
		case cisubject.EventNotListed:
			why.add(reasonEventNotListed)
			continue
		}
		ready := t.Realized && p.IdpAlias != ""
		if denial := repositoryDenial(enforce, p.Forge, t.Registered, ready, claims); denial != "" {
			why.add(denial)
			continue
		}
		matched = t
		break
	}
	if matched == nil {
		return finish(fact, outcomeDenied, why.reason())
	}
	_, exists, err := b.Store.GatewayClientID(ctx, fact.GatewayID)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, err)
	}
	if !exists {
		return finish(fact, outcomeDenied, reasonAudienceNotAllowed)
	}

	fact.MatchedKind, fact.MatchedID = matchedCITrust, matched.ID
	if r, ok := b.accept(ctx, accepted, fact); !ok {
		return r
	}
	// The form carries no client_id: federationExchange adds it only to the
	// public-client attempt (PLAT-CITR-17 step 6, PLAT-CITT-02).
	form := url.Values{
		"grant_type":         {grantTokenExchange},
		"subject_token":      {req.SubjectToken},
		"subject_token_type": {tokenTypeJWT},
		"subject_issuer":     {p.IdpAlias},
		"audience":           {fact.GatewayID},
	}
	token, err := b.federationExchange(ctx, form)
	if err != nil {
		return b.release(ctx, accepted, fail(fact, outcomeFailed, reasonKeycloakError, err))
	}
	return b.issue(ctx, accepted, fact, token)
}

// accept records the CI token as accepted before the first Keycloak or
// Kubernetes request (PLAT-CITR-24). ok is false when the request ends.
func (b *Broker) accept(ctx context.Context, t acceptedToken, fact Fact) (Result, bool) {
	if b.Used == nil {
		return fail(fact, outcomeFailed, reasonStoreError, errors.New("the single-use store is not configured")), false
	}
	// The insert ignores caller cancellation, as release does: a client that
	// disconnects while the INSERT runs could otherwise leave a committed row
	// behind a 502 store_error with no release, and the caller's retry would
	// get 403 until exp plus the skew (PLAT-CITR-24).
	replayed, err := b.Used.Accept(context.WithoutCancel(ctx), t.providerID, t.jti, t.exp)
	if err != nil {
		return fail(fact, outcomeFailed, reasonStoreError, fmt.Errorf("recording the CI token as accepted: %w", err)), false
	}
	if replayed {
		return finish(fact, outcomeDenied, reasonTokenReplayed), false
	}
	return Result{}, true
}

// release deletes the single-use row of a request that ends with 502 after
// accept, so that the caller can retry with the same CI token
// (PLAT-CITR-24). A failed delete is kept in the result's error, which the
// handler logs; the row then stays until the purge.
func (b *Broker) release(ctx context.Context, t acceptedToken, r Result) Result {
	if err := b.Used.Release(context.WithoutCancel(ctx), t.providerID, t.jti); err != nil {
		r.Err = errors.Join(r.Err, fmt.Errorf("releasing the single-use record of the CI token: %w", err))
	}
	return r
}

// issue applies the lifetime check of PLAT-CITR-24 to a Keycloak token.
func (b *Broker) issue(ctx context.Context, t acceptedToken, fact Fact, token TokenResponse) Result {
	if err := checkLifetime(token); err != nil {
		return b.release(ctx, t, fail(fact, outcomeFailed, reasonTokenLifetimeExceeded, err))
	}
	fact.Outcome = outcomeAllowed
	return Result{Fact: fact, AccessToken: token.AccessToken, ExpiresIn: token.ExpiresIn}
}

// checkLifetime refuses a token that lives more than 180 seconds, or whose
// lifetime it cannot read (PLAT-CITR-24). The token comes from Keycloak over
// TLS, so its signature is not verified here.
func checkLifetime(token TokenResponse) error {
	if !token.HasExpiresIn || token.ExpiresIn <= 0 {
		return errors.New("the Keycloak token answer has no positive expires_in")
	}
	if token.ExpiresIn > MaxTokenLifetimeSeconds {
		return fmt.Errorf("the Keycloak token answer has expires_in %d, more than %d", token.ExpiresIn, MaxTokenLifetimeSeconds)
	}
	claims, ok := tokenPayload(token.AccessToken)
	if !ok {
		return errors.New("the Keycloak access token is not a JWT")
	}
	iat, okIat := numericDate(claims["iat"])
	exp, okExp := numericDate(claims["exp"])
	if !okIat || !okExp {
		return errors.New("the Keycloak access token has no numeric iat and exp claims")
	}
	if life := exp.Sub(iat); life > MaxTokenLifetimeSeconds*time.Second {
		return fmt.Errorf("the Keycloak access token lives %s, more than %ds", life, MaxTokenLifetimeSeconds)
	}
	return nil
}

// tokenPayload decodes the payload of a JWT, with numbers as json.Number.
func tokenPayload(token string) (map[string]any, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(string(payload)))
	dec.UseNumber()
	var claims map[string]any
	if err := dec.Decode(&claims); err != nil || claims == nil {
		return nil, false
	}
	return claims, true
}

// federationExchange sends form as the federation client with the client
// authentication of PLAT-CITR-19, or the public-client detection of
// PLAT-CITT-02: at most two requests.
//
// Only the public attempt names the client with client_id. The request with
// the client assertion carries no client_id: Keycloak finds the client from
// the assertion's issuer and subject, and Keycloak 26.6 and later refuse a
// client_id that differs from the assertion sub with invalid_client
// (OBS-PRB-06, PLAT-CITR-17 step 6). The account path does the same
// (PLAT-PSA-25).
func (b *Broker) federationExchange(ctx context.Context, form url.Values) (TokenResponse, error) {
	if b.Config.PublicClient {
		public := cloneForm(form)
		public.Set("client_id", b.Config.ClientID)
		token, err := b.Keycloak.Token(ctx, public)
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
	withAuth := cloneForm(form)
	withAuth.Del("client_id")
	withAuth.Set("client_assertion_type", clientAssertionTypeJWT)
	withAuth.Set("client_assertion", assertion)
	return b.Keycloak.Token(ctx, withAuth)
}

// cloneForm copies form, so that one attempt cannot change another's form.
func cloneForm(form url.Values) url.Values {
	c := make(url.Values, len(form)+2)
	for k, v := range form {
		c[k] = append([]string(nil), v...)
	}
	return c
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

func (b *Broker) exchangeAccount(ctx context.Context, req Request, p *Provider, claims map[string]any, accepted acceptedToken, fact Fact) Result {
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

	enforce := b.enforce()
	matched := false
	why := newFirstDenial()
	for _, c := range account.Credentials {
		if c.CIProviderID != p.ID {
			continue
		}
		switch cisubject.Match(p.Forge, c.Subject, claims) {
		case cisubject.NoMatch:
			continue
		case cisubject.EventNotListed:
			why.add(reasonEventNotListed)
			continue
		}
		if denial := repositoryDenial(enforce, p.Forge, account.Repository, true, claims); denial != "" {
			why.add(denial)
			continue
		}
		matched = true
		break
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
		clientID, exists, err := b.Store.GatewayClientID(ctx, fact.GatewayID)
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
		scope = gatewayScopePfx + clientID
	}

	fact.MatchedKind, fact.MatchedID = matchedAccount, account.ID
	if r, ok := b.accept(ctx, accepted, fact); !ok {
		return r
	}
	if b.ServiceAccounts == nil {
		return b.release(ctx, accepted, fail(fact, outcomeFailed, reasonSATokenError,
			errors.New("the Kubernetes TokenRequest client is not configured (the API server is not running in a cluster)")))
	}
	saToken, err := b.ServiceAccounts.CreateToken(ctx, b.Config.AccountNamespace,
		ServiceAccountName(account.ID), []string{b.Config.Issuer}, serviceAccountTokenSecs)
	if err == nil && saToken == "" {
		err = errors.New("TokenRequest returned an empty token")
	}
	if err != nil {
		return b.release(ctx, accepted, fail(fact, outcomeFailed, reasonSATokenError, err))
	}
	// PLAT-PSA-25: Keycloak selects the account client from the assertion
	// issuer and subject. The form carries no client_id: Keycloak 26.6 and
	// later refuse a client_id that differs from the assertion sub
	// (OBS-PRB-06), and the ServiceAccount subject is not the client ID.
	token, err := b.Keycloak.Token(ctx, url.Values{
		"grant_type":            {grantClientCredentials},
		"client_assertion_type": {clientAssertionTypeJWT},
		"client_assertion":      {saToken},
		"scope":                 {scope},
	})
	if err != nil {
		r := fail(fact, outcomeFailed, reasonKeycloakError, err)
		r.Refusal = assertionRefusal(account.ID, req.Audience, err)
		return b.release(ctx, accepted, r)
	}
	// PLAT-PSA-25: a telemetry token must carry exactly the requested audience.
	// The caller passed the allowlist, so a mismatch here is a realm
	// misconfiguration: keep the same 403 for the caller, and attach the
	// cause (the audiences, never the token) so that operators can tell it
	// from a caller outside the allowlist.
	if fact.AudienceKind == kindTelemetry && !exactAudience(token.AccessToken, AudienceTelemetry) {
		return fail(fact, outcomeDenied, reasonTelemetryNotAllowed, fmt.Errorf(
			"keycloak issued a telemetry token whose audience is %s, not exactly %q: check the telemetry client scope of the account client",
			describeAudience(token.AccessToken), AudienceTelemetry))
	}
	return b.issue(ctx, accepted, fact, token)
}

// maxKeycloakErrorLen bounds the Keycloak error code in a refusal log record.
const maxKeycloakErrorLen = 64

// assertionRefusal returns the refusal fact of PLAT-PSA-25 when err is a
// Keycloak OAuth error answer that refuses the client credentials request:
// status 400 or 401 with an error code other than invalid_scope or
// invalid_request, which name a problem of the requested scope or of the form,
// not of the client assertion. A transport failure, another status, such a
// code, or an answer with no OAuth error code (for example an HTML page from a
// proxy in front of Keycloak) returns nil. Only the error code is kept, never
// error_description.
func assertionRefusal(accountID, audience string, err error) *AssertionRefusal {
	var oe *OAuthError
	if !errors.As(err, &oe) || (oe.Status != http.StatusBadRequest && oe.Status != http.StatusUnauthorized) {
		return nil
	}
	switch oe.Code {
	case "", "invalid_scope", "invalid_request":
		return nil
	}
	label := AssertionErrorOther
	switch oe.Code {
	case AssertionErrorInvalidClient, AssertionErrorUnauthorizedClient:
		label = oe.Code
	}
	code := oe.Code
	if len(code) > maxKeycloakErrorLen {
		code = code[:maxKeycloakErrorLen]
	}
	return &AssertionRefusal{AccountID: accountID, Audience: audience, Error: label, KeycloakError: code}
}

// ServiceAccountName is the account ServiceAccount name (PLAT-PSA-25).
func ServiceAccountName(accountID string) string {
	return serviceAccountPrefix + strings.ToLower(accountID)
}

// describeAudience names the aud claim of the JWT token for an error
// message: at most four values of at most 64 bytes each. It returns no other
// part of the token.
func describeAudience(token string) string {
	claims, ok := tokenPayload(token)
	if !ok {
		return "unreadable (the token is not a JWT)"
	}
	var values []string
	switch aud := claims["aud"].(type) {
	case string:
		values = []string{aud}
	case []any:
		for _, v := range aud {
			s, _ := v.(string)
			values = append(values, s)
		}
	default:
		return "missing"
	}
	const maxValues, maxLen = 4, 64
	more := len(values) > maxValues
	if more {
		values = values[:maxValues]
	}
	for i, v := range values {
		if len(v) > maxLen {
			v = v[:maxLen] + "..."
		}
		values[i] = strconv.Quote(v)
	}
	out := "[" + strings.Join(values, ", ")
	if more {
		out += ", ..."
	}
	return out + "]"
}

// exactAudience reports whether the payload of the JWT token has want as its
// only audience. The token comes from Keycloak, so it is not verified here.
func exactAudience(token, want string) bool {
	claims, ok := tokenPayload(token)
	if !ok {
		return false
	}
	switch aud := claims["aud"].(type) {
	case string:
		return aud == want
	case []any:
		if len(aud) != 1 {
			return false
		}
		s, _ := aud[0].(string)
		return s == want
	}
	return false
}
