package platformServiceAccounts

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type fakeCostCenterSource struct {
	rows []AccountCostCenter
	err  error
}

func (f fakeCostCenterSource) CostCenters(context.Context) ([]AccountCostCenter, error) {
	return f.rows, f.err
}

func TestCostCenterCollectorOneSeriesPerAccount(t *testing.T) {
	collector := newCostCenterCollector(fakeCostCenterSource{rows: []AccountCostCenter{
		{OwnerID: "user-1", CostCenter: "cc-1042"},
		{OwnerID: "user-2", CostCenter: "cc-2000"},
	}})
	want := `
# HELP hypershell_platform_service_account_info ` + costCenterHelp + `
# TYPE hypershell_platform_service_account_info gauge
hypershell_platform_service_account_info{cost_center="cc-1042",owner_id="user-1"} 1
hypershell_platform_service_account_info{cost_center="cc-2000",owner_id="user-2"} 1
`
	if err := testutil.CollectAndCompare(collector, strings.NewReader(want), "hypershell_platform_service_account_info"); err != nil {
		t.Fatal(err)
	}
}

func TestCostCenterCollectorCarriesNoName(t *testing.T) {
	desc := newCostCenterCollector(fakeCostCenterSource{}).desc.String()
	if !strings.Contains(desc, "variableLabels: [{owner_id <nil>} {cost_center <nil>}]") {
		t.Fatalf("unexpected labels: %s", desc)
	}
}

func TestCostCenterCollectorQueryErrorFailsTheScrape(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(newCostCenterCollector(fakeCostCenterSource{err: errors.New("db down")}))
	if _, err := reg.Gather(); err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("gather error = %v, want the query error", err)
	}
}
