package gatewaydb

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/lib/pq"
	"google.golang.org/protobuf/proto"

	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

func str(s string) *string { return &s }

func byteaText(t *testing.T, m proto.Message) *string {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return str(`\x` + hex.EncodeToString(b))
}

func TestCreateTableSQL(t *testing.T) {
	tbl := &Table{Name: "objects", Columns: []Column{
		{Name: "id", Type: "text", NotNull: true},
		{Name: "hit_count", Type: "bigint", Default: "0", NotNull: true},
		{Name: "n", Type: "bigint", Identity: "a"},
		{Name: "g", Type: "bigint", Generated: true, Default: "(hit_count * 2)"},
	}}
	seqs := []Sequence{{Name: "objects_n_seq", Identity: true, OwnedByTable: "objects", OwnedByColumn: "n", Start: 1, Increment: 1, Min: 1, Max: 100, Cache: 1}}
	got := createTableSQL(tbl, seqs)
	want := `CREATE TABLE "public"."objects" ("id" text NOT NULL, "hit_count" bigint DEFAULT 0 NOT NULL, ` +
		`"n" bigint GENERATED ALWAYS AS IDENTITY (INCREMENT BY 1 MINVALUE 1 MAXVALUE 100 START WITH 1 CACHE 1 NO CYCLE), ` +
		`"g" bigint GENERATED ALWAYS AS ((hit_count * 2)) STORED)`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCreateSequenceAndConstraintSQL(t *testing.T) {
	s := Sequence{Name: `we"ird`, DataType: "bigint", Start: 5, Increment: 2, Min: 1, Max: 9, Cache: 1, Cycle: true}
	if got := createSequenceSQL(s); got != `CREATE SEQUENCE "public"."we""ird" AS bigint INCREMENT BY 2 MINVALUE 1 MAXVALUE 9 START WITH 5 CACHE 1 CYCLE` {
		t.Fatalf("sequence SQL: %s", got)
	}
	if got := addConstraintSQL("t", Constraint{Name: "t_pkey", Type: "p", Definition: "PRIMARY KEY (id)"}); got != `ALTER TABLE "public"."t" ADD CONSTRAINT "t_pkey" PRIMARY KEY (id)` {
		t.Fatalf("constraint SQL: %s", got)
	}
}

func TestInsertSQL(t *testing.T) {
	tbl := &Table{Name: "t"}
	cols := []Column{{Name: "id", Type: "bigint", Identity: "a"}, {Name: "payload", Type: "bytea"}}
	got := insertSQL(tbl, cols, 2)
	want := `INSERT INTO "public"."t" ("id", "payload") OVERRIDING SYSTEM VALUE VALUES ($1::text::bigint, $2::text::bytea), ($3::text::bigint, $4::text::bytea)`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestSelectRowsSQL(t *testing.T) {
	cols := []Column{{Name: "a"}, {Name: "b"}}
	if got := selectRowsSQL("t", cols, []string{"a"}); got != `SELECT "a"::text, "b"::text FROM "public"."t" ORDER BY "a"` {
		t.Fatalf("pk order: %s", got)
	}
	if got := selectRowsSQL("t", cols, nil); got != `SELECT "a"::text, "b"::text FROM "public"."t" ORDER BY "a"::text, "b"::text` {
		t.Fatalf("no pk order: %s", got)
	}
}

func TestSQLErrorHidesValues(t *testing.T) {
	err := sqlError("load rows of objects", &pq.Error{
		Code: "22P02", Message: `invalid input syntax for type bigint: "secret-value"`,
		Detail: "Key (id)=(secret-value) already exists.", Table: "objects",
	})
	if strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("error leaks a row value: %v", err)
	}
	if !strings.Contains(err.Error(), "22P02") || !strings.Contains(err.Error(), "objects") {
		t.Fatalf("error lost its code or table: %v", err)
	}
	if strings.Contains(sqlError("x", errors.New("value secret-value")).Error(), "secret-value") {
		t.Fatal("non-driver error leaks its text")
	}
}

func TestRowCounts(t *testing.T) {
	d := &Dump{
		Tables: []Table{{Name: "a"}, {Name: "b"}},
		Data:   map[string]*TableData{"a": {Rows: [][]*string{{str("1")}, {str("2")}}}},
	}
	got := d.RowCounts()
	if got["a"] != 2 || got["b"] != 0 || len(got) != 2 {
		t.Fatalf("counts %v", got)
	}
}

// Verifies: GTW-BKP-13.01
// Sandboxes are listed from the database item with their workspace, name,
// stored definition, and service endpoints; nothing is created.
func TestSandboxesFromDump(t *testing.T) {
	sb1 := &openshellv1.Sandbox{
		Metadata: &datamodelv1.ObjectMeta{Id: "sb-1", Name: "agent-1", Labels: map[string]string{"team": "a"}},
		Spec:     &openshellv1.SandboxSpec{LogLevel: "info", ProviderAttachmentEpoch: "e1"},
	}
	sb2 := &openshellv1.Sandbox{Metadata: &datamodelv1.ObjectMeta{Id: "sb-2", Name: "agent-2"}}
	ep := &openshellv1.ServiceEndpoint{SandboxId: "sb-1", Sandbox: "agent-1", Name: "web", TargetPort: 8080}
	other := &openshellv1.ServiceEndpoint{SandboxId: "sb-9", Name: "x"}
	d := &Dump{Data: map[string]*TableData{ObjectsTable: {
		Columns: []string{"id", "object_type", "name", "workspace", "payload"},
		Rows: [][]*string{
			{str("sb-2"), str("sandbox"), str("agent-2"), str(""), byteaText(t, sb2)},
			{str("sb-1"), str("sandbox"), str("agent-1"), str("dev"), byteaText(t, sb1)},
			{str("ep-1"), str("service_endpoint"), str("agent-1-web"), str("dev"), byteaText(t, ep)},
			{str("ep-2"), str("service_endpoint"), str("x"), str("dev"), byteaText(t, other)},
			{str("p-1"), str("provider"), str("p"), str("dev"), str(`\x00`)},
		},
	}}}
	got, err := d.Sandboxes()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 sandboxes, got %d", len(got))
	}
	if got[0].Workspace != "default" || got[0].Name != "agent-2" {
		t.Fatalf("first sandbox %s/%s", got[0].Workspace, got[0].Name)
	}
	if got[1].Workspace != "dev" || got[1].Name != "agent-1" {
		t.Fatalf("second sandbox %s/%s", got[1].Workspace, got[1].Name)
	}
	if got[1].Sandbox.GetSpec().GetLogLevel() != "info" || got[1].Sandbox.GetMetadata().GetLabels()["team"] != "a" {
		t.Fatal("stored definition not decoded")
	}
	if len(got[1].Services) != 1 || got[1].Services[0].GetName() != "web" || got[1].Services[0].GetTargetPort() != 8080 {
		t.Fatalf("services %v", got[1].Services)
	}
	if len(got[0].Services) != 0 {
		t.Fatal("unrelated endpoint attached")
	}
}

func TestSandboxesWithoutObjectsTable(t *testing.T) {
	got, err := (&Dump{Data: map[string]*TableData{}}).Sandboxes()
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestSandboxesRejectsBadPayload(t *testing.T) {
	d := &Dump{Data: map[string]*TableData{ObjectsTable: {
		Columns: []string{"object_type", "payload"},
		Rows:    [][]*string{{str("sandbox"), str("not-hex")}},
	}}}
	if _, err := d.Sandboxes(); err == nil {
		t.Fatal("want error for a bad payload")
	}
}
