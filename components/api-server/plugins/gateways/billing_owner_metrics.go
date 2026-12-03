package gateways

import (
	"context"
	"strings"
	"sync"
	"unicode/utf8"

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

// ownerNameHelp describes hypershell_billing_owner_info (API-OBS-13).
const ownerNameHelp = "Name of each user who is the billing owner of at least one gateway (value 1): " +
	"the display name, else the username. Current state only; never stored in cost rollups."

// ownerNameMaxRunes bounds the owner_name label.
const ownerNameMaxRunes = 64

// billingOwnerName is the owner's display name, else the username. A username
// that is an email address is cut at the "@", so no email address is exported.
// The result is valid UTF-8, trimmed and at most ownerNameMaxRunes runes.
func billingOwnerName(displayName *string, username string) string {
	name := ""
	if displayName != nil {
		name = strings.TrimSpace(*displayName)
	}
	if name == "" {
		name = strings.TrimSpace(username)
		if at := strings.Index(name, "@"); at >= 0 {
			name = name[:at]
		}
	}
	name = strings.ToValidUTF8(name, "")
	if utf8.RuneCountInString(name) > ownerNameMaxRunes {
		name = strings.TrimSpace(string([]rune(name)[:ownerNameMaxRunes]))
	}
	return name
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
// Cardinality is one series per gateway, plus one name series per owner.
type gatewayBillingOwnerCollector struct {
	source   billingOwnerSource
	desc     *prometheus.Desc
	nameDesc *prometheus.Desc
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
		// One series per owner, not per gateway: names live beside the IDs
		// and are joined at query time, so cost rollups keep IDs only.
		nameDesc: prometheus.NewDesc(
			prometheus.BuildFQName(metricsNamespace, "", "billing_owner_info"),
			ownerNameHelp,
			[]string{"owner_id", "owner_name"},
			nil,
		),
	}
}

func (c *gatewayBillingOwnerCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.desc
	ch <- c.nameDesc
}

func (c *gatewayBillingOwnerCollector) Collect(ch chan<- prometheus.Metric) {
	owners, err := c.source.BillingOwners(context.Background())
	if err != nil {
		ch <- prometheus.NewInvalidMetric(c.desc, err)
		ch <- prometheus.NewInvalidMetric(c.nameDesc, err)
		return
	}
	named := map[string]bool{}
	for _, o := range owners {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, 1, o.GatewayID, o.Namespace, o.OwnerID)
		if named[o.OwnerID] {
			continue
		}
		named[o.OwnerID] = true
		if name := billingOwnerName(o.OwnerDisplayName, o.OwnerUsername); name != "" {
			ch <- prometheus.MustNewConstMetric(c.nameDesc, prometheus.GaugeValue, 1, o.OwnerID, name)
		}
	}
}
