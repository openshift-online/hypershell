// Package dbpool configures the API server's PostgreSQL connection pool
// beyond the open-connection limit that the rh-trex-ai framework sets
// (API-DBP-01, API-DBP-02, API-DBP-03).
//
// The framework's session factory calls only sql.DB.SetMaxOpenConns. Without
// more settings, database/sql keeps two idle connections and closes every
// other connection as soon as it is returned. Under parallel load the API
// then opens a new connection (DNS lookup, TCP, TLS, authentication) for most
// requests. This package keeps more idle connections, retires idle and old
// connections on a timer, and exports the pool statistics to Prometheus.
package dbpool

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/spf13/pflag"
)

// Flag names. They follow the framework's --db-max-open-connections.
const (
	FlagMaxIdleConnections = "db-max-idle-connections"
	FlagConnMaxIdleTime    = "db-conn-max-idle-time"
	FlagConnMaxLifetime    = "db-conn-max-lifetime"
)

// Defaults (API-DBP-01). The reasons are in
// specs/platform/api-server-database-pool.spec.md.
const (
	DefaultMaxIdleConnections = 10
	DefaultConnMaxIdleTime    = 5 * time.Minute
	DefaultConnMaxLifetime    = 30 * time.Minute
)

// MetricsDBName is the db_name label of the go_sql_* pool metrics (API-DBP-03).
const MetricsDBName = "hypershell"

// Config holds the pool settings the framework does not cover.
type Config struct {
	// MaxIdleConnections is how many unused connections the pool keeps open.
	// database/sql lowers it to the open-connection limit when it is larger.
	MaxIdleConnections int
	// ConnMaxIdleTime closes a connection that has been unused this long.
	// Zero keeps idle connections forever.
	ConnMaxIdleTime time.Duration
	// ConnMaxLifetime closes a connection this long after it was opened,
	// once it is returned to the pool. Zero keeps connections forever.
	ConnMaxLifetime time.Duration
}

// NewConfig returns the default pool settings.
func NewConfig() *Config {
	return &Config{
		MaxIdleConnections: DefaultMaxIdleConnections,
		ConnMaxIdleTime:    DefaultConnMaxIdleTime,
		ConnMaxLifetime:    DefaultConnMaxLifetime,
	}
}

// AddFlags registers the pool flags on fs.
func (c *Config) AddFlags(fs *pflag.FlagSet) {
	fs.IntVar(&c.MaxIdleConnections, FlagMaxIdleConnections, c.MaxIdleConnections,
		"Maximum idle DB connections this instance keeps open (capped at --db-max-open-connections; 0 keeps none)")
	fs.DurationVar(&c.ConnMaxIdleTime, FlagConnMaxIdleTime, c.ConnMaxIdleTime,
		"Close a DB connection after it has been idle this long (0 disables)")
	fs.DurationVar(&c.ConnMaxLifetime, FlagConnMaxLifetime, c.ConnMaxLifetime,
		"Close a DB connection this long after it was opened (0 disables)")
}

// Validate rejects negative values. database/sql treats them as "no limit" or
// "keep none", which is never what an operator who typed one meant.
func (c *Config) Validate() error {
	var errs []error
	if c.MaxIdleConnections < 0 {
		errs = append(errs, fmt.Errorf("--%s must be 0 or more, got %d", FlagMaxIdleConnections, c.MaxIdleConnections))
	}
	if c.ConnMaxIdleTime < 0 {
		errs = append(errs, fmt.Errorf("--%s must be 0 or more, got %s", FlagConnMaxIdleTime, c.ConnMaxIdleTime))
	}
	if c.ConnMaxLifetime < 0 {
		errs = append(errs, fmt.Errorf("--%s must be 0 or more, got %s", FlagConnMaxLifetime, c.ConnMaxLifetime))
	}
	return errors.Join(errs...)
}

// Apply validates the settings and sets them on db (API-DBP-01).
func (c *Config) Apply(db *sql.DB) error {
	if db == nil {
		return errors.New("apply DB pool settings: no database handle")
	}
	if err := c.Validate(); err != nil {
		return fmt.Errorf("apply DB pool settings: %w", err)
	}
	db.SetMaxIdleConns(c.MaxIdleConnections)
	db.SetConnMaxIdleTime(c.ConnMaxIdleTime)
	db.SetConnMaxLifetime(c.ConnMaxLifetime)
	return nil
}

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
