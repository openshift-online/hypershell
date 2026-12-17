package extsearch

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// extModel mirrors an extension Kind with one column that its representation
// does not return (secret_hint), like AgentRuntime.status_message.
type extModel struct {
	api.Meta
	Name       string  `json:"name"`
	SubjectRef *string `json:"subject_ref"`
	SecretHint *string `json:"secret_hint"`
}

func (extModel) TableName() string { return "ext_models" }

// unregisteredExtModel is a model whose presenter path is a registered ext
// collection but which has no RegisterKind call.
type unregisteredExtModel struct {
	api.Meta
	Name string `json:"name"`
}

func (unregisteredExtModel) TableName() string { return "repositories" }

func presentExtModel(m *extModel) (interface{}, error) {
	return map[string]interface{}{"id": m.ID, "name": m.Name, "subject": map[string]interface{}{"ref": m.SubjectRef}}, nil
}

// extModelRegistrationErr is checked by TestExtModelRegistration.
var extModelRegistrationErr = RegisterKind(presentExtModel, "id", "created_at", "updated_at", "name", "subject_ref")

func init() {
	// "repositories" is a registered ext collection (rbac.ExtKinds).
	presenters.RegisterPath(&unregisteredExtModel{}, "repositories")
}

func TestExtModelRegistration(t *testing.T) {
	if extModelRegistrationErr != nil {
		t.Fatalf("fixture registration failed: %v", extModelRegistrationErr)
	}
	k, ok := kindOf(reflect.TypeOf(extModel{}))
	if !ok || k.Table() != "ext_models" || len(k.Fields()) != 5 {
		t.Fatalf("unexpected fixture registration: ok=%v kind=%+v", ok, k)
	}
}

func listExt(t *testing.T, args *services.ListArguments) (*recordingService, *errors.ServiceError) {
	t.Helper()
	inner := &recordingService{}
	var items []extModel
	_, serr := NewValidatingService(inner).List(context.Background(), "someone", args, &items)
	return inner, serr
}

// TestExtKindSearchAcceptsOnlySearchableFields covers STD-API-04.01-.05 at the
// shared list path, before any query: a hidden column and a name that is not a
// column get the same 400 form, identifiers compare case-insensitively, the
// column part of table.column is checked, and orderBy
// follows the same rule.
func TestExtKindSearchAcceptsOnlySearchableFields(t *testing.T) {
	cases := []struct {
		name     string
		search   string
		orderBy  []string
		wantErr  bool
		contains []string
	}{
		{name: "searchable field", search: "name = 'r1'"},
		{name: "upper-case searchable field", search: "NAME = 'r1'"},
		{name: "nested searchable field", search: "subject_ref = 'main'"},
		{name: "meta columns", search: "id = 'x' and created_at > '2020-01-01' and updated_at < '2030-01-01'"},
		{name: "own table qualifier", search: "ext_models.name = 'r1'"},
		{name: "own table qualifier with upper-case field", search: "ext_models.NAME = 'r1'"},
		{name: "upper-case own table qualifier", search: "EXT_MODELS.NAME = 'r1'", wantErr: true, contains: []string{"unknown search field(s): EXT_MODELS.NAME"}},
		{name: "hidden column (04.01)", search: "secret_hint like '%x%'", wantErr: true, contains: []string{"unknown search field(s): secret_hint"}},
		{name: "deleted_at is hidden", search: "deleted_at is not null", wantErr: true, contains: []string{"unknown search field(s): deleted_at"}},
		{name: "not a column", search: "no_such_column like '%x%'", wantErr: true, contains: []string{"unknown search field(s): no_such_column"}},
		{name: "upper-case hidden column (04.02)", search: "SECRET_HINT like '%x%'", wantErr: true, contains: []string{"unknown search field(s): SECRET_HINT"}},
		{name: "qualified hidden column (04.03)", search: "ext_models.secret_hint like '%x%'", wantErr: true, contains: []string{"ext_models.secret_hint"}},
		{name: "upper-case qualified hidden column (04.03)", search: "EXT_MODELS.SECRET_HINT like '%x%'", wantErr: true, contains: []string{"EXT_MODELS.SECRET_HINT"}},
		{name: "other table qualifier", search: "gateways.name = 'x'", wantErr: true, contains: []string{"gateways.name"}},
		{name: "database-qualified identifier", search: "public.ext_models.name = 'x'", wantErr: true, contains: []string{"public.ext_models.name"}},
		{name: "quoted identifier", search: `"secret_hint" = 'x'`, wantErr: true, contains: []string{"unknown search field(s)"}},
		{name: "hidden column in an or branch", search: "name = 'a' or secret_hint = 'b'", wantErr: true, contains: []string{"secret_hint"}},
		{name: "hidden column in math", search: "secret_hint + 1 = 2", wantErr: true, contains: []string{"secret_hint"}},
		{name: "every refused field named once", search: "secret_hint = 'a' or SECRET_HINT = 'b' or bogus = 'c'", wantErr: true, contains: []string{"secret_hint, bogus"}},
		{name: "orderBy searchable field", orderBy: []string{"name asc"}},
		{name: "orderBy upper-case and qualified", orderBy: []string{"NAME desc", "ext_models.created_at"}},
		{name: "orderBy upper-case qualifier", orderBy: []string{"EXT_MODELS.name"}, wantErr: true, contains: []string{"unknown orderBy field(s): EXT_MODELS.name"}},
		{name: "orderBy hidden column (04.04)", orderBy: []string{"secret_hint asc"}, wantErr: true, contains: []string{"unknown orderBy field(s): secret_hint"}},
		{name: "orderBy upper-case hidden column (04.04)", orderBy: []string{"name", "SECRET_HINT desc"}, wantErr: true, contains: []string{"unknown orderBy field(s): SECRET_HINT"}},
		{name: "orderBy not a column", orderBy: []string{"no_such_column"}, wantErr: true, contains: []string{"unknown orderBy field(s): no_such_column"}},
		{name: "orderBy other table", orderBy: []string{"gateways.name"}, wantErr: true, contains: []string{"gateways.name"}},
		{name: "orderBy syntax error", orderBy: []string{"name; drop table x"}, wantErr: true, contains: []string{"orderBy"}},
		{name: "valid search with hidden orderBy", search: "name = 'r1'", orderBy: []string{"secret_hint"}, wantErr: true, contains: []string{"orderBy", "secret_hint"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inner, err := listExt(t, &services.ListArguments{Search: tc.search, OrderBy: tc.orderBy})
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("expected the list to pass validation, got %v", err)
				}
				if !inner.called {
					t.Fatal("a valid list must be delegated")
				}
				return
			}
			if err == nil {
				t.Fatalf("expected a 400 for search=%q orderBy=%v", tc.search, tc.orderBy)
			}
			if inner.called {
				t.Fatal("a refused list must not reach the query")
			}
			if code := statusOf(t, err); code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d (%v)", code, err)
			}
			for _, want := range tc.contains {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error %q should contain %q", err.Error(), want)
				}
			}
		})
	}
}

// TestExtKindHiddenColumnSameFormAsUnknownName is the no-oracle half of
// STD-API-04.01: the response for a hidden column differs from the response for
// a name that is not a column only in the echoed name.
func TestExtKindHiddenColumnSameFormAsUnknownName(t *testing.T) {
	_, hidden := listExt(t, &services.ListArguments{Search: "secret_hint like '%x%'"})
	_, unknown := listExt(t, &services.ListArguments{Search: "no_such_column like '%x%'"})
	if hidden == nil || unknown == nil {
		t.Fatalf("both searches must be refused: hidden=%v unknown=%v", hidden, unknown)
	}
	if statusOf(t, hidden) != statusOf(t, unknown) {
		t.Fatalf("status differs: %v vs %v", hidden, unknown)
	}
	if strings.ReplaceAll(hidden.Error(), "secret_hint", "X") != strings.ReplaceAll(unknown.Error(), "no_such_column", "X") {
		t.Fatalf("message form differs: %q vs %q", hidden.Error(), unknown.Error())
	}

	_, hidden = listExt(t, &services.ListArguments{OrderBy: []string{"secret_hint"}})
	_, unknown = listExt(t, &services.ListArguments{OrderBy: []string{"no_such_column"}})
	if hidden == nil || unknown == nil {
		t.Fatalf("both orderBy terms must be refused: hidden=%v unknown=%v", hidden, unknown)
	}
	if strings.ReplaceAll(hidden.Error(), "secret_hint", "X") != strings.ReplaceAll(unknown.Error(), "no_such_column", "X") {
		t.Fatalf("orderBy message form differs: %q vs %q", hidden.Error(), unknown.Error())
	}
}

// TestExtKindPointerSliceIsChecked: a *[]*T list is an extension Kind list too.
func TestExtKindPointerSliceIsChecked(t *testing.T) {
	inner := &recordingService{}
	var items []*extModel
	_, serr := NewValidatingService(inner).List(context.Background(), "someone",
		&services.ListArguments{Search: "secret_hint = 'x'"}, &items)
	if serr == nil || inner.called {
		t.Fatalf("a hidden column on a *[]*T ext list must be refused before the query: err=%v called=%v", serr, inner.called)
	}
}

// TestUnregisteredExtKindFailsClosed: an ext collection model with no
// RegisterKind call refuses every field, even a real column, so a new Kind that
// forgets its registration cannot become a search oracle.
func TestUnregisteredExtKindFailsClosed(t *testing.T) {
	inner := &recordingService{}
	var items []unregisteredExtModel
	svc := NewValidatingService(inner)
	if _, serr := svc.List(context.Background(), "someone", &services.ListArguments{Search: "name = 'x'"}, &items); serr == nil {
		t.Fatal("an unregistered ext Kind must refuse search on every field")
	}
	if _, serr := svc.List(context.Background(), "someone", &services.ListArguments{OrderBy: []string{"name"}}, &items); serr == nil {
		t.Fatal("an unregistered ext Kind must refuse orderBy on every field")
	}
	if inner.called {
		t.Fatal("a refused list must not reach the query")
	}
	// A list with neither search nor orderBy is unaffected.
	if _, serr := svc.List(context.Background(), "someone", &services.ListArguments{}, &items); serr != nil || !inner.called {
		t.Fatalf("an unfiltered list must be delegated: err=%v called=%v", serr, inner.called)
	}
}

// TestCoreKindKeepsUnknownColumnRule: a model that is not an ext Kind keeps the
// SDLC-CONF-13 rule (any column of the model, orderBy left to the upstream).
func TestCoreKindKeepsUnknownColumnRule(t *testing.T) {
	inner := &recordingService{}
	var items []model
	svc := NewValidatingService(inner)
	if _, serr := svc.List(context.Background(), "someone", &services.ListArguments{Search: "deleted_at is null", OrderBy: []string{"deleted_at"}}, &items); serr != nil {
		t.Fatalf("a core Kind may search any column: %v", serr)
	}
	if _, serr := svc.List(context.Background(), "someone", &services.ListArguments{Search: "bogus = 'x'"}, &items); serr == nil ||
		!strings.Contains(serr.Error(), "unknown search field(s): bogus") {
		t.Fatalf("a core Kind still refuses an unknown column naming the search parameter, got %v", serr)
	}
}

func TestRegisterKindRefusesInvalidFields(t *testing.T) {
	type badModel struct {
		api.Meta
		Name string `json:"name"`
	}
	present := func(m *badModel) (interface{}, error) { return m.Name, nil }
	for _, fields := range [][]string{{"name", "not_a_column"}, {"Name"}, {"name;"}} {
		if err := RegisterKind(present, fields...); err == nil {
			t.Fatalf("RegisterKind(%v) should fail", fields)
		}
		k, ok := kindOf(reflect.TypeOf(badModel{}))
		if !ok || len(k.Fields()) != 0 {
			t.Fatalf("an invalid registration must fail closed with no fields, got %v", k.Fields())
		}
	}
}

// TestKindPresentReturnsPresenterErrors: Present passes on the presenter's
// error (for example a stored JSON column that does not parse) and refuses a
// model of the wrong type or a Kind with no presenter, so the conformance
// probe never compares a failed rendering.
func TestKindPresentReturnsPresenterErrors(t *testing.T) {
	type failingModel struct {
		api.Meta
		Name string `json:"name"`
	}
	presentErr := errors.GeneralError("unable to present")
	if err := RegisterKind(func(m *failingModel) (interface{}, error) {
		if m.Name == "bad" {
			return nil, presentErr
		}
		return m.Name, nil
	}, "name"); err != nil {
		t.Fatalf("register: %v", err)
	}
	k, ok := kindOf(reflect.TypeOf(failingModel{}))
	if !ok {
		t.Fatal("failingModel is not registered")
	}
	if got, err := k.Present(&failingModel{Name: "ok"}); err != nil || got != "ok" {
		t.Fatalf("Present(ok) = %v, %v", got, err)
	}
	if _, err := k.Present(&failingModel{Name: "bad"}); err == nil || !strings.Contains(err.Error(), "unable to present") {
		t.Fatalf("Present must return the presenter error, got %v", err)
	}
	if _, err := k.Present(failingModel{}); err == nil {
		t.Fatal("Present must refuse a model that is not a pointer to the Kind's model")
	}
	if _, err := (&Kind{modelType: reflect.TypeOf(failingModel{})}).Present(&failingModel{}); err == nil {
		t.Fatal("Present must refuse a Kind with no presenter")
	}
}

func statusOf(t *testing.T, err *errors.ServiceError) int {
	t.Helper()
	if err == nil {
		t.Fatal("expected a ServiceError")
	}
	return err.HttpCode
}

// TestExtKindDisallowedFieldNeverSearchable: a SearchDisallowedFields column is
// refused in search and orderBy, in any letter case, even when the Kind's
// registration declares it searchable (PLAT-DATA-41). The refusal has the
// STD-API-04 form, so it does not reveal that the column exists.
// Verifies: PLAT-DATA-41.06
func TestExtKindDisallowedFieldNeverSearchable(t *testing.T) {
	type challengeModel struct {
		api.Meta
		Name      string `json:"name"`
		Challenge string `json:"challenge"`
	}
	if err := RegisterKind(func(m *challengeModel) (interface{}, error) { return m, nil }, "name", "challenge"); err != nil {
		t.Fatalf("register: %v", err)
	}
	services.SearchDisallowedFields["challengeModel"] = map[string]string{"challenge": "challenge"}
	t.Cleanup(func() { delete(services.SearchDisallowedFields, "challengeModel") })

	svc := NewValidatingService(&recordingService{})
	var items []challengeModel
	for _, args := range []*services.ListArguments{
		{Search: "challenge like 'a%'"},
		{Search: "CHALLENGE like 'a%'"},
		{Search: "challenge_models.challenge = 'x'"},
		{OrderBy: []string{"Challenge desc"}},
	} {
		_, serr := svc.List(context.Background(), "someone", args, &items)
		if serr == nil || statusOf(t, serr) != http.StatusBadRequest || !strings.Contains(serr.Error(), "unknown ") {
			t.Errorf("args %+v: want a STD-API-04 400, got %v", args, serr)
		}
	}
	if _, serr := svc.List(context.Background(), "someone", &services.ListArguments{Search: "name = 'x'", OrderBy: []string{"name"}}, &items); serr != nil {
		t.Errorf("a searchable field was refused: %v", serr)
	}
}

// ValidateKindSearch checks a search on its own before a handler wraps it in
// parentheses and adds a visibility restriction: a value that closes the
// parentheses early, a field that is not searchable, and invalid syntax are
// refused with 400; a complete expression and an empty search pass.
// Verifies: SEC-RBAC-10, PLAT-DATA-41.10
func TestValidateKindSearchAlone(t *testing.T) {
	cases := []struct {
		name    string
		search  string
		wantErr bool
	}{
		{name: "empty", search: ""},
		{name: "blank", search: "   "},
		{name: "complete expression", search: "name like 'a-%' or name like '%'"},
		{name: "closes the parentheses early", search: "name = 'x') or (name like '%'", wantErr: true},
		{name: "opens a parenthesis it does not close", search: "(name = 'x'", wantErr: true},
		{name: "hidden column", search: "secret_hint like '%'", wantErr: true},
		{name: "not a column", search: "owners like '%bob%'", wantErr: true},
		{name: "syntax error", search: "name = ", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateKindSearch(tc.search, &extModel{})
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("ValidateKindSearch(%q) = %v, want nil", tc.search, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateKindSearch(%q) = nil, want a 400", tc.search)
			}
			if code := statusOf(t, err); code != http.StatusBadRequest {
				t.Fatalf("ValidateKindSearch(%q) status = %d, want 400", tc.search, code)
			}
		})
	}
}
