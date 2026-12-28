package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// This file holds the Keycloak half of the CITrust revocation
// (ci-trust-ext-api.spec.md PLAT-CITR-28) and of the orphaned artifact sweep
// (PLAT-CITR-30). Every method is idempotent: an artifact that is already
// absent, or that lives on an IdP or a client that no longer exists, is
// revoked. A failed read is an error (unknown, not absent; STD-RCON-08).

// ciTrustGroupInfix separates the workspace from the CITrust id in a per-trust
// group name (CIFederationSpec.GroupName).
const ciTrustGroupInfix = "-citrust-"

// CITrustArtifact is a Keycloak artifact whose name carries a CITrust id
// (PLAT-CITR-30, "Candidates").
type CITrustArtifact struct {
	// ID is the Keycloak id of the mapper or group.
	ID string
	// Name is the artifact name.
	Name string
	// TrustID is the CITrust id the name carries.
	TrustID string
}

// isCITrustID reports whether id has the form of a CITrust id: a non-empty
// run of ASCII letters and digits (a KSUID). A name with any other id form is
// not a candidate, so the sweep leaves it alone.
func isCITrustID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// CITrustIDFromMapperName returns the CITrust id of an IdP mapper named
// citrust-<id>, or false when the name does not have that form.
func CITrustIDFromMapperName(name string) (string, bool) {
	id, ok := strings.CutPrefix(name, ciTrustMapperPrefix)
	if !ok || !isCITrustID(id) {
		return "", false
	}
	return id, true
}

// CITrustIDFromGroupName returns the CITrust id of a group named
// <workspace>-citrust-<id>, or false when the name does not have that form.
func CITrustIDFromGroupName(name string) (string, bool) {
	i := strings.LastIndex(name, ciTrustGroupInfix)
	if i <= 0 {
		return "", false
	}
	id := name[i+len(ciTrustGroupInfix):]
	if !isCITrustID(id) {
		return "", false
	}
	return id, true
}

// listIdpMappers lists the mappers of an IdP. found is false when the IdP does
// not exist.
func (c *Client) listIdpMappers(ctx context.Context, idpAlias string) ([]idpMapper, bool, error) {
	path := fmt.Sprintf("/admin/realms/%s/identity-provider/instances/%s/mappers",
		c.realm, url.PathEscape(idpAlias))
	resp, err := c.doRequestRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, fmt.Errorf("list IdP mappers on %q: %w", idpAlias, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, fmt.Errorf("read IdP mappers on %q: %w", idpAlias, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("list IdP mappers on %q returned %d", idpAlias, resp.StatusCode)
	}
	var mappers []idpMapper
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &mappers); err != nil {
			return nil, false, fmt.Errorf("parse IdP mappers on %q: %w", idpAlias, err)
		}
	}
	return mappers, true, nil
}

// RevokeCITrustMapper removes the subject mapper citrust-<trustID> from the IdP
// (PLAT-CITR-28, step 1). An empty alias, a missing IdP, and a missing mapper
// are absent. removed reports whether a mapper was deleted.
func (c *Client) RevokeCITrustMapper(ctx context.Context, idpAlias, trustID string) (bool, error) {
	if idpAlias == "" || trustID == "" {
		return false, nil
	}
	mappers, found, err := c.listIdpMappers(ctx, idpAlias)
	if err != nil || !found {
		return false, err
	}
	name := ciTrustMapperPrefix + trustID
	for _, m := range mappers {
		if m.Name == name {
			if err := c.DeleteIdpMapper(ctx, idpAlias, m.ID); err != nil {
				return false, fmt.Errorf("delete IdP mapper %q: %w", name, err)
			}
			return true, nil
		}
	}
	return false, nil
}

// ListCITrustMappers returns the mappers of the IdP whose name has the form
// citrust-<id> (PLAT-CITR-30). A missing IdP has none.
func (c *Client) ListCITrustMappers(ctx context.Context, idpAlias string) ([]CITrustArtifact, error) {
	if idpAlias == "" {
		return nil, nil
	}
	mappers, found, err := c.listIdpMappers(ctx, idpAlias)
	if err != nil || !found {
		return nil, err
	}
	var out []CITrustArtifact
	for _, m := range mappers {
		if id, ok := CITrustIDFromMapperName(m.Name); ok && m.ID != "" {
			out = append(out, CITrustArtifact{ID: m.ID, Name: m.Name, TrustID: id})
		}
	}
	return out, nil
}

// DeleteIdpMapper deletes the mapper with this Keycloak id; a missing mapper is
// success.
func (c *Client) DeleteIdpMapper(ctx context.Context, idpAlias, mapperID string) error {
	path := fmt.Sprintf("/admin/realms/%s/identity-provider/instances/%s/mappers/%s",
		c.realm, url.PathEscape(idpAlias), url.PathEscape(mapperID))
	return c.deleteIgnoringNotFound(ctx, path)
}

// DeleteCITrustGroup removes the top-level group with this name, which also
// removes its members and its client-role mapping (PLAT-CITR-28, step 3). A
// missing group is absent. removed reports whether a group was deleted.
func (c *Client) DeleteCITrustGroup(ctx context.Context, name string) (bool, error) {
	id, err := c.findGroup(ctx, name)
	if err != nil {
		return false, err
	}
	if id == "" {
		return false, nil
	}
	if err := c.DeleteGroup(ctx, id); err != nil {
		return false, fmt.Errorf("delete group %q: %w", name, err)
	}
	return true, nil
}

// DeleteGroup deletes the group with this Keycloak id; a missing group is
// success.
func (c *Client) DeleteGroup(ctx context.Context, groupID string) error {
	return c.deleteIgnoringNotFound(ctx, fmt.Sprintf("/admin/realms/%s/groups/%s", c.realm, url.PathEscape(groupID)))
}

// ListCITrustGroups returns every top-level group whose name has the form
// <workspace>-citrust-<id> (PLAT-CITR-30). It reads every page; a failed page
// fails the whole read, so the caller never acts on a partial list.
func (c *Client) ListCITrustGroups(ctx context.Context) ([]CITrustArtifact, error) {
	const pageSize = 100
	var out []CITrustArtifact
	for first := 0; ; first += pageSize {
		path := fmt.Sprintf("/admin/realms/%s/groups?search=%s&first=%d&max=%d&briefRepresentation=true",
			c.realm, url.QueryEscape(ciTrustGroupInfix), first, pageSize)
		body, err := c.doRequest(ctx, http.MethodGet, path, nil)
		if err != nil {
			return nil, fmt.Errorf("search CI trust groups: %w", err)
		}
		var groups []keycloakGroup
		if len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, &groups); err != nil {
				return nil, fmt.Errorf("parse CI trust group search: %w", err)
			}
		}
		for _, g := range groups {
			if id, ok := CITrustIDFromGroupName(g.Name); ok && g.ID != "" {
				out = append(out, CITrustArtifact{ID: g.ID, Name: g.Name, TrustID: id})
			}
		}
		if len(groups) < pageSize {
			return out, nil
		}
	}
}

// GatewayClientExists reports whether the gateway's Keycloak client exists. A
// gateway whose client is gone holds no CI trust artifact (PLAT-CITR-28).
func (c *Client) GatewayClientExists(ctx context.Context, gatewayClientID string) (bool, error) {
	if gatewayClientID == "" {
		return false, nil
	}
	uuid, err := c.getClientUUID(ctx, gatewayClientID)
	if err != nil {
		return false, fmt.Errorf("resolve gateway client %q: %w", gatewayClientID, err)
	}
	return uuid != "", nil
}

// RemoveGatewayExchangeAuthorization removes the gateway exchange authorization
// of a gateway client (PLAT-CITR-28, step 4). In fgap-v1 mode it detaches the
// federation requester's client policy from the token-exchange permission of the
// gateway client and keeps every other policy. In v2-attribute mode it removes
// the standard.token.exchange.enabled attribute. A missing client, a client
// without fine-grained permissions, and a policy that is not attached are
// absent. It never changes the IdP grant. removed reports whether it changed
// Keycloak.
func (c *Client) RemoveGatewayExchangeAuthorization(ctx context.Context, mode TokenExchangeMode, federationClientID, gatewayClientID string) (bool, error) {
	if gatewayClientID == "" {
		return false, nil
	}
	gatewayUUID, err := c.getClientUUID(ctx, gatewayClientID)
	if err != nil {
		return false, fmt.Errorf("resolve gateway client %q: %w", gatewayClientID, err)
	}
	if gatewayUUID == "" {
		return false, nil
	}
	if mode == "" {
		mode = defaultTokenExchangeMode
	}
	switch mode {
	case TokenExchangeModeFGAPv1:
		return c.detachFGAPv1GatewayGrant(ctx, federationClientID, gatewayClientID, gatewayUUID)
	case TokenExchangeModeV2Attribute:
		return c.removeGatewayExchangeAttribute(ctx, gatewayClientID, gatewayUUID)
	default:
		return false, fmt.Errorf("unknown token-exchange mode %q; want %q or %q", mode, TokenExchangeModeFGAPv1, TokenExchangeModeV2Attribute)
	}
}

func (c *Client) removeGatewayExchangeAttribute(ctx context.Context, gatewayClientID, gatewayUUID string) (bool, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(gatewayUUID))
	resp, err := c.doRequestRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return false, fmt.Errorf("get gateway client %q: %w", gatewayClientID, err)
	}
	respBody, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		return false, fmt.Errorf("read gateway client %q: %w", gatewayClientID, readErr)
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode >= 300 {
		return false, fmt.Errorf("get gateway client %q returned %d", gatewayClientID, resp.StatusCode)
	}
	var representation map[string]json.RawMessage
	if err := json.Unmarshal(respBody, &representation); err != nil {
		return false, fmt.Errorf("parse gateway client %q: %w", gatewayClientID, err)
	}
	attributes := make(map[string]string)
	if raw, ok := representation["attributes"]; ok &&
		len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if err := json.Unmarshal(raw, &attributes); err != nil {
			return false, fmt.Errorf("parse attributes for gateway client %q: %w", gatewayClientID, err)
		}
	}
	if _, ok := attributes[standardTokenExchangeEnabledAttribute]; !ok {
		return false, nil
	}
	delete(attributes, standardTokenExchangeEnabledAttribute)
	rawAttributes, err := json.Marshal(attributes)
	if err != nil {
		return false, fmt.Errorf("marshal attributes for gateway client %q: %w", gatewayClientID, err)
	}
	representation["attributes"] = rawAttributes
	body, err := json.Marshal(representation)
	if err != nil {
		return false, fmt.Errorf("marshal gateway client %q: %w", gatewayClientID, err)
	}
	if _, err := c.doRequest(ctx, http.MethodPut, path, body); err != nil {
		return false, fmt.Errorf("disable token exchange on gateway client %q: %w", gatewayClientID, err)
	}
	return true, nil
}

// detachFGAPv1GatewayGrant detaches the federation requester's client policy
// from the token-exchange scope permission of the gateway client. It only
// reads the management permissions; it never enables them.
func (c *Client) detachFGAPv1GatewayGrant(ctx context.Context, federationClientID, gatewayClientID, gatewayUUID string) (bool, error) {
	mgmtPath := fmt.Sprintf("/admin/realms/%s/clients/%s/management/permissions", c.realm, url.PathEscape(gatewayUUID))
	resp, err := c.doRequestRaw(ctx, http.MethodGet, mgmtPath, nil)
	if err != nil {
		return false, fmt.Errorf("get management permissions of gateway client %q: %w", gatewayClientID, err)
	}
	mgmtBody, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		return false, fmt.Errorf("read management permissions of gateway client %q: %w", gatewayClientID, readErr)
	}
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode >= 300 {
		return false, fmt.Errorf("get management permissions of gateway client %q returned %d", gatewayClientID, resp.StatusCode)
	}
	var perms managementPermissions
	if len(bytes.TrimSpace(mgmtBody)) > 0 {
		if err := json.Unmarshal(mgmtBody, &perms); err != nil {
			return false, fmt.Errorf("parse management permissions of gateway client %q: %w", gatewayClientID, err)
		}
	}
	permID := perms.ScopePermissions[tokenExchangeScope]
	if !perms.Enabled || permID == "" {
		return false, nil
	}

	rmUUID, err := c.getClientUUID(ctx, realmManagementClientID)
	if err != nil {
		return false, fmt.Errorf("look up %s client: %w", realmManagementClientID, err)
	}
	if rmUUID == "" {
		return false, fmt.Errorf("keycloak client %s not found", realmManagementClientID)
	}
	policyID, err := c.findTokenExchangeClientPolicy(ctx, rmUUID, tokenExchangePolicyName(federationClientID))
	if err != nil {
		return false, err
	}
	if policyID == "" {
		return false, nil
	}
	return c.detachPolicyFromPermission(ctx, rmUUID, permID, policyID)
}

// detachPolicyFromPermission removes policyID from the policies of a scope
// permission and keeps every other policy. It is the inverse of
// attachPolicyToPermission.
func (c *Client) detachPolicyFromPermission(ctx context.Context, realmMgmtUUID, permID, policyID string) (bool, error) {
	associatedPath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/%s/associatedPolicies",
		c.realm, realmMgmtUUID, permID)
	associatedBody, err := c.doRequest(ctx, http.MethodGet, associatedPath, nil)
	if err != nil {
		return false, fmt.Errorf("list token-exchange associated policies: %w", err)
	}
	var associated []authzPolicy
	if len(bytes.TrimSpace(associatedBody)) > 0 {
		if err := json.Unmarshal(associatedBody, &associated); err != nil {
			return false, fmt.Errorf("parse token-exchange associated policies: %w", err)
		}
	}
	keep := make([]string, 0, len(associated))
	attached := false
	for _, policy := range associated {
		if policy.ID == policyID {
			attached = true
			continue
		}
		if policy.ID != "" {
			keep = append(keep, policy.ID)
		}
	}
	if !attached {
		return false, nil
	}

	permPath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/permission/scope/%s",
		c.realm, realmMgmtUUID, permID)
	permBody, err := c.doRequest(ctx, http.MethodGet, permPath, nil)
	if err != nil {
		return false, fmt.Errorf("get token-exchange permission: %w", err)
	}
	var representation map[string]json.RawMessage
	if err := json.Unmarshal(permBody, &representation); err != nil {
		return false, fmt.Errorf("parse token-exchange permission: %w", err)
	}
	rawPolicies, err := json.Marshal(keep)
	if err != nil {
		return false, fmt.Errorf("marshal token-exchange policies: %w", err)
	}
	representation["policies"] = rawPolicies
	body, err := json.Marshal(representation)
	if err != nil {
		return false, fmt.Errorf("marshal token-exchange permission: %w", err)
	}
	if _, err := c.doRequest(ctx, http.MethodPut, permPath, body); err != nil {
		return false, fmt.Errorf("detach token-exchange policy: %w", err)
	}
	return true, nil
}
