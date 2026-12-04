package gatewaydb

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
)

// maxBindParams stays under PostgreSQL's 65535 bind parameter limit.
const maxBindParams = 60000

// maxBatchRows bounds the rows of one INSERT.
const maxBatchRows = 500

// Restore loads d into the database db is connected to, in one transaction:
// it drops existing tables and sequences of schema public (so a restore that
// was interrupted can run again), creates sequences and tables, loads every
// row, adds constraints and indexes, and sets every sequence to its dumped
// value (GTW-BKP-11 step 3). Before it commits it checks that each table holds
// exactly the dumped number of rows. role, when set, is assumed for the
// transaction so the restored objects are owned by the gateway role.
func Restore(ctx context.Context, db *sql.DB, role string, d *Dump) error {
	if d == nil {
		return fmt.Errorf("restore gateway database: dump is nil")
	}
	tx, err := begin(ctx, db, role, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := dropExisting(ctx, tx); err != nil {
		return err
	}
	for _, s := range d.Sequences {
		if s.Identity {
			continue
		}
		if _, err := tx.ExecContext(ctx, createSequenceSQL(s)); err != nil {
			return sqlError("create sequence "+s.Name, err)
		}
	}
	for i := range d.Tables {
		t := &d.Tables[i]
		if _, err := tx.ExecContext(ctx, createTableSQL(t, d.Sequences)); err != nil {
			return sqlError("create table "+t.Name, err)
		}
	}
	for i := range d.Tables {
		if err := loadRows(ctx, tx, &d.Tables[i], d.Data[d.Tables[i].Name]); err != nil {
			return err
		}
	}
	for _, phase := range []func(Constraint) bool{
		func(c Constraint) bool { return c.Type != "f" },
		func(c Constraint) bool { return c.Type == "f" },
	} {
		for _, t := range d.Tables {
			for _, c := range t.Constraints {
				if !phase(c) {
					continue
				}
				if _, err := tx.ExecContext(ctx, addConstraintSQL(t.Name, c)); err != nil {
					return sqlError("add constraint "+c.Name+" on "+t.Name, err)
				}
			}
		}
		// Indexes after the non-foreign-key constraints, before foreign keys.
		if phase(Constraint{Type: "p"}) {
			for _, t := range d.Tables {
				for _, idx := range t.Indexes {
					if _, err := tx.ExecContext(ctx, idx); err != nil {
						return sqlError("create index on "+t.Name, err)
					}
				}
			}
		}
	}
	for _, s := range d.Sequences {
		if s.Identity || s.OwnedByTable == "" || s.OwnedByColumn == "" {
			continue
		}
		stmt := "ALTER SEQUENCE " + qualified(s.Name) + " OWNED BY " + qualified(s.OwnedByTable) + "." + quoteIdent(s.OwnedByColumn)
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return sqlError("set owner of sequence "+s.Name, err)
		}
	}
	for _, s := range d.Sequences {
		if s.Identity {
			if s.OwnedByTable == "" || s.OwnedByColumn == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, "SELECT setval(pg_get_serial_sequence($1, $2), $3, $4)",
				qualified(s.OwnedByTable), s.OwnedByColumn, s.LastValue, s.IsCalled); err != nil {
				return sqlError("set identity sequence of "+s.OwnedByTable+"."+s.OwnedByColumn, err)
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, "SELECT setval($1::regclass, $2, $3)", qualified(s.Name), s.LastValue, s.IsCalled); err != nil {
			return sqlError("set sequence "+s.Name, err)
		}
	}

	got, err := countRows(ctx, tx)
	if err != nil {
		return err
	}
	want := d.RowCounts()
	for _, name := range sortedTableNames(want) {
		if got[name] != want[name] {
			return fmt.Errorf("restore gateway database: table %s has %d rows after load, the backup has %d", name, got[name], want[name])
		}
	}
	if err := tx.Commit(); err != nil {
		return sqlError("commit restore transaction", err)
	}
	return nil
}

func dropExisting(ctx context.Context, tx *sql.Tx) error {
	refs, err := listTables(ctx, tx)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if _, err := tx.ExecContext(ctx, "DROP TABLE IF EXISTS "+qualified(ref.name)+" CASCADE"); err != nil {
			return sqlError("drop existing table "+ref.name, err)
		}
	}
	rows, err := tx.QueryContext(ctx, `
SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind = 'S' ORDER BY c.relname`, Schema)
	if err != nil {
		return sqlError("list existing sequences", err)
	}
	var seqs []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return sqlError("scan existing sequence", err)
		}
		seqs = append(seqs, name)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return sqlError("list existing sequences", err)
	}
	for _, s := range seqs {
		if _, err := tx.ExecContext(ctx, "DROP SEQUENCE IF EXISTS "+qualified(s)+" CASCADE"); err != nil {
			return sqlError("drop existing sequence "+s, err)
		}
	}
	return nil
}

func sequenceOptions(s Sequence) string {
	cycle := "NO CYCLE"
	if s.Cycle {
		cycle = "CYCLE"
	}
	return fmt.Sprintf("INCREMENT BY %d MINVALUE %d MAXVALUE %d START WITH %d CACHE %d %s",
		s.Increment, s.Min, s.Max, s.Start, s.Cache, cycle)
}

// createSequenceSQL renders CREATE SEQUENCE for a standalone sequence.
func createSequenceSQL(s Sequence) string {
	typ := ""
	if s.DataType != "" {
		typ = " AS " + s.DataType
	}
	return "CREATE SEQUENCE " + qualified(s.Name) + typ + " " + sequenceOptions(s)
}

// createTableSQL renders CREATE TABLE with columns only; constraints and
// indexes are added after the rows are loaded.
func createTableSQL(t *Table, seqs []Sequence) string {
	defs := make([]string, 0, len(t.Columns))
	for _, c := range t.Columns {
		def := quoteIdent(c.Name) + " " + c.Type
		switch {
		case c.Generated:
			def += " GENERATED ALWAYS AS (" + c.Default + ") STORED"
		case c.Identity == "a" || c.Identity == "d":
			kind := "BY DEFAULT"
			if c.Identity == "a" {
				kind = "ALWAYS"
			}
			def += " GENERATED " + kind + " AS IDENTITY"
			for _, s := range seqs {
				if s.Identity && s.OwnedByTable == t.Name && s.OwnedByColumn == c.Name {
					def += " (" + sequenceOptions(s) + ")"
					break
				}
			}
		case c.Default != "":
			def += " DEFAULT " + c.Default
		}
		if c.NotNull {
			def += " NOT NULL"
		}
		defs = append(defs, def)
	}
	return "CREATE TABLE " + qualified(t.Name) + " (" + strings.Join(defs, ", ") + ")"
}

func addConstraintSQL(table string, c Constraint) string {
	return "ALTER TABLE " + qualified(table) + " ADD CONSTRAINT " + quoteIdent(c.Name) + " " + c.Definition
}

// insertSQL renders one multi-row INSERT; every value is bound as text and cast to its column type.
func insertSQL(t *Table, cols []Column, rows int) string {
	names := make([]string, len(cols))
	overriding := false
	for i, c := range cols {
		names[i] = quoteIdent(c.Name)
		if c.Identity == "a" {
			overriding = true
		}
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(qualified(t.Name))
	b.WriteString(" (")
	b.WriteString(strings.Join(names, ", "))
	b.WriteString(")")
	if overriding {
		b.WriteString(" OVERRIDING SYSTEM VALUE")
	}
	b.WriteString(" VALUES ")
	n := 1
	for r := 0; r < rows; r++ {
		if r > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(")
		for i, c := range cols {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString("$")
			b.WriteString(strconv.Itoa(n))
			// Bind as text, then cast: the driver would otherwise send a
			// bytea-typed parameter in binary form and store the hex text.
			b.WriteString("::text::")
			b.WriteString(c.Type)
			n++
		}
		b.WriteString(")")
	}
	return b.String()
}

func loadRows(ctx context.Context, tx *sql.Tx, t *Table, data *TableData) error {
	if data == nil || len(data.Rows) == 0 {
		return nil
	}
	byName := make(map[string]Column, len(t.Columns))
	for _, c := range t.Columns {
		byName[c.Name] = c
	}
	cols := make([]Column, len(data.Columns))
	for i, name := range data.Columns {
		c, ok := byName[name]
		if !ok || c.Generated {
			return fmt.Errorf("restore gateway database: table %s data names unknown column %s", t.Name, name)
		}
		cols[i] = c
	}
	if len(cols) == 0 {
		// A table without data columns: insert default rows.
		for range data.Rows {
			if _, err := tx.ExecContext(ctx, "INSERT INTO "+qualified(t.Name)+" DEFAULT VALUES"); err != nil {
				return sqlError("load rows of "+t.Name, err)
			}
		}
		return nil
	}
	batch := maxBindParams / len(cols)
	if batch > maxBatchRows {
		batch = maxBatchRows
	}
	if batch < 1 {
		batch = 1
	}
	for start := 0; start < len(data.Rows); start += batch {
		end := start + batch
		if end > len(data.Rows) {
			end = len(data.Rows)
		}
		args := make([]any, 0, (end-start)*len(cols))
		for _, row := range data.Rows[start:end] {
			if len(row) != len(cols) {
				return fmt.Errorf("restore gateway database: table %s has a row with %d cells, want %d", t.Name, len(row), len(cols))
			}
			for _, cell := range row {
				if cell == nil {
					args = append(args, nil)
				} else {
					args = append(args, *cell)
				}
			}
		}
		if _, err := tx.ExecContext(ctx, insertSQL(t, cols, end-start), args...); err != nil {
			return sqlError("load rows of "+t.Name, err)
		}
	}
	return nil
}
