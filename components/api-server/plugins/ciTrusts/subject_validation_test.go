package ciTrusts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// subjectFakeDao is an in-memory CITrustDao: providers maps a CIProvider id to its
// forge, and every write is recorded so a test can assert a rejected write changed
// nothing (PLAT-DATA-25).
type subjectFakeDao struct {
	CITrustDao
	providers map[string]string
	stored    *CITrust
	creates   int
	replaces  int
	// verified maps "provider/lowercased path" to the id of its Verified
	// Repository; states maps a live Repository id to its state (PLAT-DATA-42).
	verified map[string]string
	states   map[string]string
	linkSets int
}

func (d *subjectFakeDao) VerifiedRepositoryID(_ context.Context, provider, path string) (string, error) {
	return d.verified[provider+"/"+strings.ToLower(path)], nil
}

func (d *subjectFakeDao) RepositoryStates(_ context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		if st, ok := d.states[id]; ok {
			out[id] = st
		}
	}
	return out, nil
}

func (d *subjectFakeDao) SetRegisteredRepository(_ context.Context, _ string, repositoryID string) error {
	d.linkSets++
	if d.stored != nil {
		d.stored.RegisteredRepositoryID = repositoryID
	}
	return nil
}

func (d *subjectFakeDao) CIProviderForge(_ context.Context, id string) (string, bool, error) {
	forge, ok := d.providers[id]
	return forge, ok, nil
}

func (d *subjectFakeDao) GatewayExists(context.Context, string) (bool, error) { return true, nil }

func (d *subjectFakeDao) Get(context.Context, string) (*CITrust, error) {
	copied := *d.stored
	return &copied, nil
}

func (d *subjectFakeDao) Create(_ context.Context, ct *CITrust) (*CITrust, error) {
	d.creates++
	d.stored = ct
	return ct, nil
}

func (d *subjectFakeDao) Replace(_ context.Context, ct *CITrust) (*CITrust, error) {
	d.replaces++
	d.stored = ct
	return ct, nil
}

type subjectFakeEvents struct{ services.EventService }

func (subjectFakeEvents) Create(_ context.Context, e *api.Event) (*api.Event, *errors.ServiceError) {
	return e, nil
}

func newSubjectFakeDao() *subjectFakeDao {
	return &subjectFakeDao{providers: map[string]string{
		"cp-github": "github", "cp-gitlab": "gitlab", "cp-forgejo": "forgejo",
	}}
}

// Verifies: PLAT-DATA-25.05
func TestServiceCreate_ValidatesSubjectAgainstProviderForge(t *testing.T) {
	tests := []struct {
		name    string
		trust   CITrust
		wantErr string
	}{
		{"github repository with workflow_ref and ref_protected", CITrust{CIProviderID: "cp-github", SubjectRepository: strPtr("o/r"),
			SubjectWorkflowRef: strPtr("o/r/.github/workflows/ci.yml@refs/heads/main"), SubjectRefProtected: boolPtr(true)}, ""},
		{"gitlab project_path with workflow_ref", CITrust{CIProviderID: "cp-gitlab", SubjectProjectPath: strPtr("g/p"),
			SubjectWorkflowRef: strPtr("x@y")}, "subject.workflow_ref"},
		{"github without repository", CITrust{CIProviderID: "cp-github", SubjectRef: strPtr("refs/heads/main")}, "subject.repository"},
		{"forgejo with ref_protected", CITrust{CIProviderID: "cp-forgejo", SubjectRepository: strPtr("o/r"),
			SubjectRefProtected: boolPtr(true)}, "subject.ref_protected"},
		{"empty ref", CITrust{CIProviderID: "cp-github", SubjectRepository: strPtr("o/r"), SubjectRef: strPtr("")}, "subject.ref"},
		{"unknown provider", CITrust{CIProviderID: "cp-missing", SubjectRepository: strPtr("o/r")}, "ci_provider_id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dao := newSubjectFakeDao()
			svc := NewCITrustService(dao, subjectFakeEvents{})
			trust := tc.trust
			trust.GatewayID = "gw-1"
			trust.Role = "openshell-user"
			_, svcErr := svc.Create(context.Background(), &trust)
			if tc.wantErr == "" {
				if svcErr != nil {
					t.Fatalf("Create() = %v, want success", svcErr)
				}
				if dao.creates != 1 {
					t.Fatalf("creates = %d, want 1", dao.creates)
				}
				return
			}
			if svcErr == nil {
				t.Fatal("Create() succeeded, want a validation error")
			}
			if svcErr.HttpCode != http.StatusBadRequest {
				t.Errorf("HttpCode = %d, want 400", svcErr.HttpCode)
			}
			if !strings.Contains(svcErr.Reason, tc.wantErr) {
				t.Errorf("Reason = %q, want it to name %q", svcErr.Reason, tc.wantErr)
			}
			if dao.creates != 0 {
				t.Errorf("creates = %d, want 0: a rejected write must change nothing", dao.creates)
			}
		})
	}
}

// The update path validates the merged result: a PATCH that adds a key of another
// forge is rejected with 400 and nothing is replaced (PLAT-DATA-25).
func TestRESTPatch_RejectsSubjectKeyOfAnotherForge(t *testing.T) {
	dao := newSubjectFakeDao()
	dao.stored = &CITrust{Name: "ct", CIProviderID: "cp-gitlab", GatewayID: "gw-1", Role: "openshell-user",
		SubjectProjectPath: strPtr("g/p")}
	dao.stored.ID = "ct-1"
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)

	req := httptest.NewRequest(http.MethodPatch, "/api/hypershell/v1/ci_trusts/ct-1",
		strings.NewReader(`{"subject_workflow_ref":"g/p/.github/workflows/ci.yml@refs/heads/main"}`))
	req = mux.SetURLVars(req, map[string]string{"id": "ct-1"})
	rr := httptest.NewRecorder()
	h.Patch(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "subject.workflow_ref") {
		t.Errorf("body = %s, want it to name subject.workflow_ref", rr.Body.String())
	}
	if dao.replaces != 0 {
		t.Errorf("replaces = %d, want 0", dao.replaces)
	}
}

// A valid PATCH of subject_workflow_ref on a github trust persists.
func TestRESTPatch_PersistsSubjectWorkflowRef(t *testing.T) {
	dao := newSubjectFakeDao()
	dao.stored = &CITrust{Name: "ct", CIProviderID: "cp-github", GatewayID: "gw-1", Role: "openshell-user",
		SubjectRepository: strPtr("o/r")}
	dao.stored.ID = "ct-1"
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)

	wf := "o/r/.github/workflows/ci.yml@refs/heads/main"
	req := httptest.NewRequest(http.MethodPatch, "/api/hypershell/v1/ci_trusts/ct-1",
		strings.NewReader(`{"subject_workflow_ref":"`+wf+`"}`))
	req = mux.SetURLVars(req, map[string]string{"id": "ct-1"})
	rr := httptest.NewRecorder()
	h.Patch(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rr.Code, rr.Body.String())
	}
	if got := dao.stored.SubjectWorkflowRef; got == nil || *got != wf {
		t.Errorf("subject_workflow_ref = %v, want %q", got, wf)
	}
}

// The gRPC write path rejects an invalid subject with InvalidArgument on create
// and on update, and changes nothing (PLAT-DATA-25).
func TestGRPC_InvalidSubjectIsInvalidArgument(t *testing.T) {
	dao := newSubjectFakeDao()
	h := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)

	_, err := h.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-gitlab", GatewayId: "gw-1", Role: "openshell-user",
		SubjectProjectPath: strPtr("g/p"), SubjectWorkflowRef: strPtr("x@y"),
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("create code = %v (%v), want InvalidArgument", status.Code(err), err)
	}
	if dao.creates != 0 {
		t.Errorf("creates = %d, want 0", dao.creates)
	}

	created, err := h.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
		CiProviderId: "cp-github", GatewayId: "gw-1", Role: "openshell-user",
		SubjectRepository: strPtr("o/r"), SubjectWorkflowRef: strPtr("o/r/.github/workflows/ci.yml@refs/heads/main"),
	})
	if err != nil {
		t.Fatalf("valid create: %v", err)
	}
	if created.GetCiTrust().GetSubjectWorkflowRef() != "o/r/.github/workflows/ci.yml@refs/heads/main" {
		t.Errorf("subject_workflow_ref not presented: %q", created.GetCiTrust().GetSubjectWorkflowRef())
	}

	_, err = h.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", SubjectProjectPath: strPtr("g/p")})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("update code = %v (%v), want InvalidArgument", status.Code(err), err)
	}
	if dao.replaces != 0 {
		t.Errorf("replaces = %d, want 0", dao.replaces)
	}
}

func boolPtr(v bool) *bool { return &v }

// A row stored before subject validation (here a forgejo trust with an
// environment key, which the forge table does not list) stays writable when
// an update does not change the subject or ci_provider_id: the control plane's
// status-only gRPC write and a REST PATCH of role both succeed. An update
// that changes the subject is still validated (PLAT-DATA-25).
// Verifies: PLAT-DATA-25.06
func TestUpdate_StatusOnlyWriteOfLegacyInvalidSubjectSucceeds(t *testing.T) {
	legacy := func() *subjectFakeDao {
		dao := newSubjectFakeDao()
		dao.stored = &CITrust{Name: "ct", CIProviderID: "cp-forgejo", GatewayID: "gw-1", Role: "openshell-user",
			SubjectRepository: strPtr("o/r"), SubjectEnvironment: strPtr("production")}
		dao.stored.ID = "ct-1"
		return dao
	}

	// The control plane's status-only write.
	dao := legacy()
	g := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	if _, err := g.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{
		Id: "ct-1", StatusWorkspace: strPtr("fj-o"),
	}); err != nil {
		t.Fatalf("status-only update of a legacy row: %v", err)
	}
	if dao.replaces != 1 || dao.stored.StatusWorkspace == nil || *dao.stored.StatusWorkspace != "fj-o" {
		t.Fatalf("status-only update not written: replaces=%d status_workspace=%v", dao.replaces, dao.stored.StatusWorkspace)
	}

	// A REST PATCH that changes only role.
	dao = legacy()
	h := NewCITrustHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	req := httptest.NewRequest(http.MethodPatch, "/api/hypershell/v1/ci_trusts/ct-1",
		strings.NewReader(`{"role":"openshell-admin"}`))
	req = mux.SetURLVars(req, map[string]string{"id": "ct-1"})
	rr := httptest.NewRecorder()
	h.Patch(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("role-only PATCH of a legacy row: status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if dao.replaces != 1 || dao.stored.Role != "openshell-admin" {
		t.Fatalf("role-only PATCH not written: replaces=%d role=%q", dao.replaces, dao.stored.Role)
	}

	// A subject change on the same row is validated and refused.
	dao = legacy()
	g = NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}), nil, nil)
	_, err := g.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", SubjectRef: strPtr("refs/heads/main")})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("subject change of a legacy row: code = %v (%v), want InvalidArgument", status.Code(err), err)
	}
	if dao.replaces != 0 {
		t.Errorf("replaces = %d, want 0", dao.replaces)
	}
}
