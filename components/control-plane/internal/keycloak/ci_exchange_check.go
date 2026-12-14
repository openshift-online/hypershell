package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
)

// clientsPageSize is the page size for listing realm clients.
const clientsPageSize = 100

// maxAggregateDepth bounds the walk through aggregate policies, so a policy
// cycle cannot loop.
const maxAggregateDepth = 5

// CIExchangeRequesters is what the broker-only exchange check (PLAT-CITR-21)
// reads from Keycloak for one CI identity provider.
type CIExchangeRequesters struct {
	// ClientIDs is the sorted set of client IDs that the configured
	// token-exchange mode lets exchange a token from the identity provider.
	ClientIDs []string
	// FederationClientExists reports whether the federation client exists in
	// the realm.
	FederationClientExists bool
	// FederationClientPublic reports whether the federation client is public
	// (publicClient is true). It is false when the client does not exist.
	FederationClientPublic bool
}

// CIExchangeReadError is a failed Keycloak read of the broker-only exchange
// check. Read names what could not be read, for example
// `token-exchange permission of identity provider "github-actions"`; it holds
// no response body, so it is safe to show in a status condition. Err is the
// underlying error for logs.
type CIExchangeReadError struct {
	Read string
	Err  error
}

func (e *CIExchangeReadError) Error() string {
	return fmt.Sprintf("read %s: %v", e.Read, e.Err)
}

func (e *CIExchangeReadError) Unwrap() error { return e.Err }

func readErr(read string, err error) error {
	return &CIExchangeReadError{Read: read, Err: err}
}

type authzPolicyDetail struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	Type string `json:"type,omitempty"`
}

type clientPolicyDetail struct {
	Clients []string `json:"clients,omitempty"`
}

// ReadCIExchangeRequesters reads, without changing anything, which clients the
// token-exchange mode lets exchange a token from the identity provider idpAlias,
// and whether the federation client exists and is public (PLAT-CITR-21):
//
//   - fgap-v1: every client named by a client policy attached to the identity
//     provider's token-exchange scope permission (PLAT-CITR-11 item 1),
//     following aggregate policies. When fine-grained authorization is not
//     enabled on the identity provider, or it has no token-exchange permission,
//     no client can exchange.
//   - v2-attribute: every realm client with the standard.token.exchange.enabled
//     attribute, because the v2 external-to-internal exchange is not scoped to
//     an identity provider (PLAT-CITR-08).
//
// A failed read returns a *CIExchangeReadError, never an empty set
// (STD-RCON-08).
func (c *Client) ReadCIExchangeRequesters(ctx context.Context, mode TokenExchangeMode, idpAlias, federationClientID string) (CIExchangeRequesters, error) {
	var out CIExchangeRequesters
	if idpAlias == "" {
		return out, fmt.Errorf("identity provider alias is required")
	}
	if federationClientID == "" {
		return out, fmt.Errorf("federation client ID is required")
	}
	if mode == "" {
		mode = defaultTokenExchangeMode
	}

	federation, err := c.getClient(ctx, federationClientID)
	if err != nil {
		return out, readErr(fmt.Sprintf("federation client %q", federationClientID), err)
	}
	if federation != nil && federation.ID != "" {
		out.FederationClientExists = true
		out.FederationClientPublic = federation.PublicClient
	}

	var ids map[string]bool
	switch mode {
	case TokenExchangeModeFGAPv1:
		ids, err = c.readFGAPv1Requesters(ctx, idpAlias)
	case TokenExchangeModeV2Attribute:
		ids, err = c.readV2AttributeRequesters(ctx)
	default:
		return out, fmt.Errorf("unknown token-exchange mode %q; want %q or %q", mode, TokenExchangeModeFGAPv1, TokenExchangeModeV2Attribute)
	}
	if err != nil {
		return out, err
	}
	for id := range ids {
		out.ClientIDs = append(out.ClientIDs, id)
	}
	sort.Strings(out.ClientIDs)
	return out, nil
}

// readFGAPv1Requesters reads the clients named on the identity provider's
// token-exchange permission. It uses GET only: it never enables fine-grained
// authorization or changes a permission.
func (c *Client) readFGAPv1Requesters(ctx context.Context, idpAlias string) (map[string]bool, error) {
	permRead := fmt.Sprintf("token-exchange permission of identity provider %q", idpAlias)
	path := fmt.Sprintf("/admin/realms/%s/identity-provider/instances/%s/management/permissions",
		c.realm, url.PathEscape(idpAlias))
	body, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, readErr(permRead, err)
	}
	var perms managementPermissions
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &perms); err != nil {
			return nil, readErr(permRead, fmt.Errorf("parse management permissions: %w", err))
		}
	}
	ids := map[string]bool{}
	permID := perms.ScopePermissions[tokenExchangeScope]
	if !perms.Enabled || permID == "" {
		return ids, nil
	}

	rmUUID, err := c.getClientUUID(ctx, realmManagementClientID)
	if err != nil {
		return nil, readErr(fmt.Sprintf("%s client", realmManagementClientID), err)
	}
	if rmUUID == "" {
		return nil, readErr(fmt.Sprintf("%s client", realmManagementClientID), fmt.Errorf("client not found"))
	}

	clientUUIDs := map[string]bool{}
	if err := c.collectPolicyClients(ctx, rmUUID, permID, "policies of the "+permRead, clientUUIDs, map[string]bool{}, 0); err != nil {
		return nil, err
	}
	for uuid := range clientUUIDs {
		clientID, err := c.clientIDByUUID(ctx, uuid)
		if err != nil {
			return nil, readErr(fmt.Sprintf("client %s named by a token-exchange policy of identity provider %q", uuid, idpAlias), err)
		}
		ids[clientID] = true
	}
	return ids, nil
}

// collectPolicyClients adds to out the client UUIDs named by every client
// policy associated with the policy or permission parentID, walking aggregate
// policies. Other policy types name no client.
func (c *Client) collectPolicyClients(ctx context.Context, rmUUID, parentID, read string, out, seen map[string]bool, depth int) error {
	if depth > maxAggregateDepth {
		return readErr(read, fmt.Errorf("aggregate policies nest deeper than %d", maxAggregateDepth))
	}
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/%s/associatedPolicies",
		c.realm, rmUUID, url.PathEscape(parentID))
	body, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return readErr(read, err)
	}
	var policies []authzPolicyDetail
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &policies); err != nil {
			return readErr(read, fmt.Errorf("parse associated policies: %w", err))
		}
	}
	for _, p := range policies {
		if p.ID == "" || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		switch p.Type {
		case "client":
			policyRead := fmt.Sprintf("client policy %q", p.Name)
			policyPath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/client/%s",
				c.realm, rmUUID, url.PathEscape(p.ID))
			policyBody, err := c.doRequest(ctx, http.MethodGet, policyPath, nil)
			if err != nil {
				return readErr(policyRead, err)
			}
			var detail clientPolicyDetail
			if err := json.Unmarshal(policyBody, &detail); err != nil {
				return readErr(policyRead, fmt.Errorf("parse client policy: %w", err))
			}
			for _, uuid := range detail.Clients {
				if uuid != "" {
					out[uuid] = true
				}
			}
		case "aggregate":
			if err := c.collectPolicyClients(ctx, rmUUID, p.ID, fmt.Sprintf("policies of aggregate policy %q", p.Name), out, seen, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// clientIDByUUID returns the clientId of the client with the Keycloak UUID.
func (c *Client) clientIDByUUID(ctx context.Context, uuid string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(uuid))
	body, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	var kc keycloakClient
	if err := json.Unmarshal(body, &kc); err != nil {
		return "", fmt.Errorf("parse client: %w", err)
	}
	if kc.ClientID == "" {
		return "", fmt.Errorf("client has no clientId")
	}
	return kc.ClientID, nil
}

// readV2AttributeRequesters reads every realm client that has the v2
// standard.token.exchange.enabled attribute set.
func (c *Client) readV2AttributeRequesters(ctx context.Context) (map[string]bool, error) {
	ids := map[string]bool{}
	for first := 0; ; first += clientsPageSize {
		path := fmt.Sprintf("/admin/realms/%s/clients?first=%d&max=%d", c.realm, first, clientsPageSize)
		body, err := c.doRequest(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, readErr("realm clients", err)
		}
		var clients []keycloakClient
		if err := json.Unmarshal(body, &clients); err != nil {
			return nil, readErr("realm clients", fmt.Errorf("parse client list: %w", err))
		}
		for _, kc := range clients {
			if kc.Attributes[standardTokenExchangeEnabledAttribute] == "true" && kc.ClientID != "" {
				ids[kc.ClientID] = true
			}
		}
		if len(clients) < clientsPageSize {
			return ids, nil
		}
	}
}
