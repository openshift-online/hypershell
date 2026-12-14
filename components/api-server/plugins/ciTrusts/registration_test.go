package ciTrusts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// withMode runs the rest of a test in the verification mode m (PLAT-DATA-44).
func withMode(t *testing.T, m repoverify.Mode) {
	t.Helper()
	previous := repoverify.Current()
	repoverify.SetCurrent(repoverify.Settings{
		ConfiguredMode: m,
		InstanceURL:    "https://hypershell.example.com",
		GitHubAPIBase:  repoverify.DefaultGitHubAPIBase,
	})
	t.Cleanup(func() { repoverify.SetCurrent(previous) })
}

func registrationFakeDao() *subjectFakeDao {
	dao := newSubjectFakeDao()
	dao.verified = map[string]string{"github/acme/app": "R1"}
	dao.states = map[string]string{"R1": repoverify.StateVerified, "R2": repoverify.StatePending, "R3": repoverify.StateUnverified}
	return dao
}

func newTrust(repository string) *CITrust {
	return &CITrust{CIProviderID: "cp-github", GatewayID: "gw-1", Role: "openshell-user", SubjectRepository: strPtr(repository)}
}

// Verifies: PLAT-DATA-42.01
func TestCreate_RecordsVerifiedRepository(t *testing.T) {
	for _, m := range []repoverify.Mode{repoverify.ModeObserve, repoverify.ModeEnforce} {
		t.Run(string(m), func(t *testing.T) {
			withMode(t, m)
			dao := registrationFakeDao()
			svc := NewCITrustService(dao, subjectFakeEvents{})
			trust := newTrust("Acme/App")
			trust.RegisteredRepositoryID = "client-value"
			created, svcErr := svc.Create(context.Background(), trust)
			if svcErr != nil {
				t.Fatalf("Create() = %v", svcErr)
			}
			if created.RegisteredRepositoryID != "R1" {
				t.Errorf("registered_repository_id = %q, want R1", created.RegisteredRepositoryID)
			}
			if created.RepositoryRegistration != RegistrationVerified {
				t.Errorf("repository_registration = %q, want verified", created.RepositoryRegistration)
			}
			if len(created.EnforceWouldBlock) != 0 {
				t.Errorf("enforce_would_block = %v, want empty", created.EnforceWouldBlock)
			}
		})
	}
}

// Verifies: PLAT-DATA-42.02
func TestCreate_EnforceRefusesUnregisteredRepository(t *testing.T) {
	withMode(t, repoverify.ModeEnforce)
	dao := registrationFakeDao()
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	body := `{"ci_provider_id":"cp-github","gateway_id":"gw-1","role":"openshell-user","subject":{"repository":"acme/other"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/hypershell/ext/ci_trusts", strings.NewReader(body))
	rr := httptest.NewRecorder()
	h.Create(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s, want 400", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"reason":"repository_not_registered: acme/other`) {
		t.Errorf("body = %s, want a reason that starts with repository_not_registered: and names acme/other", rr.Body.String())
	}
	if dao.creates != 0 {
		t.Errorf("creates = %d, want 0", dao.creates)
	}
}

// Verifies: PLAT-DATA-42.03
func TestImportCreate_EnforceRefusesUnregisteredRepository(t *testing.T) {
	withMode(t, repoverify.ModeEnforce)
	dao := registrationFakeDao()
	g := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	_, err := g.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-github", GatewayId: "gw-1", Role: "openshell-user", SubjectRepository: strPtr("acme/other"),
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("code = %v (%v), want FailedPrecondition", status.Code(err), err)
	}
	if !strings.HasPrefix(status.Convert(err).Message(), "repository_not_registered") {
		t.Errorf("message = %q, want it to start with repository_not_registered", status.Convert(err).Message())
	}
	if dao.creates != 0 {
		t.Errorf("creates = %d, want 0", dao.creates)
	}
}

// Verifies: PLAT-DATA-42.04
func TestUpdate_RoleChangeKeepsLink(t *testing.T) {
	withMode(t, repoverify.ModeEnforce)
	legacy := func() *subjectFakeDao {
		dao := registrationFakeDao()
		dao.stored = newTrust("acme/legacy")
		dao.stored.ID = "ct-1"
		dao.stored.Name = "ct"
		return dao
	}

	dao := legacy()
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	req := httptest.NewRequest(http.MethodPatch, "/api/hypershell/ext/ci_trusts/ct-1", strings.NewReader(`{"role":"openshell-admin"}`))
	req = mux.SetURLVars(req, map[string]string{"id": "ct-1"})
	rr := httptest.NewRecorder()
	h.Patch(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("role-only PATCH: status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"repository_registration":"repository_not_registered"`) {
		t.Errorf("body = %s, want repository_registration repository_not_registered", rr.Body.String())
	}
	if dao.linkSets != 0 {
		t.Errorf("link writes = %d, want 0: a role change makes no lookup", dao.linkSets)
	}

	dao = legacy()
	h = NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	req = httptest.NewRequest(http.MethodPatch, "/api/hypershell/ext/ci_trusts/ct-1", strings.NewReader(`{"subject_repository":"acme/other"}`))
	req = mux.SetURLVars(req, map[string]string{"id": "ct-1"})
	rr = httptest.NewRecorder()
	h.Patch(rr, req)
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "repository_not_registered: ") {
		t.Fatalf("subject change: status = %d, body = %s, want 400 repository_not_registered", rr.Code, rr.Body.String())
	}
	if dao.replaces != 0 {
		t.Errorf("replaces = %d, want 0", dao.replaces)
	}
}

// An update that changes the subject to a repository with a Verified
// Repository stores the new link (PLAT-DATA-42, "Repository lookup").
// Verifies: PLAT-DATA-42.04
func TestUpdate_SubjectChangeLooksUpRepository(t *testing.T) {
	withMode(t, repoverify.ModeEnforce)
	dao := registrationFakeDao()
	dao.stored = newTrust("acme/legacy")
	dao.stored.ID = "ct-1"
	g := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	resp, err := g.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", SubjectRepository: strPtr("acme/APP")})
	if err != nil {
		t.Fatalf("UpdateCITrust() = %v", err)
	}
	if resp.CiTrust.RegisteredRepositoryId != "R1" || resp.CiTrust.RepositoryRegistration != RegistrationVerified {
		t.Errorf("trust = %q/%q, want R1/verified", resp.CiTrust.RegisteredRepositoryId, resp.CiTrust.RepositoryRegistration)
	}
	if dao.stored.RegisteredRepositoryID != "R1" {
		t.Errorf("stored registered_repository_id = %q, want R1", dao.stored.RegisteredRepositoryID)
	}
}

// Verifies: PLAT-DATA-42.05
func TestAnnotate_RegistrationState(t *testing.T) {
	withMode(t, repoverify.ModeEnforce)
	svc := NewCITrustService(registrationFakeDao(), subjectFakeEvents{})
	tests := []struct {
		registered string
		want       string
	}{
		{"R1", RegistrationVerified},
		{"R2", RegistrationNotVerified},
		{"R3", RegistrationNotVerified},
		{"R0-deleted", RegistrationNotRegistered},
		{"", RegistrationNotRegistered},
	}
	for _, tc := range tests {
		t.Run(tc.registered, func(t *testing.T) {
			trust := newTrust("acme/app")
			trust.RegisteredRepositoryID = tc.registered
			if svcErr := svc.Annotate(context.Background(), trust); svcErr != nil {
				t.Fatalf("Annotate() = %v", svcErr)
			}
			if trust.RepositoryRegistration != tc.want {
				t.Errorf("repository_registration = %q, want %q", trust.RepositoryRegistration, tc.want)
			}
			wantBlock := []string{}
			if tc.want != RegistrationVerified {
				wantBlock = []string{tc.want}
			}
			if !slices.Equal(trust.EnforceWouldBlock, wantBlock) {
				t.Errorf("enforce_would_block = %v, want %v", trust.EnforceWouldBlock, wantBlock)
			}
		})
	}
}

// Verifies: PLAT-DATA-42.07
func TestCreate_ObserveAcceptsUnregisteredRepository(t *testing.T) {
	withMode(t, repoverify.ModeObserve)
	dao := registrationFakeDao()
	svc := NewCITrustService(dao, subjectFakeEvents{})
	created, svcErr := svc.Create(context.Background(), newTrust("acme/other"))
	if svcErr != nil {
		t.Fatalf("Create() = %v", svcErr)
	}
	if created.RegisteredRepositoryID != "" || created.RepositoryRegistration != RegistrationNotRegistered {
		t.Errorf("trust = %q/%q, want empty/repository_not_registered", created.RegisteredRepositoryID, created.RepositoryRegistration)
	}
	if !slices.Equal(created.EnforceWouldBlock, []string{RegistrationNotRegistered}) {
		t.Errorf("enforce_would_block = %v, want [repository_not_registered]", created.EnforceWouldBlock)
	}

	g := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	resp, err := g.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-github", GatewayId: "gw-1", Role: "openshell-user", SubjectRepository: strPtr("acme/other"),
	})
	if err != nil {
		t.Fatalf("import CreateCITrust() = %v", err)
	}
	if resp.CiTrust.RegisteredRepositoryId != "" || !slices.Equal(resp.CiTrust.EnforceWouldBlock, []string{RegistrationNotRegistered}) {
		t.Errorf("import trust = %q/%v, want empty/[repository_not_registered]", resp.CiTrust.RegisteredRepositoryId, resp.CiTrust.EnforceWouldBlock)
	}
}

// A gitlab trust is looked up by subject.project_path; only github is a
// supported Repository provider, so enforce refuses it (PLAT-DATA-42).
func TestCreate_GitLabUsesProjectPath(t *testing.T) {
	withMode(t, repoverify.ModeEnforce)
	dao := registrationFakeDao()
	svc := NewCITrustService(dao, subjectFakeEvents{})
	trust := &CITrust{CIProviderID: "cp-gitlab", GatewayID: "gw-1", Role: "openshell-user", SubjectProjectPath: strPtr("acme/app")}
	_, svcErr := svc.Create(context.Background(), trust)
	if svcErr == nil || !strings.HasPrefix(svcErr.Reason, NotRegisteredReasonPrefix+"acme/app") {
		t.Fatalf("Create() = %v, want repository_not_registered: acme/app", svcErr)
	}
}

// The CITrust write cases of the observe and enforce table: each case runs in
// both modes and checks the result of each (PLAT-DATA-44, "Mode rules").
// Verifies: PLAT-DATA-44.09
func TestCITrustWriteModeTable(t *testing.T) {
	cases := []struct {
		name       string
		repository string
		registered string // the stored registered_repository_id on success
		observeOK  bool
		enforceOK  bool
	}{
		{"verified repository", "acme/app", "R1", true, true},
		{"unregistered repository", "acme/other", "", true, false},
	}
	for _, tc := range cases {
		for _, m := range []repoverify.Mode{repoverify.ModeObserve, repoverify.ModeEnforce} {
			t.Run(tc.name+"/"+string(m), func(t *testing.T) {
				withMode(t, m)
				dao := registrationFakeDao()
				svc := NewCITrustService(dao, subjectFakeEvents{})
				created, svcErr := svc.Create(context.Background(), newTrust(tc.repository))
				wantOK := tc.observeOK
				if m == repoverify.ModeEnforce {
					wantOK = tc.enforceOK
				}
				if !wantOK {
					if svcErr == nil || !strings.HasPrefix(svcErr.Reason, NotRegisteredReasonPrefix) {
						t.Fatalf("Create() = %v, want %s", svcErr, NotRegisteredReasonPrefix)
					}
					if dao.creates != 0 {
						t.Errorf("creates = %d, want 0", dao.creates)
					}
					return
				}
				if svcErr != nil {
					t.Fatalf("Create() = %v, want success", svcErr)
				}
				if created.RegisteredRepositoryID != tc.registered {
					t.Errorf("registered_repository_id = %q, want %q", created.RegisteredRepositoryID, tc.registered)
				}
			})
		}
	}
}
