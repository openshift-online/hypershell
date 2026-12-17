package rbac

import (
	"net/http"
	"testing"

	"github.com/golang-jwt/jwt/v4"
)

// Verifies: GTW-ACC-16.06
func TestAccessServiceAccountLookupHidesTheGatewayFromNonMembers(t *testing.T) {
	const route = "/api/hypershell/v1/gateways/{gateway_id}/access/service_account"
	const path = "/api/hypershell/v1/gateways/gw-1/access/service_account?client_id=hs-psa-abc"
	claims := jwt.MapClaims{"preferred_username": "caller", "sub": "caller-sub"}
	config := AuthzConfig{EnforceRBAC: true}

	// A caller with no role on the gateway gets 404, so the gateway's
	// existence is not disclosed.
	other := authorizationLookup{bindings: []BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: strPtr("gw-2")}}}
	if reached, code := serveREST(t, nil, other, nil, config, http.MethodGet, route, path, claims); reached || code != http.StatusNotFound {
		t.Fatalf("non-member: reached=%v status=%d, want 404", reached, code)
	}

	// A viewer reaches the handler, which refuses the lookup with 403.
	viewer := authorizationLookup{bindings: []BindingSummary{{RoleName: "gateway:viewer", Scope: "gateway", GatewayID: strPtr("gw-1")}}}
	if reached, code := serveREST(t, nil, viewer, nil, config, http.MethodGet, route, path, claims); !reached || code != http.StatusOK {
		t.Fatalf("viewer: reached=%v status=%d, want the handler", reached, code)
	}
}
