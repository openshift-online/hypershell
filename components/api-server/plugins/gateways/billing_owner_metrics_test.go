package gateways

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type fakeBillingOwnerSource struct {
	owners []GatewayBillingOwner
	err    error
}

func (f fakeBillingOwnerSource) BillingOwners(context.Context) ([]GatewayBillingOwner, error) {
	return f.owners, f.err
}

// Verifies: API-OBS-12.01
func TestGatewayBillingOwnerCollector_OneSeriesPerGateway(t *testing.T) {
	collector := newGatewayBillingOwnerCollector(fakeBillingOwnerSource{owners: []GatewayBillingOwner{
		{GatewayID: "gw-a", Namespace: "openshell-aaaaaaaaaaaaaaaa", OwnerID: "user-1"},
		{GatewayID: "gw-b", Namespace: "openshell-bbbbbbbbbbbbbbbb", OwnerID: "user-2"},
	}})

	want := `
# HELP hypershell_gateway_billing_owner_info ` + billingOwnerHelp + `
# TYPE hypershell_gateway_billing_owner_info gauge
hypershell_gateway_billing_owner_info{gateway_id="gw-a",gateway_namespace="openshell-aaaaaaaaaaaaaaaa",owner_id="user-1"} 1
hypershell_gateway_billing_owner_info{gateway_id="gw-b",gateway_namespace="openshell-bbbbbbbbbbbbbbbb",owner_id="user-2"} 1
`
	if err := testutil.CollectAndCompare(collector, strings.NewReader(want), "hypershell_gateway_billing_owner_info"); err != nil {
		t.Fatal(err)
	}
}

// Verifies: API-OBS-12.04
func TestGatewayBillingOwnerCollector_LabelsCarryIDsOnly(t *testing.T) {
	collector := newGatewayBillingOwnerCollector(fakeBillingOwnerSource{})
	desc := collector.desc.String()
	for _, label := range []string{"gateway_id", "gateway_namespace", "owner_id"} {
		if !strings.Contains(desc, label) {
			t.Fatalf("label %q missing from %s", label, desc)
		}
	}
	for _, forbidden := range []string{"username", "email", "name\""} {
		if strings.Contains(desc, "\""+forbidden) || strings.Contains(desc, forbidden+"\"") {
			t.Fatalf("label %q must not be exported: %s", forbidden, desc)
		}
	}
}

func TestGatewayBillingOwnerCollector_QueryErrorIsReported(t *testing.T) {
	collector := newGatewayBillingOwnerCollector(fakeBillingOwnerSource{err: errors.New("db down")})
	reg := prometheus.NewRegistry()
	reg.MustRegister(collector)
	if _, err := reg.Gather(); err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("gather error = %v, want the query error", err)
	}
}

// Verifies: API-OBS-13.01
func TestGatewayBillingOwnerCollector_OneNamePerOwner(t *testing.T) {
	jane := "Jane Doe"
	blank := "   "
	collector := newGatewayBillingOwnerCollector(fakeBillingOwnerSource{owners: []GatewayBillingOwner{
		{GatewayID: "gw-a", Namespace: "openshell-aaaaaaaaaaaaaaaa", OwnerID: "user-1", OwnerDisplayName: &jane, OwnerUsername: "jdoe"},
		{GatewayID: "gw-b", Namespace: "openshell-bbbbbbbbbbbbbbbb", OwnerID: "user-1", OwnerDisplayName: &jane, OwnerUsername: "jdoe"},
		{GatewayID: "gw-c", Namespace: "openshell-cccccccccccccccc", OwnerID: "user-2", OwnerDisplayName: &blank, OwnerUsername: "rsmith"},
		{GatewayID: "gw-d", Namespace: "openshell-dddddddddddddddd", OwnerID: "user-3", OwnerUsername: "alex@example.com"},
	}})

	want := `
# HELP hypershell_billing_owner_info ` + ownerNameHelp + `
# TYPE hypershell_billing_owner_info gauge
hypershell_billing_owner_info{owner_id="user-1",owner_name="Jane Doe"} 1
hypershell_billing_owner_info{owner_id="user-2",owner_name="rsmith"} 1
hypershell_billing_owner_info{owner_id="user-3",owner_name="alex"} 1
`
	if err := testutil.CollectAndCompare(collector, strings.NewReader(want), "hypershell_billing_owner_info"); err != nil {
		t.Fatal(err)
	}
}

// Verifies: API-OBS-13.02
func TestBillingOwnerName(t *testing.T) {
	long := strings.Repeat("é", 70)
	bad := "Ann\xffe"
	cases := []struct {
		name     string
		display  *string
		username string
		want     string
	}{
		{"display name wins", ptr("  Jane Doe "), "jdoe", "Jane Doe"},
		{"no display name", nil, "jdoe", "jdoe"},
		{"empty display name", ptr(""), "jdoe", "jdoe"},
		{"email-like username is cut at @", nil, "jane.doe@example.com", "jane.doe"},
		{"display name keeps its @", ptr("Team @ HQ"), "x", "Team @ HQ"},
		{"truncated to 64 runes", &long, "x", strings.Repeat("é", ownerNameMaxRunes)},
		{"invalid UTF-8 dropped", &bad, "x", "Anne"},
		{"nothing known", nil, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := billingOwnerName(tc.display, tc.username); got != tc.want {
				t.Fatalf("billingOwnerName = %q, want %q", got, tc.want)
			}
		})
	}
}
