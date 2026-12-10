package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
)

// The gateway scope gives a PlatformServiceAccount a token for exactly one
// gateway (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-07 and
// PLAT-PSA-09). It is an optional client scope of the service-account client.
// A Client Credentials grant that asks for it gets the gateway audience and the
// account's roles on that gateway. A grant that does not ask for it gets
// neither.
const (
	gatewayScopePrefix                = "hs-gw-"
	platformServiceAccountUserPrefix  = "service-account-hs-psa-"
	platformServiceAccountClientIDPfx = "hs-psa-"
	gatewayScopeManagedAttribute      = "hypershell.managed"
	gatewayScopeGatewayAttribute      = "hypershell.gateway-client-id"
)

// gatewayScopeRoles are the only roles a gateway token may carry.
var gatewayScopeRoles = []string{"openshell-admin", "openshell-user"}

// GatewayScopeName returns the name of the gateway scope for the gateway whose
// Keycloak client ID is gatewayClientID.
func GatewayScopeName(gatewayClientID string) string {
	return gatewayScopePrefix + gatewayClientID
}

// IsPlatformServiceAccountUsername reports whether username is the Keycloak
// service-account user of a PlatformServiceAccount.
func IsPlatformServiceAccountUsername(username string) bool {
	return strings.HasPrefix(strings.ToLower(username), platformServiceAccountUserPrefix)
}

type clientScope struct {
	ID          string            `json:"id,omitempty"`
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Protocol    string            `json:"protocol"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

type scopeRoleMappings struct {
	RealmMappings  []keycloakRole `json:"realmMappings"`
	ClientMappings map[string]struct {
		ID       string         `json:"id"`
		Mappings []keycloakRole `json:"mappings"`
	} `json:"clientMappings"`
}

func desiredGatewayScope(gatewayClientID string) clientScope {
	return clientScope{
		Name:        GatewayScopeName(gatewayClientID),
		Description: "HyperShell: gateway token for platform service accounts",
		Protocol:    "openid-connect",
		Attributes: map[string]string{
			"include.in.token.scope":     "false",
			"display.on.consent.screen":  "false",
			gatewayScopeManagedAttribute: "true",
			gatewayScopeGatewayAttribute: gatewayClientID,
		},
	}
}

// LinkGatewayScope makes the gateway scope exist and match its desired state,
// then links it to the service-account client of username as an optional
// client scope. It is idempotent.
func (c *Client) LinkGatewayScope(ctx context.Context, gatewayClientID, username string) error {
	gatewayUUID, err := c.getClientUUID(ctx, gatewayClientID)
	if err != nil {
		return fmt.Errorf("get client UUID for %s: %w", gatewayClientID, err)
	}
	if gatewayUUID == "" {
		return &ClientNotFoundError{ClientID: gatewayClientID}
	}
	scopeID, err := c.ensureGatewayScope(ctx, gatewayClientID, gatewayUUID)
	if err != nil {
		return fmt.Errorf("ensure gateway scope for %s: %w", gatewayClientID, err)
	}
	accountUUID, err := c.platformServiceAccountClientUUID(ctx, username)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/optional-client-scopes/%s", c.realm, accountUUID, scopeID)
	if _, err := c.doRequest(ctx, http.MethodPut, path, nil); err != nil {
		return fmt.Errorf("link gateway scope of %s to %s: %w", gatewayClientID, username, err)
	}
	slog.InfoContext(ctx, "Linked gateway scope to platform service account", "gateway_client_id", gatewayClientID, "username", username)
	return nil
}

// UnlinkGatewayScope removes the gateway scope from the service-account client
// of username. A missing scope, user or client is success.
func (c *Client) UnlinkGatewayScope(ctx context.Context, gatewayClientID, username string) error {
	scope, err := c.findClientScope(ctx, GatewayScopeName(gatewayClientID))
	if err != nil {
		return err
	}
	if scope == nil {
		return nil
	}
	accountUUID, err := c.platformServiceAccountClientUUID(ctx, username)
	if err != nil {
		var noUser *UserNotFoundError
		var noClient *ClientNotFoundError
		if errors.As(err, &noUser) || errors.As(err, &noClient) {
			return nil
		}
		return err
	}
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/optional-client-scopes/%s", c.realm, accountUUID, scope.ID)
	if err := c.deleteIgnoringNotFound(ctx, path); err != nil {
		return fmt.Errorf("unlink gateway scope of %s from %s: %w", gatewayClientID, username, err)
	}
	slog.InfoContext(ctx, "Unlinked gateway scope from platform service account", "gateway_client_id", gatewayClientID, "username", username)
	return nil
}

// DeleteGatewayScope deletes the gateway scope of a gateway. A missing scope is
// success. Keycloak removes the links to service-account clients with it.
func (c *Client) DeleteGatewayScope(ctx context.Context, gatewayClientID string) error {
	scope, err := c.findClientScope(ctx, GatewayScopeName(gatewayClientID))
	if err != nil {
		return err
	}
	if scope == nil {
		return nil
	}
	if scope.Attributes[gatewayScopeManagedAttribute] != "true" {
		return fmt.Errorf("client scope %s is not managed by HyperShell; refusing to delete it", scope.Name)
	}
	if err := c.deleteIgnoringNotFound(ctx, fmt.Sprintf("/admin/realms/%s/client-scopes/%s", c.realm, scope.ID)); err != nil {
		return fmt.Errorf("delete gateway scope %s: %w", scope.Name, err)
	}
	slog.InfoContext(ctx, "Deleted gateway scope", "gateway_client_id", gatewayClientID)
	return nil
}

func (c *Client) deleteIgnoringNotFound(ctx context.Context, path string) error {
	resp, err := c.doRequestRaw(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode < 300 {
		return nil
	}
	return fmt.Errorf("keycloak DELETE %s returned %d", path, resp.StatusCode)
}

// platformServiceAccountClientUUID returns the UUID of the service-account
// client behind username. It refuses any client that is not a
// PlatformServiceAccount client.
func (c *Client) platformServiceAccountClientUUID(ctx context.Context, username string) (string, error) {
	if !IsPlatformServiceAccountUsername(username) {
		return "", fmt.Errorf("user %s is not a platform service account", username)
	}
	userUUID, err := c.getUserUUID(ctx, username)
	if err != nil {
		return "", fmt.Errorf("get user UUID for %s: %w", username, err)
	}
	// Keycloak names the user "service-account-" + the client ID in lower case,
	// and the user record does not name its client. So search the clients
	// without regard to case, then confirm the match through the client's own
	// service-account user.
	wanted := strings.TrimPrefix(strings.ToLower(username), "service-account-")
	path := fmt.Sprintf("/admin/realms/%s/clients?clientId=%s&search=true", c.realm, url.QueryEscape(wanted))
	body, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", fmt.Errorf("search service-account client of %s: %w", username, err)
	}
	var clients []keycloakClient
	if err := json.Unmarshal(body, &clients); err != nil {
		return "", fmt.Errorf("parse client list: %w", err)
	}
	for _, candidate := range clients {
		if strings.ToLower(candidate.ClientID) != wanted || !strings.HasPrefix(candidate.ClientID, platformServiceAccountClientIDPfx) {
			continue
		}
		body, err := c.doRequest(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/clients/%s/service-account-user", c.realm, candidate.ID), nil)
		if err != nil {
			return "", fmt.Errorf("get service-account user of %s: %w", candidate.ClientID, err)
		}
		var owner keycloakUser
		if err := json.Unmarshal(body, &owner); err != nil {
			return "", fmt.Errorf("parse service-account user of %s: %w", candidate.ClientID, err)
		}
		if owner.ID == userUUID {
			return candidate.ID, nil
		}
	}
	return "", &ClientNotFoundError{ClientID: wanted}
}

func (c *Client) findClientScope(ctx context.Context, name string) (*clientScope, error) {
	body, err := c.doRequest(ctx, http.MethodGet, fmt.Sprintf("/admin/realms/%s/client-scopes", c.realm), nil)
	if err != nil {
		return nil, fmt.Errorf("list client scopes: %w", err)
	}
	var scopes []clientScope
	if err := json.Unmarshal(body, &scopes); err != nil {
		return nil, fmt.Errorf("parse client scopes: %w", err)
	}
	for i := range scopes {
		if scopes[i].Name == name {
			return &scopes[i], nil
		}
	}
	return nil, nil
}

// ensureGatewayScope creates or converges the scope object, its protocol
// mappers and its role scope mappings, and returns the scope ID.
func (c *Client) ensureGatewayScope(ctx context.Context, gatewayClientID, gatewayUUID string) (string, error) {
	desired := desiredGatewayScope(gatewayClientID)
	scope, err := c.findClientScope(ctx, desired.Name)
	if err != nil {
		return "", err
	}
	if scope == nil {
		body, _ := json.Marshal(desired)
		resp, err := c.doRequestRaw(ctx, http.MethodPost, fmt.Sprintf("/admin/realms/%s/client-scopes", c.realm), body)
		if err != nil {
			return "", fmt.Errorf("create client scope: %w", err)
		}
		_ = resp.Body.Close()
		// 409 means another reconcile created it at the same time.
		if resp.StatusCode >= 300 && resp.StatusCode != http.StatusConflict {
			return "", fmt.Errorf("create client scope %s returned %d", desired.Name, resp.StatusCode)
		}
		if scope, err = c.findClientScope(ctx, desired.Name); err != nil {
			return "", err
		}
		if scope == nil {
			return "", fmt.Errorf("client scope %s not found after create", desired.Name)
		}
	}
	if scope.Protocol != desired.Protocol || scope.Description != desired.Description || !attributesContain(scope.Attributes, desired.Attributes) {
		if scope.Attributes[gatewayScopeManagedAttribute] != "true" {
			return "", fmt.Errorf("client scope %s exists and is not managed by HyperShell", desired.Name)
		}
		desired.ID = scope.ID
		body, _ := json.Marshal(desired)
		if _, err := c.doRequest(ctx, http.MethodPut, fmt.Sprintf("/admin/realms/%s/client-scopes/%s", c.realm, scope.ID), body); err != nil {
			return "", fmt.Errorf("update client scope %s: %w", desired.Name, err)
		}
	}
	if err := c.ensureGatewayScopeMappers(ctx, scope.ID, gatewayClientID); err != nil {
		return "", err
	}
	if err := c.ensureGatewayScopeRoles(ctx, scope.ID, gatewayUUID); err != nil {
		return "", err
	}
	return scope.ID, nil
}

func attributesContain(current, desired map[string]string) bool {
	for key, value := range desired {
		if current[key] != value {
			return false
		}
	}
	return true
}

// ensureGatewayScopeMappers leaves exactly the gateway token mappers on the
// scope: the gateway audience, the subject, and the gateway client roles.
func (c *Client) ensureGatewayScopeMappers(ctx context.Context, scopeID, gatewayClientID string) error {
	base := fmt.Sprintf("/admin/realms/%s/client-scopes/%s/protocol-mappers/models", c.realm, scopeID)
	body, err := c.doRequest(ctx, http.MethodGet, base, nil)
	if err != nil {
		return fmt.Errorf("list gateway scope mappers: %w", err)
	}
	var current []protocolMapper
	if err := json.Unmarshal(body, &current); err != nil {
		return fmt.Errorf("parse gateway scope mappers: %w", err)
	}
	desired := make(map[string]protocolMapper)
	for _, mapper := range desiredGatewayProtocolMappers(gatewayClientID) {
		desired[mapper.Name] = mapper
	}
	for _, mapper := range current {
		want, ok := desired[mapper.Name]
		if !ok {
			if err := c.deleteIgnoringNotFound(ctx, base+"/"+url.PathEscape(mapper.ID)); err != nil {
				return fmt.Errorf("delete unexpected gateway scope mapper %s: %w", mapper.Name, err)
			}
			continue
		}
		delete(desired, mapper.Name)
		if mapper.Protocol == want.Protocol && mapper.ProtocolMapper == want.ProtocolMapper && maps.Equal(mapper.Config, want.Config) {
			continue
		}
		want.ID = mapper.ID
		payload, _ := json.Marshal(want)
		if _, err := c.doRequest(ctx, http.MethodPut, base+"/"+url.PathEscape(mapper.ID), payload); err != nil {
			return fmt.Errorf("update gateway scope mapper %s: %w", mapper.Name, err)
		}
	}
	for _, mapper := range desiredGatewayProtocolMappers(gatewayClientID) {
		if _, missing := desired[mapper.Name]; !missing {
			continue
		}
		payload, _ := json.Marshal(mapper)
		if _, err := c.doRequest(ctx, http.MethodPost, base, payload); err != nil {
			return fmt.Errorf("create gateway scope mapper %s: %w", mapper.Name, err)
		}
	}
	return nil
}

// ensureGatewayScopeRoles leaves exactly the two gateway client roles in the
// role scope mappings. Any other role could reach a gateway token.
func (c *Client) ensureGatewayScopeRoles(ctx context.Context, scopeID, gatewayUUID string) error {
	base := fmt.Sprintf("/admin/realms/%s/client-scopes/%s/scope-mappings", c.realm, scopeID)
	body, err := c.doRequest(ctx, http.MethodGet, base, nil)
	if err != nil {
		return fmt.Errorf("list gateway scope role mappings: %w", err)
	}
	var current scopeRoleMappings
	if err := json.Unmarshal(body, &current); err != nil {
		return fmt.Errorf("parse gateway scope role mappings: %w", err)
	}
	if len(current.RealmMappings) > 0 {
		payload, _ := json.Marshal(current.RealmMappings)
		if _, err := c.doRequest(ctx, http.MethodDelete, base+"/realm", payload); err != nil {
			return fmt.Errorf("remove realm roles from gateway scope: %w", err)
		}
	}
	present := make(map[string]bool)
	for _, mapping := range current.ClientMappings {
		var unexpected []keycloakRole
		for _, role := range mapping.Mappings {
			if mapping.ID == gatewayUUID && isGatewayScopeRole(role.Name) {
				present[role.Name] = true
				continue
			}
			unexpected = append(unexpected, role)
		}
		if len(unexpected) == 0 || mapping.ID == "" {
			continue
		}
		payload, _ := json.Marshal(unexpected)
		if _, err := c.doRequest(ctx, http.MethodDelete, base+"/clients/"+url.PathEscape(mapping.ID), payload); err != nil {
			return fmt.Errorf("remove unexpected client roles from gateway scope: %w", err)
		}
	}
	var missing []keycloakRole
	for _, name := range gatewayScopeRoles {
		if present[name] {
			continue
		}
		roleUUID, err := c.getClientRoleUUID(ctx, gatewayUUID, name)
		if err != nil {
			return fmt.Errorf("get role UUID for %s: %w", name, err)
		}
		missing = append(missing, keycloakRole{ID: roleUUID, Name: name})
	}
	if len(missing) == 0 {
		return nil
	}
	payload, _ := json.Marshal(missing)
	if _, err := c.doRequest(ctx, http.MethodPost, base+"/clients/"+url.PathEscape(gatewayUUID), payload); err != nil {
		return fmt.Errorf("add gateway client roles to gateway scope: %w", err)
	}
	return nil
}

func isGatewayScopeRole(name string) bool {
	for _, role := range gatewayScopeRoles {
		if role == name {
			return true
		}
	}
	return false
}
