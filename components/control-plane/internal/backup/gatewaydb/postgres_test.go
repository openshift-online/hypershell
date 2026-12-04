package gatewaydb

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// postgresDSN returns the admin DSN of a throwaway PostgreSQL server, or skips.
func postgresDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("HYPERSHELL_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("HYPERSHELL_TEST_POSTGRES_DSN is not set; skipping the PostgreSQL round-trip test")
	}
	return dsn
}

func dsnFor(t *testing.T, dsn, database string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + database
	return u.String()
}

func mustOpen(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func mustExec(t *testing.T, db *sql.DB, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
}

// openShellSchema resembles OpenShell's PostgreSQL migrations 001 to 010 plus a
// serial table, an identity table, a foreign key, and a standalone sequence.
var openShellSchema = []string{
	`CREATE TABLE _sqlx_migrations (version BIGINT PRIMARY KEY, description TEXT NOT NULL,
		installed_on TIMESTAMPTZ NOT NULL DEFAULT now(), success BOOLEAN NOT NULL,
		checksum BYTEA NOT NULL, execution_time BIGINT NOT NULL)`,
	`CREATE TABLE objects (id TEXT PRIMARY KEY, object_type TEXT NOT NULL, name TEXT, scope TEXT,
		version BIGINT, status TEXT, dedup_key TEXT, hit_count BIGINT NOT NULL DEFAULT 0,
		payload BYTEA NOT NULL, created_at_ms BIGINT NOT NULL, updated_at_ms BIGINT NOT NULL,
		labels JSONB, resource_version BIGINT NOT NULL DEFAULT 1, workspace TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX objects_name_uq ON objects (object_type, workspace, name) WHERE name IS NOT NULL`,
	`CREATE UNIQUE INDEX objects_version_uq ON objects (object_type, scope, version) WHERE scope IS NOT NULL AND version IS NOT NULL`,
	`CREATE INDEX objects_workspace_page_idx ON objects (object_type, workspace, created_at_ms, COALESCE(name, ''), id)`,
	`CREATE TABLE events (seq BIGSERIAL PRIMARY KEY, object_id TEXT NOT NULL REFERENCES objects(id) ON DELETE CASCADE,
		note TEXT, tags TEXT[], CONSTRAINT events_note_len CHECK (note IS NULL OR length(note) < 1000))`,
	`CREATE TABLE audit (n BIGINT GENERATED ALWAYS AS IDENTITY (START WITH 100 INCREMENT BY 5) PRIMARY KEY, what TEXT)`,
	`CREATE SEQUENCE request_counter START WITH 7 INCREMENT BY 3`,
}

func seedOpenShell(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, v := range []int{1, 4, 5, 6, 7, 8, 9, 10} {
		mustExec(t, db, fmt.Sprintf(`INSERT INTO _sqlx_migrations (version, description, success, checksum, execution_time)
			VALUES (%d, 'm%d', true, '\xdeadbeef', 12)`, v, v))
	}
	mustExec(t, db,
		`INSERT INTO objects (id, object_type, name, payload, created_at_ms, updated_at_ms, labels, workspace)
			VALUES ('sb-1', 'sandbox', 'agent-1', '\x0a0412027362', 1, 2, '{"team":"a"}', 'dev'),
			       ('sb-2', 'sandbox', 'agent''2', '\x', 3, 4, NULL, 'default'),
			       ('p-1', 'provider', NULL, '\x', 5, 6, '{}', '')`,
		`INSERT INTO events (object_id, note, tags) VALUES ('sb-1', 'it''s "quoted"', ARRAY['a','b,c']), ('sb-2', NULL, NULL)`,
		`INSERT INTO audit (what) VALUES ('one'), ('two')`,
		`SELECT nextval('request_counter')`,
		`SELECT nextval('request_counter')`,
	)
}

func sequenceValues(d *Dump) map[string][2]any {
	out := map[string][2]any{}
	for _, s := range d.Sequences {
		key := s.Name
		if s.Identity {
			key = "identity:" + s.OwnedByTable + "." + s.OwnedByColumn
		}
		out[key] = [2]any{s.LastValue, s.IsCalled}
	}
	return out
}

// Verifies: GTW-BKP-05.01
// The gateway database is read in one read-only snapshot transaction and its
// schema, every row, and every sequence value are restored into a fresh
// gateway database, repeatably.
func TestPostgresRoundTrip(t *testing.T) {
	admin := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	role := "gw_test" + suffix
	src, dst := "gwsrc"+suffix, "gwdst"+suffix
	adminDB := mustOpen(t, admin)
	mustExec(t, adminDB,
		fmt.Sprintf(`CREATE ROLE %s NOLOGIN`, quoteIdent(role)),
		fmt.Sprintf(`CREATE DATABASE %s OWNER %s TEMPLATE template0`, quoteIdent(src), quoteIdent(role)),
		fmt.Sprintf(`CREATE DATABASE %s OWNER %s TEMPLATE template0`, quoteIdent(dst), quoteIdent(role)),
	)
	t.Cleanup(func() {
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, quoteIdent(src)))
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, quoteIdent(dst)))
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, quoteIdent(role)))
	})

	srcDB := mustOpen(t, dsnFor(t, admin, src))
	mustExec(t, srcDB, "SET ROLE "+quoteIdent(role))
	mustExec(t, srcDB, openShellSchema...)
	seedOpenShell(t, srcDB)
	mustExec(t, srcDB, "RESET ROLE")

	dump, err := Read(ctx, srcDB, role)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if dump.OpenShellMigration != 10 {
		t.Fatalf("openshell migration %d, want 10", dump.OpenShellMigration)
	}
	wantCounts := map[string]int64{"_sqlx_migrations": 8, "objects": 3, "events": 2, "audit": 2}
	if got := dump.RowCounts(); !reflect.DeepEqual(got, wantCounts) {
		t.Fatalf("dump counts %v, want %v", got, wantCounts)
	}
	sandboxes, err := dump.Sandboxes()
	if err != nil || len(sandboxes) != 2 {
		t.Fatalf("sandboxes %v, %v", sandboxes, err)
	}

	dstDB := mustOpen(t, dsnFor(t, admin, dst))
	for i := 0; i < 2; i++ { // the second run proves the restore is idempotent
		if err := Restore(ctx, dstDB, role, dump); err != nil {
			t.Fatalf("restore run %d: %v", i+1, err)
		}
	}
	counts, err := RowCounts(ctx, dstDB, role)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(counts, wantCounts) {
		t.Fatalf("restored counts %v, want %v", counts, wantCounts)
	}
	again, err := Read(ctx, dstDB, role)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if !reflect.DeepEqual(again.Data, dump.Data) {
		for k := range dump.Data {
			if !reflect.DeepEqual(again.Data[k], dump.Data[k]) {
				t.Logf("table %s differs: cols %v vs %v rows %d vs %d", k, again.Data[k].Columns, dump.Data[k].Columns, len(again.Data[k].Rows), len(dump.Data[k].Rows))
				for i := range dump.Data[k].Rows {
					for j := range dump.Data[k].Rows[i] {
						a, b := again.Data[k].Rows[i][j], dump.Data[k].Rows[i][j]
						if (a == nil) != (b == nil) || (a != nil && *a != *b) {
							t.Logf("  row %d col %d: %v vs %v", i, j, deref(a), deref(b))
						}
					}
				}
			}
		}
		t.Fatal("restored rows differ from the backup")
	}
	if !reflect.DeepEqual(sequenceValues(again), sequenceValues(dump)) {
		t.Fatalf("restored sequences %v, want %v", sequenceValues(again), sequenceValues(dump))
	}
	if !reflect.DeepEqual(again.Tables, dump.Tables) {
		t.Fatalf("restored schema differs:\n%+v\nwant\n%+v", again.Tables, dump.Tables)
	}

	// Restored objects are owned by the gateway role, and new rows continue
	// the sequences rather than colliding with restored ones.
	var owner string
	if err := dstDB.QueryRow(`SELECT tableowner FROM pg_tables WHERE schemaname = 'public' AND tablename = 'objects'`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if owner != role {
		t.Fatalf("objects owned by %s, want %s", owner, role)
	}
	mustExec(t, dstDB, "SET ROLE "+quoteIdent(role),
		`INSERT INTO events (object_id) VALUES ('sb-1')`,
		`INSERT INTO audit (what) VALUES ('three')`)
	var n int64
	if err := dstDB.QueryRow(`SELECT max(n) FROM audit`).Scan(&n); err != nil || n != 110 {
		t.Fatalf("identity continued at %d (%v), want 110", n, err)
	}
	var next int64
	if err := dstDB.QueryRow(`SELECT nextval('request_counter')`).Scan(&next); err != nil || next != 13 {
		t.Fatalf("sequence continued at %d (%v), want 13", next, err)
	}
	mustExec(t, dstDB, "RESET ROLE")

	// A dump whose row count does not match is rejected and changes nothing.
	bad := *dump
	bad.Data = map[string]*TableData{}
	for k, v := range dump.Data {
		bad.Data[k] = v
	}
	bad.Data["audit"] = &TableData{Columns: dump.Data["audit"].Columns, Rows: append([][]*string{}, dump.Data["audit"].Rows...)}
	bad.Data["audit"].Rows = append(bad.Data["audit"].Rows, bad.Data["audit"].Rows[0])
	if err := Restore(ctx, dstDB, role, &bad); err == nil {
		t.Fatal("want an error restoring a duplicated primary key")
	}
	if after, err := RowCounts(ctx, dstDB, role); err != nil || after["audit"] != 3 {
		t.Fatalf("failed restore changed the database: %v, %v", after, err)
	}
}

func deref(s *string) string {
	if s == nil {
		return "<NULL>"
	}
	return *s
}
