package dbpool

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/pflag"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// The pool settings are rh-trex-ai flags. These tests pin the framework
// behaviour that HyperShell's spec relies on, so a framework bump that changes
// a default or drops validation fails here.

// countingDriver is a database/sql driver whose connections do nothing. It
// counts opens so a test can see when the pool dials.
type countingDriver struct{ opens atomic.Int64 }

func (d *countingDriver) Open(string) (driver.Conn, error) {
	d.opens.Add(1)
	return fakeConn{}, nil
}

type fakeConn struct{}

func (fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (fakeConn) Close() error                        { return nil }
func (fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("not supported") }

type fakeConnector struct{ d *countingDriver }

func (c fakeConnector) Connect(context.Context) (driver.Conn, error) { return c.d.Open("") }
func (c fakeConnector) Driver() driver.Driver                        { return c.d }

func newFakeDB(t *testing.T) (*sql.DB, *countingDriver) {
	t.Helper()
	d := &countingDriver{}
	sqlDB := sql.OpenDB(fakeConnector{d: d})
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB, d
}

// burst checks out n connections at once, then returns them all.
func burst(t *testing.T, sqlDB *sql.DB, n int) {
	t.Helper()
	conns := make([]*sql.Conn, 0, n)
	for i := 0; i < n; i++ {
		c, err := sqlDB.Conn(context.Background())
		if err != nil {
			t.Fatalf("checkout %d: %v", i, err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		_ = c.Close()
	}
}

// Verifies: API-DBP-01.01
func TestFrameworkDefaults(t *testing.T) {
	c := config.NewDatabaseConfig()
	if c.MaxOpenConnections != 50 || c.MaxIdleConnections != 10 ||
		c.ConnMaxIdleTime != 5*time.Minute || c.ConnMaxLifetime != 30*time.Minute {
		t.Fatalf("framework defaults = open %d, idle %d, idle time %s, lifetime %s; want 50, 10, 5m, 30m",
			c.MaxOpenConnections, c.MaxIdleConnections, c.ConnMaxIdleTime, c.ConnMaxLifetime)
	}
}

// With the framework defaults, a burst leaves 10 idle connections and the
// next burst of that size reuses them instead of dialing.
//
// Verifies: API-DBP-01.01
func TestDefaultsKeepIdleConnections(t *testing.T) {
	sqlDB, d := newFakeDB(t)
	db.ConfigurePool(sqlDB, config.NewDatabaseConfig())

	burst(t, sqlDB, 15)
	stats := sqlDB.Stats()
	if stats.Idle != 10 {
		t.Fatalf("idle after burst = %d, want 10", stats.Idle)
	}
	if stats.MaxIdleClosed != 5 {
		t.Fatalf("MaxIdleClosed = %d, want 5", stats.MaxIdleClosed)
	}

	before := d.opens.Load()
	burst(t, sqlDB, 10)
	if dials := d.opens.Load() - before; dials != 0 {
		t.Fatalf("second burst dialed %d new connections, want 0", dials)
	}
}

// Verifies: API-DBP-01.02
func TestFlagsOverrideDefaults(t *testing.T) {
	c := config.NewDatabaseConfig()
	fs := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	c.AddFlags(fs)
	err := fs.Parse([]string{
		"--db-max-idle-connections=4",
		"--db-conn-max-idle-time=90s",
		"--db-conn-max-lifetime=0",
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if c.MaxIdleConnections != 4 || c.ConnMaxIdleTime != 90*time.Second || c.ConnMaxLifetime != 0 {
		t.Fatalf("parsed = idle %d, idle time %s, lifetime %s", c.MaxIdleConnections, c.ConnMaxIdleTime, c.ConnMaxLifetime)
	}
}

// Idle connections close after the idle time, so a quiet replica gives its
// connections back to the shared server.
//
// Verifies: API-DBP-01.03
func TestIdleTimeClosesConnections(t *testing.T) {
	sqlDB, _ := newFakeDB(t)
	c := config.NewDatabaseConfig()
	c.ConnMaxIdleTime = time.Millisecond
	db.ConfigurePool(sqlDB, c)
	burst(t, sqlDB, 3)

	// database/sql checks for expired connections at most once a second.
	deadline := time.Now().Add(5 * time.Second)
	for sqlDB.Stats().Idle > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("idle connections never closed: %+v", sqlDB.Stats())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if sqlDB.Stats().MaxIdleTimeClosed == 0 {
		t.Fatalf("MaxIdleTimeClosed = 0, want > 0")
	}
}

// Verifies: API-DBP-02.01
func TestNegativeValuesRejected(t *testing.T) {
	cases := map[string]func(*config.DatabaseConfig){
		"db-max-idle-connections": func(c *config.DatabaseConfig) { c.MaxIdleConnections = -1 },
		"db-conn-max-idle-time":   func(c *config.DatabaseConfig) { c.ConnMaxIdleTime = -time.Second },
		"db-conn-max-lifetime":    func(c *config.DatabaseConfig) { c.ConnMaxLifetime = -time.Minute },
	}
	for flag, set := range cases {
		t.Run(flag, func(t *testing.T) {
			c := config.NewDatabaseConfig()
			set(c)
			err := c.Validate()
			if err == nil {
				t.Fatal("negative value accepted")
			}
			if !strings.Contains(err.Error(), flag) {
				t.Errorf("error %q does not name %s", err, flag)
			}
		})
	}
}

// Verifies: API-DBP-03.01
func TestRegisterMetricsExposesPoolStats(t *testing.T) {
	sqlDB, _ := newFakeDB(t)
	reg := prometheus.NewRegistry()
	if err := RegisterMetrics(reg, sqlDB); err != nil {
		t.Fatalf("first registration: %v", err)
	}
	if err := RegisterMetrics(reg, sqlDB); err != nil {
		t.Fatalf("second registration: %v", err)
	}
	if err := RegisterMetrics(reg, nil); err == nil {
		t.Fatal("registration accepted a nil database")
	}

	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	want := map[string]bool{
		"go_sql_max_open_connections":        false,
		"go_sql_idle_connections":            false,
		"go_sql_in_use_connections":          false,
		"go_sql_wait_count_total":            false,
		"go_sql_wait_duration_seconds_total": false,
		"go_sql_max_idle_closed_total":       false,
		"go_sql_max_idle_time_closed_total":  false,
		"go_sql_max_lifetime_closed_total":   false,
	}
	for _, f := range families {
		if _, ok := want[f.GetName()]; !ok {
			continue
		}
		want[f.GetName()] = true
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "db_name" && l.GetValue() != MetricsDBName {
					t.Errorf("%s db_name = %q, want %q", f.GetName(), l.GetValue(), MetricsDBName)
				}
			}
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("metric %s not exported", name)
		}
	}
}
