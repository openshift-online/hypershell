package gatewaydb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// defaultPostgresImage matches the API server's test database image.
const defaultPostgresImage = "postgres:18"

// testServer is the PostgreSQL server the tests of this package share: the
// one HYPERSHELL_TEST_POSTGRES_DSN names, or a container started on first use
// and removed by TestMain.
var testServer struct {
	once      sync.Once
	dsn       string
	skip      string
	err       error
	container *postgres.PostgresContainer
}

func TestMain(m *testing.M) {
	code := m.Run()
	if c := testServer.container; c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		if err := c.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "terminate the PostgreSQL test container: %v\n", err)
		}
		cancel()
	}
	os.Exit(code)
}

// postgresDSN returns the admin DSN of a throwaway PostgreSQL server. It uses
// HYPERSHELL_TEST_POSTGRES_DSN when set, and otherwise starts a PostgreSQL
// container through testcontainers (POSTGRES_IMAGE overrides the image). It
// skips only when no container runtime is available.
func postgresDSN(t *testing.T) string {
	t.Helper()
	testServer.once.Do(startTestServer)
	if testServer.skip != "" {
		t.Skip(testServer.skip)
	}
	if testServer.err != nil {
		t.Fatalf("start the PostgreSQL test server: %v", testServer.err)
	}
	return testServer.dsn
}

func startTestServer() {
	if dsn := os.Getenv("HYPERSHELL_TEST_POSTGRES_DSN"); dsn != "" {
		testServer.dsn = dsn
		return
	}
	// Ryuk needs Docker's bridge network, which Podman does not have.
	if os.Getenv("TESTCONTAINERS_RYUK_DISABLED") == "" && strings.Contains(os.Getenv("DOCKER_HOST"), "podman") {
		_ = os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if !containerRuntimeAvailable(ctx) {
		testServer.skip = "no container runtime is available and HYPERSHELL_TEST_POSTGRES_DSN is not set; " +
			"skipping the PostgreSQL tests (start Docker or Podman, or set the DSN of a throwaway server)"
		return
	}
	image := os.Getenv("POSTGRES_IMAGE")
	if image == "" {
		image = defaultPostgresImage
	}
	var c *postgres.PostgresContainer
	var err error
	// Docker can hand two containers the same ephemeral host port; a new
	// attempt gets a new port.
	for attempt := 1; attempt <= 3; attempt++ {
		c, err = postgres.Run(ctx, image,
			postgres.WithDatabase("postgres"), postgres.WithUsername("postgres"), postgres.WithPassword("postgres"),
			testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(2*time.Minute)),
		)
		if err == nil || !strings.Contains(err.Error(), "address already in use") {
			break
		}
		if c != nil {
			_ = c.Terminate(ctx)
			c = nil
		}
	}
	if c != nil {
		testServer.container = c
	}
	if err != nil {
		testServer.err = err
		return
	}
	testServer.dsn, testServer.err = c.ConnectionString(ctx, "sslmode=disable")
}

// containerRuntimeAvailable reports whether testcontainers can reach a Docker
// or Podman daemon.
func containerRuntimeAvailable(ctx context.Context) (ok bool) {
	defer func() {
		// testcontainers panics in some versions when no daemon is found.
		if recover() != nil {
			ok = false
		}
	}()
	provider, err := testcontainers.NewDockerProvider()
	if err != nil {
		return false
	}
	defer func() { _ = provider.Close() }()
	return provider.Health(ctx) == nil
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

// The dump copies only ordinary tables and sequences; any other object in
// schema public fails the read with a named reason instead of producing a
// backup that would restore incompletely.
func TestReadRejectsUnsupportedObjects(t *testing.T) {
	admin := postgresDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	role, name := "gw_unsup"+suffix, "gwunsup"+suffix
	adminDB := mustOpen(t, admin)
	mustExec(t, adminDB,
		fmt.Sprintf(`CREATE ROLE %s NOLOGIN`, quoteIdent(role)),
		fmt.Sprintf(`CREATE DATABASE %s OWNER %s TEMPLATE template0`, quoteIdent(name), quoteIdent(role)),
	)
	t.Cleanup(func() {
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, quoteIdent(name)))
		_, _ = adminDB.Exec(fmt.Sprintf(`DROP ROLE IF EXISTS %s`, quoteIdent(role)))
	})
	db := mustOpen(t, dsnFor(t, admin, name))
	mustExec(t, db, "SET ROLE "+quoteIdent(role),
		`CREATE TABLE objects (id TEXT PRIMARY KEY, name TEXT COLLATE "C")`,
		`CREATE TYPE mood AS ENUM ('ok', 'sad')`,
		`CREATE DOMAIN positive AS INTEGER CHECK (VALUE > 0)`,
		`CREATE TYPE pair AS (a INTEGER, b INTEGER)`,
		`CREATE VIEW named_objects AS SELECT id, name FROM objects WHERE name IS NOT NULL`,
		`CREATE FUNCTION touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$`,
		`CREATE TRIGGER objects_touch BEFORE UPDATE ON objects FOR EACH ROW EXECUTE FUNCTION touch()`,
		`CREATE TABLE events (seq BIGINT, at DATE) PARTITION BY RANGE (at)`,
		`CREATE TABLE events_2026 PARTITION OF events FOR VALUES FROM ('2026-01-01') TO ('2027-01-01')`,
		"RESET ROLE",
	)
	_, err := Read(ctx, db, role)
	if !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("Read error = %v, want ErrUnsupportedSchema", err)
	}
	for _, want := range []string{
		"enum type mood", "domain positive", "composite type pair", "view named_objects", "function touch",
		"trigger objects_touch on table objects", "partitioned table events", "partition events_2026",
		"non-default collation C on column objects.name",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("Read error does not name %q: %v", want, err)
		}
	}
}
