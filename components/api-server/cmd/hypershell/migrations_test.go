package main

import (
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// Every plugin that main.go links registers its migrations in init. gormigrate
// refuses the whole list when two migrations share an ID, so a duplicate stops
// `hypershell migrate` in every environment. Catch it here, where every plugin
// is linked, before it reaches a deployment.
func TestRegisteredMigrationIDsAreUnique(t *testing.T) {
	migrations := db.LoadDiscoveredMigrations()
	if len(migrations) == 0 {
		t.Fatal("no migrations registered; the plugin imports in main.go are missing")
	}
	seen := make(map[string]int, len(migrations))
	for i, m := range migrations {
		if m.ID == "" {
			t.Errorf("migration at sorted index %d has an empty ID", i)
			continue
		}
		if prev, ok := seen[m.ID]; ok {
			t.Errorf("migration ID %q is registered twice (sorted indexes %d and %d); give the newer migration a new, unused ID", m.ID, prev, i)
			continue
		}
		seen[m.ID] = i
	}
}
