package ciTrusts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

func eventsPtr(names ...string) *[]string { return &names }

func githubTrust(events *[]string) CITrust {
	return CITrust{Name: "ct", CIProviderID: "cp-github", GatewayID: "gw-1", Role: "openshell-user",
		SubjectRepository: strPtr("o/r"), SubjectEvents: events}
}

// Verifies: PLAT-DATA-25.07
func TestServiceCreate_StoresEventsSorted(t *testing.T) {
	dao := newSubjectFakeDao()
	svc := NewCITrustService(dao, subjectFakeEvents{})
	trust := githubTrust(eventsPtr("workflow_dispatch", "pull_request", "push"))
	if _, svcErr := svc.Create(context.Background(), &trust); svcErr != nil {
		t.Fatalf("Create() = %v, want success", svcErr)
	}
	if dao.stored.SubjectEvents == nil {
		t.Fatal("stored events = nil, want the list")
	}
	want := []string{"pull_request", "push", "workflow_dispatch"}
	if got := *dao.stored.SubjectEvents; !reflect.DeepEqual(got, want) {
		t.Errorf("stored events = %v, want %v", got, want)
	}
	presented := PresentCITrust(dao.stored)
	if !reflect.DeepEqual(presented.Subject.Events, want) {
		t.Errorf("presented subject.events = %v, want %v", presented.Subject.Events, want)
	}
	if got := ciTrustToProto(dao.stored).GetSubjectEvents().GetNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("gRPC subject_events = %v, want %v", got, want)
	}
}

// A trust without events presents no events key and no gRPC message: the broker
// default list applies (PLAT-DATA-25).
func TestPresent_NoEventsIsUnset(t *testing.T) {
	trust := githubTrust(nil)
	if presented := PresentCITrust(&trust); presented.Subject.Events != nil {
		t.Errorf("presented subject.events = %v, want unset", presented.Subject.Events)
	}
	if got := ciTrustToProto(&trust).GetSubjectEvents(); got != nil {
		t.Errorf("gRPC subject_events = %v, want unset", got)
	}
}

// Verifies: PLAT-DATA-25.08
// Verifies: PLAT-DATA-25.09
// Verifies: PLAT-DATA-25.10
// Verifies: PLAT-CITR-26.04
//
// The service has no broker dependency, so these refusals hold on an API
// server with none of the broker settings (PLAT-CITR-26 "Ring safety").
func TestServiceCreate_ValidatesEvents(t *testing.T) {
	tooMany := make([]string, 21)
	for i := range tooMany {
		tooMany[i] = "event_" + string(rune('a'+i))
	}
	tests := []struct {
		name       string
		trust      CITrust
		wantPrefix string // "" means accepted
		wantKey    string
	}{
		{"github merge_group accepted", githubTrust(eventsPtr("merge_group")), "", ""},
		{"github issues accepted", githubTrust(eventsPtr("issues")), "", ""},
		{"github pull_request_target refused", githubTrust(eventsPtr("push", "pull_request_target")), "event_not_allowed:", "subject.events"},
		{"gitlab events refused", CITrust{CIProviderID: "cp-gitlab", SubjectProjectPath: strPtr("g/p"), SubjectEvents: eventsPtr("push")},
			"field_not_supported_by_provider:", "subject.events"},
		{"forgejo events refused", CITrust{CIProviderID: "cp-forgejo", SubjectRepository: strPtr("o/r"), SubjectEvents: eventsPtr("push")},
			"field_not_supported_by_provider:", "subject.events"},
		{"empty list", githubTrust(eventsPtr()), "subject.events", "subject.events"},
		{"duplicate names", githubTrust(eventsPtr("push", "push")), "subject.events", "subject.events"},
		{"upper case name", githubTrust(eventsPtr("Push")), "subject.events", "subject.events"},
		{"hyphenated name", githubTrust(eventsPtr("pull-request")), "subject.events", "subject.events"},
		{"more than 20 names", githubTrust(&tooMany), "subject.events", "subject.events"},
		{"unsupported key before pull_request_target", CITrust{CIProviderID: "cp-gitlab", SubjectProjectPath: strPtr("g/p"),
			SubjectEvents: eventsPtr("pull_request_target")}, "field_not_supported_by_provider:", "subject.events"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dao := newSubjectFakeDao()
			svc := NewCITrustService(dao, subjectFakeEvents{})
			trust := tc.trust
			trust.GatewayID = "gw-1"
			trust.Role = "openshell-user"
			_, svcErr := svc.Create(context.Background(), &trust)
			if tc.wantPrefix == "" {
				if svcErr != nil {
					t.Fatalf("Create() = %v, want success", svcErr)
				}
				return
			}
			if svcErr == nil {
				t.Fatal("Create() succeeded, want a validation error")
			}
			if svcErr.HttpCode != http.StatusBadRequest {
				t.Errorf("HttpCode = %d, want 400", svcErr.HttpCode)
			}
			if !strings.HasPrefix(svcErr.Reason, tc.wantPrefix) {
				t.Errorf("Reason = %q, want prefix %q", svcErr.Reason, tc.wantPrefix)
			}
			if !strings.Contains(svcErr.Reason, tc.wantKey) {
				t.Errorf("Reason = %q, want it to name %q", svcErr.Reason, tc.wantKey)
			}
			if dao.creates != 0 {
				t.Errorf("creates = %d, want 0", dao.creates)
			}
		})
	}
}

// Verifies: PLAT-DATA-25.09
func TestGRPCCreate_EventsOnGitLabIsInvalidArgumentWithCode(t *testing.T) {
	dao := newSubjectFakeDao()
	h := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	_, err := h.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-gitlab", GatewayId: "gw-1", Role: "openshell-user", Name: strPtr("ct"),
		SubjectProjectPath: strPtr("g/p"), SubjectEvents: &pb.CISubjectEvents{Names: []string{"push"}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument (err %v)", status.Code(err), err)
	}
	msg := status.Convert(err).Message()
	if !strings.HasPrefix(msg, "field_not_supported_by_provider:") || !strings.Contains(msg, "subject.events") {
		t.Errorf("message = %q, want prefix field_not_supported_by_provider: naming subject.events", msg)
	}
	if dao.creates != 0 {
		t.Errorf("creates = %d, want 0", dao.creates)
	}

	_, err = h.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-github", GatewayId: "gw-1", Role: "openshell-user", Name: strPtr("ct"),
		SubjectRepository: strPtr("o/r"), SubjectEvents: &pb.CISubjectEvents{Names: []string{"pull_request_target"}},
	})
	if status.Code(err) != codes.InvalidArgument || !strings.HasPrefix(status.Convert(err).Message(), "event_not_allowed:") {
		t.Errorf("pull_request_target: err = %v, want InvalidArgument with prefix event_not_allowed:", err)
	}

	// A set message with no names is an empty list, refused, not "unset".
	_, err = h.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-github", GatewayId: "gw-1", Role: "openshell-user", Name: strPtr("ct"),
		SubjectRepository: strPtr("o/r"), SubjectEvents: &pb.CISubjectEvents{},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("empty events message: err = %v, want InvalidArgument", err)
	}
}

func patchTrust(t *testing.T, dao *subjectFakeDao, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	req := httptest.NewRequest(http.MethodPatch, "/api/hypershell/v1/ci_trusts/ct-1", strings.NewReader(body))
	req = mux.SetURLVars(req, map[string]string{"id": "ct-1"})
	rr := httptest.NewRecorder()
	h.Patch(rr, req)
	return rr
}

func storedGithubTrust(events *[]string) *subjectFakeDao {
	dao := newSubjectFakeDao()
	trust := githubTrust(events)
	trust.ID = "ct-1"
	dao.stored = &trust
	return dao
}

// Verifies: PLAT-DATA-25.12
func TestRESTPatch_Events(t *testing.T) {
	t.Run("a list replaces the stored list", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		rr := patchTrust(t, dao, `{"subject":{"events":["workflow_dispatch","pull_request"]}}`)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rr.Code, rr.Body.String())
		}
		want := []string{"pull_request", "workflow_dispatch"}
		if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, want) {
			t.Errorf("stored events = %v, want %v", dao.stored.SubjectEvents, want)
		}
	})
	t.Run("the flat subject_events key replaces the list", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		rr := patchTrust(t, dao, `{"subject_events":["schedule"]}`)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rr.Code, rr.Body.String())
		}
		if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, []string{"schedule"}) {
			t.Errorf("stored events = %v, want [schedule]", dao.stored.SubjectEvents)
		}
	})
	t.Run("an omitted key keeps the stored list", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push", "schedule"))
		rr := patchTrust(t, dao, `{"role":"openshell-admin"}`)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rr.Code, rr.Body.String())
		}
		if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, []string{"push", "schedule"}) {
			t.Errorf("stored events = %v, want [push schedule] kept", dao.stored.SubjectEvents)
		}
		if dao.stored.Role != "openshell-admin" {
			t.Errorf("role = %q, want openshell-admin", dao.stored.Role)
		}
	})
	for _, body := range []string{`{"subject":{"events":null}}`, `{"subject_events":null}`, `{"role":"openshell-admin","subject":{"events":null}}`} {
		t.Run("null is 400 and changes nothing: "+body, func(t *testing.T) {
			dao := storedGithubTrust(eventsPtr("push"))
			rr := patchTrust(t, dao, body)
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body = %s", rr.Code, rr.Body.String())
			}
			if dao.replaces != 0 {
				t.Errorf("replaces = %d, want 0", dao.replaces)
			}
			if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, []string{"push"}) {
				t.Errorf("stored events = %v, want [push] kept", dao.stored.SubjectEvents)
			}
			if dao.stored.Role != "openshell-user" {
				t.Errorf("role = %q, want openshell-user kept", dao.stored.Role)
			}
		})
	}
	t.Run("pull_request_target is 400 with event_not_allowed and changes nothing", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		rr := patchTrust(t, dao, `{"subject":{"events":["pull_request_target"]}}`)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body = %s", rr.Code, rr.Body.String())
		}
		if !strings.Contains(rr.Body.String(), `"reason":"event_not_allowed:`) {
			t.Errorf("body = %s, want a reason starting with event_not_allowed:", rr.Body.String())
		}
		if dao.replaces != 0 {
			t.Errorf("replaces = %d, want 0", dao.replaces)
		}
	})
	t.Run("nested subject fields are applied", func(t *testing.T) {
		dao := storedGithubTrust(nil)
		rr := patchTrust(t, dao, `{"subject":{"environment":"production","ref":"refs/heads/main"}}`)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body = %s", rr.Code, rr.Body.String())
		}
		if got := dao.stored.SubjectEnvironment; got == nil || *got != "production" {
			t.Errorf("environment = %v, want production", got)
		}
		if got := dao.stored.SubjectRef; got == nil || *got != "refs/heads/main" {
			t.Errorf("ref = %v, want refs/heads/main", got)
		}
		if dao.stored.SubjectEvents != nil {
			t.Errorf("events = %v, want still unset", *dao.stored.SubjectEvents)
		}
	})
}

// Verifies: PLAT-DATA-25.12
func TestGRPCUpdate_Events(t *testing.T) {
	update := func(dao *subjectFakeDao, req *pb.UpdateCITrustRequest) error {
		h := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
		req.Id = "ct-1"
		_, err := h.UpdateCITrust(context.Background(), req)
		return err
	}
	t.Run("a set list replaces", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		if err := update(dao, &pb.UpdateCITrustRequest{SubjectEvents: &pb.CISubjectEvents{Names: []string{"schedule", "merge_group"}}}); err != nil {
			t.Fatalf("UpdateCITrust() = %v", err)
		}
		if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, []string{"merge_group", "schedule"}) {
			t.Errorf("stored events = %v, want [merge_group schedule]", dao.stored.SubjectEvents)
		}
	})
	t.Run("unset keeps", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		if err := update(dao, &pb.UpdateCITrustRequest{SubjectRef: strPtr("refs/heads/main")}); err != nil {
			t.Fatalf("UpdateCITrust() = %v", err)
		}
		if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, []string{"push"}) {
			t.Errorf("stored events = %v, want [push] kept", dao.stored.SubjectEvents)
		}
	})
	t.Run("clear_subject_events outside the import is InvalidArgument", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		err := update(dao, &pb.UpdateCITrustRequest{ClearSubjectEvents: true})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("code = %v, want InvalidArgument (err %v)", status.Code(err), err)
		}
		if dao.replaces != 0 {
			t.Errorf("replaces = %d, want 0", dao.replaces)
		}
		if dao.stored.SubjectEvents == nil || !reflect.DeepEqual(*dao.stored.SubjectEvents, []string{"push"}) {
			t.Errorf("stored events = %v, want [push] kept", dao.stored.SubjectEvents)
		}
	})
	t.Run("clear_subject_events with subject_events is InvalidArgument", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		err := update(dao, &pb.UpdateCITrustRequest{ClearSubjectEvents: true, SubjectEvents: &pb.CISubjectEvents{Names: []string{"schedule"}}})
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("code = %v, want InvalidArgument (err %v)", status.Code(err), err)
		}
		if dao.replaces != 0 {
			t.Errorf("replaces = %d, want 0", dao.replaces)
		}
	})
	t.Run("pull_request_target is InvalidArgument with event_not_allowed", func(t *testing.T) {
		dao := storedGithubTrust(eventsPtr("push"))
		err := update(dao, &pb.UpdateCITrustRequest{SubjectEvents: &pb.CISubjectEvents{Names: []string{"pull_request_target"}}})
		if status.Code(err) != codes.InvalidArgument || !strings.HasPrefix(status.Convert(err).Message(), "event_not_allowed:") {
			t.Errorf("err = %v, want InvalidArgument with prefix event_not_allowed:", err)
		}
		if dao.replaces != 0 {
			t.Errorf("replaces = %d, want 0", dao.replaces)
		}
	})
}

// The import update path replaces the event list with the manifest's: an omitted
// list clears it (PLAT-CITR-10).
func TestGRPCImportUpdate_ReplacesEvents(t *testing.T) {
	stored := githubTrust(eventsPtr("push"))
	stored.ID = "ct-1"
	stored.RepositoryID = strPtr("repo-1")
	svc := &captureCITrustService{getResult: &stored}
	h := NewCITrustGRPCHandler(svc, nil, nil)
	_, err := h.UpdateCITrust(importCtx("repo-1"), &pb.UpdateCITrustRequest{
		Id: "ct-1", Role: strPtr("openshell-user"), SubjectRepository: strPtr("o/r"), ClearSubjectEvents: true,
	})
	if err != nil {
		t.Fatalf("UpdateCITrust() = %v", err)
	}
	if svc.replaced == nil || svc.replaced.SubjectEvents != nil {
		t.Errorf("replaced events = %+v, want cleared", svc.replaced)
	}

	stored = githubTrust(nil)
	stored.ID = "ct-1"
	stored.RepositoryID = strPtr("repo-1")
	svc = &captureCITrustService{getResult: &stored}
	h = NewCITrustGRPCHandler(svc, nil, nil)
	_, err = h.UpdateCITrust(importCtx("repo-1"), &pb.UpdateCITrustRequest{
		Id: "ct-1", Role: strPtr("openshell-user"), SubjectRepository: strPtr("o/r"),
		SubjectEvents: &pb.CISubjectEvents{Names: []string{"schedule"}},
	})
	if err != nil {
		t.Fatalf("UpdateCITrust() = %v", err)
	}
	if svc.replaced == nil || svc.replaced.SubjectEvents == nil || !reflect.DeepEqual(*svc.replaced.SubjectEvents, []string{"schedule"}) {
		t.Errorf("replaced events = %+v, want [schedule]", svc.replaced)
	}
}

// optionsFakeDao answers the gateway and CI provider reads of the options.
type optionsFakeDao struct {
	CITrustDao
	gateways  map[string]bool
	providers []ProviderOption
	total     int64
	limit     int
}

func (d *optionsFakeDao) GatewayExists(_ context.Context, id string) (bool, error) {
	return d.gateways[id], nil
}

func (d *optionsFakeDao) ProviderOptions(_ context.Context, limit int) ([]ProviderOption, int64, error) {
	d.limit = limit
	return d.providers, d.total, nil
}

func getOptions(t *testing.T, a *tenancyAuthorizer, dao *optionsFakeDao, query string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, a)
	req := httptest.NewRequest(http.MethodGet, "/api/hypershell/ext/ci_trusts/options"+query, nil)
	req = req.WithContext(ctxWithUser())
	rr := httptest.NewRecorder()
	h.Options(rr, req)
	return rr
}

// Verifies: PLAT-CITR-27.01
// Verifies: PLAT-CITR-27.02
// Verifies: SEC-RBAC-22.06
func TestOptions(t *testing.T) {
	gw := "gw-1"
	dao := func() *optionsFakeDao {
		return &optionsFakeDao{
			gateways: map[string]bool{gw: true},
			providers: []ProviderOption{
				{ID: "cp-a", Name: "alpha", Forge: "github", Ready: true},
				{ID: "cp-b", Name: "beta", Forge: "gitlab", Ready: false},
			},
			total: 2,
		}
	}
	tests := []struct {
		name       string
		summaries  []rbac.BindingSummary
		query      string
		wantStatus int
		wantManage bool
	}{
		{"owner manages", owner(gw), "?gateway_id=gw-1", http.StatusOK, true},
		{"admin manages", []rbac.BindingSummary{{RoleName: "gateway:admin", Scope: "gateway", GatewayID: &gw}}, "?gateway_id=gw-1", http.StatusOK, true},
		{"platform admin manages", []rbac.BindingSummary{{RoleName: "platform:admin", Scope: "global"}}, "?gateway_id=gw-1", http.StatusOK, true},
		{"viewer reads only", []rbac.BindingSummary{{RoleName: "gateway:viewer", Scope: "gateway", GatewayID: &gw}}, "?gateway_id=gw-1", http.StatusOK, false},
		{"owner of another gateway is 404", owner("gw-2"), "?gateway_id=gw-1", http.StatusNotFound, false},
		{"creator only is 404", []rbac.BindingSummary{{RoleName: "gateway:creator", Scope: "global"}}, "?gateway_id=gw-1", http.StatusNotFound, false},
		{"unbound is 404", nil, "?gateway_id=gw-1", http.StatusNotFound, false},
		{"unknown gateway is 404 for platform admin", []rbac.BindingSummary{{RoleName: "platform:admin", Scope: "global"}}, "?gateway_id=gw-x", http.StatusNotFound, false},
		{"missing gateway_id is 400", owner(gw), "", http.StatusBadRequest, false},
	}
	var notFoundBody string
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := dao()
			rr := getOptions(t, &tenancyAuthorizer{bindings: stubBindingLookup{summaries: tc.summaries}}, d, tc.query)
			if rr.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rr.Code, tc.wantStatus, rr.Body.String())
			}
			if tc.wantStatus == http.StatusNotFound {
				// Every 404 of the options is the same response (SEC-RBAC-10).
				body := rr.Body.String()
				if notFoundBody == "" {
					notFoundBody = body
				} else if body != notFoundBody {
					t.Errorf("404 body = %s, want the same as %s", body, notFoundBody)
				}
				return
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			var got openapi.CITrustOptions
			if err := got.UnmarshalJSON(rr.Body.Bytes()); err != nil {
				t.Fatalf("decode options: %v; body = %s", err, rr.Body.String())
			}
			if got.GatewayId != gw || got.CanManage != tc.wantManage {
				t.Errorf("gateway_id = %q can_manage = %v, want %q %v", got.GatewayId, got.CanManage, gw, tc.wantManage)
			}
			wantRoles := []string{}
			if tc.wantManage {
				wantRoles = []string{"openshell-user", "openshell-admin"}
			}
			if !reflect.DeepEqual(got.AllowedRoles, wantRoles) {
				t.Errorf("allowed_roles = %v, want %v", got.AllowedRoles, wantRoles)
			}
			if len(got.Providers) != 2 || got.Providers[0].Id != "cp-a" || !got.Providers[0].Ready || got.Providers[1].Ready {
				t.Errorf("providers = %+v, want alpha (ready) then beta (not ready)", got.Providers)
			}
			if got.ProvidersTotal != 2 {
				t.Errorf("providers_total = %d, want 2", got.ProvidersTotal)
			}
			if d.limit != MaxProviderOptions {
				t.Errorf("provider limit = %d, want %d", d.limit, MaxProviderOptions)
			}
			for _, leaked := range []string{"issuer", "jwks", "audience", "idp_alias"} {
				if strings.Contains(rr.Body.String(), leaked) {
					t.Errorf("body = %s, must not carry %s", rr.Body.String(), leaked)
				}
			}
		})
	}
}

func owner(gw string) []rbac.BindingSummary {
	return []rbac.BindingSummary{{RoleName: "gateway:owner", Scope: "gateway", GatewayID: &gw}}
}
