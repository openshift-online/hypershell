package rbac

import (
	"context"
	"net/http"
	"testing"
)

// Verifies: SEC-RBAC-37
// dashboard:viewer grants only the read surface the operational dashboard's
// API-backed panels need, and nothing that writes or manages access.

var dashboardViewerOnly = []BindingSummary{{RoleName: "dashboard:viewer", Scope: "global"}}

func TestIsAuthorized_DashboardViewerReadSurface(t *testing.T) {
	allowed := []struct {
		name                                    string
		method, resource, resourceID, gatewayID string
	}{
		{"list gateways", http.MethodGet, "gateways", "", ""},
		{"read any gateway", http.MethodGet, "gateways", "gw-1", "gw-1"},
		{"list managed clusters", http.MethodGet, "managed_clusters", "", ""},
		{"read a managed cluster", http.MethodGet, "managed_clusters", "mc-1", ""},
		{"list a gateway's access grants", http.MethodGet, "access", "", "gw-1"},
	}
	for _, tc := range allowed {
		t.Run(tc.name, func(t *testing.T) {
			if !isAuthorized(tc.method, tc.resource, tc.resourceID, tc.gatewayID, dashboardViewerOnly, nil, false) {
				t.Errorf("dashboard:viewer should be authorized for %s %s", tc.method, tc.resource)
			}
		})
	}
}

func TestIsAuthorized_DashboardViewerCannotWriteOrManage(t *testing.T) {
	denied := []struct {
		name                                    string
		method, resource, resourceID, gatewayID string
	}{
		{"create gateway", http.MethodPost, "gateways", "", ""},
		{"modify gateway", http.MethodPatch, "gateways", "gw-1", "gw-1"},
		{"delete gateway", http.MethodDelete, "gateways", "gw-1", "gw-1"},
		{"create managed cluster", http.MethodPost, "managed_clusters", "", ""},
		{"delete managed cluster", http.MethodDelete, "managed_clusters", "mc-1", ""},
		{"grant gateway access", http.MethodPost, "access", "", "gw-1"},
		{"change a grant", http.MethodPatch, "access", "user-1", "gw-1"},
		{"revoke a grant", http.MethodDelete, "access", "user-1", "gw-1"},
		{"read sandbox events", http.MethodGet, "sandbox_events", "", "gw-1"},
		{"list service accounts", http.MethodGet, "service_accounts", "", "gw-1"},
		{"list users", http.MethodGet, "users", "", ""},
	}
	for _, tc := range denied {
		t.Run(tc.name, func(t *testing.T) {
			if isAuthorized(tc.method, tc.resource, tc.resourceID, tc.gatewayID, dashboardViewerOnly, nil, false) {
				t.Errorf("dashboard:viewer must not be authorized for %s %s", tc.method, tc.resource)
			}
		})
	}
	if CanEditGateway(dashboardViewerOnly, "gw-1") {
		t.Error("CanEditGateway must be false for dashboard:viewer")
	}
	if CanDeleteGateway(dashboardViewerOnly, "gw-1") {
		t.Error("CanDeleteGateway must be false for dashboard:viewer")
	}
}

func TestHasDashboardViewerRole(t *testing.T) {
	withRoles := func(roles ...string) context.Context {
		return context.WithValue(context.Background(), ContextJWTRolesKey, roles)
	}
	if !HasDashboardViewerRole(withRoles("dashboard:viewer"), "user-1") {
		t.Error("dashboard:viewer realm role should be detected")
	}
	if HasDashboardViewerRole(withRoles("dashboard:viewer"), "") {
		t.Error("an anonymous caller must not be treated as a dashboard viewer")
	}
	if HasDashboardViewerRole(withRoles("gateway:creator", "fleet:reader"), "user-1") {
		t.Error("other roles must not imply dashboard:viewer")
	}
}
