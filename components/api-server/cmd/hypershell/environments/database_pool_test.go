package environments

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/openshift-online/hypershell/components/api-server/pkg/dbpool"
	dbmocks "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db/mocks"
)

// configurePool sets the pool settings on the session factory's own *sql.DB,
// the one GORM and the request transactions share, and registers its metrics.
//
// Verifies: API-DBP-01.01, API-DBP-03.01
func TestConfigurePoolAppliesToSessionFactory(t *testing.T) {
	factory := dbmocks.NewMockSessionFactory()
	t.Cleanup(func() { _ = factory.Close() })
	reg := prometheus.NewRegistry()

	if err := configurePool(factory, dbpool.NewConfig(), reg); err != nil {
		t.Fatalf("configurePool: %v", err)
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	found := false
	for _, f := range families {
		if f.GetName() == "go_sql_max_open_connections" {
			found = true
		}
	}
	if !found {
		t.Fatal("pool metrics not registered for the session factory's database")
	}
}

// Verifies: API-DBP-02.01
func TestConfigurePoolRejectsInvalidSettings(t *testing.T) {
	factory := dbmocks.NewMockSessionFactory()
	t.Cleanup(func() { _ = factory.Close() })

	bad := dbpool.NewConfig()
	bad.MaxIdleConnections = -1
	if err := configurePool(factory, bad, prometheus.NewRegistry()); err == nil {
		t.Fatal("configurePool accepted a negative idle limit")
	}
}
