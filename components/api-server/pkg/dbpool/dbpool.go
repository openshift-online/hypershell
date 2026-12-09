// Package dbpool exports the API server's PostgreSQL connection pool
// statistics to Prometheus (API-DBP-03).
//
// The pool settings themselves (open and idle limits, idle time, lifetime)
// are rh-trex-ai DatabaseConfig flags that the framework's session factory
// applies (API-DBP-01, API-DBP-02).
package dbpool

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// MetricsDBName is the db_name label of the go_sql_* pool metrics (API-DBP-03).
const MetricsDBName = "hypershell"

// RegisterMetrics registers the standard database/sql pool collector for db
// with reg (API-DBP-03). A collector already registered for the same database
// counts as success, so a second call does not fail.
func RegisterMetrics(reg prometheus.Registerer, db *sql.DB) error {
	if db == nil {
		return errors.New("register DB pool metrics: no database handle")
	}
	err := reg.Register(collectors.NewDBStatsCollector(db, MetricsDBName))
	var already prometheus.AlreadyRegisteredError
	if errors.As(err, &already) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("register DB pool metrics: %w", err)
	}
	return nil
}
