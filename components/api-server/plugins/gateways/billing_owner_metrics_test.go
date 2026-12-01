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
