package gatewaydb

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrUnsupportedSchema reports that schema public holds an object the logical
// dump cannot copy. Backing up such a database would restore it incompletely,
// so the backup fails and names each object (GTW-BKP-05 database item).
var ErrUnsupportedSchema = errors.New("the gateway database holds objects a backup cannot copy")

// unsupportedQueries find the objects of schema $1 that the dump does not
// cover: it copies ordinary tables (columns, defaults, constraints, indexes),
// their rows, and sequences, and nothing else. Each query returns one text
// column describing an object by kind and name; names are catalog names,
// never row values. Objects that belong to an extension are reported as the
// extension.
var unsupportedQueries = []struct {
	op    string
	query string
}{
	{"list extensions", `
SELECT 'extension ' || e.extname
FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
WHERE n.nspname = $1`},
	{"list types", `
SELECT CASE t.typtype WHEN 'e' THEN 'enum type ' WHEN 'd' THEN 'domain ' WHEN 'r' THEN 'range type '
	WHEN 'm' THEN 'multirange type ' ELSE 'composite type ' END || t.typname
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
WHERE n.nspname = $1 AND t.typtype IN ('e', 'd', 'r', 'm', 'c')
	AND (t.typtype <> 'c' OR EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = t.typrelid AND c.relkind = 'c'))
	AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')`},
	{"list relations", `
SELECT CASE WHEN c.relispartition THEN 'partition ' ELSE CASE c.relkind WHEN 'v' THEN 'view ' WHEN 'm' THEN 'materialized view '
	WHEN 'p' THEN 'partitioned table ' WHEN 'f' THEN 'foreign table ' ELSE 'relation ' END END || c.relname
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND (c.relkind IN ('v', 'm', 'p', 'f') OR c.relispartition)
	AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')`},
	{"list inherited tables", `
SELECT 'inherited table ' || c.relname
FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND NOT c.relispartition`},
	{"list functions", `
SELECT CASE p.prokind WHEN 'p' THEN 'procedure ' WHEN 'a' THEN 'aggregate ' WHEN 'w' THEN 'window function ' ELSE 'function ' END || p.proname
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1
	AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')`},
	{"list triggers", `
SELECT 'trigger ' || t.tgname || ' on table ' || c.relname
FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND NOT t.tgisinternal`},
	{"list rules", `
SELECT 'rule ' || r.rulename || ' on table ' || c.relname
FROM pg_rewrite r JOIN pg_class c ON c.oid = r.ev_class JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind = 'r'`},
	{"list policies", `
SELECT 'row security on table ' || c.relname
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind = 'r' AND (c.relrowsecurity OR EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid))`},
	{"list collations", `
SELECT 'collation ' || co.collname
FROM pg_collation co JOIN pg_namespace n ON n.oid = co.collnamespace
WHERE n.nspname = $1
UNION ALL
SELECT 'non-default collation ' || co.collname || ' on column ' || c.relname || '.' || a.attname
FROM pg_attribute a
	JOIN pg_class c ON c.oid = a.attrelid
	JOIN pg_namespace n ON n.oid = c.relnamespace
	JOIN pg_type t ON t.oid = a.atttypid
	JOIN pg_collation co ON co.oid = a.attcollation
WHERE n.nspname = $1 AND c.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped
	AND a.attcollation <> 0 AND a.attcollation <> t.typcollation`},
}

// checkSupported fails with ErrUnsupportedSchema, naming every object, when
// schema public holds an object the dump does not copy.
func checkSupported(ctx context.Context, q queryer) error {
	var found []string
	for _, uq := range unsupportedQueries {
		rows, err := q.QueryContext(ctx, uq.query, Schema)
		if err != nil {
			return sqlError(uq.op, err)
		}
		for rows.Next() {
			var what string
			if err := rows.Scan(&what); err != nil {
				_ = rows.Close()
				return sqlError(uq.op, err)
			}
			found = append(found, what)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return sqlError(uq.op, err)
		}
	}
	if len(found) > 0 {
		return fmt.Errorf("%w: %s", ErrUnsupportedSchema, strings.Join(found, ", "))
	}
	return nil
}
