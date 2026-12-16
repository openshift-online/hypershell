package serviceaccountkeycloak

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	jwt "github.com/golang-jwt/jwt/v4"
)

// Keycloak objects of a PlatformServiceAccount
// (specs/platform/platform-service-accounts.spec.md).
const (
	// ManagementScopeName is the optional realm client scope that turns a
	// client-credentials token into a management token (PLAT-PSA-07).
	ManagementScopeName = "hypershell-api-access"
	// ManagementAudience is the audience the HyperShell management API accepts.
	// The realm's own clients add it with the same custom-audience mapper.
	ManagementAudience = "hypershell-api"
	// PlatformServiceAccountRole is the only realm role a PlatformServiceAccount
	// holds (PLAT-PSA-02).
	PlatformServiceAccountRole = "gateway:creator"
	// PlatformServiceAccountClientIDPrefix prefixes the Keycloak clientId.
	PlatformServiceAccountClientIDPrefix = "hs-psa-"

	platformAdminRole = "platform:admin"

	// The platform markers are deliberately different from managedAttribute and
	// serviceAccountIDAttribute. ListManagedClients, DeleteGatewayServiceAccounts
	// and requireManagedClient select on managedAttribute, so they can never
	// list, disable, or delete a platform service-account client.
	platformManagedAttribute          = "hypershell.platform-service-account"
	platformServiceAccountIDAttribute = "hypershell.platform-service-account-id"

	scopeInTokenAttribute   = "include.in.token.scope"
	scopeOnConsentAttribute = "display.on.consent.screen"
)

// ErrInvalidPlatformSpec means the caller sent a PlatformServiceAccountSpec
// that can never be provisioned.
var ErrInvalidPlatformSpec = errors.New("invalid platform service-account specification")

// PlatformServiceAccountSpec is the desired Keycloak state for one
// PlatformServiceAccount.
type PlatformServiceAccountSpec struct {
	ClientID                   string
	DisplayName                string
	ServiceAccountID           string
	CreatorUserID              string
	ExpectedIssuer             string
	AccessTokenLifetimeSeconds int
}

// ProvisionedPlatformServiceAccount contains the identifiers that can be
// persisted and the one-time client secret that must only be returned to the
// caller.
type ProvisionedPlatformServiceAccount struct {
	ClientUUID   string
	ClientID     string
	ClientSecret string
	// Subject is the Keycloak service-account user ID (JWT sub).
	Subject string
	// Username is the Keycloak service-account username as Keycloak reports it.
	Username string
}

type kcClientScope struct {
	ID          string            `json:"id,omitempty"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Protocol    string            `json:"protocol"`
	Attributes  map[string]string `json:"attributes"`
}

type kcScopeMapper struct {
	ID             string            `json:"id,omitempty"`
	Name           string            `json:"name"`
	Protocol       string            `json:"protocol"`
	ProtocolMapper string            `json:"protocolMapper"`
	Config         map[string]string `json:"config"`
}

// managementScopeMappers returns the exact protocol mappers of the management
// scope. The service-account client has no default client scope, so every claim
// the management API needs comes from here.
func managementScopeMappers() []managedProtocolMapper {
	return []managedProtocolMapper{
		{
			// Same mapper style as the realm's own management clients
			// (hypershell-frontend, hypershell-cli, hypershell-control-plane):
			// hypershell-api is a custom audience, not a Keycloak client.
			name: "hypershell-api-audience", protocol: "openid-connect", protocolMapper: "oidc-audience-mapper",
			config: map[string]string{
				"included.custom.audience":  ManagementAudience,
				"included.client.audience":  "",
				"id.token.claim":            "false",
				"access.token.claim":        "true",
				"introspection.token.claim": "true",
			},
		},
		{
			// The API server reads realm roles from the top-level groups claim
			// (components/api-server/pkg/rbac/jwt_roles.go). The role scope
			// mapping of the scope limits the output to gateway:creator.
			name: "realm-roles", protocol: "openid-connect", protocolMapper: "oidc-usermodel-realm-role-mapper",
			config: map[string]string{
				"claim.name":                "groups",
				"multivalued":               "true",
				"jsonType.label":            "String",
				"id.token.claim":            "false",
				"access.token.claim":        "true",
				"userinfo.token.claim":      "false",
				"introspection.token.claim": "true",
			},
		},
		{
			// Keycloak 25+ takes sub from the "basic" client scope, which this
			// client does not have.
			name: "sub", protocol: "openid-connect", protocolMapper: "oidc-sub-mapper",
			config: map[string]string{
				"access.token.claim":        "true",
				"introspection.token.claim": "true",
			},
		},
		{
			name: "username", protocol: "openid-connect", protocolMapper: "oidc-usermodel-attribute-mapper",
			config: map[string]string{
				"user.attribute":            "username",
				"claim.name":                "preferred_username",
				"jsonType.label":            "String",
				"id.token.claim":            "false",
				"access.token.claim":        "true",
				"userinfo.token.claim":      "false",
				"introspection.token.claim": "true",
			},
		},
	}
}

func normalizePlatformSpec(spec PlatformServiceAccountSpec) (PlatformServiceAccountSpec, error) {
	if spec.ServiceAccountID == "" || spec.ExpectedIssuer == "" {
		return spec, fmt.Errorf("%w: service-account ID and expected issuer are required", ErrInvalidPlatformSpec)
	}
	if spec.ClientID != PlatformServiceAccountClientIDPrefix+spec.ServiceAccountID {
		return spec, fmt.Errorf("%w: client ID must be %s{service-account ID}", ErrInvalidPlatformSpec, PlatformServiceAccountClientIDPrefix)
	}
	if spec.AccessTokenLifetimeSeconds == 0 {
		spec.AccessTokenLifetimeSeconds = defaultAccessTokenLifetimeSecs
	}
	if spec.AccessTokenLifetimeSeconds < 1 || spec.AccessTokenLifetimeSeconds > 900 {
		return spec, fmt.Errorf("%w: access-token lifetime must be between 1 and 900 seconds", ErrInvalidPlatformSpec)
	}
	return spec, nil
}

// ProvisionPlatformServiceAccount creates the service-account client disabled,
// ensures the management scope, links it as an optional scope, grants
// gateway:creator, and verifies a management token before it returns the
// secret. A client left behind by an interrupted attempt for the same
// PlatformServiceAccount is adopted and gets a new secret. On any failure the
// client is deleted (new) or disabled (adopted) and no secret is returned.
func (c *Client) ProvisionPlatformServiceAccount(ctx context.Context, spec PlatformServiceAccountSpec) (_ *ProvisionedPlatformServiceAccount, err error) {
	if !c.Configured() {
		return nil, errors.New("keycloak service-account provisioner is not configured")
	}
	spec, err = normalizePlatformSpec(spec)
	if err != nil {
		return nil, err
	}

	scopeID, role, err := c.ensureManagementScope(ctx)
	if err != nil {
		return nil, fmt.Errorf("ensure management scope: %w", err)
	}
	clientUUID, adopted, err := c.createOrAdoptPlatformClient(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("create platform service-account client: %w", err)
	}
	defer func() {
		if err == nil {
			return
		}
		// The request context may be the reason for the failure; clean up anyway.
		cleanupCtx := context.WithoutCancel(ctx)
		var cleanupErr error
		if adopted {
			cleanupErr = c.setEnabled(cleanupCtx, clientUUID, false)
		} else {
			cleanupErr = c.deleteClient(cleanupCtx, clientUUID)
		}
		if cleanupErr != nil && !errors.Is(cleanupErr, ErrNotFound) {
			err = fmt.Errorf("%w; cleanup of the partial client also failed: %w", err, cleanupErr)
		}
	}()

	subject, username, err := c.serviceAccountUser(ctx, clientUUID)
	if err != nil {
		return nil, fmt.Errorf("resolve service-account user: %w", err)
	}
	if err := c.linkOptionalScope(ctx, clientUUID, scopeID); err != nil {
		return nil, fmt.Errorf("link management scope: %w", err)
	}
	if err := c.replacePlatformUserRoles(ctx, subject, role); err != nil {
		return nil, fmt.Errorf("set service-account realm roles: %w", err)
	}
	var secret string
	if adopted {
		// The earlier secret may have left the control plane. Replace it.
		secret, err = c.regenerateClientSecret(ctx, clientUUID)
	} else {
		secret, err = c.getClientSecret(ctx, clientUUID)
	}
	if err != nil {
		return nil, fmt.Errorf("obtain one-time client credential: %w", err)
	}
	if err := c.setEnabled(ctx, clientUUID, true); err != nil {
		return nil, fmt.Errorf("enable platform service-account client: %w", err)
	}
	if err := c.verifyPlatformClientCredentials(ctx, spec, secret, subject); err != nil {
		return nil, fmt.Errorf("verify platform service-account token: %w", err)
	}
	return &ProvisionedPlatformServiceAccount{
		ClientUUID: clientUUID, ClientID: spec.ClientID, ClientSecret: secret,
		Subject: subject, Username: username,
	}, nil
}

// RegeneratePlatformServiceAccountSecret makes Keycloak generate a new client
// secret and returns it. The previous secret stops working. The enabled state
// is left unchanged.
func (c *Client) RegeneratePlatformServiceAccountSecret(ctx context.Context, clientUUID, serviceAccountID string) (string, error) {
	if !c.Configured() {
		return "", errors.New("keycloak service-account provisioner is not configured")
	}
	client, err := c.requirePlatformClient(ctx, clientUUID, serviceAccountID)
	if err != nil {
		return "", err
	}
	if isImportedOrigin(client) {
		// The federated-jwt client of an imported account has no usable
		// secret, and no secret operation may run on it (PLAT-PSA-29).
		return "", ErrImportedNoSecret
	}
	secret, err := c.regenerateClientSecret(ctx, clientUUID)
	if err != nil {
		return "", fmt.Errorf("regenerate client credential: %w", err)
	}
	return secret, nil
}

// SetPlatformServiceAccountEnabled enables or disables the client. It writes
// nothing when the client already has the requested state. An empty clientUUID
// resolves the client by its clientId. For the client of an imported account it
// then removes any default client scope that Keycloak linked on the write.
func (c *Client) SetPlatformServiceAccountEnabled(ctx context.Context, clientUUID, serviceAccountID string, enabled bool) error {
	if !c.Configured() {
		return errors.New("keycloak service-account provisioner is not configured")
	}
	client, err := c.resolvePlatformClient(ctx, clientUUID, serviceAccountID)
	if err != nil {
		return err
	}
	if client.Enabled == enabled {
		return nil
	}
	if err := c.setEnabled(ctx, client.ID, enabled); err != nil {
		return err
	}
	if !isImportedOrigin(client) {
		return nil
	}
	// The enabled-state write is a full write of the client representation,
	// on which Keycloak can link a default client scope such as the built-in
	// service_account scope. The client of an imported account keeps no
	// default client scope (PLAT-PSA-29, Default client scopes). A failure
	// keeps the client and the ServiceAccount; the next reconciler pass
	// reports KeycloakClientPending and converges the links again.
	if _, err := c.removeDefaultScopeLinks(ctx, client.ID); err != nil {
		return fmt.Errorf("remove default client scopes: %w", err)
	}
	return c.requireNoDefaultScopeLinks(ctx, client.ID)
}

// DeletePlatformServiceAccount disables and deletes the client. Keycloak
// removes the service-account user with it. An empty clientUUID resolves the
// client by its clientId. A missing client is success.
func (c *Client) DeletePlatformServiceAccount(ctx context.Context, clientUUID, serviceAccountID string) error {
	if !c.Configured() {
		return errors.New("keycloak service-account provisioner is not configured")
	}
	client, err := c.resolvePlatformClient(ctx, clientUUID, serviceAccountID)
	if errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if err := c.setEnabled(ctx, client.ID, false); errors.Is(err, ErrNotFound) {
		// Deleted concurrently after the ownership check: nothing left to do.
		return nil
	} else if err != nil {
		return err
	}
	return c.deleteClient(ctx, client.ID)
}

// resolvePlatformClient finds the client by UUID or, when the UUID is empty, by
// its clientId hs-psa-{service-account ID}. The empty-UUID form lets the API
// server clean up a create that was interrupted before the UUID was saved. The
// ownership check of requirePlatformClient applies in both forms.
func (c *Client) resolvePlatformClient(ctx context.Context, clientUUID, serviceAccountID string) (*kcClient, error) {
	if serviceAccountID == "" {
		return nil, ErrNotManaged
	}
	if clientUUID == "" {
		found, err := c.clientUUID(ctx, PlatformServiceAccountClientIDPrefix+serviceAccountID)
		if err != nil {
			return nil, err
		}
		if found == "" {
			return nil, ErrNotFound
		}
		clientUUID = found
	}
	return c.requirePlatformClient(ctx, clientUUID, serviceAccountID)
}

// requirePlatformClient is the guard that stops the realm-admin credential
// from touching any client other than the platform service-account client of
// exactly this PlatformServiceAccount.
func (c *Client) requirePlatformClient(ctx context.Context, clientUUID, serviceAccountID string) (*kcClient, error) {
	if clientUUID == "" || serviceAccountID == "" {
		return nil, ErrNotManaged
	}
	client, err := c.getClient(ctx, clientUUID)
	if err != nil {
		return nil, err
	}
	if client.Attributes[platformManagedAttribute] != "true" ||
		client.Attributes[platformServiceAccountIDAttribute] != serviceAccountID ||
		client.ClientID != PlatformServiceAccountClientIDPrefix+serviceAccountID {
		return nil, ErrNotManaged
	}
	return client, nil
}

func platformClientPayload(spec PlatformServiceAccountSpec) map[string]any {
	attributes := map[string]string{
		platformManagedAttribute: "true", platformServiceAccountIDAttribute: spec.ServiceAccountID,
		accessTokenLifespanAttribute: fmt.Sprint(spec.AccessTokenLifetimeSeconds), clientRefreshTokenAttribute: "false",
		deviceGrantAttribute: "false", cibaGrantAttribute: "false",
	}
	if spec.CreatorUserID != "" {
		attributes[creatorUserIDAttribute] = spec.CreatorUserID
	}
	return map[string]any{
		"clientId": spec.ClientID, "name": spec.DisplayName, "enabled": false,
		"protocol": "openid-connect", "publicClient": false,
		"clientAuthenticatorType": "client-secret", "serviceAccountsEnabled": true,
		"standardFlowEnabled": false, "implicitFlowEnabled": false,
		"directAccessGrantsEnabled": false, "authorizationServicesEnabled": false,
		"fullScopeAllowed": false, "redirectUris": []string{}, "webOrigins": []string{},
		"attributes": attributes,
	}
}

// createOrAdoptPlatformClient creates the client disabled. When the clientId
// already exists and carries the platform markers of the same
// PlatformServiceAccount, it disables that client and restores its
// configuration instead. Any other existing client is an error.
func (c *Client) createOrAdoptPlatformClient(ctx context.Context, spec PlatformServiceAccountSpec) (clientUUID string, adopted bool, err error) {
	payload := platformClientPayload(spec)
	// No default scope: a token requested without a scope carries no audience
	// and no role. The management scope is linked as optional afterwards.
	payload["defaultClientScopes"] = []string{}
	payload["optionalClientScopes"] = []string{}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", false, fmt.Errorf("encode client: %w", err)
	}
	_, status, headers, err := c.adminRaw(ctx, http.MethodPost, fmt.Sprintf("/admin/realms/%s/clients", c.realm), body)
	if err != nil {
		return "", false, err
	}
	switch status {
	case http.StatusCreated:
		parts := strings.Split(strings.TrimRight(headers.Get("Location"), "/"), "/")
		if parts[len(parts)-1] == "" {
			return "", false, errors.New("keycloak create response omitted the client identifier")
		}
		return parts[len(parts)-1], false, nil
	case http.StatusConflict:
	default:
		return "", false, statusError("create platform service-account client", status)
	}

	existingUUID, err := c.clientUUID(ctx, spec.ClientID)
	if err != nil {
		return "", false, err
	}
	if existingUUID == "" {
		return "", false, errors.New("keycloak reported a client conflict but the client was not found")
	}
	existing, err := c.requirePlatformClient(ctx, existingUUID, spec.ServiceAccountID)
	if err != nil {
		return "", false, fmt.Errorf("existing client %s cannot be adopted: %w", spec.ClientID, err)
	}
	if isImportedOrigin(existing) {
		// No operation converts an account to the other origin (PLAT-PSA-23).
		return "", false, fmt.Errorf("existing client %s cannot be adopted: %w", spec.ClientID, ErrOriginMismatch)
	}
	// The scope lists are left out: Keycloak keeps the current links, and the
	// caller links the management scope next.
	update := platformClientPayload(spec)
	update["id"] = existingUUID
	body, err = json.Marshal(update)
	if err != nil {
		return "", false, fmt.Errorf("encode client: %w", err)
	}
	_, status, err = c.admin(ctx, http.MethodPut, fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(existingUUID)), body)
	if err != nil {
		return "", false, err
	}
	if status >= 300 {
		return "", false, statusError("restore platform service-account client", status)
	}
	return existingUUID, true, nil
}

func (c *Client) serviceAccountUser(ctx context.Context, clientUUID string) (subject, username string, err error) {
	body, status, err := c.admin(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/clients/%s/service-account-user", c.realm, url.PathEscape(clientUUID)), nil)
	if err != nil {
		return "", "", err
	}
	if status != http.StatusOK {
		return "", "", statusError("resolve service-account user", status)
	}
	var user struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	if err := json.Unmarshal(body, &user); err != nil || user.ID == "" || user.Username == "" {
		return "", "", errors.New("parse Keycloak service-account user")
	}
	return user.ID, user.Username, nil
}

func (c *Client) regenerateClientSecret(ctx context.Context, clientUUID string) (string, error) {
	body, status, err := c.admin(ctx, http.MethodPost, fmt.Sprintf("/admin/realms/%s/clients/%s/client-secret", c.realm, url.PathEscape(clientUUID)), nil)
	if err != nil {
		return "", err
	}
	if status == http.StatusNotFound {
		return "", ErrNotFound
	}
	if status != http.StatusOK {
		return "", statusError("regenerate client credential", status)
	}
	var credential struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(body, &credential); err != nil || credential.Value == "" {
		return "", errors.New("keycloak returned an empty client credential")
	}
	return credential.Value, nil
}

func (c *Client) linkOptionalScope(ctx context.Context, clientUUID, scopeID string) error {
	// Remove a default link first: a default scope would add the audience and
	// the role to every token, including one requested without a scope.
	base := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(clientUUID))
	_, status, err := c.admin(ctx, http.MethodDelete, base+"/default-client-scopes/"+url.PathEscape(scopeID), nil)
	if err != nil {
		return err
	}
	if status >= 300 && status != http.StatusNotFound {
		return statusError("unlink default client scope", status)
	}
	_, status, err = c.admin(ctx, http.MethodPut, base+"/optional-client-scopes/"+url.PathEscape(scopeID), nil)
	if err != nil {
		return err
	}
	if status >= 300 {
		return statusError("link optional client scope", status)
	}
	return nil
}

// replacePlatformUserRoles leaves the service-account user with exactly one
// role: the realm role gateway:creator. Keycloak gives a new user the realm's
// default roles, so those are removed here.
func (c *Client) replacePlatformUserRoles(ctx context.Context, subject string, role kcRole) error {
	userPath := fmt.Sprintf("/admin/realms/%s/users/%s/role-mappings", c.realm, url.PathEscape(subject))
	body, status, err := c.admin(ctx, http.MethodGet, userPath, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError("list service-account role mappings", status)
	}
	var current roleMappingSet
	if err := json.Unmarshal(body, &current); err != nil {
		return errors.New("parse service-account role mappings")
	}
	unexpected, present := splitRoles(current.RealmMappings, role.Name)
	if err := c.changeRoles(ctx, http.MethodDelete, userPath+"/realm", unexpected, "remove unexpected service-account realm roles"); err != nil {
		return err
	}
	for _, mapping := range current.ClientMappings {
		if mapping.ID == "" {
			continue
		}
		if err := c.changeRoles(ctx, http.MethodDelete, userPath+"/clients/"+url.PathEscape(mapping.ID), mapping.Mappings, "remove unexpected service-account client roles"); err != nil {
			return err
		}
	}
	if present {
		return nil
	}
	return c.changeRoles(ctx, http.MethodPost, userPath+"/realm", []kcRole{role}, "assign service-account realm role")
}

func splitRoles(roles []kcRole, keep string) (others []kcRole, present bool) {
	for _, role := range roles {
		if role.Name == keep {
			present = true
			continue
		}
		others = append(others, role)
	}
	return others, present
}

func (c *Client) changeRoles(ctx context.Context, method, path string, roles []kcRole, operation string) error {
	if len(roles) == 0 {
		return nil
	}
	payload, err := json.Marshal(roles)
	if err != nil {
		return fmt.Errorf("encode roles: %w", err)
	}
	_, status, err := c.admin(ctx, method, path, payload)
	if err != nil {
		return err
	}
	if status >= 300 {
		return statusError(operation, status)
	}
	return nil
}

// ensureManagementScope creates or converges the realm client scope
// hypershell-api-access: its attributes, its exact protocol mappers, and a role
// scope mapping for gateway:creator only. It returns the scope ID and the
// gateway:creator realm role. A converged scope gets no write.
func (c *Client) ensureManagementScope(ctx context.Context) (string, kcRole, error) {
	// This lock serializes the provisions of this client. The PSA identity
	// path has its own client and lock, so it can converge the same scope at
	// the same time; ensureClientScopeObject handles the 409 of the scope that
	// the other client created first.
	if err := c.scopeMu.Lock(ctx); err != nil {
		return "", kcRole{}, fmt.Errorf("wait for the management client scope: %w", err)
	}
	defer c.scopeMu.Unlock()

	scopeID, err := c.ensureManagementScopeObject(ctx)
	if err != nil {
		return "", kcRole{}, err
	}
	if err := c.ensureManagementScopeMappers(ctx, scopeID); err != nil {
		return "", kcRole{}, err
	}
	role, err := c.ensureManagementScopeRoles(ctx, scopeID)
	if err != nil {
		return "", kcRole{}, err
	}
	return scopeID, role, nil
}

func (c *Client) findClientScope(ctx context.Context, name string) (*kcClientScope, error) {
	body, status, err := c.admin(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/client-scopes", c.realm), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, statusError("list client scopes", status)
	}
	var scopes []kcClientScope
	if err := json.Unmarshal(body, &scopes); err != nil {
		return nil, errors.New("parse Keycloak client scopes")
	}
	for i := range scopes {
		if scopes[i].Name == name {
			return &scopes[i], nil
		}
	}
	return nil, nil
}

func (c *Client) ensureManagementScopeObject(ctx context.Context) (string, error) {
	return c.ensureClientScopeObject(ctx, kcClientScope{
		Name:        ManagementScopeName,
		Description: "HyperShell management API access for platform service accounts",
		Protocol:    "openid-connect",
		Attributes:  map[string]string{scopeInTokenAttribute: "true", scopeOnConsentAttribute: "false"},
	}, "management")
}

// ensureClientScopeObject creates the realm client scope or converges its
// protocol and attributes. A converged scope gets no write. label names the
// scope in errors.
func (c *Client) ensureClientScopeObject(ctx context.Context, desired kcClientScope, label string) (string, error) {
	existing, err := c.findClientScope(ctx, desired.Name)
	if err != nil {
		return "", err
	}
	if existing == nil {
		body, err := json.Marshal(desired)
		if err != nil {
			return "", fmt.Errorf("encode client scope: %w", err)
		}
		_, status, err := c.admin(ctx, http.MethodPost, fmt.Sprintf("/admin/realms/%s/client-scopes", c.realm), body)
		if err != nil {
			return "", err
		}
		// 409: another controller replica created it between the list and the
		// create. Read it back and converge it like any existing scope.
		if status != http.StatusCreated && status != http.StatusConflict {
			return "", statusError("create "+label+" client scope", status)
		}
		existing, err = c.findClientScope(ctx, desired.Name)
		if err != nil {
			return "", err
		}
		if existing == nil || existing.ID == "" {
			return "", errors.New(label + " client scope is missing after it was created")
		}
		if status == http.StatusCreated {
			return existing.ID, nil
		}
	}
	if existing.ID == "" {
		return "", errors.New("keycloak returned a client scope without an identifier")
	}
	converged := existing.Protocol == desired.Protocol
	for key, value := range desired.Attributes {
		if existing.Attributes[key] != value {
			converged = false
		}
	}
	if converged {
		return existing.ID, nil
	}
	desired.ID = existing.ID
	body, err := json.Marshal(desired)
	if err != nil {
		return "", fmt.Errorf("encode client scope: %w", err)
	}
	_, status, err := c.admin(ctx, http.MethodPut, fmt.Sprintf("/admin/realms/%s/client-scopes/%s", c.realm, url.PathEscape(existing.ID)), body)
	if err != nil {
		return "", err
	}
	if status >= 300 {
		return "", statusError("update "+label+" client scope", status)
	}
	return existing.ID, nil
}

func (c *Client) ensureManagementScopeMappers(ctx context.Context, scopeID string) error {
	return c.ensureScopeMappers(ctx, scopeID, managementScopeMappers(), "management")
}

// ensureScopeMappers leaves exactly the desired protocol mappers on the client
// scope. It deletes every other mapper and writes nothing when converged.
func (c *Client) ensureScopeMappers(ctx context.Context, scopeID string, desired []managedProtocolMapper, label string) error {
	path := fmt.Sprintf("/admin/realms/%s/client-scopes/%s/protocol-mappers/models", c.realm, url.PathEscape(scopeID))
	body, status, err := c.admin(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError("list "+label+" scope protocol mappers", status)
	}
	var current []kcScopeMapper
	if err := json.Unmarshal(body, &current); err != nil {
		return errors.New("parse " + label + " scope protocol mappers")
	}
	wanted := make(map[string]managedProtocolMapper, len(desired))
	for _, mapper := range desired {
		wanted[mapper.name] = mapper
	}
	live := make(map[string]kcScopeMapper, len(current))
	for _, mapper := range current {
		if _, ok := wanted[mapper.Name]; !ok {
			// Any extra mapper can inject an audience or a role claim.
			_, deleteStatus, deleteErr := c.admin(ctx, http.MethodDelete, path+"/"+url.PathEscape(mapper.ID), nil)
			if deleteErr != nil {
				return deleteErr
			}
			if deleteStatus >= 300 && deleteStatus != http.StatusNotFound {
				return statusError("remove unexpected "+label+" scope protocol mapper", deleteStatus)
			}
			continue
		}
		live[mapper.Name] = mapper
	}
	for _, want := range desired {
		representation := kcScopeMapper{Name: want.name, Protocol: want.protocol, ProtocolMapper: want.protocolMapper, Config: want.config}
		found, exists := live[want.name]
		if exists && scopeMapperConverged(found, want) {
			continue
		}
		method, target, operation := http.MethodPost, path, "create "+label+" scope protocol mapper"
		if exists {
			representation.ID = found.ID
			method, target, operation = http.MethodPut, path+"/"+url.PathEscape(found.ID), "update "+label+" scope protocol mapper"
		}
		payload, err := json.Marshal(representation)
		if err != nil {
			return fmt.Errorf("encode protocol mapper: %w", err)
		}
		_, writeStatus, writeErr := c.admin(ctx, method, target, payload)
		if writeErr != nil {
			return writeErr
		}
		if writeStatus >= 300 {
			return statusError(operation, writeStatus)
		}
	}
	return nil
}

func scopeMapperConverged(live kcScopeMapper, want managedProtocolMapper) bool {
	if live.Protocol != want.protocol || live.ProtocolMapper != want.protocolMapper {
		return false
	}
	// A missing key reads as the empty string, so an omitted required value
	// fails closed to repair.
	for key, value := range want.config {
		if live.Config[key] != value {
			return false
		}
	}
	return true
}

// ensureManagementScopeRoles leaves gateway:creator as the only role of the
// scope and returns that role. The provisioner client has manage-clients and
// manage-users but not view-realm, so it may not read a realm role by name.
// The role comes from the scope's own mappings, from the roles Keycloak
// offers for the scope, or from the provisioner's own service-account user.
// Keycloak without the v1 fine-grained admin permissions (RHBK 26.6) offers
// that client no roles for the scope, so the last source is needed there.
func (c *Client) ensureManagementScopeRoles(ctx context.Context, scopeID string) (kcRole, error) {
	path := fmt.Sprintf("/admin/realms/%s/client-scopes/%s/scope-mappings", c.realm, url.PathEscape(scopeID))
	body, status, err := c.admin(ctx, http.MethodGet, path, nil)
	if err != nil {
		return kcRole{}, err
	}
	if status != http.StatusOK {
		return kcRole{}, statusError("list management scope role mappings", status)
	}
	var current roleMappingSet
	if err := json.Unmarshal(body, &current); err != nil {
		return kcRole{}, errors.New("parse management scope role mappings")
	}
	// Any other role here, platform:admin above all, could reach a token.
	unexpected, present := splitRoles(current.RealmMappings, PlatformServiceAccountRole)
	if err := c.changeRoles(ctx, http.MethodDelete, path+"/realm", unexpected, "remove unexpected management scope realm roles"); err != nil {
		return kcRole{}, err
	}
	for _, mapping := range current.ClientMappings {
		if mapping.ID == "" {
			continue
		}
		if err := c.changeRoles(ctx, http.MethodDelete, path+"/clients/"+url.PathEscape(mapping.ID), mapping.Mappings, "remove unexpected management scope client roles"); err != nil {
			return kcRole{}, err
		}
	}
	if present {
		for _, role := range current.RealmMappings {
			if role.Name == PlatformServiceAccountRole && role.ID != "" {
				return role, nil
			}
		}
		return kcRole{}, fmt.Errorf("parse realm role %s", PlatformServiceAccountRole)
	}
	body, status, err = c.admin(ctx, http.MethodGet, path+"/realm/available", nil)
	if err != nil {
		return kcRole{}, err
	}
	if status != http.StatusOK {
		return kcRole{}, statusError("list realm roles available to the management scope", status)
	}
	var available []kcRole
	if err := json.Unmarshal(body, &available); err != nil {
		return kcRole{}, errors.New("parse realm roles available to the management scope")
	}
	role, found := findRole(available, PlatformServiceAccountRole)
	if !found {
		role, found, err = c.ownRealmRole(ctx, PlatformServiceAccountRole)
		if err != nil {
			return kcRole{}, err
		}
	}
	if !found {
		return kcRole{}, fmt.Errorf("realm role %s is neither offered for the management scope nor held by the provisioner client %s in realm %s", PlatformServiceAccountRole, c.clientID, c.realm)
	}
	if err := c.changeRoles(ctx, http.MethodPost, path+"/realm", []kcRole{role}, "assign management scope realm role"); err != nil {
		return kcRole{}, err
	}
	return role, nil
}

func findRole(roles []kcRole, name string) (kcRole, bool) {
	for _, role := range roles {
		if role.Name == name && role.ID != "" {
			return role, true
		}
	}
	return kcRole{}, false
}

// ownRealmRole finds a realm role among the direct realm roles of the
// provisioner client's own service-account user. view-users is enough for
// this read, so it works where the client may not read realm roles.
func (c *Client) ownRealmRole(ctx context.Context, name string) (kcRole, bool, error) {
	ownUUID, err := c.clientUUID(ctx, c.clientID)
	if err != nil {
		return kcRole{}, false, err
	}
	if ownUUID == "" {
		return kcRole{}, false, nil
	}
	subject, err := c.serviceAccountUserID(ctx, ownUUID)
	if err != nil {
		return kcRole{}, false, err
	}
	body, status, err := c.admin(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/users/%s/role-mappings/realm", c.realm, url.PathEscape(subject)), nil)
	if err != nil {
		return kcRole{}, false, err
	}
	if status != http.StatusOK {
		return kcRole{}, false, statusError("list provisioner realm roles", status)
	}
	var roles []kcRole
	if err := json.Unmarshal(body, &roles); err != nil {
		return kcRole{}, false, errors.New("parse provisioner realm roles")
	}
	role, found := findRole(roles, name)
	return role, found, nil
}

type platformGrant struct {
	claims       jwt.MapClaims
	expiresIn    int64
	refreshToken bool
}

func (c *Client) platformClientCredentialsGrant(ctx context.Context, clientID, secret, scope string) (*platformGrant, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {secret}}
	if scope != "" {
		form.Set("scope", scope)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.issuer()+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errors.New("build token verification request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("call token verification endpoint")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError("token verification endpoint", resp.StatusCode)
	}
	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil || result.AccessToken == "" {
		return nil, errors.New("parse token verification response")
	}
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(result.AccessToken, claims); err != nil {
		return nil, errors.New("parse service-account access token")
	}
	return &platformGrant{claims: claims, expiresIn: result.ExpiresIn, refreshToken: result.RefreshToken != ""}, nil
}

// tokenRealmRoles returns every realm role the token carries in any claim the
// API server reads (roles, groups, realm_access.roles), with the same leading
// slash normalization.
func tokenRealmRoles(claims jwt.MapClaims) []string {
	var roles []string
	for _, path := range []string{"roles", "groups", "realm_access.roles"} {
		for _, role := range stringSliceClaimAtPath(claims, path) {
			roles = append(roles, strings.TrimPrefix(role, "/"))
		}
	}
	return roles
}

// verifyPlatformClientCredentials proves the two token shapes of PLAT-PSA-07
// with the real secret: a management token for the management API only, and a
// token without a scope that carries no management audience and no role.
func (c *Client) verifyPlatformClientCredentials(ctx context.Context, spec PlatformServiceAccountSpec, secret, subject string) error {
	management, err := c.platformClientCredentialsGrant(ctx, spec.ClientID, secret, ManagementScopeName)
	if err != nil {
		return err
	}
	if management.refreshToken {
		return errors.New("client-credentials grant unexpectedly returned a refresh token")
	}
	claims := management.claims
	if stringClaim(claims, "iss") != spec.ExpectedIssuer {
		return errors.New("management token issuer does not match")
	}
	if stringClaim(claims, "sub") != subject {
		return errors.New("management token subject does not match the service-account user")
	}
	if azp := stringClaim(claims, "azp"); azp != "" && azp != spec.ClientID {
		return errors.New("management token authorized party does not match")
	}
	if !equalStrings(audienceClaim(claims["aud"]), []string{ManagementAudience}) {
		return fmt.Errorf("management token audience must be exactly %s", ManagementAudience)
	}
	roles := tokenRealmRoles(claims)
	hasCreator := false
	for _, role := range roles {
		switch role {
		case PlatformServiceAccountRole:
			hasCreator = true
		case platformAdminRole:
			return fmt.Errorf("management token carries the forbidden realm role %s", platformAdminRole)
		default:
			return fmt.Errorf("management token carries the unexpected realm role %q", role)
		}
	}
	if !hasCreator {
		return fmt.Errorf("management token does not carry the realm role %s", PlatformServiceAccountRole)
	}
	iat, iatOK := numberClaim(claims["iat"])
	exp, expOK := numberClaim(claims["exp"])
	want := int64(spec.AccessTokenLifetimeSeconds)
	lifetime := exp - iat
	if !iatOK || !expOK || lifetime < want-5 || lifetime > want+5 || management.expiresIn < want-5 || management.expiresIn > want+5 {
		return errors.New("management token lifetime does not match")
	}

	unscoped, err := c.platformClientCredentialsGrant(ctx, spec.ClientID, secret, "")
	if err != nil {
		return err
	}
	for _, audience := range audienceClaim(unscoped.claims["aud"]) {
		if audience == ManagementAudience {
			return errors.New("token requested without a scope carries the management audience")
		}
	}
	if roles := tokenRealmRoles(unscoped.claims); len(roles) > 0 {
		return fmt.Errorf("token requested without a scope carries realm roles %q", roles)
	}
	return nil
}
