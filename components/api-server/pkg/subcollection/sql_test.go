package subcollection

import (
	"net/url"
	"strings"
	"testing"

	"github.com/lib/pq"
)

var testSpec = Spec{
	Sortable:       map[string]bool{"name": true},
	Searchable:     map[string]bool{"name": true, "host": true},
	DefaultOrderBy: []OrderTerm{{Field: "name"}},
}

var testColumns = map[string]string{"name": "item->>'name'", "host": "item->>'host'"}

func parsed(t *testing.T, search string) *SearchNode {
	t.Helper()
	q, err := Parse(url.Values{"search": {search}}, testSpec)
	if err != nil {
		t.Fatalf("parse %q: %v", search, err)
	}
	return q.Search
}

// Search values are bound as parameters and never spliced into the SQL, and
// "and" binds tighter than "or" (STD-API-02).
//
// Verifies: STD-API-02, OSG-SVCX-16.04
func TestWhereSQLBindsEveryValue(t *testing.T) {
	where, args, err := WhereSQL(parsed(t, "name = 'a''; DROP TABLE x' or host ilike 'w%' and name in ('p', 'q')"), testColumns)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(where, "DROP") || strings.Contains(where, "w%") {
		t.Fatalf("a value reached the SQL text: %s", where)
	}
	want := "((item->>'name' = ?)) OR (((item->>'host' ILIKE ?)) AND ((item->>'name' = ANY(?::text[]))))"
	if where != want {
		t.Fatalf("where = %s, want %s", where, want)
	}
	if len(args) != 3 || args[0] != "a'; DROP TABLE x" || args[1] != "w%" {
		t.Fatalf("args = %#v", args)
	}
	if values, ok := args[2].(*pq.StringArray); !ok || len(*values) != 2 {
		t.Fatalf("in values must bind as one array, got %#v", args[2])
	}
}

// Every operator of the search language renders to its SQL form.
//
// Verifies: STD-API-02
func TestWhereSQLOperators(t *testing.T) {
	cases := map[string]string{
		"name != 'a'":               "(item->>'name' <> ?)",
		"name like 'a%'":            "(item->>'name' LIKE ?)",
		"name not in ('a')":         "(item->>'name' <> ALL(?::text[]))",
		"(name = 'a')":              "((item->>'name' = ?))",
		"name = 'a' and host = 'b'": "((item->>'name' = ?)) AND ((item->>'host' = ?))",
	}
	for search, want := range cases {
		where, _, err := WhereSQL(parsed(t, search), testColumns)
		if err != nil {
			t.Fatalf("%s: %v", search, err)
		}
		if where != want {
			t.Errorf("%s: where = %s, want %s", search, where, want)
		}
	}
}

// No search matches every row; a field without a column or a term without a
// value is an error, never a panic or an unfiltered query.
func TestWhereSQLEdges(t *testing.T) {
	if where, args, err := WhereSQL(nil, testColumns); err != nil || where != "TRUE" || args != nil {
		t.Fatalf("nil search = %q %v %v", where, args, err)
	}
	if _, _, err := WhereSQL(&SearchNode{Term: &SearchTerm{Field: "secret", Op: "=", Values: []string{"x"}}}, testColumns); err == nil {
		t.Fatal("a field without a column must fail")
	}
	if _, _, err := WhereSQL(&SearchNode{Term: &SearchTerm{Field: "name", Op: "="}}, testColumns); err == nil {
		t.Fatal("a term without a value must fail")
	}
}

// Undeclared fields and malformed parameters are rejected naming the
// parameter.
//
// Verifies: STD-API-02.01
func TestParseRejectsNamingTheParameter(t *testing.T) {
	cases := map[string]url.Values{
		"search":  {"search": {"secret = 'x'"}},
		"orderBy": {"orderBy": {"host asc"}},
		"size":    {"size": {"101"}},
		"page":    {"page": {"0"}},
		"page ":   {"page": {"999999999999999999"}},
	}
	for param, values := range cases {
		_, err := Parse(values, testSpec)
		if err == nil {
			t.Fatalf("%s: accepted %v", param, values)
		}
		if !strings.Contains(err.Reason, strings.TrimSpace(param)) {
			t.Errorf("%s: reason %q does not name the parameter", param, err.Reason)
		}
	}
}
