package platformServiceAccounts

import (
	"context"
	"sync"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/prometheus/client_golang/prometheus"
)

// costCenterHelp describes hypershell_platform_service_account_info (PLAT-PSA-14).
const costCenterHelp = "Cost center of each PlatformServiceAccount (value 1). owner_id is the account user's ID " +
	"and joins hypershell_gateway_billing_owner_info; the account name is not exported."

// AccountCostCenter is one live account that has a cost center.
type AccountCostCenter struct {
	OwnerID    string `gorm:"column:owner_id"`
	CostCenter string `gorm:"column:cost_center"`
}

// costCenterSource lists the cost center of every live account. The SQL
// source implements it; tests use a fake.
type costCenterSource interface {
	CostCenters(ctx context.Context) ([]AccountCostCenter, error)
}

type sqlCostCenterSource struct{ sessionFactory *db.SessionFactory }

// CostCenters reads the accounts that are not deleted, have an account user
// and have a cost center.
func (s sqlCostCenterSource) CostCenters(ctx context.Context) ([]AccountCostCenter, error) {
	var rows []AccountCostCenter
	err := (*s.sessionFactory).New(ctx).
		Table("platform_service_accounts").
		Select("user_id AS owner_id, cost_center").
		Where("deleted_at IS NULL AND user_id IS NOT NULL AND user_id <> '' AND cost_center IS NOT NULL AND cost_center <> ''").
		Order("user_id").
		Scan(&rows).Error
	return rows, err
}

var costCenterMetricsOnce sync.Once

// RegisterCostCenterMetrics registers the cost-center collector. It is safe to
// call multiple times; later calls are no-ops.
func RegisterCostCenterMetrics(factory *db.SessionFactory) {
	costCenterMetricsOnce.Do(func() {
		prometheus.MustRegister(newCostCenterCollector(sqlCostCenterSource{sessionFactory: factory}))
	})
}

// costCenterCollector reads the cost centers on every scrape, so a changed
// cost center applies from the next scrape and an old value disappears at
// once. Cardinality is one series per account with a cost center.
type costCenterCollector struct {
	source costCenterSource
	desc   *prometheus.Desc
}

func newCostCenterCollector(source costCenterSource) *costCenterCollector {
	return &costCenterCollector{
		source: source,
		desc: prometheus.NewDesc(
			"hypershell_platform_service_account_info",
			costCenterHelp,
			[]string{"owner_id", "cost_center"},
			nil,
		),
	}
}

func (c *costCenterCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

func (c *costCenterCollector) Collect(ch chan<- prometheus.Metric) {
	rows, err := c.source.CostCenters(context.Background())
	if err != nil {
		ch <- prometheus.NewInvalidMetric(c.desc, err)
		return
	}
	for _, r := range rows {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, 1, r.OwnerID, r.CostCenter)
	}
}
