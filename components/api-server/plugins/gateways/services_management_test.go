package gateways

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// Verifies: SEC-RBAC-40.01, SEC-RBAC-40.02
func TestServiceManagementBindings(t *testing.T) {
	a, b, c := "owned", "administered", "other"
	h := gatewayHandler{enforceRBAC: true}
	bindings := []rbac.BindingSummary{
		{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &a},
		{RoleName: "platform:admin", Scope: "platform"},
		{RoleName: "gateway:admin", Scope: "gateway", GatewayID: &b},
		{RoleName: "gateway:viewer", Scope: "gateway", GatewayID: &c},
		{RoleName: "gateway:owner", Scope: "platform", GatewayID: &c},
	}
	if !h.canManageServices(bindings, a) || !h.canManageServices(bindings, b) || h.canManageServices(bindings, c) || h.canManageServices(nil, a) {
		t.Fatal("service management must require owner or admin on this gateway")
	}
	on, off := true, false
	current := &Gateway{ServiceDiscoveryEnabled: &on}
	next := &Gateway{ServiceDiscoveryEnabled: &off}
	manager := context.WithValue(t.Context(), serviceManagerKey{}, true)
	if err := enforceGatewayFieldPolicyUpdate(manager, rbac.GatewayWriterUser, current, next); err != nil {
		t.Fatal(err)
	}
	if enforceGatewayFieldPolicyUpdate(withTargetBundleWriter(t.Context()), rbac.GatewayWriterUser, current, next) == nil {
		t.Fatal("platform authority leaked into service policy")
	}
	next.TargetBundle = &b
	if enforceGatewayFieldPolicyUpdate(manager, rbac.GatewayWriterUser, current, next) == nil {
		t.Fatal("service management leaked into bundle policy")
	}
}

type serviceTestBindings []rbac.BindingSummary

func (b serviceTestBindings) FindBindingsByUserID(context.Context, string) ([]rbac.BindingSummary, error) {
	return b, nil
}

// Verifies: SEC-RBAC-40.01
func TestServiceHandlerDeniesForeignGatewayBeforeInventoryLookup(t *testing.T) {
	owned, foreign := "a", "b"
	h := gatewayHandler{enforceRBAC: true, bindingLookup: serviceTestBindings{
		{Scope: "gateway", RoleName: "gateway:owner", GatewayID: &owned},
		{Scope: "gateway", RoleName: "gateway:admin", GatewayID: &owned},
		{Scope: "gateway", RoleName: "gateway:viewer", GatewayID: &foreign},
		{Scope: "platform", RoleName: "platform:admin"},
	}}
	for _, method := range []string{http.MethodGet, http.MethodPatch, http.MethodPost} {
		ctx := context.WithValue(t.Context(), rbac.ContextUserIDKey, "user")
		req := httptest.NewRequestWithContext(ctx, method, "/api/hypershell/v1/gateways/b/services", nil)
		w := httptest.NewRecorder()
		h.services(w, mux.SetURLVars(req, map[string]string{"id": foreign}))
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s returned %d", method, w.Code)
		}
	}
}
