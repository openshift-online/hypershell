package serviceaccountkeycloak

import (
	"context"
	"errors"
)

// Keycloak side of the per-account identity lifecycle of imported
// PlatformServiceAccounts (specs/platform/platform-service-accounts.spec.md,
// PLAT-PSA-29).
const (
	// ImportedOriginAttribute is the origin marker of the client of an
	// imported account. Only clients that carry it with ImportedOriginValue are
	// observed by the identity reconciler and can be orphans.
	ImportedOriginAttribute = "hypershell.platform-service-account-origin"
	ImportedOriginValue     = "imported"

	// TelemetryScopeName is the optional client scope that adds only the
	// hypershell-sdlc-telemetry audience and the subject (PLAT-PSA-29).
	TelemetryScopeName = "hypershell-sdlc-telemetry"
	TelemetryAudience  = "hypershell-sdlc-telemetry"

	// KubernetesIdentityProviderAlias is the realm identity provider that
	// trusts the hub cluster's service-account issuer. It is a deployment
	// prerequisite: the control plane never reads it, and only names it as the
	// jwt.credential.issuer of the client (PLAT-PSA-29).
	KubernetesIdentityProviderAlias = "kubernetes"

	// FederatedJWTAuthenticator is the Keycloak federated client authenticator.
	FederatedJWTAuthenticator = "federated-jwt"

	// DefaultImportedAccessTokenLifespanSeconds is the default
	// access.token.lifespan of the client of every imported account
	// (HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS,
	// PLAT-PSA-29). Keycloak can compute the iat and exp claims of one token
	// across a second boundary, so exp - iat can be one second more than the
	// lifespan; the default keeps such a token within the 180-second cap of the
	// CI token broker (ci-trust-ext-api.spec.md, PLAT-CITR-24).
	DefaultImportedAccessTokenLifespanSeconds = 175
	// MaxImportedAccessTokenLifespanSeconds is the largest accepted
	// access.token.lifespan of the client of an imported account: the CI token
	// broker cap (PLAT-CITR-24).
	MaxImportedAccessTokenLifespanSeconds = 180
)

var (
	// ErrIdentityProviderMissing means Keycloak refused a create or an update
	// of the client of an imported account with 400 Bad Request and an error
	// that names the kubernetes identity provider or the jwt.credential.issuer
	// attribute. The refusal is a known outcome, not a failed read
	// (PLAT-PSA-29, Kubernetes identity provider).
	ErrIdentityProviderMissing = errors.New("keycloak refused the client: the realm identity provider \"" +
		KubernetesIdentityProviderAlias + "\" (jwt.credential.issuer) is missing or invalid")
	// ErrOriginMismatch means an existing client has the other origin. No
	// operation converts an account to the other origin (PLAT-PSA-23).
	ErrOriginMismatch = errors.New("the existing client has the other platform service-account origin")
	// ErrImportedNoSecret refuses every client-secret operation on the client
	// of an imported account.
	ErrImportedNoSecret = errors.New("the client of an imported platform service account has no client secret")
	// ErrImportedClientWrite marks a ConvergeImportedClient failure after it
	// attempted a Keycloak write: the client does not match yet. A failure
	// before any write is a failed read and does not carry this error.
	ErrImportedClientWrite = errors.New("a keycloak write to the imported client failed")
)

// ImportedClientSpec is the desired Keycloak state of the client of one
// imported account.
type ImportedClientSpec struct {
	// AccountID is the PlatformServiceAccount ID in its stored letter case.
	AccountID string
	// DisplayName is the client name. It never selects an object.
	DisplayName string
	// Subject is jwt.credential.sub:
	// system:serviceaccount:<namespace>:hs-psa-<lowercase account ID>.
	Subject string
	// Enabled is false when the account is disabled.
	Enabled bool
	// ExpectedIssuer is the realm issuer that a verified token must carry.
	ExpectedIssuer string
	// AccessTokenLifespanSeconds is the access.token.lifespan of the client,
	// from 1 to MaxImportedAccessTokenLifespanSeconds inclusive. Zero means
	// DefaultImportedAccessTokenLifespanSeconds; any other value outside the
	// range is refused before any Keycloak request (PLAT-PSA-29).
	AccessTokenLifespanSeconds int
	// DetachedCleanup lets the delete of a partial client that this call
	// created outlive a cancelled context (the provisioner path). When it is
	// false, a cancelled context skips the cleanup and makes no further write:
	// the identity reconciler then leaves the partial client to the orphan
	// collection of the next leader (PLAT-PSA-29).
	DetachedCleanup bool
}

// ImportedClient is one observed client with the imported origin marker.
type ImportedClient struct {
	UUID      string
	ClientID  string
	AccountID string
	Enabled   bool
}

// ImportedClientResult is the outcome of converging one imported client.
type ImportedClientResult struct {
	ClientUUID string
	ClientID   string
	// ServiceAccountUserID is the Keycloak service-account user ID (JWT sub).
	ServiceAccountUserID string
	// Username is the Keycloak service-account username.
	Username string
	// Created is true when this call created the client.
	Created bool
	// Changed is true when this call made any Keycloak write.
	Changed bool
}

// ImportedIdentityKeycloak is the Keycloak port of the identity reconciler and
// of the provisioner for imported accounts. *Client implements it.
type ImportedIdentityKeycloak interface {
	Configured() bool
	// EnsureTelemetryScope creates or converges the telemetry client scope.
	EnsureTelemetryScope(ctx context.Context) error
	// ListImportedClients lists every client whose origin marker is imported.
	ListImportedClients(ctx context.Context) ([]ImportedClient, error)
	// ConvergeImportedClient creates the client or restores every value of
	// PLAT-PSA-29 on it, and reads it back. It makes no write when the client
	// already matches. It returns ErrOriginMismatch for a client of the same
	// client ID without the origin marker, and ErrIdentityProviderMissing when
	// Keycloak refuses the client write with an error that names the
	// kubernetes identity provider. It makes no request to an identity-provider
	// endpoint, so the administrator client needs no identity-provider role.
	ConvergeImportedClient(ctx context.Context, spec ImportedClientSpec) (*ImportedClientResult, error)
	// DeleteImportedClient deletes the client of the account and confirms it is
	// absent. A client that is already absent is success.
	DeleteImportedClient(ctx context.Context, accountID string) error
	// IsImportedClient reports whether the client of the account carries the
	// imported origin marker. found is false when no client exists.
	IsImportedClient(ctx context.Context, clientUUID, accountID string) (imported, found bool, err error)
}
