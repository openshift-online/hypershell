package environments

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/openshift-online/hypershell/components/api-server/pkg/dbpool"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db/db_session"
)

// DatabasePool holds the pool settings the framework does not cover. The serve
// command registers their flags (main.go); the environments that open a real
// database apply them (API-DBP-01).
var DatabasePool = dbpool.NewConfig()

// newPooledSessionFactory opens the framework's production session factory,
// then applies DatabasePool to its connection pool and registers the pool
// metrics with the default Prometheus registry (API-DBP-01, API-DBP-03).
func newPooledSessionFactory(dbConfig *config.DatabaseConfig) (db.SessionFactory, error) {
	factory := db_session.NewProdFactory(dbConfig)
	if err := configurePool(factory, DatabasePool, prometheus.DefaultRegisterer); err != nil {
		return nil, err
	}
	return factory, nil
}

func configurePool(factory db.SessionFactory, pool *dbpool.Config, reg prometheus.Registerer) error {
	sqlDB := factory.DirectDB()
	if err := pool.Apply(sqlDB); err != nil {
		return err
	}
	if err := dbpool.RegisterMetrics(reg, sqlDB); err != nil {
		return fmt.Errorf("database pool: %w", err)
	}
	return nil
}
