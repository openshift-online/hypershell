package environments

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	dbmocks "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db/mocks"
)

// The pool metrics are registered for the session factory's own *sql.DB, the
// one GORM and the request transactions share.
//
// Verifies: API-DBP-03.01
func TestRegisterPoolMetricsForSessionFactory(t *testing.T) {
	factory := dbmocks.NewMockSessionFactory()
	t.Cleanup(func() { _ = factory.Close() })
	reg := prometheus.NewRegistry()

	if err := registerPoolMetrics(factory, reg); err != nil {
		t.Fatalf("registerPoolMetrics: %v", err)
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	for _, f := range families {
		if f.GetName() == "go_sql_max_open_connections" {
			return
		}
	}
	t.Fatal("pool metrics not registered for the session factory's database")
}
