package extsearch

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"

	"gorm.io/gorm/schema"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// fieldPattern is the only shape a declared searchable field, a table name, or
// the column part of a search or orderBy identifier may take once lower-cased.
// Anything else (a quoted identifier, a database-qualified name) is not a
// searchable field.
var fieldPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Kind is the registration of one extension Kind's searchable fields
// (STD-API-04). A searchable field is a column of the Kind's table whose value
// the Kind's public REST representation returns, at the top level or nested.
// Every other identifier is refused on the shared list path.
type Kind struct {
	modelType reflect.Type
	table     string
	columns   map[string]bool
	fields    map[string]bool
	present   func(model interface{}) (interface{}, error)
	err       error
}

var (
	kindsMu sync.RWMutex
	kinds   = map[reflect.Type]*Kind{}
)

// RegisterKind declares the searchable fields of an extension Kind whose model
// is T (STD-API-04). present is the Kind's REST presenter; it is the source of
// truth for which columns the representation returns, and the Kind conformance
// test (SDLC-CONF-13.09) proves each declared field against it. present returns
// the presenter's error for a model it cannot render. fields are the
// column names that the representation returns. A field that is not a column of
// T, or is not a plain lower-case identifier, makes the registration invalid.
//
// An invalid registration is still recorded, with no searchable fields, so the
// Kind fails closed: every search and orderBy field is refused until the
// registration is fixed. The returned error says why; the caller logs it.
//
// Call RegisterKind from the plugin's init function, next to the presenter
// path and kind registration.
func RegisterKind[T any](present func(*T) (interface{}, error), fields ...string) error {
	modelType := reflect.TypeOf((*T)(nil)).Elem()
	k := &Kind{
		modelType: modelType,
		fields:    map[string]bool{},
		present: func(model interface{}) (interface{}, error) {
			m, ok := model.(*T)
			if !ok {
				return nil, fmt.Errorf("present %s: got %T, want *%s", modelType, model, modelType)
			}
			return present(m)
		},
	}

	sch, err := schema.Parse(reflect.New(modelType).Interface(), &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		k.err = fmt.Errorf("register searchable fields of %s: parse schema: %w", modelType, err)
	} else {
		k.table = strings.ToLower(sch.Table)
		k.columns = make(map[string]bool, len(sch.DBNames))
		for _, name := range sch.DBNames {
			k.columns[strings.ToLower(name)] = true
		}
		for _, f := range fields {
			switch {
			case !fieldPattern.MatchString(f):
				k.err = fmt.Errorf("register searchable fields of %s: invalid field name %q", modelType, f)
			case !k.columns[f]:
				k.err = fmt.Errorf("register searchable fields of %s: %q is not a column", modelType, f)
			}
			if k.err != nil {
				break
			}
			k.fields[f] = true
		}
	}
	if k.err != nil {
		// Fail closed: an invalid registration has no searchable fields.
		k.fields = map[string]bool{}
	}

	kindsMu.Lock()
	kinds[modelType] = k
	kindsMu.Unlock()
	return k.err
}

// Kinds returns every registered extension Kind, ordered by table name. The Kind
// conformance tests enumerate it (SDLC-CONF-13.09).
func Kinds() []*Kind {
	kindsMu.RLock()
	out := make([]*Kind, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k)
	}
	kindsMu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].table < out[j].table })
	return out
}

// ModelType is the Go struct type of the Kind's model.
func (k *Kind) ModelType() reflect.Type { return k.modelType }

// Table is the Kind's table name.
func (k *Kind) Table() string { return k.table }

// Path is the Kind's REST collection name, for example "ci_trusts", as the
// presenter path registry knows it.
func (k *Kind) Path() string {
	return presenters.LoadDiscoveredPaths(reflect.New(k.modelType).Interface())
}

// Err is the registration error, or nil for a valid registration.
func (k *Kind) Err() error { return k.err }

// Columns returns every column of the Kind's table, sorted.
func (k *Kind) Columns() []string { return sortedKeys(k.columns) }

// Fields returns the Kind's searchable fields, sorted.
func (k *Kind) Fields() []string { return sortedKeys(k.fields) }

// Present renders model, a pointer to the Kind's model, with the Kind's REST
// presenter. It returns the presenter's error, or an error when model is not a
// pointer to the Kind's model or the Kind has no presenter.
func (k *Kind) Present(model interface{}) (interface{}, error) {
	if k.present == nil {
		return nil, fmt.Errorf("present %s: the Kind has no registered presenter", k.modelType)
	}
	return k.present(model)
}

// searchable reports whether a search or orderBy identifier names one of the
// Kind's searchable fields. The field name is compared case-insensitively. It
// accepts a bare column (name) and a column qualified by the Kind's own table
// name in lower case (agent_runtimes.name). The qualifier must be lower case
// because the upstream join resolution compares it case-sensitively and would
// otherwise answer with a different 400. A qualifier that names another table is
// refused: an extension Kind declares no joined fields, so a joined table could
// reveal rows the caller may not read. Any other form (a quoted identifier, a
// JSON path, a database-qualified name) does not match fieldPattern and is
// refused.
func (k *Kind) searchable(ident string) bool {
	parts := strings.Split(strings.TrimSpace(ident), ".")
	col := parts[0]
	switch len(parts) {
	case 1:
	case 2:
		if parts[0] != k.table {
			return false
		}
		col = parts[1]
	default:
		return false
	}
	col = strings.ToLower(col)
	if disallowedFields(reflect.New(k.modelType).Interface())[col] {
		// A SearchDisallowedFields column is never searchable, even if a
		// registration declares it (PLAT-DATA-41).
		return false
	}
	return fieldPattern.MatchString(col) && k.fields[col]
}

// validate checks the search filter and every orderBy term of an extension Kind
// list against the Kind's searchable fields (STD-API-04). It returns a 400 that
// names the parameter and every refused field, before any query runs. A column
// that the representation does not return gets the same response form as a
// name that is not a column, so the response does not reveal which hidden
// columns exist.
func (k *Kind) validate(args *services.ListArguments) *errors.ServiceError {
	if search := strings.TrimSpace(args.Search); search != "" {
		if serr := validateSearch(search, k.searchable, nil); serr != nil {
			return serr
		}
	}
	var refused []string
	seen := map[string]bool{}
	for _, raw := range args.OrderBy {
		parts := strings.Fields(raw)
		if len(parts) == 0 {
			// The upstream parser refuses an empty term with its own 400.
			continue
		}
		if _, serr := db.ParseOrderTerm(raw); serr != nil {
			return serr
		}
		field := parts[0]
		if !k.searchable(field) && !seen[strings.ToLower(field)] {
			seen[strings.ToLower(field)] = true
			refused = append(refused, field)
		}
	}
	if len(refused) > 0 {
		return errors.BadRequest("unknown orderBy field(s): %s", strings.Join(refused, ", "))
	}
	return nil
}

// ValidateKindSearch checks a caller's search on its own, before a handler
// combines it with a visibility restriction (SEC-RBAC-10). Only a complete,
// valid expression can be wrapped in parentheses without closing them early,
// so a value such as `name = 'x') or (name = 'y'` is refused here instead of
// escaping the restriction. For an extension Kind the search accepts only the
// Kind's searchable fields (STD-API-04); for any other model it accepts the
// model's columns (ValidateSearchColumns). An empty search is valid.
func ValidateKindSearch(search string, model interface{}) *errors.ServiceError {
	search = strings.TrimSpace(search)
	if search == "" {
		return nil
	}
	modelType := reflect.TypeOf(model)
	for modelType != nil && modelType.Kind() == reflect.Pointer {
		modelType = modelType.Elem()
	}
	if modelType != nil && modelType.Kind() == reflect.Struct {
		if kind, isExt := kindOf(modelType); isExt {
			return validateSearch(search, kind.searchable, nil)
		}
	}
	return ValidateSearchColumns(search, model)
}

// kindOf returns the extension Kind registration for a model struct type, and
// whether the type is an extension Kind at all. A type that the presenter path
// registry maps to a registered ext collection (rbac.ExtKinds) but that has no
// RegisterKind call is an extension Kind with no searchable fields: it fails
// closed, so a new Kind that forgets its registration refuses every field
// rather than accepting every column.
func kindOf(modelType reflect.Type) (*Kind, bool) {
	kindsMu.RLock()
	k, ok := kinds[modelType]
	kindsMu.RUnlock()
	if ok {
		return k, true
	}
	path := presenters.LoadDiscoveredPaths(reflect.New(modelType).Interface())
	if path != "" && rbac.IsExtKind(path) {
		return &Kind{modelType: modelType, fields: map[string]bool{}}, true
	}
	return nil, false
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
