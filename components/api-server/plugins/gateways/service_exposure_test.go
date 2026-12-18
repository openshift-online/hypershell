package gateways

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

func ptrBool(v bool) *bool    { return &v }
func ptrStr(v string) *string { return &v }
func managedGateway() *Gateway {
	return &Gateway{ClusterId: "test-cluster", WorkspaceMode: ptrStr("managed")}
}
func sharedGateway() *Gateway {
	return &Gateway{ClusterId: "test-cluster", WorkspaceMode: ptrStr("shared")}
}
func withManager() context.Context {
	return context.WithValue(context.Background(), serviceManagerKey{}, true)
}

// Verifies: OSG-SVCX-02.04, OSG-SVCX-03.03
func TestExposureChangeDoesNotAdvanceGeneration(t *testing.T) {
	current := managedGateway()
	current.ServiceDiscoveryEnabled = ptrBool(true)
	next := *current
	next.ServiceDiscoveryEnabled = ptrBool(false)
	next.ServiceExposureGeneration = current.ServiceExposureGeneration + 1
	if desiredStateChanged(current, &next) {
		t.Fatal("an exposure change must not advance generation or reopen provisioning")
	}
}

// Verifies: OSG-SVCX-02.03, OSG-SVCX-03.05
func TestNonOwnerWritesPreserveExposure(t *testing.T) {
	for _, kind := range []rbac.GatewayWriterKind{rbac.GatewayWriterControlPlane, rbac.GatewayWriterUser} {
		current := managedGateway()
		current.ServiceDiscoveryEnabled = ptrBool(false)
		current.ServiceExposureGeneration = 4
		current.ObservedServiceExposureGeneration = 3
		current.ServiceExposureState = ptrStr("disabled")
		// A status replacement built from a stale read carries no setting.
		incoming := *current
		incoming.ServiceDiscoveryEnabled = nil
		incoming.ServiceExposureGeneration = 0
		incoming.ObservedServiceExposureGeneration = 9
		incoming.ServiceExposureState = ptrStr("enabled")
		err := enforceGatewayFieldPolicyUpdate(context.Background(), kind, current, &incoming)
		if kind == rbac.GatewayWriterUser {
			if err == nil {
				t.Fatal("a user write outside the owner/admin PATCH must not change the setting")
			}
			continue
		}
		if err != nil {
			t.Fatalf("control-plane write rejected: %v", err)
		}
		if incoming.ServiceDiscoveryEnabled == nil || *incoming.ServiceDiscoveryEnabled || incoming.ServiceExposureGeneration != 4 ||
			incoming.ObservedServiceExposureGeneration != 3 || *incoming.ServiceExposureState != "disabled" {
			t.Fatalf("control-plane write changed exposure fields: %+v", incoming)
		}
	}
}

// Verifies: OSG-SVCX-02
func TestStoredExposureChoiceCannotBeCleared(t *testing.T) {
	current := managedGateway()
	current.ServiceDiscoveryEnabled = ptrBool(true)
	incoming := *current
	incoming.ServiceDiscoveryEnabled = nil
	if enforceGatewayFieldPolicyUpdate(withManager(), rbac.GatewayWriterUser, current, &incoming) == nil {
		t.Fatal("a stored exposure choice must not return to absent")
	}
}

// Verifies: OSG-SVCX-02.01, OSG-SVCX-02.02, OSG-SVCX-01.01
func TestExposureStateDerivation(t *testing.T) {
	t.Setenv(serviceClustersEnv, "test-cluster")
	pending := managedGateway()
	pending.ServiceDiscoveryEnabled = ptrBool(false)
	pending.ServiceExposureGeneration = 2
	pending.ObservedServiceExposureGeneration = 1
	pending.ServiceExposureState = ptrStr("enabled")
	observed := managedGateway()
	observed.ServiceDiscoveryEnabled = ptrBool(true)
	observed.ServiceExposureGeneration = 1
	observed.ObservedServiceExposureGeneration = 1
	observed.ServiceExposureState = ptrStr("unavailable")
	created := managedGateway()
	created.ServiceDiscoveryEnabled = ptrBool(true)
	created.ServiceExposureGeneration = 1
	for name, tc := range map[string]struct {
		gw   *Gateway
		want string
	}{
		"migrated row records no choice": {managedGateway(), "not_evaluated"},
		"shared mode is ineligible":      {sharedGateway(), "ineligible"},
		"new managed gateway":            {created, "enabling"},
		"pending opt-out":                {pending, "disabling"},
		"controller observation":         {observed, "unavailable"},
	} {
		if got := tc.gw.exposureState(); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// The service collections validate STD-API-02 parameters with the shared
// search language and name the rejected parameter; search, order and paging
// run in SQL (see TestServiceCollectionPagesInSQL).
// Verifies: OSG-SVCX-16, STD-API-02.01
func TestServiceQueryParameters(t *testing.T) {
	q, svcErr := parseServiceQuery(httptest.NewRequest("GET", "/services?size=4&page=2&orderBy=name%20asc,host%20desc&gateway=gw-a", nil), true)
	if svcErr != nil {
		t.Fatalf("valid query rejected: %v", svcErr)
	}
	if q.Size != 4 || q.Offset() != 4 || len(q.OrderBy) != 2 || q.OrderBy[1].Field != "host" || !q.OrderBy[1].Desc || q.gateway != "gw-a" {
		t.Fatalf("parsed %+v", q)
	}
	if q, _ = parseServiceQuery(httptest.NewRequest("GET", "/services", nil), true); q.Size != 20 || len(q.OrderBy) != 2 || q.OrderBy[0].Field != "gateway" || q.OrderBy[1].Field != "name" {
		t.Fatalf("defaults %+v", q)
	}
	if q, _ = parseServiceQuery(httptest.NewRequest("GET", "/gateways/g/services?gateway=other", nil), false); q.gateway != "" {
		t.Fatal("the per-gateway collection took a gateway filter")
	}
	search := url.QueryEscape("name ilike '%web%' or (sandbox = 'demo' and workspace in ('default'))")
	if q, svcErr = parseServiceQuery(httptest.NewRequest("GET", "/services?search="+search, nil), true); svcErr != nil || len(q.Search.Terms()) != 3 {
		t.Fatalf("search language rejected: %v", svcErr)
	}
	for query, param := range map[string]string{
		"size=0":                                "size",
		"size=101":                              "size",
		"page=0":                                "page",
		"orderBy=secret%20asc":                  "orderBy",
		"orderBy=workspace%20asc":               "orderBy",
		"orderBy=name%20up":                     "orderBy",
		"search=BOX-S1":                         "search",
		"search=" + url.QueryEscape("id = 'x'"): "search",
		"gateway=" + strings.Repeat("g", 257):   "gateway",
		"search=" + strings.Repeat("x", 2100):   "query string",
	} {
		_, svcErr := parseServiceQuery(httptest.NewRequest("GET", "/services?"+query, nil), true)
		if svcErr == nil || !strings.Contains(svcErr.Reason, param) {
			t.Errorf("%s: got %v, want a 400 naming %s", query, svcErr, param)
		}
	}
}

// Verifies: OSG-SVCX-14
// applied reports whether the desired policy equals the access the controller
// last reported, also when an unapplied change is switched back.
func TestSwitchPolicyApplied(t *testing.T) {
	for _, tc := range []struct {
		name        string
		access      string
		applied     bool
		to          string
		wantApplied bool
	}{
		{"new installation to public", "authenticated", true, "public", false},
		{"unapplied public switched back", "public", false, "authenticated", true},
		{"applied public to sso", "public", true, "authenticated", false},
		{"unapplied revocation switched back", "authenticated", false, "public", true},
		{"same policy keeps applied", "public", false, "public", false},
	} {
		got := switchPolicy(serviceItem{Access: tc.access, Applied: tc.applied}, tc.to)
		if got.Access != tc.to || got.Applied != tc.wantApplied {
			t.Errorf("%s: got access %q applied %v, want %q %v", tc.name, got.Access, got.Applied, tc.to, tc.wantApplied)
		}
	}
}
