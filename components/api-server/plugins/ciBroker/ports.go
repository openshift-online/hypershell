package ciBroker

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

// Provider is the part of a CIProvider the broker reads (PLAT-DATA-24).
type Provider struct {
	ID       string
	Name     string
	Forge    string
	Issuer   string
	JWKSURL  string
	Audience string
	// IdpAlias is status.idp_alias; empty when it is not set.
	IdpAlias string
}

// RepositoryRef is the part of a Repository that the forge identity binding
// and the verification mode read (PLAT-DATA-25, PLAT-DATA-42, PLAT-PSA-25).
// The store returns nil for a missing or deleted Repository.
type RepositoryRef struct {
	ID string
	// State is the verification_state, for example Verified.
	State string
	// ForgeRepositoryID and ForgeOwnerID are the recorded forge identity
	// (PLAT-DATA-37); both are empty when none is recorded.
	ForgeRepositoryID string
	ForgeOwnerID      string
}

// Trust is the part of a CITrust the broker reads.
type Trust struct {
	ID        string
	GatewayID string
	Subject   cisubject.Subject
	// Realized is true when status.exchange_endpoint and status.workspace
	// are both set (PLAT-CITR-06). Readiness also needs the provider's
	// idp_alias, which the broker checks.
	Realized bool
	// Registered is the registered Repository (registered_repository_id,
	// PLAT-DATA-42); nil when there is none or it is deleted.
	Registered *RepositoryRef
}

// Credential is one federated credential of an account (PLAT-PSA-24).
type Credential struct {
	ID           string
	CIProviderID string
	Subject      cisubject.Subject
}

// Account is the part of a PlatformServiceAccount the broker reads.
type Account struct {
	ID               string
	Name             string
	Status           string
	Imported         bool
	Disabled         bool
	IdentityReady    bool
	KeycloakClientID string
	UserID           string
	// RepositoryURL is the url of the importing Repository; empty when it is
	// unknown.
	RepositoryURL string
	// Repository is the importing Repository (PLAT-PSA-27); nil when it is
	// missing or deleted.
	Repository  *RepositoryRef
	Credentials []Credential
}

// Store reads the broker's resources. A missing resource is (nil, nil) or
// false; an error is a failure of the store itself.
type Store interface {
	ProviderByName(ctx context.Context, name string) (*Provider, error)
	// CITrusts lists the live CITrusts of providerID on gatewayID, or on every
	// gateway when gatewayID is empty, ordered by ID.
	CITrusts(ctx context.Context, providerID, gatewayID string) ([]Trust, error)
	// AccountByName returns the live account with its federated credentials
	// and the url of its importing Repository.
	AccountByName(ctx context.Context, name string) (*Account, error)
	// GatewayClientID returns the Keycloak client ID of the live gateway
	// gatewayID (the client_id of its oidc object, or the gateway ID when
	// none is persisted, PLAT-PSA-09). found is false for no live gateway.
	GatewayClientID(ctx context.Context, gatewayID string) (clientID string, found bool, err error)
	// UserHasGatewayRole reports whether userID holds a live per-gateway role
	// on gatewayID.
	UserHasGatewayRole(ctx context.Context, userID, gatewayID string) (bool, error)
}

// UsedTokens is the single-use record of accepted CI tokens (PLAT-CITR-24).
// It never stores a token.
type UsedTokens interface {
	// Accept inserts the pair (providerID, jti) in one atomic statement.
	// replayed is true when the pair exists; err is any other failure.
	Accept(ctx context.Context, providerID, jti string, exp time.Time) (replayed bool, err error)
	// Release deletes the pair so that the caller can retry.
	Release(ctx context.Context, providerID, jti string) error
	// Purge deletes the rows whose exp is more than skew before the
	// store's own clock. The store's clock, not the clock of the replica
	// that runs the purge, decides, so that clock skew between replicas
	// cannot purge a row early and open a replay window (PLAT-CITR-24).
	Purge(ctx context.Context, skew time.Duration) (int64, error)
}

// AccountRights reports whether the last namespace self-check matched
// (PLAT-CITR-25). It is false before the first check completes.
type AccountRights interface {
	Passing() bool
}

// TokenResponse is a successful Keycloak token response. The broker drops
// a refresh token and an ID token, so they are not read.
type TokenResponse struct {
	AccessToken string
	// ExpiresIn is Keycloak's expires_in; HasExpiresIn is false when the
	// answer has no numeric expires_in.
	ExpiresIn    int64
	HasExpiresIn bool
}

// OAuthError is an OAuth error answer of the token endpoint.
type OAuthError struct {
	Status int
	Code   string
}

func (e *OAuthError) Error() string {
	return fmt.Sprintf("token endpoint answered %d %s", e.Status, e.Code)
}

// TokenEndpoint posts a form to the Keycloak token endpoint. An OAuth error
// answer is returned as *OAuthError.
type TokenEndpoint interface {
	Token(ctx context.Context, form url.Values) (TokenResponse, error)
}

// ServiceAccountTokens is the Kubernetes TokenRequest API (PLAT-PSA-25).
type ServiceAccountTokens interface {
	CreateToken(ctx context.Context, namespace, name string, audiences []string, expirationSeconds int64) (string, error)
}

// Fact is the decision fact of one broker request (PLAT-CITR-18). It never
// carries a token.
type Fact struct {
	Outcome    string
	Path       string
	Provider   string
	Repository string
	// EventName is the first 64 bytes of the verified CI token's event_name
	// claim. It is never a metric label (PLAT-CITR-18).
	EventName    string
	AudienceKind string
	GatewayID    string
	MatchedKind  string
	MatchedID    string
	Reason       string
	// ProviderKnown reports whether Provider names an existing CIProvider.
	// It is not part of the logged fact; the metric uses it to bound the
	// provider label (see MetricsProbe).
	ProviderKnown bool
}

// Error values of an AssertionRefusal (PLAT-PSA-25). Any other Keycloak
// error code is AssertionErrorOther, so the metric label stays bounded.
const (
	AssertionErrorInvalidClient      = "invalid_client"
	AssertionErrorUnauthorizedClient = "unauthorized_client"
	AssertionErrorOther              = "other"
)

// AssertionRefusal is the refusal fact of PLAT-PSA-25: Keycloak refused the
// client assertion of a federated exchange on the account path. It is the
// operator signal for a missing or misconfigured realm identity provider,
// which the control plane does not read (PLAT-PSA-29). It never carries a
// token, an assertion, or a Keycloak error_description.
type AssertionRefusal struct {
	AccountID string
	// Audience is the requested audience: hypershell-api,
	// hypershell-sdlc-telemetry, or a gateway ID.
	Audience string
	// Error is one of the AssertionError values, the bounded label of the
	// refusal counter.
	Error string
	// KeycloakError is the Keycloak error code as answered, at most
	// maxKeycloakErrorLen bytes, for the log record.
	KeycloakError string
}

// AssertionProbe receives one fact for each refused client assertion
// (PLAT-PSA-25). The fact is in addition to the decision fact of the request.
type AssertionProbe interface {
	AssertionRefused(ctx context.Context, fact AssertionRefusal)
}

// Probe receives exactly one decision fact per broker request (UIS-OBS-03).
type Probe interface {
	Decision(ctx context.Context, fact Fact)
}

// Clock returns the current time.
type Clock func() time.Time
