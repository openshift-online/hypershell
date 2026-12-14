// Package extsearch provides defensive validation for the shared list search
// path used by every HyperShell Kind (core and extension).
//
// The shared list/search path translates a `search=` filter into SQL via the
// upstream generic service. That path does not verify that a bare column named in
// the filter actually exists on the target table: an unknown column flows into the
// generated SQL, the row-count statement fails, and the request transaction is
// left aborted so the downstream SELECT returns 500 / SQLSTATE 25P02 (issue #871).
//
// ValidateSearchColumns closes that gap (SDLC-CONF-13(b)): it parses the search
// filter and rejects any unknown column with a clean 400 that names the bad
// column, BEFORE the clause is compiled into SQL and reaches the database, so a
// malformed or unsupported search can never poison the request transaction. The
// validation is wired in once, in the shared generic-service wrapper (see
// service.go), so it covers EVERY Kind - core kinds (gateways, managed_clusters)
// and extension kinds alike - and cannot be omitted by the next Kind author.
//
// The validation is fail-closed: it walks the parsed TSL tree itself rather than
// trusting an upstream walker to visit every column identifier. Any operand shape
// it cannot fully enumerate (an identifier hidden in an IN array, an unrecognized
// node type) is rejected with a 400 rather than passed through to SQL.
//
// Extension Kinds (`/api/hypershell/ext/`) get a stricter rule (STD-API-04):
// `search` and `orderBy` accept only the Kind's searchable fields, the columns
// whose value the REST representation returns, declared with RegisterKind (see
// kinds.go). Every other identifier, including a column that the representation
// does not return, is refused with a 400, so search cannot be used as an oracle
// for a hidden value. Core `/v1` Kinds keep the unknown-column check.
package extsearch

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/yaacov/tree-search-language/pkg/tsl"
	"gorm.io/gorm/schema"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// columnCache memoizes the parsed column set per model type so the schema is
// parsed once per Kind rather than on every list request.
var columnCache sync.Map // reflect.Type -> map[string]bool

// ValidateSearchColumns parses the TSL search expression and returns a clean 400
// (BadRequest) if it is malformed, if it names a bare column that is not a known
// column of model, or if it contains an operand this validator cannot fully
// enumerate. model is a pointer to a GORM model value (for example
// &CIProvider{}); its column set is derived from the GORM schema, so column tag
// overrides (for example ci_provider_id) and the embedded api.Meta columns (id,
// created_at, updated_at, deleted_at) are all honored.
//
// This is the core `/v1` Kind rule (SDLC-CONF-13). An extension Kind uses the
// stricter searchable-field rule of STD-API-04 instead (see Kind).
//
// An empty search is valid (returns nil). Qualified identifiers (table.column and
// JSON `->` paths) are left to the shared join-resolution layer, which already
// reports an unknown related resource as a 400; this function guards the bare
// column case that otherwise reaches SQL unchecked.
func ValidateSearchColumns(search string, model interface{}) *errors.ServiceError {
	search = strings.TrimSpace(search)
	if search == "" {
		return nil
	}
	cols, serr := columnSet(model)
	if serr != nil {
		return serr
	}
	disallowed := disallowedFields(model)
	// A disallowed column is refused in every letter case, bare or qualified
	// (table.column). PostgreSQL folds an unquoted identifier to lower case, so
	// "CHALLENGE" names the same column as "challenge", while the upstream
	// disallowed check is an exact, case-sensitive lookup (PLAT-DATA-41,
	// "Challenge visibility").
	deny := func(field string) bool { return disallowed[identifierColumn(field)] }
	return validateSearch(search, func(field string) bool {
		// Only validate bare column references against this model's columns.
		// Qualified identifiers (table.column) and JSON paths are handled by the
		// upstream join resolution.
		if strings.Contains(field, ".") || strings.Contains(field, "->") {
			return true
		}
		return cols[strings.ToLower(field)]
	}, deny)
}

// validateSearch parses a non-empty TSL search expression and calls accept for
// every identifier in every operand position. It returns a clean 400 if the
// expression is malformed, if it contains an operand shape that cannot be fully
// enumerated, if deny (when not nil) refuses any identifier, or if accept
// refuses any identifier. The 400 names the refused identifiers as the client
// wrote them, once each per column. A denied identifier is reported before an
// unknown one.
func validateSearch(search string, accept, deny func(field string) bool) *errors.ServiceError {
	tree, err := tsl.ParseTSL(search)
	if err != nil {
		return errors.BadRequest("invalid search filter: %s", search)
	}

	var invalid, denied []string
	seen := map[string]bool{}
	deniedSeen := map[string]bool{}
	collect := func(field string) {
		if deny != nil && deny(field) {
			if col := identifierColumn(field); !deniedSeen[col] {
				deniedSeen[col] = true
				denied = append(denied, field)
			}
			return
		}
		key := strings.ToLower(field)
		if !accept(field) && !seen[key] {
			seen[key] = true
			invalid = append(invalid, field)
		}
	}

	// Fail-closed walk of the parsed tree. Unlike the upstream ident.Walk (which
	// does not descend into IN-array operands, so a column hidden there would
	// reach SQL unchecked), checkNode enumerates every identifier in every operand
	// position and rejects any operand shape it cannot classify.
	if err := checkNode(tree, collect); err != nil {
		return errors.BadRequest("invalid search filter: %s", err.Error())
	}
	if len(denied) > 0 {
		return errors.BadRequest("%s is not a valid field name", strings.Join(denied, ", "))
	}
	if len(invalid) > 0 {
		return errors.BadRequest("unknown search field(s): %s", strings.Join(invalid, ", "))
	}
	return nil
}

// ValidateOrderBy refuses an orderBy term that names a disallowed column of
// model in any letter case, bare or qualified (table.column), before the
// upstream order-by parser sees it (PLAT-DATA-41, "Challenge visibility").
// The upstream parser also checks the term; this check does not depend on it.
func ValidateOrderBy(orderBy []string, model interface{}) *errors.ServiceError {
	disallowed := disallowedFields(model)
	if len(disallowed) == 0 {
		return nil
	}
	for _, term := range orderBy {
		for _, part := range strings.Split(term, ",") {
			fields := strings.Fields(part)
			if len(fields) == 0 {
				continue
			}
			if disallowed[identifierColumn(fields[0])] {
				return errors.BadRequest("%s is not a sortable field", fields[0])
			}
		}
	}
	return nil
}

// identifierColumn is the lower-case column part of a search or sort
// identifier: the name after the last "." of a qualified identifier, with a
// JSON path ("->") and surrounding quotes and spaces removed.
func identifierColumn(field string) string {
	name := field
	if i := strings.Index(name, "->"); i >= 0 {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToLower(strings.Trim(name, "\"`[] \t"))
}

// disallowedFields is the lower-case set of the columns that a list of the
// Kind of model may not search or sort by: the upstream
// services.SearchDisallowedFields entry of the Kind, keyed by the Go type
// name of the model as the upstream generic service keys it.
func disallowedFields(model interface{}) map[string]bool {
	t := reflect.TypeOf(model)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return nil
	}
	entry := services.SearchDisallowedFields[t.Name()]
	if len(entry) == 0 {
		return nil
	}
	out := make(map[string]bool, len(entry))
	for k, v := range entry {
		out[strings.ToLower(k)] = true
		if v != "" {
			out[strings.ToLower(v)] = true
		}
	}
	return out
}

// checkNode walks a parsed TSL node, invoking collect for every column
// identifier it finds, and returns an error (fail-closed) for any operand shape
// it cannot enumerate. A column identifier that slips past enumeration would
// otherwise reach SQL and abort the request transaction (issue #871).
func checkNode(n tsl.Node, collect func(string)) error {
	switch n.Func {
	case tsl.IdentOp:
		name, ok := n.Left.(string)
		if !ok {
			return fmt.Errorf("unrecognized identifier operand")
		}
		collect(name)
		return nil
	case tsl.StringOp, tsl.NumberOp, tsl.NullOp:
		// Literal leaves carry a value, not a column reference.
		return nil
	default:
		if err := checkOperand(n.Left, collect); err != nil {
			return err
		}
		return checkOperand(n.Right, collect)
	}
}

// checkOperand classifies one side of a node. It descends into nested nodes and
// node arrays (for example the operand of an IN clause, which the upstream walker
// skips), treats bare literal values as benign, and fails closed on any other
// shape so an unenumerable operand can never pass validation.
func checkOperand(v interface{}, collect func(string)) error {
	switch t := v.(type) {
	case nil:
		return nil
	case tsl.Node:
		return checkNode(t, collect)
	case []tsl.Node:
		for _, child := range t {
			if err := checkNode(child, collect); err != nil {
				return err
			}
		}
		return nil
	case string, float64, bool:
		// A bare literal value (not wrapped in a node). Not a column reference.
		return nil
	default:
		return fmt.Errorf("unsupported search operand %T", v)
	}
}

// columnSet returns the lowercase set of database column names for model, parsed
// from the GORM schema and memoized per type.
func columnSet(model interface{}) (map[string]bool, *errors.ServiceError) {
	t := reflect.TypeOf(model)
	if cached, ok := columnCache.Load(t); ok {
		return cached.(map[string]bool), nil
	}
	sch, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		return nil, errors.GeneralError("cannot parse search model schema: %s", err.Error())
	}
	cols := make(map[string]bool, len(sch.DBNames))
	for _, name := range sch.DBNames {
		cols[strings.ToLower(name)] = true
	}
	columnCache.Store(t, cols)
	return cols, nil
}
