package backup

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Verifies: GTW-BKP-10.02
// The migration ceiling the restore check uses must belong to the OpenShell
// release in OPENSHELL_VERSION; a version bump without a constant update fails.
func TestPinnedOpenShellTag(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "OPENSHELL_VERSION")
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	tag := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if v, ok := strings.CutPrefix(line, "OPENSHELL_TAG="); ok {
			tag = v
		}
	}
	if tag == "" {
		t.Fatalf("OPENSHELL_TAG not found in %s", path)
	}
	if tag != PinnedOpenShellTag {
		t.Fatalf("OPENSHELL_VERSION pins %s but backup.PinnedOpenShellTag is %s: update PinnedOpenShellTag and PinnedOpenShellMigration (highest crates/openshell-server/migrations/postgres file at the new tag)", tag, PinnedOpenShellTag)
	}
	if PinnedOpenShellMigration <= 0 {
		t.Fatal("PinnedOpenShellMigration must be positive")
	}
}
