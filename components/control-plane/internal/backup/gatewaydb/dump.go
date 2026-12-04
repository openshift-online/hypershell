// Package gatewaydb reads and restores a gateway database (gw_<gatewayID>) as a
// logical dump: the schema of schema public as DDL parts, every row of every
// table as text, and every sequence value (gateway-backup-restore.spec.md,
// GTW-BKP-05 database item, GTW-BKP-11 step 3).
//
// Row values are database content and may be sensitive. No function here logs
// them or places them in an error: SQL errors are reduced to their SQLSTATE and
// object names (sqlError).
package gatewaydb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/lib/pq"
)

// Schema is the only schema a gateway database dump covers; OpenShell creates
// all its objects there.
const Schema = "public"

// MigrationsTable is OpenShell's sqlx migration history table.
const MigrationsTable = "_sqlx_migrations"

// Column is one table column.
type Column struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Default string `json:"default,omitempty"`
	NotNull bool   `json:"not_null,omitempty"`
	// Identity is "" (none), "a" (GENERATED ALWAYS) or "d" (BY DEFAULT).
	Identity string `json:"identity,omitempty"`
	// Generated marks a stored generated column; Default then holds its
	// generation expression and the column carries no row data.
	Generated bool `json:"generated,omitempty"`
}

// Constraint is one table constraint as pg_get_constraintdef renders it.
type Constraint struct {
	Name string `json:"name"`
	// Type is the pg_constraint contype: p, u, c, f, or x.
	Type       string `json:"type"`
	Definition string `json:"definition"`
}

// Table is one ordinary table of schema public.
type Table struct {
	Name        string       `json:"name"`
	Columns     []Column     `json:"columns"`
	Constraints []Constraint `json:"constraints,omitempty"`
	// Indexes are pg_get_indexdef statements of indexes that do not back a
	// constraint.
	Indexes []string `json:"indexes,omitempty"`
}

// Sequence is one sequence of schema public with its current value.
type Sequence struct {
	Name          string `json:"name"`
	DataType      string `json:"data_type"`
	Start         int64  `json:"start"`
	Increment     int64  `json:"increment"`
	Min           int64  `json:"min"`
	Max           int64  `json:"max"`
	Cache         int64  `json:"cache"`
	Cycle         bool   `json:"cycle,omitempty"`
	OwnedByTable  string `json:"owned_by_table,omitempty"`
	OwnedByColumn string `json:"owned_by_column,omitempty"`
	// Identity marks the sequence of an identity column. It is recreated with
	// the column and restored with setval through pg_get_serial_sequence.
	Identity  bool  `json:"identity,omitempty"`
	LastValue int64 `json:"last_value"`
	IsCalled  bool  `json:"is_called"`
}

// TableData holds every row of one table as text; a nil cell is NULL.
type TableData struct {
	Columns []string    `json:"columns"`
	Rows    [][]*string `json:"rows"`
}

// Dump is a consistent logical copy of a gateway database.
type Dump struct {
	Tables    []Table               `json:"tables"`
	Sequences []Sequence            `json:"sequences"`
	Data      map[string]*TableData `json:"data"`
	// OpenShellMigration is the highest version in _sqlx_migrations, 0 when
	// the table is absent.
	OpenShellMigration int64 `json:"openshell_migration"`
}

// RowCounts returns the number of rows of each table in the dump.
func (d *Dump) RowCounts() map[string]int64 {
	counts := make(map[string]int64, len(d.Tables))
	for _, t := range d.Tables {
		var n int64
		if data := d.Data[t.Name]; data != nil {
			n = int64(len(data.Rows))
		}
		counts[t.Name] = n
	}
	return counts
}

// quoteIdent quotes a PostgreSQL identifier.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// qualified returns public."name".
func qualified(name string) string {
	return quoteIdent(Schema) + "." + quoteIdent(name)
}

// quoteLiteral quotes a string literal.
func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// sqlError reduces a driver error to text that cannot carry row values: a
// PostgreSQL error keeps only its SQLSTATE and the object names it reports.
func sqlError(op string, err error) error {
	if err == nil {
		return nil
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		parts := []string{"SQLSTATE " + string(pqErr.Code) + " (" + pqErr.Code.Name() + ")"}
		if pqErr.Table != "" {
			parts = append(parts, "table "+pqErr.Table)
		}
		if pqErr.Column != "" {
			parts = append(parts, "column "+pqErr.Column)
		}
		if pqErr.Constraint != "" {
			parts = append(parts, "constraint "+pqErr.Constraint)
		}
		return fmt.Errorf("%s: %s", op, strings.Join(parts, ", "))
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, sql.ErrNoRows) || errors.Is(err, sql.ErrTxDone) {
		return fmt.Errorf("%s: %w", op, err)
	}
	return fmt.Errorf("%s: database error", op)
}

// begin starts a transaction and switches to role and schema public for its
// duration.
func begin(ctx context.Context, db *sql.DB, role string, opts *sql.TxOptions) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return nil, sqlError("begin transaction", err)
	}
	if role != "" {
		if _, err := tx.ExecContext(ctx, "SET LOCAL ROLE "+quoteIdent(role)); err != nil {
			_ = tx.Rollback()
			return nil, sqlError("set role", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path = "+quoteIdent(Schema)); err != nil {
		_ = tx.Rollback()
		return nil, sqlError("set search_path", err)
	}
	return tx, nil
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type tableRef struct {
	oid  uint32
	name string
}

func listTables(ctx context.Context, q queryer) ([]tableRef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT c.oid, c.relname
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r', 'p') AND NOT c.relispartition
ORDER BY c.relname`, Schema)
	if err != nil {
		return nil, sqlError("list tables", err)
	}
	defer func() { _ = rows.Close() }()
	var out []tableRef
	for rows.Next() {
		var t tableRef
		if err := rows.Scan(&t.oid, &t.name); err != nil {
			return nil, sqlError("scan table", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, sqlError("list tables", err)
	}
	return out, nil
}

// Read takes a logical dump of the database db is connected to, in one
// REPEATABLE READ READ ONLY transaction so every table reflects one point in
// time (GTW-BKP-05). role, when set, is assumed for the transaction.
func Read(ctx context.Context, db *sql.DB, role string) (*Dump, error) {
	tx, err := begin(ctx, db, role, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	refs, err := listTables(ctx, tx)
	if err != nil {
		return nil, err
	}
	d := &Dump{Data: make(map[string]*TableData, len(refs))}
	for _, ref := range refs {
		t, err := readTable(ctx, tx, ref)
		if err != nil {
			return nil, err
		}
		d.Tables = append(d.Tables, *t)
		data, err := readRows(ctx, tx, ref, t)
		if err != nil {
			return nil, err
		}
		d.Data[t.Name] = data
	}
	if d.Sequences, err = readSequences(ctx, tx); err != nil {
		return nil, err
	}
	if d.OpenShellMigration, err = readMigration(ctx, tx); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, sqlError("commit read transaction", err)
	}
	return d, nil
}

func readTable(ctx context.Context, q queryer, ref tableRef) (*Table, error) {
	t := &Table{Name: ref.name}
	rows, err := q.QueryContext(ctx, `
SELECT a.attname, format_type(a.atttypid, a.atttypmod),
       COALESCE(pg_get_expr(d.adbin, d.adrelid), ''), a.attnotnull,
       a.attidentity::text, a.attgenerated::text
FROM pg_attribute a
LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
WHERE a.attrelid = $1 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, ref.oid)
	if err != nil {
		return nil, sqlError("read columns of "+ref.name, err)
	}
	for rows.Next() {
		var c Column
		var identity, generated string
		if err := rows.Scan(&c.Name, &c.Type, &c.Default, &c.NotNull, &identity, &generated); err != nil {
			_ = rows.Close()
			return nil, sqlError("scan column of "+ref.name, err)
		}
		c.Identity = strings.TrimSpace(identity)
		c.Generated = strings.TrimSpace(generated) == "s"
		t.Columns = append(t.Columns, c)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, sqlError("read columns of "+ref.name, err)
	}

	rows, err = q.QueryContext(ctx, `
SELECT conname, contype::text, pg_get_constraintdef(oid)
FROM pg_constraint
WHERE conrelid = $1 AND contype IN ('p', 'u', 'c', 'f', 'x')
ORDER BY conname`, ref.oid)
	if err != nil {
		return nil, sqlError("read constraints of "+ref.name, err)
	}
	for rows.Next() {
		var c Constraint
		if err := rows.Scan(&c.Name, &c.Type, &c.Definition); err != nil {
			_ = rows.Close()
			return nil, sqlError("scan constraint of "+ref.name, err)
		}
		t.Constraints = append(t.Constraints, c)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, sqlError("read constraints of "+ref.name, err)
	}

	rows, err = q.QueryContext(ctx, `
SELECT pg_get_indexdef(i.indexrelid)
FROM pg_index i
WHERE i.indrelid = $1 AND NOT EXISTS (
  SELECT 1 FROM pg_constraint c
  WHERE c.conindid = i.indexrelid AND c.conrelid = i.indrelid AND c.contype IN ('p', 'u', 'x'))
ORDER BY 1`, ref.oid)
	if err != nil {
		return nil, sqlError("read indexes of "+ref.name, err)
	}
	for rows.Next() {
		var def string
		if err := rows.Scan(&def); err != nil {
			_ = rows.Close()
			return nil, sqlError("scan index of "+ref.name, err)
		}
		t.Indexes = append(t.Indexes, def)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, sqlError("read indexes of "+ref.name, err)
	}
	return t, nil
}

// dataColumns returns the columns that carry row data (not generated).
func dataColumns(t *Table) []Column {
	var out []Column
	for _, c := range t.Columns {
		if !c.Generated {
			out = append(out, c)
		}
	}
	return out
}

func primaryKeyColumns(ctx context.Context, q queryer, oid uint32) ([]string, error) {
	rows, err := q.QueryContext(ctx, `
SELECT a.attname
FROM pg_index i
JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey::int2[])
WHERE i.indrelid = $1 AND i.indisprimary
ORDER BY array_position(i.indkey::int2[], a.attnum)`, oid)
	if err != nil {
		return nil, sqlError("read primary key", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, sqlError("scan primary key", err)
		}
		out = append(out, name)
	}
	return out, sqlError("read primary key", rows.Err())
}

// selectRowsSQL builds the row query: every data column as text, ordered by
// the primary key, or by every column's text form without one.
func selectRowsSQL(table string, cols []Column, pk []string) string {
	sel := make([]string, len(cols))
	for i, c := range cols {
		sel[i] = quoteIdent(c.Name) + "::text"
	}
	var order []string
	if len(pk) > 0 {
		for _, p := range pk {
			order = append(order, quoteIdent(p))
		}
	} else {
		order = sel
	}
	if len(sel) == 0 {
		return "SELECT FROM " + qualified(table)
	}
	return "SELECT " + strings.Join(sel, ", ") + " FROM " + qualified(table) + " ORDER BY " + strings.Join(order, ", ")
}

func readRows(ctx context.Context, q queryer, ref tableRef, t *Table) (*TableData, error) {
	cols := dataColumns(t)
	pk, err := primaryKeyColumns(ctx, q, ref.oid)
	if err != nil {
		return nil, err
	}
	data := &TableData{Columns: make([]string, len(cols)), Rows: [][]*string{}}
	for i, c := range cols {
		data.Columns[i] = c.Name
	}
	rows, err := q.QueryContext(ctx, selectRowsSQL(t.Name, cols, pk))
	if err != nil {
		return nil, sqlError("read rows of "+t.Name, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		cells := make([]sql.NullString, len(cols))
		dest := make([]any, len(cols))
		for i := range cells {
			dest[i] = &cells[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, sqlError("scan row of "+t.Name, err)
		}
		row := make([]*string, len(cols))
		for i, c := range cells {
			if c.Valid {
				v := c.String
				row[i] = &v
			}
		}
		data.Rows = append(data.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, sqlError("read rows of "+t.Name, err)
	}
	return data, nil
}

func readSequences(ctx context.Context, q queryer) ([]Sequence, error) {
	rows, err := q.QueryContext(ctx, `
SELECT c.relname, format_type(s.seqtypid, NULL), s.seqstart, s.seqincrement,
       s.seqmin, s.seqmax, s.seqcache, s.seqcycle,
       COALESCE(dep.deptype::text, ''), COALESCE(t.relname, ''), COALESCE(a.attname, '')
FROM pg_sequence s
JOIN pg_class c ON c.oid = s.seqrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_depend dep ON dep.classid = 'pg_class'::regclass AND dep.objid = c.oid
  AND dep.refclassid = 'pg_class'::regclass AND dep.deptype IN ('a', 'i')
LEFT JOIN pg_class t ON t.oid = dep.refobjid
LEFT JOIN pg_attribute a ON a.attrelid = dep.refobjid AND a.attnum = dep.refobjsubid
WHERE n.nspname = $1
ORDER BY c.relname`, Schema)
	if err != nil {
		return nil, sqlError("list sequences", err)
	}
	var seqs []Sequence
	for rows.Next() {
		var s Sequence
		var deptype string
		if err := rows.Scan(&s.Name, &s.DataType, &s.Start, &s.Increment, &s.Min, &s.Max, &s.Cache, &s.Cycle,
			&deptype, &s.OwnedByTable, &s.OwnedByColumn); err != nil {
			_ = rows.Close()
			return nil, sqlError("scan sequence", err)
		}
		s.Identity = deptype == "i"
		seqs = append(seqs, s)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, sqlError("list sequences", err)
	}
	for i := range seqs {
		if err := q.QueryRowContext(ctx, "SELECT last_value, is_called FROM "+qualified(seqs[i].Name)).
			Scan(&seqs[i].LastValue, &seqs[i].IsCalled); err != nil {
			return nil, sqlError("read value of sequence "+seqs[i].Name, err)
		}
	}
	return seqs, nil
}

func readMigration(ctx context.Context, q queryer) (int64, error) {
	var exists bool
	if err := q.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", qualified(MigrationsTable)).Scan(&exists); err != nil {
		return 0, sqlError("check migration table", err)
	}
	if !exists {
		return 0, nil
	}
	var v int64
	if err := q.QueryRowContext(ctx, "SELECT COALESCE(max(version), 0) FROM "+qualified(MigrationsTable)).Scan(&v); err != nil {
		return 0, sqlError("read highest migration", err)
	}
	return v, nil
}

// RowCounts counts the rows of every table of schema public in one read-only
// transaction.
func RowCounts(ctx context.Context, db *sql.DB, role string) (map[string]int64, error) {
	tx, err := begin(ctx, db, role, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	counts, err := countRows(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, sqlError("commit count transaction", err)
	}
	return counts, nil
}

func countRows(ctx context.Context, q queryer) (map[string]int64, error) {
	refs, err := listTables(ctx, q)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(refs))
	for _, ref := range refs {
		var n int64
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM "+qualified(ref.name)).Scan(&n); err != nil {
			return nil, sqlError("count rows of "+ref.name, err)
		}
		counts[ref.name] = n
	}
	return counts, nil
}

// sortedTableNames returns the names of counts in order.
func sortedTableNames(counts map[string]int64) []string {
	names := make([]string, 0, len(counts))
	for n := range counts {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
