package backup

// PinnedOpenShellTag is the OpenShell release this controller build runs
// (OPENSHELL_TAG in the repository's OPENSHELL_VERSION file).
//
// PinnedOpenShellMigration is the highest PostgreSQL migration version that
// release ships (crates/openshell-server/migrations/postgres at that tag). A
// restore is accepted only when the backup's openshell_migration is at most
// this value (GTW-BKP-10 step 5).
//
// Keep both in sync when OPENSHELL_VERSION changes: TestPinnedOpenShellTag
// fails when OPENSHELL_TAG no longer equals PinnedOpenShellTag, so a bump
// cannot land without re-reading the new tag's highest migration file name.
const (
	PinnedOpenShellTag       = "v0.1.10-rhaiv.0"
	PinnedOpenShellMigration = int64(10)
)
