package ciTrusts

import (
	"context"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var revocationMetricsOnce sync.Once

// RegisterRevocationMetrics registers the gauge
// hypershell_ci_trust_revocations_pending{cluster_id}: the number of
// revocation-pending CITrust tombstones by revocation cluster
// (ci-trust-ext-api.spec.md PLAT-CITR-29, "Signal"). It is refreshed from the
// database on every scrape. Later calls are no-ops.
func RegisterRevocationMetrics(dao RevocationDao) {
	revocationMetricsOnce.Do(func() {
		prometheus.MustRegister(newRevocationCollector(dao))
	})
}

type revocationCollector struct {
	dao  RevocationDao
	desc *prometheus.Desc
}

// revocationCollectTimeout bounds the pending-count query of one scrape.
const revocationCollectTimeout = 5 * time.Second

func newRevocationCollector(dao RevocationDao) *revocationCollector {
	return &revocationCollector{
		dao: dao,
		desc: prometheus.NewDesc(
			"hypershell_ci_trust_revocations_pending",
			"Number of deleted CITrusts whose access revocation is pending, by revocation cluster.",
			[]string{"cluster_id"},
			nil,
		),
	}
}

func (c *revocationCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

func (c *revocationCollector) Collect(ch chan<- prometheus.Metric) {
	// Bound the query so a slow database cannot stall a /metrics scrape.
	ctx, cancel := context.WithTimeout(context.Background(), revocationCollectTimeout)
	defer cancel()
	rows, err := c.dao.CountPendingRevocations(ctx)
	if err != nil {
		ch <- prometheus.NewInvalidMetric(c.desc, err)
		return
	}
	for _, r := range rows {
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, float64(r.Count), r.ClusterID)
	}
}
