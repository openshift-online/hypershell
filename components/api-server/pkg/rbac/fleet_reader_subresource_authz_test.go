package rbac

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/golang-jwt/jwt/v4"
)

const (
	accessCollectionRoute   = "/api/hypershell/v1/gateways/{gateway_id}/access"
	saCollectionRoute       = "/api/hypershell/v1/gateways/{gateway_id}/service_accounts"
	saItemRoute             = "/api/hypershell/v1/gateways/{gateway_id}/service_accounts/{service_account_id}"
	accessItemRoute         = "/api/hypershell/v1/gateways/{gateway_id}/access/{user_id}"
	accessDirectoryRoute    = "/api/hypershell/v1/gateways/{gateway_id}/access/directory"
	accessLookupRoute       = "/api/hypershell/v1/gateways/{gateway_id}/access/service_account"
	saRevokeRoute           = "/api/hypershell/v1/gateways/{gateway_id}/service_accounts/{service_account_id}/revoke"
	saRoleRoute             = "/api/hypershell/v1/gateways/{gateway_id}/service_accounts/{service_account_id}/role"
	fleetReaderTestUsername = "prober"
)

func fleetReaderOnly() authorizationLookup {
	return authorizationLookup{bindings: []BindingSummary{{RoleName: roleFleetReader, Scope: "global"}}}
}

func fleetReaderClaims() jwt.MapClaims {
	return jwt.MapClaims{"preferred_username": fleetReaderTestUsername, "sub": "prober-sub"}
}

// Verifies: SEC-RBAC-29.07, SEC-RBAC-29.08
// fleet:reader reaches the collection GET of any gateway's access grants and
// OpenShellGatewayServiceAccounts without a gateway binding.
func TestFleetReaderReachesGatewaySubresourceLists(t *testing.T) {
	config := AuthzConfig{EnforceRBAC: true}
	for _, tc := range []struct{ route, path string }{
		{accessCollectionRoute, "/api/hypershell/v1/gateways/gw-1/access"},
		{saCollectionRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts"},
		{saCollectionRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts?page=2&size=50"},
	} {
		reached, code := serveREST(t, nil, fleetReaderOnly(), nil, config, http.MethodGet, tc.route, tc.path, fleetReaderClaims())
		if !reached || code != http.StatusOK {
			t.Errorf("GET %s: reached=%v status=%d, want the handler", tc.path, reached, code)
		}
	}
}

// Verifies: SEC-RBAC-29.09, SEC-RBAC-29.11
// Every other operation on the access sub-resource is refused with 403 (the
// caller can read the gateway, GTW-ACC-08); every other operation on the
// service-account sub-resource is refused with 404 (no gateway binding,
// OSG-SACC). None reaches a handler, so none can return a secret.
func TestFleetReaderRefusedOtherSubresourceOperations(t *testing.T) {
	config := AuthzConfig{EnforceRBAC: true}
	for _, tc := range []struct {
		name   string
		method string
		route  string
		path   string
		want   int
	}{
		{"grant", http.MethodPost, accessCollectionRoute, "/api/hypershell/v1/gateways/gw-1/access", http.StatusForbidden},
		{"change role", http.MethodPatch, accessItemRoute, "/api/hypershell/v1/gateways/gw-1/access/u-1", http.StatusForbidden},
		{"revoke access", http.MethodDelete, accessItemRoute, "/api/hypershell/v1/gateways/gw-1/access/u-1", http.StatusForbidden},
		{"directory search", http.MethodGet, accessDirectoryRoute, "/api/hypershell/v1/gateways/gw-1/access/directory?q=ali", http.StatusForbidden},
		{"client ID lookup", http.MethodGet, accessLookupRoute, "/api/hypershell/v1/gateways/gw-1/access/service_account?client_id=hs-psa-x", http.StatusForbidden},
		{"create service account", http.MethodPost, saCollectionRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts", http.StatusNotFound},
		{"get service account", http.MethodGet, saItemRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts/sa-1", http.StatusNotFound},
		{"delete service account", http.MethodDelete, saItemRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts/sa-1", http.StatusNotFound},
		{"revoke service account", http.MethodPost, saRevokeRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts/sa-1/revoke", http.StatusNotFound},
		{"change service account role", http.MethodPost, saRoleRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts/sa-1/role", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached, code := serveREST(t, nil, fleetReaderOnly(), nil, config, tc.method, tc.route, tc.path, fleetReaderClaims())
			if reached || code != tc.want {
				t.Errorf("%s %s: reached=%v status=%d, want %d without reaching the handler", tc.method, tc.path, reached, code, tc.want)
			}
		})
	}
}

// Without fleet:reader, a caller with no binding on the gateway still gets an
// existence-hiding 404 on the access and service-account lists.
func TestNonMemberStillHiddenFromGatewaySubresourceLists(t *testing.T) {
	config := AuthzConfig{EnforceRBAC: true}
	other := authorizationLookup{bindings: []BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: strPtr("gw-2")}}}
	for _, tc := range []struct{ route, path string }{
		{accessCollectionRoute, "/api/hypershell/v1/gateways/gw-1/access"},
		{saCollectionRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts"},
	} {
		reached, code := serveREST(t, nil, other, nil, config, http.MethodGet, tc.route, tc.path, fleetReaderClaims())
		if reached || code != http.StatusNotFound {
			t.Errorf("GET %s: reached=%v status=%d, want 404", tc.path, reached, code)
		}
	}
}

// fleet:reader combined with a gateway:owner binding keeps the full owner
// authority: the binding, not fleet:reader, authorizes the other operations.
func TestFleetReaderWithOwnerBindingKeepsOwnerOperations(t *testing.T) {
	config := AuthzConfig{EnforceRBAC: true}
	both := authorizationLookup{bindings: []BindingSummary{
		{RoleName: roleFleetReader, Scope: "global"},
		{RoleName: "gateway:owner", Scope: "gateway", GatewayID: strPtr("gw-1")},
	}}
	if reached, code := serveREST(t, nil, both, nil, config, http.MethodPost, saCollectionRoute, "/api/hypershell/v1/gateways/gw-1/service_accounts", fleetReaderClaims()); !reached || code != http.StatusOK {
		t.Errorf("owner create: reached=%v status=%d, want the handler", reached, code)
	}
	if reached, code := serveREST(t, nil, both, nil, config, http.MethodPost, accessCollectionRoute, "/api/hypershell/v1/gateways/gw-1/access", fleetReaderClaims()); !reached || code != http.StatusOK {
		t.Errorf("owner grant: reached=%v status=%d, want the handler", reached, code)
	}
}

// isFleetReaderListRead admits only the collection GET of the two
// sub-resources, and only for fleet:reader.
func TestIsFleetReaderListReadMatchesOnlyCollectionGET(t *testing.T) {
	reader := []BindingSummary{{RoleName: roleFleetReader, Scope: "global"}}
	cases := []struct {
		name       string
		method     string
		resource   string
		gatewayID  string
		collection bool
		bindings   []BindingSummary
		want       bool
	}{
		{"access list", http.MethodGet, "access", "gw-1", true, reader, true},
		{"service account list", http.MethodGet, "service_accounts", "gw-1", true, reader, true},
		{"not a collection", http.MethodGet, "access", "gw-1", false, reader, false},
		{"write", http.MethodPost, "service_accounts", "gw-1", true, reader, false},
		{"other resource", http.MethodGet, "sandbox_events", "gw-1", true, reader, false},
		{"no gateway", http.MethodGet, "access", "", true, reader, false},
		{"no fleet reader", http.MethodGet, "access", "gw-1", true, []BindingSummary{{RoleName: "gateway:creator", Scope: "global"}}, false},
	}
	for _, tc := range cases {
		if got := isFleetReaderListRead(tc.method, tc.resource, tc.gatewayID, tc.collection, tc.bindings); got != tc.want {
			t.Errorf("%s: isFleetReaderListRead = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// isGatewaySubresourceCollection matches only the exact collection path when no
// route is known (the path fallback).
func TestIsGatewaySubresourceCollectionPathFallback(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/hypershell/v1/gateways/gw-1/access":                 true,
		"/api/hypershell/v1/gateways/gw-1/access/":                true,
		"/api/hypershell/v1/gateways/gw-1/access/directory":       false,
		"/api/hypershell/v1/gateways/gw-1/access/service_account": false,
		"/api/hypershell/v1/gateways/gw-1/access/u-1":             false,
		"/api/hypershell/v1/gateways//access":                     false,
		"/api/hypershell/v1/managed_clusters/gw-1/access":         false,
		"/api/hypershell/ext/gateways/gw-1/access":                false,
	} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if got := isGatewaySubresourceCollection(r, "access"); got != want {
			t.Errorf("isGatewaySubresourceCollection(%q) = %v, want %v", path, got, want)
		}
	}
}
