package gateways

import (
	"context"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
)

// billingOwnerHelp describes hypershell_gateway_billing_owner_info (API-OBS-12).
const billingOwnerHelp = "Billing owner of each gateway (value 1): the oldest current gateway:owner. " +
	"owner_id is the opaque HyperShell user ID; no username or email is exported."

// billingOwnerSource lists the billing owner of every gateway. The ownership
// DAO implements it; tests use a fake.
type billingOwnerSource interface {
	BillingOwners(ctx context.Context) ([]GatewayBillingOwner, error)
}

var billingOwnerMetricsOnce sync.Once

// RegisterGatewayBillingOwnerMetrics registers the billing-owner collector.
// It is safe to call multiple times; later calls are no-ops.
func RegisterGatewayBillingOwnerMetrics(source billingOwnerSource) {
	billingOwnerMetricsOnce.Do(func() {
		prometheus.MustRegister(newGatewayBillingOwnerCollector(source))
	})
}

// gatewayBillingOwnerCollector reads the owners on every scrape with one
// query, so the series always match the current RoleBindings and a gateway
// that is deleted or changes owner stops reporting its old series at once.
// Cardinality is one series per gateway.
type gatewayBillingOwnerCollector struct {
	source billingOwnerSource
	desc   *prometheus.Desc
}

func newGatewayBillingOwnerCollector(source billingOwnerSource) *gatewayBillingOwnerCollector {
	return &gatewayBillingOwnerCollector{
		source: source,
		desc: prometheus.NewDesc(
			prometheus.BuildFQName(metricsNamespace, "gateway", "billing_owner_info"),
			billingOwnerHelp,
			// gateway_namespace, not namespace: a ServiceMonitor scrape sets its
			// own namespace target label and would rename ours to
			// exported_namespace.
			[]string{"gateway_id", "gateway_namespace", "owner_id"},
			nil,
		),
	}
}

func (c *gatewayBillingOwnerCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.desc
}

func (c *gatewayBillingOwnerCollector) Collect(ch chan<- prometheus.Metric) {
	owners, err := c.source.BillingOwners(context.Background())
	if err != nil {
		ch <- prometheus.NewInvalidMetric(c.desc, err)
		return
	}
	for _, o := range owners {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, 1, o.GatewayID, o.Namespace, o.OwnerID)
	}
}
