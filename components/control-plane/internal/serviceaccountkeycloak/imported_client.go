package serviceaccountkeycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
)

// Keycloak client of an imported PlatformServiceAccount
// (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-29).

var _ ImportedIdentityKeycloak = (*Client)(nil)

const (
	// The federated-jwt authenticator selects the client by the identity
	// provider alias and the assertion subject (outside-prober.spec.md).
	jwtCredentialIssuerAttribute = "jwt.credential.issuer"
	jwtCredentialSubAttribute    = "jwt.credential.sub"

	telemetryAudienceMapperName = "hypershell-sdlc-telemetry-audience"
)

// adminWriteRecorder counts the Keycloak administrator writes of one call, so
// that ConvergeImportedClient can report whether it changed anything.
type adminWriteRecorderKey struct{}

func withAdminWriteRecorder(ctx context.Context) (context.Context, *atomic.Int64) {
	counter := &atomic.Int64{}
	return context.WithValue(ctx, adminWriteRecorderKey{}, counter), counter
}

func recordAdminWrite(ctx context.Context) {
	if counter, ok := ctx.Value(adminWriteRecorderKey{}).(*atomic.Int64); ok {
		counter.Add(1)
	}
}

func isImportedOrigin(client *kcClient) bool {
	return client != nil && client.Attributes[ImportedOriginAttribute] == ImportedOriginValue
}

// telemetryScopeMappers returns the exact two protocol mappers of the telemetry
// scope: the custom audience and the subject mapper of the management scope.
// No role mapper: a telemetry token carries no role.
func telemetryScopeMappers() []managedProtocolMapper {
	mappers := []managedProtocolMapper{{
		name: telemetryAudienceMapperName, protocol: "openid-connect", protocolMapper: "oidc-audience-mapper",
		config: map[string]string{
			"included.custom.audience":  TelemetryAudience,
			"included.client.audience":  "",
			"id.token.claim":            "false",
			"access.token.claim":        "true",
			"introspection.token.claim": "true",
		},
	}}
	for _, mapper := range managementScopeMappers() {
		if mapper.protocolMapper == "oidc-sub-mapper" {
			mappers = append(mappers, mapper)
		}
	}
	return mappers
}

// identityProviderRefusal reports whether a 400 Bad Request body of a client
// write names the kubernetes identity provider or the jwt.credential.issuer
// attribute (PLAT-PSA-29). The body is matched as text, so that a change of the
// JSON error field names keeps working. Keycloak 26.7 does not validate the
// issuer alias when it stores a federated-jwt client, so there a missing
// provider fails closed at the first federated exchange instead; this branch
// keeps a Keycloak that refuses the write on the defined outcome.
func identityProviderRefusal(status int, body []byte) bool {
	if status != http.StatusBadRequest {
		return false
	}
	text := strings.ToLower(string(body))
	if strings.Contains(text, jwtCredentialIssuerAttribute) {
		return true
	}
	if !strings.Contains(text, KubernetesIdentityProviderAlias) {
		return false
	}
	for _, name := range []string{"identity provider", "identity-provider", "identityprovider"} {
		if strings.Contains(text, name) {
			return true
		}
	}
	return false
}

// EnsureTelemetryScope creates or converges the realm client scope
// hypershell-sdlc-telemetry. A converged scope gets no write.
func (c *Client) EnsureTelemetryScope(ctx context.Context) error {
	if !c.Configured() {
		return errors.New("keycloak service-account provisioner is not configured")
	}
	_, err := c.ensureTelemetryScope(ctx)
	return err
}

func (c *Client) ensureTelemetryScope(ctx context.Context) (string, error) {
	if err := c.scopeMu.Lock(ctx); err != nil {
		return "", fmt.Errorf("wait for the telemetry client scope: %w", err)
	}
	defer c.scopeMu.Unlock()

	scopeID, err := c.ensureClientScopeObject(ctx, kcClientScope{
		Name:        TelemetryScopeName,
		Description: "HyperShell SDLC telemetry audience for imported platform service accounts",
		Protocol:    "openid-connect",
		// The same values as the management scope (PLAT-PSA-29).
		Attributes: map[string]string{scopeInTokenAttribute: "true", scopeOnConsentAttribute: "false"},
	}, "telemetry")
	if err != nil {
		return "", fmt.Errorf("ensure telemetry client scope: %w", err)
	}
	if err := c.ensureScopeMappers(ctx, scopeID, telemetryScopeMappers(), "telemetry"); err != nil {
		return "", fmt.Errorf("ensure telemetry scope protocol mappers: %w", err)
	}
	if err := c.removeScopeRoleMappings(ctx, scopeID); err != nil {
		return "", fmt.Errorf("ensure telemetry scope has no role: %w", err)
	}
	return scopeID, nil
}

// removeScopeRoleMappings removes every realm and client role scope mapping of
// the client scope. It writes nothing when the scope has none.
func (c *Client) removeScopeRoleMappings(ctx context.Context, scopeID string) error {
	path := fmt.Sprintf("/admin/realms/%s/client-scopes/%s/scope-mappings", c.realm, url.PathEscape(scopeID))
	body, status, err := c.admin(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError("list telemetry scope role mappings", status)
	}
	var current roleMappingSet
	if err := json.Unmarshal(body, &current); err != nil {
		return errors.New("parse telemetry scope role mappings")
	}
	if err := c.changeRoles(ctx, http.MethodDelete, path+"/realm", current.RealmMappings, "remove telemetry scope realm roles"); err != nil {
		return err
	}
	for _, mapping := range current.ClientMappings {
		if mapping.ID == "" {
			continue
		}
		if err := c.changeRoles(ctx, http.MethodDelete, path+"/clients/"+url.PathEscape(mapping.ID), mapping.Mappings, "remove telemetry scope client roles"); err != nil {
			return err
		}
	}
	return nil
}

func validateImportedSpec(spec ImportedClientSpec) error {
	if spec.AccountID == "" || strings.ContainsAny(spec.AccountID, " \t\r\n/") {
		return fmt.Errorf("%w: a valid account ID is required", ErrInvalidPlatformSpec)
	}
	if !strings.HasPrefix(spec.Subject, "system:serviceaccount:") {
		return fmt.Errorf("%w: the subject must be a Kubernetes service-account subject", ErrInvalidPlatformSpec)
	}
	if spec.AccessTokenLifespanSeconds < 0 || spec.AccessTokenLifespanSeconds > MaxImportedAccessTokenLifespanSeconds {
		return fmt.Errorf("%w: the access token lifespan %d is not from 1 to %d seconds",
			ErrInvalidPlatformSpec, spec.AccessTokenLifespanSeconds, MaxImportedAccessTokenLifespanSeconds)
	}
	return nil
}

// importedAccessTokenLifespan is the access.token.lifespan of the client: the
// configured value, or the default when the spec leaves it zero.
func importedAccessTokenLifespan(spec ImportedClientSpec) int {
	if spec.AccessTokenLifespanSeconds == 0 {
		return DefaultImportedAccessTokenLifespanSeconds
	}
	return spec.AccessTokenLifespanSeconds
}

func importedClientAttributes(spec ImportedClientSpec) map[string]string {
	return map[string]string{
		platformManagedAttribute:          "true",
		platformServiceAccountIDAttribute: spec.AccountID,
		ImportedOriginAttribute:           ImportedOriginValue,
		jwtCredentialIssuerAttribute:      KubernetesIdentityProviderAlias,
		jwtCredentialSubAttribute:         spec.Subject,
		accessTokenLifespanAttribute:      strconv.Itoa(importedAccessTokenLifespan(spec)),
		clientRefreshTokenAttribute:       "false",
		deviceGrantAttribute:              "false",
		cibaGrantAttribute:                "false",
	}
}

// importedClientFields are the top-level values of the client of an imported
// account. They are the values of a REST-created client (platformClientPayload)
// with the federated-jwt authenticator.
func importedClientFields(spec ImportedClientSpec) map[string]any {
	fields := map[string]any{
		"clientId": PlatformServiceAccountClientIDPrefix + spec.AccountID, "enabled": spec.Enabled,
		"protocol": "openid-connect", "publicClient": false,
		"clientAuthenticatorType": FederatedJWTAuthenticator, "serviceAccountsEnabled": true,
		"standardFlowEnabled": false, "implicitFlowEnabled": false,
		"directAccessGrantsEnabled": false, "authorizationServicesEnabled": false,
		"fullScopeAllowed": false, "redirectUris": []string{}, "webOrigins": []string{},
	}
	if spec.DisplayName != "" {
		fields["name"] = spec.DisplayName
	}
	return fields
}

// importedClientConverged reports whether the observed client has every value
// of PLAT-PSA-29. Attributes that HyperShell does not set are ignored.
func importedClientConverged(client *kcClient, spec ImportedClientSpec) bool {
	if client.ClientID != PlatformServiceAccountClientIDPrefix+spec.AccountID ||
		client.Enabled != spec.Enabled ||
		client.Protocol != "openid-connect" ||
		client.PublicClient ||
		client.ClientAuthenticatorType != FederatedJWTAuthenticator ||
		!client.ServiceAccountsEnabled ||
		client.StandardFlowEnabled || client.ImplicitFlowEnabled ||
		client.DirectAccessGrantsEnabled || client.AuthorizationServicesEnabled ||
		client.FullScopeAllowed ||
		len(client.RedirectURIs) != 0 || len(client.WebOrigins) != 0 {
		return false
	}
	if spec.DisplayName != "" && client.Name != spec.DisplayName {
		return false
	}
	for key, value := range importedClientAttributes(spec) {
		if client.Attributes[key] != value {
			return false
		}
	}
	return true
}

// ConvergeImportedClient creates the client of an imported account or restores
// every value of PLAT-PSA-29 on it, then reads it back. It never reads,
// generates, or uses a client secret.
func (c *Client) ConvergeImportedClient(ctx context.Context, spec ImportedClientSpec) (_ *ImportedClientResult, err error) {
	if !c.Configured() {
		return nil, errors.New("keycloak service-account provisioner is not configured")
	}
	if err := validateImportedSpec(spec); err != nil {
		return nil, err
	}
	ctx, writes := withAdminWriteRecorder(ctx)
	clientID := PlatformServiceAccountClientIDPrefix + spec.AccountID
	defer func() {
		// Mark a failure after a write attempt, so that the caller reports the
		// client as pending instead of treating it as a failed read.
		if err != nil && writes.Load() > 0 && !errors.Is(err, ErrOriginMismatch) && !errors.Is(err, ErrIdentityProviderMissing) {
			err = errors.Join(ErrImportedClientWrite, err)
		}
	}()

	// The realm kubernetes identity provider is not read: a missing provider
	// shows as a refused client write (ErrIdentityProviderMissing), or fails
	// closed at the first federated exchange (PLAT-PSA-29).

	// Check the origin before any write, so that a client of the other origin
	// changes nothing.
	existing, err := c.findImportedCandidate(ctx, clientID)
	if err != nil {
		return nil, err
	}

	managementScopeID, role, err := c.ensureManagementScope(ctx)
	if err != nil {
		return nil, fmt.Errorf("ensure management scope: %w", err)
	}
	telemetryScopeID, err := c.ensureTelemetryScope(ctx)
	if err != nil {
		return nil, err
	}

	created := false
	if existing == nil {
		existing, created, err = c.createImportedClient(ctx, spec)
		if err != nil {
			return nil, err
		}
	}
	clientUUID := existing.ID
	if created {
		defer func() {
			if err == nil {
				return
			}
			if cleanupErr := c.cleanupPartialClient(ctx, clientUUID, spec.DetachedCleanup); cleanupErr != nil {
				err = fmt.Errorf("%w; cleanup of the partial client also failed: %w", err, cleanupErr)
			}
		}()
	}

	// A new client stays disabled until it is fully configured.
	writeSpec := spec
	if created {
		writeSpec.Enabled = false
	}
	clientWritten := !importedClientConverged(existing, writeSpec)
	if clientWritten {
		if err := c.restoreImportedClient(ctx, clientUUID, writeSpec); err != nil {
			return nil, fmt.Errorf("restore client %s: %w", clientID, err)
		}
	}
	scopesWritten, err := c.convergeImportedScopeLinks(ctx, clientUUID, managementScopeID, telemetryScopeID)
	if err != nil {
		return nil, fmt.Errorf("converge client scopes of %s: %w", clientID, err)
	}
	subject, username, err := c.serviceAccountUser(ctx, clientUUID)
	if err != nil {
		return nil, fmt.Errorf("resolve service-account user: %w", err)
	}
	if err := c.ensurePlatformUserRealmRole(ctx, subject, role); err != nil {
		return nil, fmt.Errorf("set service-account realm role: %w", err)
	}
	if created && spec.Enabled {
		// The enable is a full write of the client representation, so it
		// recognises an identity-provider refusal like the first write.
		if err := c.restoreImportedClient(ctx, clientUUID, spec); err != nil {
			return nil, fmt.Errorf("enable imported platform service-account client: %w", err)
		}
		// Keycloak can link a default client scope, such as the built-in
		// service_account scope, when it accepts a write of the client
		// representation with service accounts enabled. Converge the scope
		// links again after this last write (PLAT-PSA-29, Default client
		// scopes).
		written, err := c.convergeImportedScopeLinks(ctx, clientUUID, managementScopeID, telemetryScopeID)
		if err != nil {
			return nil, fmt.Errorf("converge client scopes of %s: %w", clientID, err)
		}
		scopesWritten = scopesWritten || written
	}
	if created || clientWritten || scopesWritten {
		if err := c.verifyImportedClient(ctx, clientUUID, spec, managementScopeID, telemetryScopeID); err != nil {
			return nil, err
		}
	}
	return &ImportedClientResult{
		ClientUUID: clientUUID, ClientID: clientID,
		ServiceAccountUserID: subject, Username: username,
		Created: created, Changed: writes.Load() > 0,
	}, nil
}

// errCleanupSkipped means the context was cancelled, so the partial client was
// left for the orphan collection instead of being deleted.
var errCleanupSkipped = errors.New("context cancelled; the partial client is left for orphan collection")

// cleanupPartialClient deletes a client that this call created and could not
// finish. With detached set (the provisioner path) the delete outlives a
// cancelled request context, so that no partial client stays (PLAT-PSA-03.02).
// Without it (the reconciler path) a cancelled context, for example a lost
// lease, makes no further write (PLAT-PSA-29).
func (c *Client) cleanupPartialClient(ctx context.Context, clientUUID string, detached bool) error {
	if detached {
		return c.deleteClient(context.WithoutCancel(ctx), clientUUID)
	}
	if ctx.Err() != nil {
		return errCleanupSkipped
	}
	return c.deleteClient(ctx, clientUUID)
}

// findImportedCandidate returns the client of the client ID, nil when none
// exists, and ErrOriginMismatch when it lacks the imported origin marker.
func (c *Client) findImportedCandidate(ctx context.Context, clientID string) (*kcClient, error) {
	clientUUID, err := c.clientUUID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("resolve client %s: %w", clientID, err)
	}
	if clientUUID == "" {
		return nil, nil
	}
	client, err := c.getClient(ctx, clientUUID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read client %s: %w", clientID, err)
	}
	if !isImportedOrigin(client) {
		return nil, fmt.Errorf("client %s: %w", clientID, ErrOriginMismatch)
	}
	return client, nil
}

// createImportedClient creates the client disabled, with no client scope.
// A 409 (a concurrent create) converges the existing client instead.
func (c *Client) createImportedClient(ctx context.Context, spec ImportedClientSpec) (*kcClient, bool, error) {
	payload := importedClientFields(spec)
	payload["enabled"] = false
	payload["attributes"] = importedClientAttributes(spec)
	// No default scope: Keycloak would otherwise add the realm default scopes.
	payload["defaultClientScopes"] = []string{}
	payload["optionalClientScopes"] = []string{}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, false, fmt.Errorf("encode client: %w", err)
	}
	clientID := PlatformServiceAccountClientIDPrefix + spec.AccountID
	responseBody, status, headers, err := c.adminRaw(ctx, http.MethodPost, fmt.Sprintf("/admin/realms/%s/clients", c.realm), body)
	if err != nil {
		return nil, false, fmt.Errorf("create imported platform service-account client: %w", err)
	}
	if identityProviderRefusal(status, responseBody) {
		return nil, false, fmt.Errorf("create client %s: %w", clientID, ErrIdentityProviderMissing)
	}
	switch status {
	case http.StatusCreated:
		parts := strings.Split(strings.TrimRight(headers.Get("Location"), "/"), "/")
		clientUUID := parts[len(parts)-1]
		if clientUUID == "" {
			return nil, false, errors.New("keycloak create response omitted the client identifier")
		}
		client, err := c.getClient(ctx, clientUUID)
		if err != nil {
			cleanupErr := c.cleanupPartialClient(ctx, clientUUID, spec.DetachedCleanup)
			if cleanupErr != nil {
				return nil, false, fmt.Errorf("read created client %s: %w; cleanup of the partial client also failed: %w", clientID, err, cleanupErr)
			}
			return nil, false, fmt.Errorf("read created client %s: %w", clientID, err)
		}
		return client, true, nil
	case http.StatusConflict:
		client, err := c.findImportedCandidate(ctx, clientID)
		if err != nil {
			return nil, false, err
		}
		if client == nil {
			return nil, false, errors.New("keycloak reported a client conflict but the client was not found")
		}
		return client, false, nil
	default:
		return nil, false, statusError("create imported platform service-account client", status)
	}
}

// restoreImportedClient writes every value of PLAT-PSA-29 onto the existing
// representation. Values that HyperShell does not set, including attributes
// and the client-scope links, keep their current value.
func (c *Client) restoreImportedClient(ctx context.Context, clientUUID string, spec ImportedClientSpec) error {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(clientUUID))
	body, status, err := c.admin(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	if status != http.StatusOK {
		return statusError("get imported platform service-account client", status)
	}
	var representation map[string]json.RawMessage
	if err := json.Unmarshal(body, &representation); err != nil {
		return errors.New("parse Keycloak client")
	}
	attributes := map[string]string{}
	if raw, ok := representation["attributes"]; ok && len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		if err := json.Unmarshal(raw, &attributes); err != nil {
			return errors.New("parse Keycloak client attributes")
		}
	}
	for key, value := range importedClientAttributes(spec) {
		attributes[key] = value
	}
	fields := importedClientFields(spec)
	fields["attributes"] = attributes
	for key, value := range fields {
		encoded, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("encode client field %s: %w", key, err)
		}
		representation[key] = encoded
	}
	// No client secret is written back or used (PLAT-PSA-29). Keycloak keeps
	// its stored value when the field is absent from the update.
	delete(representation, "secret")
	// The scope links are converged through their own endpoints.
	delete(representation, "defaultClientScopes")
	delete(representation, "optionalClientScopes")
	payload, err := json.Marshal(representation)
	if err != nil {
		return fmt.Errorf("encode client: %w", err)
	}
	responseBody, status, err := c.admin(ctx, http.MethodPut, path, payload)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	if identityProviderRefusal(status, responseBody) {
		return ErrIdentityProviderMissing
	}
	if status >= 300 {
		return statusError("restore imported platform service-account client", status)
	}
	return nil
}

func (c *Client) clientScopeLinks(ctx context.Context, clientUUID, kind string) ([]kcClientScope, error) {
	body, status, err := c.admin(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/clients/%s/%s-client-scopes", c.realm, url.PathEscape(clientUUID), kind), nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, statusError("list "+kind+" client scopes", status)
	}
	var scopes []kcClientScope
	if err := json.Unmarshal(body, &scopes); err != nil {
		return nil, fmt.Errorf("parse %s client scopes", kind)
	}
	return scopes, nil
}

// convergeImportedScopeLinks removes every default client scope and links the
// management and telemetry scopes as optional. Other optional scopes, such as
// the gateway scopes of PLAT-PSA-09, stay. It reports whether it wrote.
func (c *Client) convergeImportedScopeLinks(ctx context.Context, clientUUID, managementScopeID, telemetryScopeID string) (bool, error) {
	base := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(clientUUID))
	written, err := c.removeDefaultScopeLinks(ctx, clientUUID)
	if err != nil {
		return false, err
	}
	optional, err := c.clientScopeLinks(ctx, clientUUID, "optional")
	if err != nil {
		return false, err
	}
	for _, scopeID := range []string{managementScopeID, telemetryScopeID} {
		if scopeLinked(optional, scopeID) {
			continue
		}
		_, status, err := c.admin(ctx, http.MethodPut, base+"/optional-client-scopes/"+url.PathEscape(scopeID), nil)
		if err != nil {
			return false, err
		}
		if status >= 300 {
			return false, statusError("link optional client scope", status)
		}
		written = true
	}
	return written, nil
}

// removeDefaultScopeLinks unlinks every default client scope of the client. It
// removes only the link: the realm client scope stays, because other clients
// use it (PLAT-PSA-29, Default client scopes). It reports whether it wrote.
func (c *Client) removeDefaultScopeLinks(ctx context.Context, clientUUID string) (bool, error) {
	base := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(clientUUID))
	defaults, err := c.clientScopeLinks(ctx, clientUUID, "default")
	if err != nil {
		return false, err
	}
	written := false
	for _, scope := range defaults {
		if scope.ID == "" {
			return false, errors.New("keycloak returned a default client scope without an identifier")
		}
		_, status, err := c.admin(ctx, http.MethodDelete, base+"/default-client-scopes/"+url.PathEscape(scope.ID), nil)
		if err != nil {
			return false, err
		}
		if status >= 300 && status != http.StatusNotFound {
			return false, statusError("unlink default client scope", status)
		}
		written = true
	}
	return written, nil
}

// remainingDefaultScopesError names each default client scope that a client
// still has after the removal and the read-back (PLAT-PSA-29).
func remainingDefaultScopesError(scopes []kcClientScope) error {
	names := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		name := scope.Name
		if name == "" {
			name = scope.ID
		}
		names = append(names, name)
	}
	return &DefaultScopesRemainError{Names: names}
}

// DefaultScopesRemainError reports the default client scopes that remain
// linked to an imported client after the second read-back (PLAT-PSA-29,
// Default client scopes). Its message names each scope. Scope names are realm
// configuration, not secrets, so callers can surface the message in a
// condition or a response.
type DefaultScopesRemainError struct {
	Names []string
}

func (e *DefaultScopesRemainError) Error() string {
	quoted := make([]string, 0, len(e.Names))
	for _, name := range e.Names {
		quoted = append(quoted, strconv.Quote(name))
	}
	noun := "scope"
	if len(quoted) > 1 {
		noun = "scopes"
	}
	return fmt.Sprintf("imported platform service-account client still has default client %s %s", noun, strings.Join(quoted, ", "))
}

// requireNoDefaultScopeLinks reads the default client scopes of the client
// back. When one remains, it removes the default client scopes once more and
// reads them back again. It fails, naming each remaining scope, when a default
// client scope remains after that second read-back (PLAT-PSA-29, Default
// client scopes).
func (c *Client) requireNoDefaultScopeLinks(ctx context.Context, clientUUID string) error {
	defaults, err := c.clientScopeLinks(ctx, clientUUID, "default")
	if err != nil {
		return fmt.Errorf("read back client scopes: %w", err)
	}
	if len(defaults) == 0 {
		return nil
	}
	if _, err := c.removeDefaultScopeLinks(ctx, clientUUID); err != nil {
		return fmt.Errorf("remove default client scopes again: %w", err)
	}
	defaults, err = c.clientScopeLinks(ctx, clientUUID, "default")
	if err != nil {
		return fmt.Errorf("read back client scopes: %w", err)
	}
	if len(defaults) != 0 {
		return remainingDefaultScopesError(defaults)
	}
	return nil
}

func scopeLinked(scopes []kcClientScope, scopeID string) bool {
	for _, scope := range scopes {
		if scope.ID == scopeID {
			return true
		}
	}
	return false
}

// ensurePlatformUserRealmRole leaves gateway:creator as the only realm role of
// the service-account user. Client roles are the gateway roles that the
// role-binding reconciliation owns (PLAT-PSA-09), so they are not touched.
func (c *Client) ensurePlatformUserRealmRole(ctx context.Context, subject string, role kcRole) error {
	path := fmt.Sprintf("/admin/realms/%s/users/%s/role-mappings/realm", c.realm, url.PathEscape(subject))
	body, status, err := c.admin(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return statusError("list service-account realm roles", status)
	}
	var current []kcRole
	if err := json.Unmarshal(body, &current); err != nil {
		return errors.New("parse service-account realm roles")
	}
	unexpected, present := splitRoles(current, role.Name)
	if err := c.changeRoles(ctx, http.MethodDelete, path, unexpected, "remove unexpected service-account realm roles"); err != nil {
		return err
	}
	if present {
		return nil
	}
	return c.changeRoles(ctx, http.MethodPost, path, []kcRole{role}, "assign service-account realm role")
}

// verifyImportedClient reads the client and its scope links back and fails
// when they do not have the values of PLAT-PSA-29. A default client scope that
// the read-back finds is removed once more before the check fails.
func (c *Client) verifyImportedClient(ctx context.Context, clientUUID string, spec ImportedClientSpec, managementScopeID, telemetryScopeID string) error {
	client, err := c.getClient(ctx, clientUUID)
	if err != nil {
		return fmt.Errorf("read back imported platform service-account client: %w", err)
	}
	if !importedClientConverged(client, spec) {
		return errors.New("imported platform service-account client does not have the written configuration")
	}
	if err := c.requireNoDefaultScopeLinks(ctx, clientUUID); err != nil {
		return err
	}
	optional, err := c.clientScopeLinks(ctx, clientUUID, "optional")
	if err != nil {
		return fmt.Errorf("read back client scopes: %w", err)
	}
	if !scopeLinked(optional, managementScopeID) || !scopeLinked(optional, telemetryScopeID) {
		return errors.New("imported platform service-account client lacks the management or telemetry optional scope")
	}
	return nil
}

// ListImportedClients lists every client whose origin marker is imported. It
// asks Keycloak to filter by the attribute and falls back to a scan when the
// server does not allow the attribute search. The marker is checked here too.
func (c *Client) ListImportedClients(ctx context.Context) ([]ImportedClient, error) {
	if !c.Configured() {
		return nil, errors.New("keycloak service-account provisioner is not configured")
	}
	const pageSize = 100
	out := make([]ImportedClient, 0)
	query := ImportedOriginAttribute + ":" + ImportedOriginValue
	scan := false
	for first := 0; ; first += pageSize {
		params := url.Values{}
		if !scan {
			params.Set("q", query)
		}
		params.Set("first", fmt.Sprint(first))
		params.Set("max", fmt.Sprint(pageSize))
		body, status, err := c.admin(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/clients?%s", c.realm, params.Encode()), nil)
		if err != nil {
			return nil, fmt.Errorf("list imported clients: %w", err)
		}
		if !scan && first == 0 && status == http.StatusBadRequest && bytes.Contains(body, []byte("not allowed for search")) {
			slog.Warn("Keycloak refused client attribute search; scanning every realm client",
				"realm", c.realm, "option", "spi-client--jpa--searchable-attributes")
			scan = true
			first = -pageSize
			continue
		}
		if status != http.StatusOK {
			return nil, statusError("list imported clients", status)
		}
		var page []kcClient
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, errors.New("parse Keycloak client list")
		}
		for i := range page {
			client := &page[i]
			if client.Attributes == nil {
				// A representation without attributes cannot prove the origin.
				fetched, getErr := c.getClient(ctx, client.ID)
				if errors.Is(getErr, ErrNotFound) {
					continue
				}
				if getErr != nil {
					return nil, fmt.Errorf("list imported clients: %w", getErr)
				}
				client = fetched
			}
			if !isImportedOrigin(client) {
				continue
			}
			out = append(out, ImportedClient{
				UUID: client.ID, ClientID: client.ClientID,
				AccountID: client.Attributes[platformServiceAccountIDAttribute], Enabled: client.Enabled,
			})
		}
		if len(page) < pageSize {
			break
		}
	}
	return out, nil
}

// DeleteImportedClient deletes the client of the imported account and confirms
// that it is absent. An absent client is success. Shared scopes stay.
func (c *Client) DeleteImportedClient(ctx context.Context, accountID string) error {
	if !c.Configured() {
		return errors.New("keycloak service-account provisioner is not configured")
	}
	if accountID == "" {
		return fmt.Errorf("%w: account ID is required", ErrInvalidPlatformSpec)
	}
	clientID := PlatformServiceAccountClientIDPrefix + accountID
	client, err := c.findImportedCandidate(ctx, clientID)
	if err != nil {
		return err
	}
	if client == nil {
		return nil
	}
	if err := c.deleteClient(ctx, client.ID); err != nil {
		return fmt.Errorf("delete client %s: %w", clientID, err)
	}
	if _, err := c.getClient(ctx, client.ID); err == nil {
		return fmt.Errorf("client %s is still present after delete", clientID)
	} else if !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("confirm client %s is absent: %w", clientID, err)
	}
	return nil
}

// IsImportedClient reports whether the client of the account carries the
// imported origin marker. An empty clientUUID resolves the client by its
// clientId. found is false when no client exists.
func (c *Client) IsImportedClient(ctx context.Context, clientUUID, accountID string) (imported, found bool, err error) {
	if !c.Configured() {
		return false, false, errors.New("keycloak service-account provisioner is not configured")
	}
	if accountID == "" {
		return false, false, fmt.Errorf("%w: account ID is required", ErrInvalidPlatformSpec)
	}
	clientID := PlatformServiceAccountClientIDPrefix + accountID
	if clientUUID != "" {
		client, err := c.getClient(ctx, clientUUID)
		switch {
		case err == nil && client.ClientID == clientID:
			return isImportedOrigin(client), true, nil
		case err != nil && !errors.Is(err, ErrNotFound):
			return false, false, fmt.Errorf("read client %s: %w", clientID, err)
		}
		// The stored UUID is stale (the client was recreated and the new UUID
		// is not reported yet) or names another client: look the client up by
		// its client ID, so that a delete never skips a live client.
	}
	resolved, err := c.clientUUID(ctx, clientID)
	if err != nil {
		return false, false, fmt.Errorf("resolve client %s: %w", clientID, err)
	}
	if resolved == "" {
		return false, false, nil
	}
	client, err := c.getClient(ctx, resolved)
	if errors.Is(err, ErrNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("read client %s: %w", clientID, err)
	}
	if client.ClientID != clientID {
		return false, false, nil
	}
	return isImportedOrigin(client), true, nil
}
