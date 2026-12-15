package gateways

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

func ptrBool(v bool) *bool     { return &v }
func ptrStr(v string) *string  { return &v }
func managedGateway() *Gateway { return &Gateway{WorkspaceMode: ptrStr("managed")} }
func sharedGateway() *Gateway  { return &Gateway{WorkspaceMode: ptrStr("shared")} }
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

// Verifies: OSG-SVCX-16.01
func TestServicePaging(t *testing.T) {
	items := []serviceItem{}
	for _, gw := range []string{"b", "a"} {
		for _, id := range []string{"s3", "s1", "s2"} {
			items = append(items, serviceItem{ID: id, GatewayID: gw, Gateway: "gw-" + gw, Name: "web", Sandbox: "box-" + id, Host: id + ".example"})
		}
	}
	req := httptest.NewRequest("GET", "/services?size=4&page=2&orderBy=name%20asc", nil)
	p, ok := parseServicePaging(req)
	if !ok {
		t.Fatal("valid paging rejected")
	}
	page, total := p.apply(items)
	if total != 6 || len(page) != 2 || page[0].GatewayID != "b" || page[0].ID != "s2" || page[1].ID != "s3" {
		t.Fatalf("unstable order or wrong page: total %d, %+v", total, page)
	}
	p, _ = parseServicePaging(httptest.NewRequest("GET", "/services?search=BOX-S1&gateway=gw-a", nil))
	if page, total = p.apply(items); total != 1 || page[0].GatewayID != "a" || page[0].ID != "s1" {
		t.Fatalf("search and gateway filter: total %d, %+v", total, page)
	}
	if p, _ = parseServicePaging(httptest.NewRequest("GET", "/services", nil)); p.size != 20 {
		t.Fatalf("default size %d", p.size)
	}
	for _, q := range []string{"size=0", "size=101", "page=0", "orderBy=secret%20asc", "orderBy=name%20up", "search=" + strings.Repeat("x", 2100)} {
		if _, ok := parseServicePaging(httptest.NewRequest("GET", "/services?"+q, nil)); ok {
			t.Errorf("%s accepted", q)
		}
	}
}
