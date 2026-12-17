package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	deviceAuthorizationGrantAttribute = "oauth2.device.authorization.grant.enabled"

	e2eClientID                   = "hypershell-e2e"
	e2eTokenExchangePolicyName    = "hypershell-e2e-token-exchange"
	realmManagementClientID       = "realm-management"
	frontendClientID              = "hypershell-frontend"
	tokenExchangeScope            = "token-exchange"
	tokenExchangeDecisionStrategy = "UNANIMOUS"
)

// tokenExchangePolicyName is the deterministic name of the fine-grained
// authorization v1 client policy that authorizes a single requester client to
// token-exchange. It is derived from the requester client id so each requester
// gets its own policy and a repeated reconcile finds the same one (idempotent).
// For the e2e requester it yields e2eTokenExchangePolicyName; for the CI
// federation requester it yields "ci-federation-token-exchange".
func tokenExchangePolicyName(requesterClientID string) string {
	return requesterClientID + "-token-exchange"
}

// Client wraps the Keycloak Admin REST API for gateway OIDC provisioning.
// Configuration and httpClient do not change after construction. The HTTP
// client supports concurrent requests. mu protects token and tokenExpiry.
type Client struct {
	serverURL    string
	realm        string
	clientID     string
	clientSecret string

	mu          sync.Mutex
	token       string
	tokenExpiry time.Time
	httpClient  *http.Client
}

// NewClient creates a Keycloak Admin REST API client that authenticates
// using the client_credentials grant.
func NewClient(serverURL, realm, clientID, clientSecret string) *Client {
	return &Client{
		serverURL:    strings.TrimRight(serverURL, "/"),
		realm:        realm,
		clientID:     clientID,
		clientSecret: clientSecret,
		httpClient:   &http.Client{Timeout: 30 * time.Second},
	}
}

// Issuer returns the OIDC issuer URL for the configured realm.
func (c *Client) Issuer() string {
	return fmt.Sprintf("%s/realms/%s", c.serverURL, c.realm)
}

// Realm returns the configured realm name.
func (c *Client) Realm() string {
	return c.realm
}

type keycloakClient struct {
	ID                        string            `json:"id,omitempty"`
	ClientID                  string            `json:"clientId"`
	Enabled                   bool              `json:"enabled"`
	PublicClient              bool              `json:"publicClient"`
	StandardFlowEnabled       bool              `json:"standardFlowEnabled"`
	DirectAccessGrantsEnabled bool              `json:"directAccessGrantsEnabled"`
	FullScopeAllowed          bool              `json:"fullScopeAllowed"`
	Attributes                map[string]string `json:"attributes,omitempty"`
}

type keycloakRole struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
}

type protocolMapper struct {
	ID             string            `json:"id,omitempty"`
	Name           string            `json:"name"`
	Protocol       string            `json:"protocol"`
	ProtocolMapper string            `json:"protocolMapper"`
	Config         map[string]string `json:"config"`
}

func desiredGatewayProtocolMappers(gatewayName string) []protocolMapper {
	return []protocolMapper{
		{Name: "audience", Protocol: "openid-connect", ProtocolMapper: "oidc-audience-mapper", Config: map[string]string{
			"included.client.audience": gatewayName, "id.token.claim": "false", "access.token.claim": "true",
		}},
		{Name: "sub", Protocol: "openid-connect", ProtocolMapper: "oidc-sub-mapper", Config: map[string]string{
			"access.token.claim": "true",
		}},
		{Name: "client-roles", Protocol: "openid-connect", ProtocolMapper: "oidc-usermodel-client-role-mapper", Config: map[string]string{
			"claim.name": "hypershell.roles", "multivalued": "true", "jsonType.label": "String",
			"id.token.claim": "true", "access.token.claim": "true", "usermodel.clientRoleMapping.clientId": gatewayName,
		}},
	}
}

type keycloakUser struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email,omitempty"`
	FirstName string `json:"firstName,omitempty"`
	LastName  string `json:"lastName,omitempty"`
}

// RealmUser is a projection of a Keycloak realm user for the gateway access
// directory (GTW-ACC-09). Subject is the Keycloak user id (the OIDC sub).
type RealmUser struct {
	Username string
	Name     string
	Email    string
	Subject  string
}

// ClientNotFoundError is returned when a Keycloak client lookup finds no
// matching clientId. The RoleBindingReconciler uses this to distinguish the
// expected race (client not yet provisioned) from permanent failures.
type ClientNotFoundError struct {
	ClientID string
}

func (e *ClientNotFoundError) Error() string {
	return fmt.Sprintf("keycloak client %s not found", e.ClientID)
}

// UserNotFoundError is returned when a Keycloak user lookup finds no matching
// username. The RoleBindingReconciler uses this to distinguish the expected
// provisioning race (the user record has not yet propagated to Keycloak) from
// permanent failures, mirroring ClientNotFoundError.
type UserNotFoundError struct {
	Username string
}

func (e *UserNotFoundError) Error() string {
	return fmt.Sprintf("keycloak user %s not found", e.Username)
}

// ProvisionGatewayClient creates a Keycloak OIDC client for a gateway with
// roles and protocol mappers. Returns the Keycloak-internal client UUID.
func (c *Client) ProvisionGatewayClient(ctx context.Context, gatewayName string) (string, error) {
	slog.InfoContext(ctx, "Creating Keycloak OIDC client", "gateway_name", gatewayName, "realm", c.realm)
	clientUUID, err := c.createClient(ctx, gatewayName)
	if err != nil {
		return "", fmt.Errorf("create keycloak client: %w", err)
	}
	slog.InfoContext(ctx, "Created Keycloak client", "gateway_name", gatewayName, "client_uuid", clientUUID)

	slog.InfoContext(ctx, "Creating Keycloak client roles", "gateway_name", gatewayName, "roles", []string{"openshell-admin", "openshell-user"})
	if err := c.createClientRoles(ctx, clientUUID); err != nil {
		slog.WarnContext(ctx, "Keycloak role creation failed, rolling back client", "gateway_name", gatewayName, "error", err)
		if rollbackErr := c.deleteClientByUUID(ctx, clientUUID); rollbackErr != nil {
			slog.WarnContext(ctx, "Failed to roll back Keycloak client after role creation failure", "gateway_name", gatewayName, "error", rollbackErr)
		}
		return "", fmt.Errorf("create client roles: %w", err)
	}
	slog.InfoContext(ctx, "Created Keycloak client roles", "gateway_name", gatewayName)

	slog.InfoContext(ctx, "Creating Keycloak protocol mappers", "gateway_name", gatewayName)
	if err := c.createProtocolMappers(ctx, clientUUID, gatewayName); err != nil {
		slog.WarnContext(ctx, "Keycloak protocol mapper creation failed, rolling back client", "gateway_name", gatewayName, "error", err)
		if rollbackErr := c.deleteClientByUUID(ctx, clientUUID); rollbackErr != nil {
			slog.WarnContext(ctx, "Failed to roll back Keycloak client after mapper creation failure", "gateway_name", gatewayName, "error", rollbackErr)
		}
		return "", fmt.Errorf("create protocol mappers: %w", err)
	}
	slog.InfoContext(ctx, "Created Keycloak protocol mappers", "gateway_name", gatewayName)

	slog.InfoContext(ctx, "Granting token-exchange on Keycloak client", "grantee_client_id", e2eClientID, "gateway_name", gatewayName)
	if err := c.EnsureE2ETokenExchange(ctx, clientUUID); err != nil {
		slog.WarnContext(ctx, "Keycloak token-exchange grant failed, rolling back client", "gateway_name", gatewayName, "error", err)
		if rollbackErr := c.deleteClientByUUID(ctx, clientUUID); rollbackErr != nil {
			slog.WarnContext(ctx, "Failed to roll back Keycloak client after token-exchange grant failure", "gateway_name", gatewayName, "error", rollbackErr)
		}
		return "", fmt.Errorf("grant e2e token-exchange: %w", err)
	}

	return clientUUID, nil
}

// DeleteGatewayClient removes the Keycloak client for a gateway.
// Returns nil if the client does not exist.
func (c *Client) DeleteGatewayClient(ctx context.Context, gatewayName string) error {
	slog.InfoContext(ctx, "Looking up Keycloak client for deletion", "gateway_name", gatewayName)
	clientUUID, err := c.getClientUUID(ctx, gatewayName)
	if err != nil {
		return err
	}
	if clientUUID == "" {
		slog.InfoContext(ctx, "Keycloak client not found, nothing to delete", "gateway_name", gatewayName)
		return nil
	}
	// The gateway scope belongs to this gateway only (PLAT-PSA-09).
	if err := c.DeleteGatewayScope(ctx, gatewayName); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Deleting Keycloak client", "gateway_name", gatewayName, "client_uuid", clientUUID)
	if err := c.deleteClientByUUID(ctx, clientUUID); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Deleted Keycloak client", "gateway_name", gatewayName)
	return nil
}

// DeleteGatewayServiceAccountClients disables and removes every
// HyperShell-managed service-account client for a gateway. Selection uses the
// immutable gateway attribute, so it also removes clients orphaned from the API
// database. All clients are disabled before any are deleted.
func (c *Client) DeleteGatewayServiceAccountClients(ctx context.Context, gatewayID string) error {
	const pageSize = 100
	listed := make([]keycloakClient, 0)
	for first := 0; ; first += pageSize {
		path := fmt.Sprintf("/admin/realms/%s/clients?first=%d&max=%d", c.realm, first, pageSize)
		response, err := c.doRequest(ctx, http.MethodGet, path, nil)
		if err != nil {
			return errors.New("list Keycloak clients")
		}
		var page []keycloakClient
		if err := json.Unmarshal(response, &page); err != nil {
			return fmt.Errorf("parse keycloak client list: %w", err)
		}
		listed = append(listed, page...)
		if len(page) < pageSize {
			break
		}
	}
	managed := make([]string, 0)
	for _, item := range listed {
		clientPath := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, url.PathEscape(item.ID))
		body, getErr := c.doRequest(ctx, http.MethodGet, clientPath, nil)
		if getErr != nil {
			return errors.New("inspect Keycloak client")
		}
		var representation map[string]json.RawMessage
		if err := json.Unmarshal(body, &representation); err != nil {
			return fmt.Errorf("parse keycloak client: %w", err)
		}
		var attributes map[string]string
		if raw := representation["attributes"]; len(raw) != 0 {
			_ = json.Unmarshal(raw, &attributes)
		}
		if attributes["hypershell.service-account"] != "true" || attributes["hypershell.gateway-id"] != gatewayID {
			continue
		}
		representation["enabled"], _ = json.Marshal(false)
		payload, _ := json.Marshal(representation)
		if _, putErr := c.doRequest(ctx, http.MethodPut, clientPath, payload); putErr != nil {
			return errors.New("disable gateway service-account client")
		}
		managed = append(managed, item.ID)
	}
	for _, clientUUID := range managed {
		if err := c.deleteClientByUUID(ctx, clientUUID); err != nil {
			return errors.New("delete gateway service-account client")
		}
	}
	return nil
}

// ErrInconsistentListing reports that the realm users changed while
// ListRealmUsers read them, so the listing cannot be shown to hold every user
// that existed for the whole read exactly once (GTW-ACC-09 snapshot
// consistency). Callers keep their previous snapshot and read again.
var ErrInconsistentListing = errors.New("realm users changed during the listing")

// realmUserPageSize is the page size of ListRealmUsers.
const realmUserPageSize = 100

// ListRealmUsers returns every user in the configured realm as a directory
// projection (GTW-ACC-09), paging the Keycloak Admin users endpoint. The name is the
// first+last name when present, else the username.
//
// It reads the user count, the listing once (one request per page), and the
// count a second time only when the listing reached the count: two or three
// admin requests for a realm of up to one page. Offset paging is not atomic: a
// user created or deleted between two page reads shifts later pages, so a
// plain listing can skip an existing user or hold another twice.
// ListRealmUsers detects such a shift without a second listing:
//
//   - Each page after the first starts one position earlier and must begin
//     with the last user of the previous page (the anchor). A net create or
//     delete before the anchor moves it, and the listing is rejected.
//   - A page that comes back short is the end of the realm at the moment it
//     was read, so no user after the anchor is missed.
//   - A listing that reaches the count without a short page may have missed
//     users that a create pushed past the count, so the count is read again
//     and must not have changed.
//   - No user (by Keycloak subject) may be listed twice.
//
// The endpoint returns users in a stable order (by username), which offset
// paging relies on. Each page is one read, so the users that sort after an
// anchor are read from one moment. A rejected listing returns an error
// wrapping ErrInconsistentListing.
//
// Known limits, which the directory's confirming read (directory.refreshOnce)
// covers: a listing that reached the count can still miss an existing user
// when a user created and deleted during the read took its place, and a
// username rename that moves a user before the anchor, together with a delete,
// can hide that user. A provider that does not return users in a stable order
// fails the anchor check on every multi-page listing, so the directory keeps
// its previous snapshot and logs the failed cycles rather than publishing a
// wrong one.
//
// The count bounds the page sizes: no request reaches past the count, because
// over-fetching a federated realm can time out. The count may include users
// the listing leaves out (Keycloak service-account users); the listing then
// ends early with a short page.
func (c *Client) ListRealmUsers(ctx context.Context) ([]RealmUser, error) {
	total, err := c.realmUserCount(ctx)
	if err != nil {
		return nil, fmt.Errorf("count realm users: %w", err)
	}
	out := make([]RealmUser, 0, total)
	keys := make(map[string]struct{}, total)
	for len(out) < total {
		want := min(realmUserPageSize, total-len(out))
		first, anchor := len(out), 0
		if first > 0 {
			first, anchor = first-1, 1
		}
		page, err := c.realmUserPage(ctx, first, want+anchor)
		if err != nil {
			return nil, err
		}
		if anchor == 1 {
			if len(page) == 0 || RealmUserKey(page[0]) != RealmUserKey(out[len(out)-1]) {
				return nil, fmt.Errorf("%w: users before position %d changed between page reads", ErrInconsistentListing, first)
			}
			page = page[1:]
		}
		for _, u := range page {
			key := RealmUserKey(u)
			if _, duplicate := keys[key]; duplicate {
				return nil, fmt.Errorf("%w: user %q listed twice", ErrInconsistentListing, u.Username)
			}
			keys[key] = struct{}{}
			out = append(out, u)
		}
		if len(page) < want {
			return out, nil
		}
	}
	after, err := c.realmUserCount(ctx)
	if err != nil {
		return nil, fmt.Errorf("recount realm users: %w", err)
	}
	if after != total {
		return nil, fmt.Errorf("%w: user count went from %d to %d", ErrInconsistentListing, total, after)
	}
	return out, nil
}

// realmUserPage reads one page of realm users in their brief representation,
// which carries the username, names, email and id the directory needs without
// the attributes the full representation loads.
func (c *Client) realmUserPage(ctx context.Context, first, pageMax int) ([]RealmUser, error) {
	path := fmt.Sprintf("/admin/realms/%s/users?briefRepresentation=true&first=%d&max=%d", c.realm, first, pageMax)
	response, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, fmt.Errorf("list realm users: %w", err)
	}
	var page []keycloakUser
	if err := json.Unmarshal(response, &page); err != nil {
		return nil, fmt.Errorf("parse realm user list: %w", err)
	}
	users := make([]RealmUser, 0, len(page))
	for _, u := range page {
		users = append(users, RealmUser{
			Username: u.Username,
			Name:     displayName(u),
			Email:    u.Email,
			Subject:  u.ID,
		})
	}
	return users, nil
}

// RealmUserKey identifies a realm user: the Keycloak subject, or the
// lower-cased username when a representation has no subject.
func RealmUserKey(u RealmUser) string {
	if u.Subject != "" {
		return "sub:" + u.Subject
	}
	return "user:" + strings.ToLower(u.Username)
}

// realmUserCount returns the configured realm's user count. ListRealmUsers
// reads it to bound its page sizes and, after a listing that reached it, to
// detect a realm change.
func (c *Client) realmUserCount(ctx context.Context) (int, error) {
	path := fmt.Sprintf("/admin/realms/%s/users/count", c.realm)
	response, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0, err
	}
	var count int
	if err := json.Unmarshal(response, &count); err != nil {
		return 0, fmt.Errorf("parse realm user count: %w", err)
	}
	return count, nil
}

func displayName(u keycloakUser) string {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		return u.Username
	}
	return name
}

// AssignClientRole assigns a Keycloak client role to a user on a gateway.
func (c *Client) AssignClientRole(ctx context.Context, gatewayName, username, roleName string) error {
	slog.InfoContext(ctx, "Assigning Keycloak client role to user", "role", roleName, "username", username, "gateway_name", gatewayName)

	slog.InfoContext(ctx, "Resolving Keycloak client UUID", "gateway_name", gatewayName)
	clientUUID, err := c.getClientUUID(ctx, gatewayName)
	if err != nil {
		return fmt.Errorf("get client UUID for %s: %w", gatewayName, err)
	}
	if clientUUID == "" {
		return &ClientNotFoundError{ClientID: gatewayName}
	}
	slog.InfoContext(ctx, "Resolved Keycloak client UUID", "gateway_name", gatewayName, "client_uuid", clientUUID)

	slog.InfoContext(ctx, "Resolving Keycloak client role", "role", roleName, "gateway_name", gatewayName)
	roleUUID, err := c.getClientRoleUUID(ctx, clientUUID, roleName)
	if err != nil {
		return fmt.Errorf("get role UUID for %s on %s: %w", roleName, gatewayName, err)
	}
	slog.InfoContext(ctx, "Resolved Keycloak client role UUID", "role", roleName, "role_uuid", roleUUID)

	slog.InfoContext(ctx, "Resolving Keycloak user", "username", username)
	userUUID, err := c.getUserUUID(ctx, username)
	if err != nil {
		return fmt.Errorf("get user UUID for %s: %w", username, err)
	}
	slog.InfoContext(ctx, "Resolved Keycloak user UUID", "username", username, "user_uuid", userUUID)

	roles := []keycloakRole{{ID: roleUUID, Name: roleName}}
	body, _ := json.Marshal(roles)

	path := fmt.Sprintf("/admin/realms/%s/users/%s/role-mappings/clients/%s",
		c.realm, userUUID, clientUUID)
	_, err = c.doRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return fmt.Errorf("assign role %s to %s on %s: %w", roleName, username, gatewayName, err)
	}

	slog.InfoContext(ctx, "Assigned Keycloak client role to user", "role", roleName, "username", username, "gateway_name", gatewayName)
	return nil
}

// RemoveClientRole removes a Keycloak client role from a user on a gateway.
func (c *Client) RemoveClientRole(ctx context.Context, gatewayName, username, roleName string) error {
	slog.InfoContext(ctx, "Removing Keycloak client role from user", "role", roleName, "username", username, "gateway_name", gatewayName)

	clientUUID, err := c.getClientUUID(ctx, gatewayName)
	if err != nil {
		return fmt.Errorf("get client UUID for %s: %w", gatewayName, err)
	}
	if clientUUID == "" {
		slog.InfoContext(ctx, "Keycloak client not found, nothing to remove", "gateway_name", gatewayName)
		return nil
	}

	roleUUID, err := c.getClientRoleUUID(ctx, clientUUID, roleName)
	if err != nil {
		return fmt.Errorf("get role UUID for %s on %s: %w", roleName, gatewayName, err)
	}

	userUUID, err := c.getUserUUID(ctx, username)
	if err != nil {
		var notFound *UserNotFoundError
		if errors.As(err, &notFound) {
			// The user holds no roles once absent from Keycloak, so there is
			// nothing to remove. Mirror the missing-client no-op above and treat
			// this as a terminal success rather than a retryable provisioning
			// race (which only applies to the assign path).
			slog.InfoContext(ctx, "Keycloak user not found, nothing to remove", "username", username)
			return nil
		}
		return fmt.Errorf("get user UUID for %s: %w", username, err)
	}

	roles := []keycloakRole{{ID: roleUUID, Name: roleName}}
	body, _ := json.Marshal(roles)

	path := fmt.Sprintf("/admin/realms/%s/users/%s/role-mappings/clients/%s",
		c.realm, userUUID, clientUUID)
	_, err = c.doRequest(ctx, http.MethodDelete, path, body)
	if err != nil {
		return fmt.Errorf("remove role %s from %s on %s: %w", roleName, username, gatewayName, err)
	}

	slog.InfoContext(ctx, "Removed Keycloak client role from user", "role", roleName, "username", username, "gateway_name", gatewayName)
	return nil
}

// GetClientUUID returns the Keycloak-internal UUID for a client by clientId,
// or empty string if not found.
func (c *Client) GetClientUUID(ctx context.Context, gatewayName string) (string, error) {
	uuid, err := c.getClientUUID(ctx, gatewayName)
	if err != nil {
		slog.WarnContext(ctx, "Failed to look up Keycloak client", "gateway_name", gatewayName, "error", err)
		return "", err
	}
	if uuid == "" {
		slog.InfoContext(ctx, "Keycloak client not found in realm", "gateway_name", gatewayName, "realm", c.realm)
	} else {
		slog.InfoContext(ctx, "Keycloak client found", "gateway_name", gatewayName, "client_uuid", uuid)
	}
	return uuid, nil
}

// GetConsoleClientSecret returns the client secret for an existing console
// client by clientId. The console reconciler calls it when the console client
// already exists and the secret must be written into the console Secret again.
func (c *Client) GetConsoleClientSecret(ctx context.Context, consoleClientID string) (string, error) {
	clientUUID, err := c.getClientUUID(ctx, consoleClientID)
	if err != nil {
		return "", err
	}
	if clientUUID == "" {
		return "", &ClientNotFoundError{ClientID: consoleClientID}
	}
	return c.getClientSecret(ctx, clientUUID)
}

func (c *Client) createClient(ctx context.Context, gatewayName string) (string, error) {
	payload := map[string]interface{}{
		"clientId":                  gatewayName,
		"name":                      gatewayName,
		"publicClient":              true,
		"standardFlowEnabled":       true,
		"directAccessGrantsEnabled": true,
		"fullScopeAllowed":          false,
		"redirectUris":              []string{"http://127.0.0.1:*", "http://localhost:*"},
		"attributes": map[string]string{
			"pkce.code.challenge.method":      "S256",
			deviceAuthorizationGrantAttribute: "true",
		},
		"defaultClientScopes": []string{
			"profile", "email", "roles", "web-origins", "acr",
		},
		"protocolMappers": desiredGatewayProtocolMappers(gatewayName)[:1],
	}

	body, _ := json.Marshal(payload)
	path := fmt.Sprintf("/admin/realms/%s/clients", c.realm)
	resp, err := c.doRequestRaw(ctx, http.MethodPost, path, body)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusConflict {
		return "", fmt.Errorf("keycloak client %s already exists", gatewayName)
	}
	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("create client returned %d: %s", resp.StatusCode, string(respBody))
	}

	location := resp.Header.Get("Location")
	parts := strings.Split(location, "/")
	if len(parts) == 0 {
		return "", fmt.Errorf("no client UUID in Location header")
	}
	return parts[len(parts)-1], nil
}

// EnsureDeviceAuthorizationGrant enables OAuth 2.0 Device Authorization Grant
// on an existing Keycloak client. The full representation is fetched and
// updated so unrelated client settings and attributes are preserved.
func (c *Client) EnsureDeviceAuthorizationGrant(ctx context.Context, clientUUID string) error {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, clientUUID)
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return fmt.Errorf("get keycloak client %s: %w", clientUUID, err)
	}

	var representation map[string]json.RawMessage
	if err := json.Unmarshal(respBody, &representation); err != nil {
		return fmt.Errorf("parse keycloak client %s: %w", clientUUID, err)
	}

	attributes := make(map[string]string)
	if rawAttributes, ok := representation["attributes"]; ok &&
		len(rawAttributes) > 0 && !bytes.Equal(bytes.TrimSpace(rawAttributes), []byte("null")) {
		if err := json.Unmarshal(rawAttributes, &attributes); err != nil {
			return fmt.Errorf("parse attributes for keycloak client %s: %w", clientUUID, err)
		}
	}

	if attributes[deviceAuthorizationGrantAttribute] == "true" {
		return nil
	}
	attributes[deviceAuthorizationGrantAttribute] = "true"

	rawAttributes, err := json.Marshal(attributes)
	if err != nil {
		return fmt.Errorf("marshal attributes for keycloak client %s: %w", clientUUID, err)
	}
	representation["attributes"] = rawAttributes

	body, err := json.Marshal(representation)
	if err != nil {
		return fmt.Errorf("marshal keycloak client %s: %w", clientUUID, err)
	}
	if _, err := c.doRequest(ctx, http.MethodPut, path, body); err != nil {
		return fmt.Errorf("enable device authorization grant on keycloak client %s: %w", clientUUID, err)
	}
	return nil
}

type managementPermissions struct {
	Enabled          bool              `json:"enabled"`
	Resource         string            `json:"resource,omitempty"`
	ScopePermissions map[string]string `json:"scopePermissions,omitempty"`
}

type authzPolicy struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// EnsureE2ETokenExchange grants the hypershell-e2e client FGAP v1
// token-exchange onto targetClientUUID and, when present, hypershell-frontend.
// Area 4 exchanges onto the per-gateway client; area 9 exchanges onto the
// hypershell-frontend client, whose audience mapper emits the hypershell-api
// management API audience. Skip unless that client exists and is enabled: a
// present-but-disabled representation (Kind, local OpenShift, hub) must not
// enable admin-fine-grained-authz or attach token-exchange policies on the
// gateway reconcile path.
func (c *Client) EnsureE2ETokenExchange(ctx context.Context, targetClientUUID string) error {
	if targetClientUUID == "" {
		return fmt.Errorf("target client UUID is required for token-exchange")
	}

	e2e, err := c.getClient(ctx, e2eClientID)
	if err != nil {
		return fmt.Errorf("look up %s client: %w", e2eClientID, err)
	}
	if e2e == nil {
		slog.InfoContext(ctx, "Keycloak e2e client not present, skipping token-exchange grants", "client_id", e2eClientID)
		return nil
	}
	if !e2e.Enabled {
		slog.InfoContext(ctx, "Keycloak e2e client is present but disabled, skipping token-exchange grants", "client_id", e2eClientID)
		return nil
	}
	e2eUUID := e2e.ID
	if e2eUUID == "" {
		return fmt.Errorf("keycloak client %s is enabled but has no id", e2eClientID)
	}

	rmUUID, err := c.getClientUUID(ctx, realmManagementClientID)
	if err != nil {
		return fmt.Errorf("look up %s client: %w", realmManagementClientID, err)
	}
	if rmUUID == "" {
		return fmt.Errorf("keycloak client %s not found", realmManagementClientID)
	}

	// Enabling FGAP on the target client lazily initializes realm-management's
	// authorization resource server. Without it, the policy search/create
	// endpoints 404 on a fresh realm, so this must precede the policy work.
	targetPermID, err := c.enableTokenExchangePermissions(ctx, targetClientUUID)
	if err != nil {
		return err
	}

	policyID, err := c.ensureE2EClientPolicy(ctx, rmUUID, e2eUUID)
	if err != nil {
		return err
	}

	if err := c.attachPolicyToPermission(ctx, rmUUID, targetPermID, policyID); err != nil {
		return fmt.Errorf("grant token-exchange on client %s: %w", targetClientUUID, err)
	}

	frontendUUID, err := c.getClientUUID(ctx, frontendClientID)
	if err != nil {
		return fmt.Errorf("look up %s client: %w", frontendClientID, err)
	}
	if frontendUUID == "" || frontendUUID == targetClientUUID {
		return nil
	}
	frontendPermID, err := c.enableTokenExchangePermissions(ctx, frontendUUID)
	if err != nil {
		return err
	}
	if err := c.attachPolicyToPermission(ctx, rmUUID, frontendPermID, policyID); err != nil {
		return fmt.Errorf("grant token-exchange on %s: %w", frontendClientID, err)
	}
	return nil
}

// ensureE2EClientPolicy finds-or-creates the e2e requester's token-exchange client
// policy. It is a thin wrapper over the generalized ensureTokenExchangeClientPolicy
// so the e2e impersonation path and the CI federation path share one implementation
// (PLAT-CITR-11 generalization).
func (c *Client) ensureE2EClientPolicy(ctx context.Context, realmMgmtUUID, e2eClientUUID string) (string, error) {
	return c.ensureTokenExchangeClientPolicy(ctx, realmMgmtUUID, e2eClientUUID, e2eTokenExchangePolicyName)
}

// ensureTokenExchangeClientPolicy finds-or-creates a fine-grained authorization v1
// client policy named policyName that authorizes exactly requesterClientUUID to
// token-exchange. It is idempotent: an existing policy of that name is reused, and a
// 409 from a concurrent create re-reads rather than failing. This is the reusable
// building block for both the e2e impersonation requester and the CI federation
// requester (PLAT-CITR-11).
func (c *Client) ensureTokenExchangeClientPolicy(ctx context.Context, realmMgmtUUID, requesterClientUUID, policyName string) (string, error) {
	if id, err := c.findTokenExchangeClientPolicy(ctx, realmMgmtUUID, policyName); err != nil {
		return "", err
	} else if id != "" {
		return id, nil
	}

	payload, err := json.Marshal(map[string]interface{}{
		"name":             policyName,
		"logic":            "POSITIVE",
		"decisionStrategy": tokenExchangeDecisionStrategy,
		"clients":          []string{requesterClientUUID},
	})
	if err != nil {
		return "", fmt.Errorf("marshal %s policy: %w", policyName, err)
	}

	path := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/client", c.realm, realmMgmtUUID)
	resp, err := c.doRequestRaw(ctx, http.MethodPost, path, payload)
	if err != nil {
		return "", fmt.Errorf("create %s policy: %w", policyName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode == http.StatusConflict {
		id, err := c.findTokenExchangeClientPolicy(ctx, realmMgmtUUID, policyName)
		if err != nil {
			return "", err
		}
		if id == "" {
			return "", fmt.Errorf("create %s policy returned 409 but the policy was not found", policyName)
		}
		return id, nil
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("create %s policy returned %d: %s", policyName, resp.StatusCode, string(body))
	}

	var created authzPolicy
	if err := json.Unmarshal(body, &created); err != nil {
		return "", fmt.Errorf("parse %s policy: %w", policyName, err)
	}
	if created.ID == "" {
		return "", fmt.Errorf("create %s policy returned no id", policyName)
	}
	return created.ID, nil
}

func (c *Client) findTokenExchangeClientPolicy(ctx context.Context, realmMgmtUUID, policyName string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/search?name=%s",
		c.realm, realmMgmtUUID, url.QueryEscape(policyName))
	resp, err := c.doRequestRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", fmt.Errorf("search %s policy: %w", policyName, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)

	// Keycloak's policy search-by-name returns 404 (not an empty 200/204) when no
	// policy of that name exists yet, so treat it as "not found" and let the caller
	// create the policy rather than failing the reconcile.
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound || len(bytes.TrimSpace(body)) == 0 {
		return "", nil
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("search %s policy returned %d: %s", policyName, resp.StatusCode, string(body))
	}

	var found authzPolicy
	if err := json.Unmarshal(body, &found); err != nil {
		return "", fmt.Errorf("parse %s policy search: %w", policyName, err)
	}
	return found.ID, nil
}

func (c *Client) attachPolicyToPermission(ctx context.Context, realmMgmtUUID, permID, policyID string) error {
	associatedPath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/policy/%s/associatedPolicies",
		c.realm, realmMgmtUUID, permID)
	associatedBody, err := c.doRequest(ctx, http.MethodGet, associatedPath, nil)
	if err != nil {
		return fmt.Errorf("list token-exchange associated policies: %w", err)
	}
	var associated []authzPolicy
	if len(bytes.TrimSpace(associatedBody)) > 0 {
		if err := json.Unmarshal(associatedBody, &associated); err != nil {
			return fmt.Errorf("parse token-exchange associated policies: %w", err)
		}
	}
	for _, policy := range associated {
		if policy.ID == policyID {
			return nil
		}
	}

	permPath := fmt.Sprintf("/admin/realms/%s/clients/%s/authz/resource-server/permission/scope/%s",
		c.realm, realmMgmtUUID, permID)
	permBody, err := c.doRequest(ctx, http.MethodGet, permPath, nil)
	if err != nil {
		return fmt.Errorf("get token-exchange permission: %w", err)
	}

	var representation map[string]json.RawMessage
	if err := json.Unmarshal(permBody, &representation); err != nil {
		return fmt.Errorf("parse token-exchange permission: %w", err)
	}

	policyIDs := make([]string, 0, len(associated)+1)
	for _, policy := range associated {
		if policy.ID != "" {
			policyIDs = append(policyIDs, policy.ID)
		}
	}
	policyIDs = append(policyIDs, policyID)
	rawPolicies, err := json.Marshal(policyIDs)
	if err != nil {
		return fmt.Errorf("marshal token-exchange policies: %w", err)
	}
	representation["policies"] = rawPolicies

	if rawStrategy, ok := representation["decisionStrategy"]; !ok ||
		len(rawStrategy) == 0 ||
		bytes.Equal(bytes.TrimSpace(rawStrategy), []byte("null")) ||
		bytes.Equal(bytes.TrimSpace(rawStrategy), []byte(`""`)) {
		representation["decisionStrategy"] = json.RawMessage(`"` + tokenExchangeDecisionStrategy + `"`)
	}

	body, err := json.Marshal(representation)
	if err != nil {
		return fmt.Errorf("marshal token-exchange permission: %w", err)
	}
	if _, err := c.doRequest(ctx, http.MethodPut, permPath, body); err != nil {
		return fmt.Errorf("attach token-exchange policy: %w", err)
	}
	return nil
}

// enableTokenExchangePermissions enables fine-grained authorization v1 on a
// Keycloak client and returns its token-exchange scope-permission id.
func (c *Client) enableTokenExchangePermissions(ctx context.Context, targetClientUUID string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/management/permissions", c.realm, targetClientUUID)
	return c.enableTokenExchangeManagementPermissions(ctx, path, fmt.Sprintf("client %s", targetClientUUID))
}

// enableIdpTokenExchangePermissions enables fine-grained authorization v1 on a
// Keycloak identity provider and returns its token-exchange scope-permission id. It
// is the IdP analogue of enableTokenExchangePermissions and backs the IdP
// token-exchange grant in fgap-v1 mode (PLAT-CITR-11).
func (c *Client) enableIdpTokenExchangePermissions(ctx context.Context, idpAlias string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/identity-provider/instances/%s/management/permissions",
		c.realm, url.PathEscape(idpAlias))
	return c.enableTokenExchangeManagementPermissions(ctx, path, fmt.Sprintf("IdP %s", idpAlias))
}

// enableTokenExchangeManagementPermissions PUTs {enabled:true} to a management
// permissions endpoint (a client's or an IdP's) and returns the token-exchange
// scope-permission id, re-reading once if the PUT response omitted it. resourceDesc
// names the resource for error messages. This is the reusable building block shared
// by the e2e impersonation path and the CI federation fgap-v1 grants (PLAT-CITR-11).
func (c *Client) enableTokenExchangeManagementPermissions(ctx context.Context, path, resourceDesc string) (string, error) {
	payload, err := json.Marshal(managementPermissions{Enabled: true})
	if err != nil {
		return "", fmt.Errorf("marshal management permissions: %w", err)
	}

	body, err := c.doRequest(ctx, http.MethodPut, path, payload)
	if err != nil {
		return "", fmt.Errorf("enable management permissions on %s: %w", resourceDesc, err)
	}

	var perms managementPermissions
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &perms); err != nil {
			return "", fmt.Errorf("parse management permissions for %s: %w", resourceDesc, err)
		}
	}
	if permID := perms.ScopePermissions[tokenExchangeScope]; permID != "" {
		return permID, nil
	}

	getBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", fmt.Errorf("get management permissions for %s: %w", resourceDesc, err)
	}
	if err := json.Unmarshal(getBody, &perms); err != nil {
		return "", fmt.Errorf("parse management permissions for %s: %w", resourceDesc, err)
	}
	permID := perms.ScopePermissions[tokenExchangeScope]
	if permID == "" {
		return "", fmt.Errorf("%s has no token-exchange permission; enable admin-fine-grained-authz:v1", resourceDesc)
	}
	return permID, nil
}

func (c *Client) createClientRoles(ctx context.Context, clientUUID string) error {
	for _, roleName := range []string{"openshell-admin", "openshell-user"} {
		role := keycloakRole{Name: roleName}
		body, _ := json.Marshal(role)
		path := fmt.Sprintf("/admin/realms/%s/clients/%s/roles", c.realm, clientUUID)
		if _, err := c.doRequest(ctx, http.MethodPost, path, body); err != nil {
			return fmt.Errorf("create role %s: %w", roleName, err)
		}
	}
	return nil
}

func (c *Client) createProtocolMappers(ctx context.Context, clientUUID, gatewayName string) error {
	mappers := desiredGatewayProtocolMappers(gatewayName)[1:]

	path := fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", c.realm, clientUUID)
	for _, mapper := range mappers {
		body, _ := json.Marshal(mapper)
		if _, err := c.doRequest(ctx, http.MethodPost, path, body); err != nil {
			return fmt.Errorf("create mapper %s: %w", mapper.Name, err)
		}
	}
	return nil
}

func (c *Client) getClient(ctx context.Context, clientID string) (*keycloakClient, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients?clientId=%s", c.realm, url.QueryEscape(clientID))
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	var clients []keycloakClient
	if err := json.Unmarshal(respBody, &clients); err != nil {
		return nil, fmt.Errorf("parse client list: %w", err)
	}
	for i := range clients {
		if clients[i].ClientID == clientID {
			return &clients[i], nil
		}
	}
	return nil, nil
}

func (c *Client) getClientUUID(ctx context.Context, clientID string) (string, error) {
	kc, err := c.getClient(ctx, clientID)
	if err != nil {
		return "", err
	}
	if kc == nil {
		return "", nil
	}
	return kc.ID, nil
}

func (c *Client) listClientRoles(ctx context.Context, clientUUID string) ([]keycloakRole, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/roles", c.realm, clientUUID)
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var roles []keycloakRole
	if err := json.Unmarshal(respBody, &roles); err != nil {
		return nil, fmt.Errorf("parse client roles: %w", err)
	}
	return roles, nil
}

// EnsureConsoleClientConfig reconciles the full desired configuration of an
// existing console client so drift is corrected on every reconcile rather than
// only at creation. It updates the redirect URIs and web origins (which change
// when the console host / base domain changes -- a stale value breaks the OIDC
// redirect and CORS), re-asserts fullScopeAllowed=false and the confidential
// standard-flow flags (per-gateway isolation depends on fullScopeAllowed being
// false), upserts the protocol mappers (audience, client-roles, sub), and
// re-grants the gateway-client scope mappings. It is idempotent and safe to run
// each pass.
func (c *Client) EnsureConsoleClientConfig(ctx context.Context, consoleClientID, gatewayClientID, redirectURI, webOrigin string) error {
	consoleUUID, err := c.getClientUUID(ctx, consoleClientID)
	if err != nil {
		return fmt.Errorf("resolve console client %s: %w", consoleClientID, err)
	}
	if consoleUUID == "" {
		return fmt.Errorf("console client %s not found", consoleClientID)
	}
	if err := c.updateConsoleClientRepresentation(ctx, consoleUUID, consoleClientID, redirectURI, webOrigin); err != nil {
		return err
	}
	if err := c.ensureConsoleProtocolMappers(ctx, consoleUUID, gatewayClientID); err != nil {
		return err
	}
	return c.addConsoleScopeMappings(ctx, consoleUUID, gatewayClientID)
}

// updateConsoleClientRepresentation GET-merges the desired config fields onto the
// existing console client representation and PUTs it back, so fields Keycloak
// manages outside this set (e.g. the client secret) are preserved while the
// console-owned settings are reconciled to their desired values.
func (c *Client) updateConsoleClientRepresentation(ctx context.Context, consoleUUID, consoleClientID, redirectURI, webOrigin string) error {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, consoleUUID)
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return fmt.Errorf("get console client %s: %w", consoleClientID, err)
	}
	var rep map[string]interface{}
	if err := json.Unmarshal(respBody, &rep); err != nil {
		return fmt.Errorf("parse console client %s: %w", consoleClientID, err)
	}

	rep["publicClient"] = false
	rep["standardFlowEnabled"] = true
	rep["directAccessGrantsEnabled"] = false
	rep["serviceAccountsEnabled"] = false
	rep["fullScopeAllowed"] = false
	rep["redirectUris"] = []string{redirectURI}
	rep["webOrigins"] = []string{webOrigin}

	attrs, _ := rep["attributes"].(map[string]interface{})
	if attrs == nil {
		attrs = map[string]interface{}{}
	}
	attrs["pkce.code.challenge.method"] = "S256"
	rep["attributes"] = attrs
	rep["defaultClientScopes"] = []string{
		"profile", "email", "roles", "web-origins", "acr",
	}

	body, err := json.Marshal(rep)
	if err != nil {
		return fmt.Errorf("marshal console client %s: %w", consoleClientID, err)
	}
	if _, err := c.doRequest(ctx, http.MethodPut, path, body); err != nil {
		return fmt.Errorf("update console client %s: %w", consoleClientID, err)
	}
	return nil
}

// addConsoleScopeMappings grants the console client (by UUID) scope for every
// role defined on the gateway client. With fullScopeAllowed=false (required for
// per-gateway isolation), Keycloak filters every role mapper's output to the
// requesting client's scope, so without this grant the console access token
// omits hypershell.roles entirely and the gateway denies every request with
// "role 'openshell-user' required". Idempotent (re-POSTing existing scope
// mappings is a Keycloak no-op) and grants only this one gateway client's roles,
// so isolation is preserved. See EnsureConsoleClientConfig / ProvisionConsoleClient.
func (c *Client) addConsoleScopeMappings(ctx context.Context, consoleUUID, gatewayClientID string) error {
	gatewayUUID, err := c.getClientUUID(ctx, gatewayClientID)
	if err != nil {
		return fmt.Errorf("resolve gateway client %s: %w", gatewayClientID, err)
	}
	if gatewayUUID == "" {
		return fmt.Errorf("gateway client %s not found", gatewayClientID)
	}
	roles, err := c.listClientRoles(ctx, gatewayUUID)
	if err != nil {
		return fmt.Errorf("list roles on gateway client %s: %w", gatewayClientID, err)
	}
	if len(roles) == 0 {
		return nil
	}
	body, err := json.Marshal(roles)
	if err != nil {
		return fmt.Errorf("marshal scope mapping roles: %w", err)
	}
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/scope-mappings/clients/%s", c.realm, consoleUUID, gatewayUUID)
	if _, err := c.doRequest(ctx, http.MethodPost, path, body); err != nil {
		return fmt.Errorf("add console scope mappings from gateway client %s: %w", gatewayClientID, err)
	}
	return nil
}

func (c *Client) getClientRoleUUID(ctx context.Context, clientUUID, roleName string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/roles/%s", c.realm, clientUUID, url.PathEscape(roleName))
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}

	var role keycloakRole
	if err := json.Unmarshal(respBody, &role); err != nil {
		return "", fmt.Errorf("parse role: %w", err)
	}
	return role.ID, nil
}

func (c *Client) getUserUUID(ctx context.Context, username string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/users?username=%s&exact=true", c.realm, url.QueryEscape(username))
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}

	var users []keycloakUser
	if err := json.Unmarshal(respBody, &users); err != nil {
		return "", fmt.Errorf("parse user list: %w", err)
	}
	for _, u := range users {
		if u.Username == username {
			return u.ID, nil
		}
	}
	return "", &UserNotFoundError{Username: username}
}

func (c *Client) deleteClientByUUID(ctx context.Context, clientUUID string) error {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s", c.realm, clientUUID)
	_, err := c.doRequest(ctx, http.MethodDelete, path, nil)
	return err
}

func (c *Client) ensureToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.token != "" && time.Now().Before(c.tokenExpiry) {
		return c.token, nil
	}

	slog.InfoContext(ctx, "Acquiring Keycloak admin token", "url", c.serverURL, "realm", c.realm, "client_id", c.clientID)
	tokenURL := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", c.serverURL, c.realm)
	data := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return "", fmt.Errorf("create token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("token request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token endpoint returned %d: %s", resp.StatusCode, string(body))
	}

	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", fmt.Errorf("parse token response: %w", err)
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("empty access token from keycloak")
	}
	if tok.ExpiresIn <= 0 {
		tok.ExpiresIn = 300
	}

	c.token = tok.AccessToken
	c.tokenExpiry = time.Now().Add(time.Duration(float64(tok.ExpiresIn)*0.8) * time.Second)
	slog.InfoContext(ctx, "Acquired Keycloak admin token", "expires_in_seconds", tok.ExpiresIn)
	return c.token, nil
}

func (c *Client) doRequest(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	resp, err := c.doRequestRaw(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("keycloak %s %s returned %d: %s", method, path, resp.StatusCode, string(respBody))
	}
	return respBody, nil
}

func (c *Client) doRequestRaw(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("authenticate to keycloak: %w", err)
	}

	fullURL := c.serverURL + path
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return c.httpClient.Do(req)
}

// ProvisionConsoleClient creates a confidential Keycloak OIDC client for the
// web console, wires it to the given gateway client for audience and role
// mappers, and returns the new client's UUID and generated client secret.
func (c *Client) ProvisionConsoleClient(ctx context.Context, consoleClientID, gatewayClientID, redirectURI, webOrigin string) (clientUUID string, clientSecret string, err error) {
	slog.InfoContext(ctx, "Creating confidential Keycloak console client", "client_id", consoleClientID, "realm", c.realm)
	clientUUID, err = c.createConsoleClient(ctx, consoleClientID, gatewayClientID, redirectURI, webOrigin)
	if err != nil {
		return "", "", fmt.Errorf("create console keycloak client: %w", err)
	}
	slog.InfoContext(ctx, "Created Keycloak console client", "client_id", consoleClientID, "client_uuid", clientUUID)

	slog.InfoContext(ctx, "Creating protocol mappers on Keycloak console client", "client_id", consoleClientID)
	if err = c.createConsoleProtocolMappers(ctx, clientUUID, gatewayClientID); err != nil {
		slog.WarnContext(ctx, "Keycloak console protocol mapper creation failed, rolling back client", "client_id", consoleClientID, "error", err)
		if rollbackErr := c.deleteClientByUUID(ctx, clientUUID); rollbackErr != nil {
			slog.WarnContext(ctx, "Failed to roll back Keycloak console client after mapper creation failure", "client_id", consoleClientID, "error", rollbackErr)
		}
		return "", "", fmt.Errorf("create console protocol mappers: %w", err)
	}
	slog.InfoContext(ctx, "Created protocol mappers on Keycloak console client", "client_id", consoleClientID)

	slog.InfoContext(ctx, "Granting Keycloak console client scope for gateway client roles", "client_id", consoleClientID, "gateway_client_id", gatewayClientID)
	if err = c.addConsoleScopeMappings(ctx, clientUUID, gatewayClientID); err != nil {
		slog.WarnContext(ctx, "Keycloak console scope mapping failed, rolling back client", "client_id", consoleClientID, "error", err)
		if rollbackErr := c.deleteClientByUUID(ctx, clientUUID); rollbackErr != nil {
			slog.WarnContext(ctx, "Failed to roll back Keycloak console client after scope mapping failure", "client_id", consoleClientID, "error", rollbackErr)
		}
		return "", "", fmt.Errorf("grant console scope mappings: %w", err)
	}
	slog.InfoContext(ctx, "Granted Keycloak console client scope for gateway client roles", "client_id", consoleClientID, "gateway_client_id", gatewayClientID)

	slog.InfoContext(ctx, "Fetching Keycloak console client secret", "client_id", consoleClientID)
	clientSecret, err = c.getClientSecret(ctx, clientUUID)
	if err != nil {
		slog.WarnContext(ctx, "Keycloak console client secret fetch failed, rolling back client", "client_id", consoleClientID, "error", err)
		if rollbackErr := c.deleteClientByUUID(ctx, clientUUID); rollbackErr != nil {
			slog.WarnContext(ctx, "Failed to roll back Keycloak console client after secret fetch failure", "client_id", consoleClientID, "error", rollbackErr)
		}
		return "", "", fmt.Errorf("get console client secret: %w", err)
	}
	slog.InfoContext(ctx, "Provisioned Keycloak console client", "client_id", consoleClientID, "client_uuid", clientUUID)

	return clientUUID, clientSecret, nil
}

// DeleteConsoleClient removes the Keycloak client for a web console.
// Returns nil if the client does not exist.
func (c *Client) DeleteConsoleClient(ctx context.Context, consoleClientID string) error {
	slog.InfoContext(ctx, "Looking up Keycloak console client for deletion", "client_id", consoleClientID)
	clientUUID, err := c.getClientUUID(ctx, consoleClientID)
	if err != nil {
		return err
	}
	if clientUUID == "" {
		slog.InfoContext(ctx, "Keycloak console client not found, nothing to delete", "client_id", consoleClientID)
		return nil
	}
	slog.InfoContext(ctx, "Deleting Keycloak console client", "client_id", consoleClientID, "client_uuid", clientUUID)
	if err := c.deleteClientByUUID(ctx, clientUUID); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Deleted Keycloak console client", "client_id", consoleClientID)
	return nil
}

// GatewayClientSynced reports whether the desired gateway OIDC client is
// present and still has the control plane's managed settings, roles, and
// protocol mappers. Client representations and identifiers never enter metric
// labels or values.
func (c *Client) GatewayClientSynced(ctx context.Context, clientID string) (bool, error) {
	client, err := c.getClient(ctx, clientID)
	if err != nil {
		return false, fmt.Errorf("look up gateway client: %w", err)
	}
	if client == nil {
		return false, nil
	}
	if !client.Enabled || !client.PublicClient || !client.StandardFlowEnabled ||
		!client.DirectAccessGrantsEnabled || client.FullScopeAllowed ||
		client.Attributes["pkce.code.challenge.method"] != "S256" ||
		client.Attributes[deviceAuthorizationGrantAttribute] != "true" {
		return false, nil
	}
	roles, err := c.listClientRoles(ctx, client.ID)
	if err != nil {
		return false, fmt.Errorf("inspect gateway client roles: %w", err)
	}
	roleNames := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		roleNames[role.Name] = struct{}{}
	}
	for _, name := range []string{"openshell-admin", "openshell-user"} {
		if _, ok := roleNames[name]; !ok {
			return false, nil
		}
	}
	mappers, err := c.listClientProtocolMapperModels(ctx, client.ID)
	if err != nil {
		return false, fmt.Errorf("inspect gateway client protocol mappers: %w", err)
	}
	for _, desired := range desiredGatewayProtocolMappers(clientID) {
		actual, ok := mappers[desired.Name]
		if !ok || actual.Protocol != desired.Protocol || actual.ProtocolMapper != desired.ProtocolMapper {
			return false, nil
		}
		for key, value := range desired.Config {
			if actual.Config[key] != value {
				return false, nil
			}
		}
	}
	return true, nil
}

func (c *Client) createConsoleClient(ctx context.Context, consoleClientID, gatewayClientID, redirectURI, webOrigin string) (string, error) {
	payload := map[string]interface{}{
		"clientId":                  consoleClientID,
		"name":                      consoleClientID,
		"publicClient":              false,
		"standardFlowEnabled":       true,
		"directAccessGrantsEnabled": false,
		"serviceAccountsEnabled":    false,
		"fullScopeAllowed":          false,
		"redirectUris":              []string{redirectURI},
		"webOrigins":                []string{webOrigin},
		"attributes": map[string]string{
			"pkce.code.challenge.method": "S256",
		},
		"defaultClientScopes": []string{
			"profile", "email", "roles", "web-origins", "acr",
		},
	}

	body, _ := json.Marshal(payload)
	path := fmt.Sprintf("/admin/realms/%s/clients", c.realm)
	resp, err := c.doRequestRaw(ctx, http.MethodPost, path, body)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusConflict {
		return "", fmt.Errorf("keycloak client %s already exists", consoleClientID)
	}
	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("create console client returned %d: %s", resp.StatusCode, string(respBody))
	}

	location := resp.Header.Get("Location")
	parts := strings.Split(location, "/")
	if len(parts) == 0 {
		return "", fmt.Errorf("no client UUID in Location header")
	}
	return parts[len(parts)-1], nil
}

// desiredConsoleProtocolMappers is the canonical set of protocol mappers a
// console client must carry: the audience mapper (so the gateway accepts the
// token), the client-roles mapper (so hypershell.roles is populated), and the
// sub mapper. It is the single source of truth shared by the create and the
// reconcile (upsert) paths.
func desiredConsoleProtocolMappers(gatewayClientID string) []map[string]interface{} {
	return []map[string]interface{}{
		{
			"name":           "audience",
			"protocol":       "openid-connect",
			"protocolMapper": "oidc-audience-mapper",
			"config": map[string]string{
				"included.client.audience": gatewayClientID,
				"id.token.claim":           "false",
				"access.token.claim":       "true",
			},
		},
		{
			"name":           "client-roles",
			"protocol":       "openid-connect",
			"protocolMapper": "oidc-usermodel-client-role-mapper",
			"config": map[string]string{
				"claim.name":                           "hypershell.roles",
				"multivalued":                          "true",
				"jsonType.label":                       "String",
				"id.token.claim":                       "true",
				"access.token.claim":                   "true",
				"usermodel.clientRoleMapping.clientId": gatewayClientID,
			},
		},
		{
			"name":           "sub",
			"protocol":       "openid-connect",
			"protocolMapper": "oidc-sub-mapper",
			"config": map[string]string{
				"access.token.claim": "true",
			},
		},
	}
}

func (c *Client) createConsoleProtocolMappers(ctx context.Context, clientUUID, gatewayClientID string) error {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", c.realm, clientUUID)
	for _, mapper := range desiredConsoleProtocolMappers(gatewayClientID) {
		body, _ := json.Marshal(mapper)
		if _, err := c.doRequest(ctx, http.MethodPost, path, body); err != nil {
			return fmt.Errorf("create console mapper %s: %w", mapper["name"], err)
		}
	}
	return nil
}

// ensureConsoleProtocolMappers upserts the desired protocol mappers on an
// existing console client: a mapper missing by name is created, and one present
// is updated in place so a stale audience or client-roles config is corrected.
// Idempotent, so it is safe to run on every reconcile.
func (c *Client) ensureConsoleProtocolMappers(ctx context.Context, clientUUID, gatewayClientID string) error {
	existing, err := c.listClientProtocolMappers(ctx, clientUUID)
	if err != nil {
		return fmt.Errorf("list console protocol mappers: %w", err)
	}
	base := fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", c.realm, clientUUID)
	for _, mapper := range desiredConsoleProtocolMappers(gatewayClientID) {
		name, _ := mapper["name"].(string)
		if id, ok := existing[name]; ok {
			// PUT the desired representation over the existing mapper (Keycloak
			// requires the id in both the path and the body).
			mapper["id"] = id
			body, _ := json.Marshal(mapper)
			if _, err := c.doRequest(ctx, http.MethodPut, base+"/"+id, body); err != nil {
				return fmt.Errorf("update console mapper %s: %w", name, err)
			}
			continue
		}
		body, _ := json.Marshal(mapper)
		if _, err := c.doRequest(ctx, http.MethodPost, base, body); err != nil {
			return fmt.Errorf("create console mapper %s: %w", name, err)
		}
	}
	return nil
}

// listClientProtocolMappers returns the existing protocol mappers on a client,
// keyed by mapper name.
func (c *Client) listClientProtocolMappers(ctx context.Context, clientUUID string) (map[string]string, error) {
	mappers, err := c.listClientProtocolMapperModels(ctx, clientUUID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(mappers))
	for name, mapper := range mappers {
		out[name] = mapper.ID
	}
	return out, nil
}

func (c *Client) listClientProtocolMapperModels(ctx context.Context, clientUUID string) (map[string]protocolMapper, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/protocol-mappers/models", c.realm, clientUUID)
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var mappers []protocolMapper
	if err := json.Unmarshal(respBody, &mappers); err != nil {
		return nil, fmt.Errorf("parse protocol mappers: %w", err)
	}
	out := make(map[string]protocolMapper, len(mappers))
	for _, m := range mappers {
		out[m.Name] = m
	}
	return out, nil
}

func (c *Client) getClientSecret(ctx context.Context, clientUUID string) (string, error) {
	path := fmt.Sprintf("/admin/realms/%s/clients/%s/client-secret", c.realm, clientUUID)
	respBody, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}

	var secret struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(respBody, &secret); err != nil {
		return "", fmt.Errorf("parse client secret response: %w", err)
	}
	if secret.Value == "" {
		return "", fmt.Errorf("empty client secret returned for client uuid %s", clientUUID)
	}
	return secret.Value, nil
}
