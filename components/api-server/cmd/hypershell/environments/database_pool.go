package environments

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/openshift-online/hypershell/components/api-server/pkg/dbpool"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db/db_session"
)

// newPooledSessionFactory opens the framework's production session factory,
// which applies the --db-* pool flags (API-DBP-01), and registers the pool
// metrics with the default Prometheus registry (API-DBP-03).
func newPooledSessionFactory(dbConfig *config.DatabaseConfig) (db.SessionFactory, error) {
	factory := db_session.NewProdFactory(dbConfig)
	if err := registerPoolMetrics(factory, prometheus.DefaultRegisterer); err != nil {
		return nil, err
	}
	return factory, nil
}

func registerPoolMetrics(factory db.SessionFactory, reg prometheus.Registerer) error {
	if err := dbpool.RegisterMetrics(reg, factory.DirectDB()); err != nil {
		return fmt.Errorf("database pool: %w", err)
	}
	return nil
}
