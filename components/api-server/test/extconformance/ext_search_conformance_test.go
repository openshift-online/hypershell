// Package extconformance holds the per-ext-Kind search conformance table test
// (SDLC-CONF-13.09, STD-API-04). It needs no database: it takes every extension
// Kind and its columns from the plugin registrations and the GORM models, proves
// each Kind's declared searchable fields against the Kind's REST presenter, and
// runs every column through the shared list path.
package extconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"

	// Every extension Kind plugin registers its searchable fields in init.
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentRuntimes"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentWorkspaces"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/inferenceRoutes"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/platformGatewayPolicies"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/providerBindings"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/providerSpecs"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/sandboxTemplates"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/secretSources"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/workspaceMemberships"
)

// recordingService stands in for the upstream generic list service.
type recordingService struct{ called bool }

func (r *recordingService) List(context.Context, string, *services.ListArguments, interface{}) (*api.PagingMeta, *errors.ServiceError) {
	r.called = true
	return &api.PagingMeta{}, nil
}

// list runs args through the shared validating list service for the Kind's
// model and reports the error and whether the query would have run.
func list(k *extsearch.Kind, args *services.ListArguments) (*errors.ServiceError, bool) {
	inner := &recordingService{}
	items := reflect.New(reflect.SliceOf(k.ModelType())).Interface()
	_, serr := extsearch.NewValidatingService(inner).List(context.Background(), "someone", args, items)
	return serr, inner.called
}

func kindsByPath(t *testing.T) map[string]*extsearch.Kind {
	t.Helper()
	out := map[string]*extsearch.Kind{}
	for _, k := range extsearch.Kinds() {
		out[k.Path()] = k
	}
	return out
}

// TestEveryExtKindRegistersSearchableFields: every extension collection has a
// valid searchable-field registration whose path is that collection.
func TestEveryExtKindRegistersSearchableFields(t *testing.T) {
	byPath := kindsByPath(t)
	for _, path := range rbac.ExtKinds() {
		k, ok := byPath[path]
		if !ok {
			t.Errorf("ext Kind %s has no extsearch.RegisterKind call in its plugin init", path)
			continue
		}
		if err := k.Err(); err != nil {
			t.Errorf("ext Kind %s has an invalid searchable-field registration: %v", path, err)
		}
		if len(k.Fields()) == 0 {
			t.Errorf("ext Kind %s declares no searchable fields", path)
		}
	}
	for path := range byPath {
		if !rbac.IsExtKind(path) {
			t.Errorf("%s registers searchable fields but is not an ext Kind", path)
		}
	}
}

// presentedNotSearchable lists, per ext Kind path, the columns that the Kind's
// representation returns but that the Kind's spec excludes from its searchable
// fields (STD-API-04 lets a Kind declare a smaller set). Every entry MUST cite
// the spec requirement that excludes it.
var presentedNotSearchable = map[string]map[string]bool{
	// PLAT-DATA-38, "Searchable fields": returned only while the Repository is
	// not Verified.
	"repositories": {
		"pull_request_number": true, "pull_request_url": true,
		"pull_request_title": true, "pull_request_author": true,
	},
}

// TestExtKindSearchableFieldsMatchRepresentation proves each declared field
// against the Kind's REST presenter: a column is searchable exactly when
// changing its value changes the representation. A column that the
// representation does not return (status_message, deleted_at) must not be
// declared, and a column that it returns must be declared, so a field added to
// the representation is not silently left unsearchable either.
func TestExtKindSearchableFieldsMatchRepresentation(t *testing.T) {
	for _, k := range extsearch.Kinds() {
		k := k
		t.Run(k.Path(), func(t *testing.T) {
			sch := parseSchema(t, k.ModelType())
			declared := toSet(k.Fields())
			for _, col := range k.Columns() {
				f := sch.LookUpField(col)
				if f == nil {
					t.Fatalf("column %s has no model field", col)
				}
				if tag := f.StructField.Tag.Get("json"); tag == "-" && declared[col] {
					t.Errorf("column %s is json:\"-\" but declared searchable", col)
				}
				returned, err := representationReturns(k, sch, col)
				if err != nil {
					t.Errorf("probe column %s: %v", col, err)
					continue
				}
				switch {
				case returned && !declared[col] && presentedNotSearchable[k.Path()][col]:
					// The Kind's spec declares a smaller set (STD-API-04).
				case returned && !declared[col]:
					t.Errorf("column %s is returned by the representation but not declared searchable", col)
				case !returned && declared[col]:
					t.Errorf("column %s is declared searchable but the representation does not return it", col)
				}
			}
		})
	}
}

// TestExtKindHiddenColumnsRefusedSearchableFieldsAccepted is the SDLC-CONF-13.09
// table: for every ext Kind, every column that is not a searchable field (always
// including deleted_at) is refused in search and orderBy with a 400 that names
// the field and the parameter, before the query, bare, upper-case, and
// table-qualified; every searchable field is accepted in both.
// Verifies: SDLC-CONF-13.09
func TestExtKindHiddenColumnsRefusedSearchableFieldsAccepted(t *testing.T) {
	for _, k := range extsearch.Kinds() {
		k := k
		fields := toSet(k.Fields())
		var hidden []string
		for _, col := range k.Columns() {
			if !fields[col] {
				hidden = append(hidden, col)
			}
		}
		if !contains(hidden, "deleted_at") {
			t.Errorf("%s: deleted_at must not be searchable", k.Path())
		}
		t.Run(k.Path(), func(t *testing.T) {
			for _, col := range hidden {
				for _, ident := range []string{col, strings.ToUpper(col), k.Table() + "." + col, strings.ToUpper(k.Table() + "." + col)} {
					assertRefused(t, k, &services.ListArguments{Search: ident + " is not null"}, "search", ident)
					assertRefused(t, k, &services.ListArguments{OrderBy: []string{ident + " asc"}}, "orderBy", ident)
				}
			}
			for _, col := range k.Fields() {
				for _, ident := range []string{col, strings.ToUpper(col), k.Table() + "." + col} {
					assertAccepted(t, k, &services.ListArguments{Search: ident + " is not null"})
					assertAccepted(t, k, &services.ListArguments{OrderBy: []string{ident + " desc"}})
				}
			}
			// The table qualifier must be the lower-case table name.
			for _, col := range k.Fields() {
				ident := strings.ToUpper(k.Table()) + "." + col
				assertRefused(t, k, &services.ListArguments{Search: ident + " is not null"}, "search", ident)
			}
			// A column of another table is refused, even a searchable name.
			assertRefused(t, k, &services.ListArguments{Search: "gateways.name = 'x'"}, "search", "gateways.name")
			assertRefused(t, k, &services.ListArguments{OrderBy: []string{"gateways.name"}}, "orderBy", "gateways.name")
		})
	}
}

// TestExtKindClientSearchInventory keeps every search and orderBy that the
// shipped clients send today accepted (STD-API-04.06):
//   - hsctl apply and secret-source upload: search=name = '<name>' (every ext Kind)
//   - web console platform policies list: orderBy=name asc
//   - web console BFF cost attribution: search=subject = '<subject>' on
//     workspace_memberships
//   - hsctl list passes a user's --search and --order-by through; name is the
//     common case and stays accepted on every ext Kind
//   - CITrust nested subject and status fields (STD-API-04.05)
//
// The terminal UI sorts and filters on the client and the control plane lists
// over gRPC without search, so neither sends search or orderBy.
// Verifies: STD-API-04.06
func TestExtKindClientSearchInventory(t *testing.T) {
	byPath := kindsByPath(t)
	for _, path := range rbac.ExtKinds() {
		k, ok := byPath[path]
		if !ok {
			t.Fatalf("ext Kind %s is not registered", path)
		}
		assertAccepted(t, k, &services.ListArguments{Search: "name = 'o''brien-runtime'"})
		assertAccepted(t, k, &services.ListArguments{OrderBy: []string{"name"}})
		assertAccepted(t, k, &services.ListArguments{Search: "name = 'x'", OrderBy: []string{"name asc"}})
	}
	assertAccepted(t, byPath["platform_gateway_policies"], &services.ListArguments{OrderBy: []string{"name asc"}})
	assertAccepted(t, byPath["workspace_memberships"], &services.ListArguments{Search: "subject = 'alice'"})
	for _, search := range []string{
		"subject_repository = 'org/repo'",
		"subject_project_path = 'group/project'",
		"subject_ref = 'refs/heads/main'",
		"subject_environment = 'prod'",
		"subject_workflow_ref like 'org/repo/%'",
		"subject_ref_protected is not null",
		"status_workspace is not null",
	} {
		assertAccepted(t, byPath["ci_trusts"], &services.ListArguments{Search: search})
	}
	assertAccepted(t, byPath["ci_providers"], &services.ListArguments{Search: "status_idp_alias = 'gitlab'"})
}

// TestAgentRuntimeStatusMessage covers STD-API-04.01-04.04 for the column the
// specification names: AgentRuntime.status_message.
// Verifies: STD-API-04.01, STD-API-04.02, STD-API-04.03, STD-API-04.04
func TestAgentRuntimeStatusMessage(t *testing.T) {
	k := kindsByPath(t)["agent_runtimes"]
	if k == nil {
		t.Fatal("agent_runtimes is not registered")
	}
	if contains(k.Fields(), "status_message") || !contains(k.Columns(), "status_message") {
		t.Fatalf("status_message must be a column that is not searchable: fields=%v", k.Fields())
	}
	hidden, _ := list(k, &services.ListArguments{Search: "status_message like '%a%'"})
	unknown, _ := list(k, &services.ListArguments{Search: "no_such_column like '%a%'"})
	if hidden == nil || unknown == nil || hidden.HttpCode != unknown.HttpCode ||
		strings.Replace(hidden.Error(), "status_message", "X", 1) != strings.Replace(unknown.Error(), "no_such_column", "X", 1) {
		t.Fatalf("a hidden column must get the same response form as an unknown column: %v vs %v", hidden, unknown)
	}
	assertRefused(t, k, &services.ListArguments{Search: "STATUS_MESSAGE like '%a%'"}, "search", "STATUS_MESSAGE")
	assertAccepted(t, k, &services.ListArguments{Search: "NAME like '%a%'"})
	assertRefused(t, k, &services.ListArguments{Search: "agent_runtimes.status_message like '%a%'"}, "search", "agent_runtimes.status_message")
	assertAccepted(t, k, &services.ListArguments{Search: "agent_runtimes.name like '%a%'"})
	assertRefused(t, k, &services.ListArguments{OrderBy: []string{"status_message"}}, "orderBy", "status_message")
	assertAccepted(t, k, &services.ListArguments{OrderBy: []string{"name asc"}})
}

func assertRefused(t *testing.T, k *extsearch.Kind, args *services.ListArguments, param, ident string) {
	t.Helper()
	serr, called := list(k, args)
	if serr == nil {
		t.Errorf("%s: search=%q orderBy=%v should be refused", k.Path(), args.Search, args.OrderBy)
		return
	}
	if called {
		t.Errorf("%s: a refused list reached the query", k.Path())
	}
	if serr.HttpCode != http.StatusBadRequest {
		t.Errorf("%s: want 400, got %d (%v)", k.Path(), serr.HttpCode, serr)
	}
	if want := fmt.Sprintf("unknown %s field(s): %s", param, ident); !strings.Contains(serr.Error(), want) {
		t.Errorf("%s: error %q should contain %q", k.Path(), serr.Error(), want)
	}
}

func assertAccepted(t *testing.T, k *extsearch.Kind, args *services.ListArguments) {
	t.Helper()
	if k == nil {
		t.Fatal("kind is not registered")
	}
	serr, called := list(k, args)
	if serr != nil || !called {
		t.Errorf("%s: search=%q orderBy=%v should be accepted, got %v", k.Path(), args.Search, args.OrderBy, serr)
	}
}

func parseSchema(t *testing.T, modelType reflect.Type) *schema.Schema {
	t.Helper()
	sch, err := schema.Parse(reflect.New(modelType).Interface(), &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse schema of %s: %v", modelType, err)
	}
	return sch
}

// representationReturns reports whether the Kind's presenter output changes
// when one column changes, with every other column held at a fixed value.
func representationReturns(k *extsearch.Kind, sch *schema.Schema, col string) (bool, error) {
	render := func(variant int) (string, error) {
		m := reflect.New(k.ModelType())
		for _, c := range k.Columns() {
			v := 0
			if c == col {
				v = variant
			}
			f := sch.LookUpField(c)
			fv := f.ReflectValueOf(context.Background(), m.Elem())
			if docs, ok := jsonDocumentProbes[k.Table()+"."+c]; ok {
				fv.SetString(docs[v])
				continue
			}
			if fv.Kind() == reflect.String && strings.Contains(strings.ToLower(f.TagSettings["TYPE"]), "json") {
				fv.SetString(fmt.Sprintf(`{"probe":"%d-%s"}`, v, c))
				continue
			}
			if err := setProbe(fv, c, v); err != nil {
				return "", err
			}
		}
		presented, err := k.Present(m.Interface())
		if err != nil {
			return "", err
		}
		out, err := json.Marshal(presented)
		return string(out), err
	}
	a, err := render(1)
	if err != nil {
		return false, err
	}
	b, err := render(2)
	if err != nil {
		return false, err
	}
	return a != b, nil
}

// jsonDocumentProbes holds, for a JSON document column that the presenter
// decodes into a typed value, three documents of that type (baseline, variant
// 1, variant 2) so the probe reaches the decoded fields.
var jsonDocumentProbes = map[string][3]string{
	"platform_gateway_policies.target": {`{"all":true}`, `{"gateway_ids":["g1"]}`, `{"gateway_ids":["g2"],"exclude":["g3"]}`},
	"ci_providers.conditions": {
		`[]`,
		`[{"type":"BrokerOnlyExchange","status":"True","reason":"probe-1","message":"m1","last_transition_time":"2024-01-02T03:04:05Z"}]`,
		`[{"type":"BrokerOnlyExchange","status":"False","reason":"probe-2","message":"m2","last_transition_time":"2024-01-02T04:04:05Z"}]`,
	},
}

var probeTime = time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

// setProbe stores a probe value for column col in v. Probe values for variants
// 1 and 2 differ; variant 0 is the baseline the other columns hold. JSON
// columns get a JSON object so a presenter that decodes them still renders.
func setProbe(v reflect.Value, col string, variant int) error {
	switch v.Interface().(type) {
	case time.Time:
		v.Set(reflect.ValueOf(probeTime.Add(time.Duration(variant) * time.Hour)))
		return nil
	case gorm.DeletedAt:
		v.Set(reflect.ValueOf(gorm.DeletedAt{Time: probeTime.Add(time.Duration(variant) * time.Hour), Valid: true}))
		return nil
	}
	switch v.Kind() {
	case reflect.Pointer:
		elem := reflect.New(v.Type().Elem())
		if err := setProbe(elem.Elem(), col, variant); err != nil {
			return err
		}
		v.Set(elem)
	case reflect.String:
		v.SetString(fmt.Sprintf("probe-%d-%s", variant, col))
	case reflect.Bool:
		v.SetBool(variant != 1)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(10 + variant))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(10 + variant))
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.String {
			v.Set(reflect.ValueOf([]string{fmt.Sprintf("probe-%d-%s", variant, col)}).Convert(v.Type()))
			return nil
		}
		if v.Type().Elem().Kind() != reflect.Uint8 {
			return fmt.Errorf("unsupported slice type %s", v.Type())
		}
		raw := fmt.Sprintf(`{"probe":"%d-%s"}`, variant, col)
		v.Set(reflect.ValueOf([]byte(raw)).Convert(v.Type()))
	default:
		return fmt.Errorf("unsupported column type %s", v.Type())
	}
	return nil
}

func toSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, i := range items {
		out[i] = true
	}
	return out
}

func contains(items []string, want string) bool {
	for _, i := range items {
		if i == want {
			return true
		}
	}
	return false
}
