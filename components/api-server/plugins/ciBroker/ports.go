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

// Trust is the part of a CITrust the broker reads.
type Trust struct {
	ID        string
	GatewayID string
	Subject   cisubject.Subject
	IDs       cisubject.IDs
	// Realized is true when status.exchange_endpoint and status.workspace
	// are both set (PLAT-CITR-06). Readiness also needs the provider's
	// idp_alias, which the broker checks.
	Realized bool
}

// Credential is one federated credential of an account (PLAT-PSA-24).
type Credential struct {
	ID           string
	CIProviderID string
	Subject      cisubject.Subject
	IDs          cisubject.IDs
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
	Credentials   []Credential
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
	GatewayExists(ctx context.Context, gatewayID string) (bool, error)
	// UserHasGatewayRole reports whether userID holds a live per-gateway role
	// on gatewayID.
	UserHasGatewayRole(ctx context.Context, userID, gatewayID string) (bool, error)
}

// TokenResponse is a successful Keycloak token response.
type TokenResponse struct {
	AccessToken string
	ExpiresIn   int64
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
	Outcome      string
	Path         string
	Provider     string
	Repository   string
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

// Probe receives exactly one decision fact per broker request (UIS-OBS-03).
type Probe interface {
	Decision(ctx context.Context, fact Fact)
}

// Clock returns the current time.
type Clock func() time.Time
