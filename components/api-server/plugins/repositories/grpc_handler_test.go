package repositories

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// stubRepositoryService is a minimal RepositoryService for gRPC handler tests.
type stubRepositoryService struct {
	got       *Repository
	ret       *Repository
	err       *errors.ServiceError
	deletedID string
	// statusID and status record an UpdateStatus call.
	statusID    string
	status      *string
	statusCalls int
}

func (s *stubRepositoryService) UpdateStatus(ctx context.Context, id string, status *string) (*Repository, *errors.ServiceError) {
	s.statusCalls++
	s.statusID = id
	s.status = status
	if s.err != nil {
		return nil, s.err
	}
	return s.ret, nil
}

func (s *stubRepositoryService) Get(ctx context.Context, id string) (*Repository, *errors.ServiceError) {
	if s.err != nil {
		return nil, s.err
	}
	return s.ret, nil
}
func (s *stubRepositoryService) Create(ctx context.Context, r *Repository) (*Repository, *errors.ServiceError) {
	s.got = r
	if s.err != nil {
		return nil, s.err
	}
	return s.ret, nil
}
func (s *stubRepositoryService) Replace(ctx context.Context, r *Repository) (*Repository, *errors.ServiceError) {
	s.got = r
	if s.err != nil {
		return nil, s.err
	}
	return s.ret, nil
}
func (s *stubRepositoryService) Delete(ctx context.Context, id string) *errors.ServiceError {
	s.deletedID = id
	return s.err
}
func (s *stubRepositoryService) All(ctx context.Context) (RepositoryList, *errors.ServiceError) {
	return RepositoryList{}, s.err
}
func (s *stubRepositoryService) FindByIDs(ctx context.Context, ids []string) (RepositoryList, *errors.ServiceError) {
	return RepositoryList{}, s.err
}

func sampleRepository() *Repository {
	r := &Repository{Name: "hypershell", Url: "https://github.com/openshift-online/hypershell", Provider: "github", SecretSourceId: "ss-1"}
	r.ID = "repo-1"
	return r
}

func TestRepositoryToProto(t *testing.T) {
	r := sampleRepository()
	branch := "main"
	r.DefaultBranch = &branch
	got := repositoryToProto(r)
	if got.GetMetadata().GetId() != "repo-1" {
		t.Fatalf("id = %q, want repo-1", got.GetMetadata().GetId())
	}
	if got.GetMetadata().GetKind() != "Repository" {
		t.Fatalf("kind = %q, want Repository", got.GetMetadata().GetKind())
	}
	if got.GetMetadata().GetHref() != "/api/hypershell/ext/repositories/repo-1" {
		t.Fatalf("href = %q", got.GetMetadata().GetHref())
	}
	if got.GetName() != "hypershell" || got.GetProvider() != "github" || got.GetDefaultBranch() != "main" {
		t.Fatalf("field mapping wrong: %+v", got)
	}
}

func TestCreateRepository_ValidatesRequiredFields(t *testing.T) {
	h := &repositoryGRPCHandler{service: &stubRepositoryService{}}
	// secret_source_id is NOT a required field: only name, url, and provider are.
	cases := []*pb.CreateRepositoryRequest{
		{Url: "u", Provider: "github", SecretSourceId: "ss-1"},
		{Name: "n", Provider: "github", SecretSourceId: "ss-1"},
		{Name: "n", Url: "u", SecretSourceId: "ss-1"},
	}
	for i, req := range cases {
		if _, err := h.CreateRepository(context.Background(), req); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("case %d: code = %s, want InvalidArgument", i, status.Code(err))
		}
	}
}

// A create request with an empty secret_source_id SHALL be accepted by the handler
// (public repository, anonymous read): secret_source_id is optional.
func TestCreateRepository_EmptySecretSourceAccepted(t *testing.T) {
	svc := &stubRepositoryService{ret: sampleRepository()}
	h := &repositoryGRPCHandler{service: svc}
	if _, err := h.CreateRepository(context.Background(), &pb.CreateRepositoryRequest{
		Name: "n", Url: "https://github.com/acme/app", Provider: "github",
	}); err != nil {
		t.Fatalf("expected empty secret_source_id to be accepted, got %v", err)
	}
	if svc.got.SecretSourceId != "" {
		t.Fatalf("expected empty secret_source_id passed to service, got %q", svc.got.SecretSourceId)
	}
}

func TestCreateRepository_Success(t *testing.T) {
	svc := &stubRepositoryService{ret: sampleRepository()}
	h := &repositoryGRPCHandler{service: svc}
	resp, err := h.CreateRepository(context.Background(), &pb.CreateRepositoryRequest{
		Name: "hypershell", Url: "https://github.com/openshift-online/hypershell", Provider: "github", SecretSourceId: "ss-1",
	})
	if err != nil {
		t.Fatalf("CreateRepository error = %v", err)
	}
	if resp.GetRepository().GetMetadata().GetId() != "repo-1" {
		t.Fatalf("id = %q, want repo-1", resp.GetRepository().GetMetadata().GetId())
	}
	if svc.got.Name != "hypershell" || svc.got.SecretSourceId != "ss-1" {
		t.Fatalf("service received wrong model: %+v", svc.got)
	}
}

// Updating secret_source_id to empty (clearing the credential, converting a private
// repository to public) SHALL be accepted: secret_source_id is optional.
func TestUpdateRepository_ClearSecretSourceAccepted(t *testing.T) {
	svc := &stubRepositoryService{ret: sampleRepository()}
	h := &repositoryGRPCHandler{service: svc}
	empty := ""
	if _, err := h.UpdateRepository(context.Background(), &pb.UpdateRepositoryRequest{
		Id: "repo-1", SecretSourceId: &empty,
	}); err != nil {
		t.Fatalf("expected clearing secret_source_id to be accepted, got %v", err)
	}
	if svc.got.SecretSourceId != "" {
		t.Fatalf("expected secret_source_id cleared to empty, got %q", svc.got.SecretSourceId)
	}
}

func TestGetRepository_NotFound(t *testing.T) {
	h := &repositoryGRPCHandler{service: &stubRepositoryService{err: errors.NotFound("missing")}}
	if _, err := h.GetRepository(context.Background(), &pb.GetRepositoryRequest{Id: "repo-x"}); status.Code(err) != codes.NotFound {
		t.Fatalf("code = %s, want NotFound", status.Code(err))
	}
}

func TestGetRepository_ValidatesID(t *testing.T) {
	h := &repositoryGRPCHandler{service: &stubRepositoryService{}}
	if _, err := h.GetRepository(context.Background(), &pb.GetRepositoryRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %s, want InvalidArgument", status.Code(err))
	}
}

func TestUpdateRepository_AppliesFields(t *testing.T) {
	svc := &stubRepositoryService{ret: sampleRepository()}
	svc.ret.Status = nil
	// Get returns the same stub.ret; Replace records the applied model.
	h := &repositoryGRPCHandler{service: svc}
	newBranch := "develop"
	if _, err := h.UpdateRepository(context.Background(), &pb.UpdateRepositoryRequest{Id: "repo-1", DefaultBranch: &newBranch}); err != nil {
		t.Fatalf("UpdateRepository error = %v", err)
	}
	if svc.got.DefaultBranch == nil || *svc.got.DefaultBranch != "develop" {
		t.Fatalf("default_branch not applied: %+v", svc.got)
	}
}

// A status-only UpdateRepository goes to the status-only write and never to
// Replace, so it changes no other field and runs no url check; a request that
// also sets a registrant field takes the full update path.
// Verifies: SEC-RBAC-38.08
func TestUpdateRepository_StatusOnlyUsesStatusWrite(t *testing.T) {
	svc := &stubRepositoryService{ret: sampleRepository()}
	h := &repositoryGRPCHandler{service: svc}
	line := "PlatformServiceAccount/ci-bot: name_taken: exists"
	if _, err := h.UpdateRepository(context.Background(), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: &line}); err != nil {
		t.Fatalf("UpdateRepository error = %v", err)
	}
	if svc.statusCalls != 1 || svc.statusID != "repo-1" || svc.status == nil || *svc.status != line {
		t.Fatalf("status write = (%d, %q, %v), want one call for repo-1", svc.statusCalls, svc.statusID, svc.status)
	}
	if svc.got != nil {
		t.Fatalf("status-only update called Replace with %+v", svc.got)
	}

	svc = &stubRepositoryService{ret: sampleRepository()}
	h = &repositoryGRPCHandler{service: svc}
	branch := "dev"
	if _, err := h.UpdateRepository(context.Background(), &pb.UpdateRepositoryRequest{Id: "repo-1", Status: &line, DefaultBranch: &branch}); err != nil {
		t.Fatalf("UpdateRepository error = %v", err)
	}
	if svc.statusCalls != 0 || svc.got == nil {
		t.Fatalf("a mixed update must use Replace, got statusCalls=%d got=%v", svc.statusCalls, svc.got)
	}
}

func TestUpdateRepository_StatusOnlyNotFound(t *testing.T) {
	h := &repositoryGRPCHandler{service: &stubRepositoryService{err: errors.NotFound("missing")}}
	empty := ""
	if _, err := h.UpdateRepository(context.Background(), &pb.UpdateRepositoryRequest{Id: "repo-x", Status: &empty}); status.Code(err) != codes.NotFound {
		t.Fatalf("code = %s, want NotFound", status.Code(err))
	}
}

func TestDeleteRepository_Success(t *testing.T) {
	svc := &stubRepositoryService{}
	h := &repositoryGRPCHandler{service: svc}
	if _, err := h.DeleteRepository(context.Background(), &pb.DeleteRepositoryRequest{Id: "repo-1"}); err != nil {
		t.Fatalf("DeleteRepository error = %v", err)
	}
	if svc.deletedID != "repo-1" {
		t.Fatalf("deleted id = %q, want repo-1", svc.deletedID)
	}
}

// The service's url errors SHALL map to gRPC codes: a non-accepted url is
// InvalidArgument and a duplicate normalized url is AlreadyExists carrying the
// repository_url_conflict reason (PLAT-DATA-10).
// Verifies: PLAT-DATA-10.05, PLAT-DATA-10.08
func TestCreateRepository_URLErrorCodes(t *testing.T) {
	cases := []struct {
		err  *errors.ServiceError
		code codes.Code
	}{
		{errors.Validation("invalid url"), codes.InvalidArgument},
		{errors.Conflict("repository_url_conflict: https://github.com/acme/app"), codes.AlreadyExists},
	}
	for _, tc := range cases {
		h := &repositoryGRPCHandler{service: &stubRepositoryService{err: tc.err}}
		_, err := h.CreateRepository(context.Background(), &pb.CreateRepositoryRequest{
			Name: "n", Url: "https://github.com/acme/app", Provider: "github",
		})
		if status.Code(err) != tc.code {
			t.Fatalf("code = %s, want %s", status.Code(err), tc.code)
		}
		if status.Convert(err).Message() != tc.err.Reason {
			t.Fatalf("message = %q, want %q", status.Convert(err).Message(), tc.err.Reason)
		}
	}
}
