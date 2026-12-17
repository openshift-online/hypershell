package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
)

// NewAppsClient uses the caller's verified transport for the Keycloak broker.
func NewAppsClient(server, realm, id, secret string, transport *http.Client) *Client {
	c := NewClient(server, realm, id, secret)
	c.httpClient = transport
	return c
}

// ReconcileAppRedirects only owns callback URLs on explicitly marked clients.
// The broker's existing scopes, login flow and credentials remain untouched.
func (c *Client) ReconcileAppRedirects(ctx context.Context, id, installation string, urls []string) error {
	uid, err := c.getClientUUID(ctx, id)
	if err != nil {
		return err
	}
	if uid == "" {
		return errors.New("unknown application client")
	}
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, uid)
	raw, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	var rep map[string]any
	if err = json.Unmarshal(raw, &rep); err != nil {
		return err
	}
	attrs, _ := rep["attributes"].(map[string]any)
	if attrs["hypershell.installation"] != installation || rep["publicClient"] != false || rep["clientId"] != id {
		return errors.New("application client ownership mismatch")
	}
	current := []string{}
	uris, _ := rep["redirectUris"].([]any)
	for _, uri := range uris {
		if s, ok := uri.(string); ok {
			current = append(current, s)
		}
	}
	slices.Sort(current)
	if slices.Equal(current, urls) {
		return nil
	}
	cpotel.ServiceEvent(ctx, "callback_update", 1)
	rep["redirectUris"] = urls
	delete(rep, "secret")
	body, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	_, err = c.doRequest(ctx, http.MethodPut, path, body)
	return err
}

// EnsureAppClient creates a confidential browser-only client. Existing clients
// must carry the installation ownership marker before their secret is read.
func (c *Client) EnsureAppClient(ctx context.Context, id, installation string) (string, error) {
	uid, err := c.getClientUUID(ctx, id)
	if err != nil {
		return "", err
	}
	if uid == "" {
		body, err := json.Marshal(map[string]any{"clientId": id, "protocol": "openid-connect", "enabled": true, "publicClient": false, "standardFlowEnabled": true, "directAccessGrantsEnabled": false, "serviceAccountsEnabled": false, "implicitFlowEnabled": false, "defaultClientScopes": appScopes(), "optionalClientScopes": []string{}, "redirectUris": []string{}, "attributes": map[string]string{"hypershell.installation": installation, "pkce.code.challenge.method": "S256"}})
		if err != nil {
			return "", err
		}
		if _, err = c.doRequest(ctx, http.MethodPost, "/admin/realms/"+c.realm+"/clients", body); err != nil {
			return "", err
		}
		uid, err = c.getClientUUID(ctx, id)
		if err != nil || uid == "" {
			return "", errors.New("application client not ready")
		}
	}
	scopes, err := c.ownedAppScopes(ctx, uid, id, installation)
	if err != nil {
		return "", err
	}
	if err := c.ensureAppScopes(ctx, uid, scopes); err != nil {
		return "", err
	}
	if err := c.ensureAppIdentity(ctx, uid); err != nil {
		return "", err
	}
	return c.getClientSecret(ctx, uid)
}

func (c *Client) ownedAppScopes(ctx context.Context, uid, id, installation string) ([]string, error) {
	raw, err := c.doRequest(ctx, http.MethodGet, "/admin/realms/"+c.realm+"/clients/"+uid, nil)
	if err != nil {
		return nil, err
	}
	var rep struct {
		ClientID            string `json:"clientId"`
		Attributes          map[string]string
		PublicClient        bool
		DefaultClientScopes []string
	}
	if json.Unmarshal(raw, &rep) != nil || rep.Attributes["hypershell.installation"] != installation || rep.ClientID != id || rep.PublicClient {
		return nil, errors.New("application client ownership mismatch")
	}
	return rep.DefaultClientScopes, nil
}

// Imported realms may have no default client scopes. Bind the standard
// subject and profile claims explicitly, including on already-owned clients.
func appScopes() []string { return []string{"basic", "profile", "email"} }

func (c *Client) ensureAppScopes(ctx context.Context, uid string, current []string) error {
	for _, name := range appScopes() {
		if slices.Contains(current, name) {
			continue
		}
		scope, err := c.findClientScope(ctx, name)
		if err != nil {
			return err
		}
		if scope == nil || scope.ID == "" || scope.Protocol != "openid-connect" {
			return fmt.Errorf("required OIDC scope %s unavailable", name)
		}
		path := fmt.Sprintf("/admin/realms/%s/clients/%s/default-client-scopes/%s", c.realm, uid, scope.ID)
		if _, err := c.doRequest(ctx, http.MethodPut, path, nil); err != nil {
			return fmt.Errorf("bind application scope %s: %w", name, err)
		}
	}
	return nil
}

func (c *Client) DeleteAppClient(ctx context.Context, id, installation string) error {
	uid, err := c.getClientUUID(ctx, id)
	if err != nil || uid == "" {
		return err
	}
	if _, err = c.ownedAppScopes(ctx, uid, id, installation); err != nil {
		return err
	}
	return c.deleteClientByUUID(ctx, uid)
}

// The session note identifies the IdP for this login. The directory attribute
// alone would also be present on a local login to a linked account.
func appIdentityMappers() []protocolMapper {
	return []protocolMapper{
		{Name: "hypershell-app-broker", Protocol: "openid-connect", ProtocolMapper: "oidc-usersessionmodel-note-mapper", Config: map[string]string{
			"user.session.note": "identity_provider", "claim.name": "hs_broker", "jsonType.label": "String", "id.token.claim": "true", "access.token.claim": "true"}},
		{Name: "hypershell-app-directory", Protocol: "openid-connect", ProtocolMapper: "oidc-usermodel-attribute-mapper", Config: map[string]string{
			"user.attribute": "rhatUUID", "claim.name": "hs_directory_id", "jsonType.label": "String", "id.token.claim": "true", "access.token.claim": "true"}},
	}
}

func (c *Client) ensureAppIdentity(ctx context.Context, uid string) error {
	existing, err := c.listClientProtocolMapperModels(ctx, uid)
	if err != nil {
		return err
	}
	base := fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", c.realm, uid)
	for _, desired := range appIdentityMappers() {
		method, path := http.MethodPost, base
		if prior, ok := existing[desired.Name]; ok {
			if prior.Protocol == desired.Protocol && prior.ProtocolMapper == desired.ProtocolMapper && attributesContain(prior.Config, desired.Config) {
				continue
			}
			if prior.ID == "" {
				return errors.New("missing application mapper identity")
			}
			desired.ID = prior.ID
			method, path = http.MethodPut, base+"/"+prior.ID
		}
		body, err := json.Marshal(desired)
		if err != nil {
			return err
		}
		if _, err = c.doRequest(ctx, method, path, body); err != nil {
			return fmt.Errorf("configure application mapper %s: %w", desired.Name, err)
		}
	}
	return nil
}
