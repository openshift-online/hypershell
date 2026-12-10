package ciTrusts

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/forgeid"
)

// fakeResolver is a forgeid.Resolver that records its calls. It answers err
// when set, and otherwise fixed IDs for github and gitlab and none for forgejo.
type fakeResolver struct {
	calls   int
	issuers []string
	err     error
}

func (r *fakeResolver) Resolve(_ context.Context, forge, issuer string, _ cisubject.Subject) (cisubject.IDs, error) {
	r.calls++
	r.issuers = append(r.issuers, issuer)
	if r.err != nil {
		return cisubject.IDs{}, r.err
	}
	switch forge {
	case cisubject.ForgeGitHub:
		return cisubject.IDs{RepositoryID: "123", RepositoryOwnerID: "456"}, nil
	case cisubject.ForgeGitLab:
		return cisubject.IDs{ProjectID: "42", NamespaceID: "77"}, nil
	}
	return cisubject.IDs{}, nil
}

func githubTrust() *CITrust {
	return &CITrust{CIProviderID: "cp-github", GatewayID: "gw-1", Role: "openshell-user", SubjectRepository: strPtr("acme/app")}
}

// Verifies: PLAT-DATA-25.07
func TestCreate_RecordsForgeIDsAndIgnoresCallerIDs(t *testing.T) {
	dao := newSubjectFakeDao()
	resolver := &fakeResolver{}
	svc := NewCITrustService(dao, subjectFakeEvents{}, resolver)
	trust := githubTrust()
	trust.SubjectIDs = cisubject.IDs{RepositoryID: "999"}
	created, svcErr := svc.Create(context.Background(), trust)
	if svcErr != nil {
		t.Fatalf("create: %v", svcErr)
	}
	if want := (cisubject.IDs{RepositoryID: "123", RepositoryOwnerID: "456"}); created.SubjectIDs != want {
		t.Fatalf("subject_ids = %+v, want %+v", created.SubjectIDs, want)
	}
	if resolver.calls != 1 || resolver.issuers[0] != "https://issuer.example.com" {
		t.Fatalf("resolver calls = %d issuers = %v", resolver.calls, resolver.issuers)
	}
	if got := cisubject.Evaluate("github", created.Subject(), created.SubjectIDs,
		map[string]any{"repository": "acme/app", "repository_id": "999", "repository_owner_id": "456"}); got == cisubject.Match {
		t.Fatal("a token with the caller-supplied repository_id matched")
	}
}

// Verifies: PLAT-DATA-25.08, PLAT-DATA-25.09
func TestCreate_ForgeRefusalAndOutageStoreNothing(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantHTTP int
		wantGRPC codes.Code
	}{
		{"not found", &forgeid.NotFoundError{Key: "subject.repository", Value: "acme/gone", Detail: "the forge does not report it"}, http.StatusBadRequest, codes.InvalidArgument},
		{"outage", &forgeid.UnavailableError{Key: "subject.repository", Detail: "the forge cannot be reached"}, http.StatusServiceUnavailable, codes.Unavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dao := newSubjectFakeDao()
			svc := NewCITrustService(dao, subjectFakeEvents{}, &fakeResolver{err: tt.err})
			_, svcErr := svc.Create(context.Background(), githubTrust())
			if svcErr == nil || svcErr.HttpCode != tt.wantHTTP {
				t.Fatalf("svcErr = %v, want HTTP %d", svcErr, tt.wantHTTP)
			}
			if tt.wantHTTP == http.StatusBadRequest && !strings.Contains(svcErr.Reason, "subject.repository") {
				t.Fatalf("reason %q does not name subject.repository", svcErr.Reason)
			}
			g := NewCITrustGRPCHandler(svc, nil, nil)
			_, err := g.CreateCITrust(context.Background(), &pb.CreateCITrustRequest{
				CiProviderId: "cp-github", GatewayId: "gw-1", Role: "openshell-user", SubjectRepository: strPtr("acme/app"),
			})
			if status.Code(err) != tt.wantGRPC {
				t.Fatalf("gRPC code = %v (%v), want %v", status.Code(err), err, tt.wantGRPC)
			}
			if dao.creates != 0 {
				t.Fatalf("creates = %d, want 0", dao.creates)
			}
		})
	}
}

// Verifies: PLAT-DATA-25.06, PLAT-CITR-06.01
func TestReplace_ForgeIDsAndStatusFollowTheMatcher(t *testing.T) {
	stored := func() *subjectFakeDao {
		dao := newSubjectFakeDao()
		dao.stored = githubTrust()
		dao.stored.ID = "ct-1"
		dao.stored.SubjectIDs = cisubject.IDs{RepositoryID: "1", RepositoryOwnerID: "2"}
		dao.stored.StatusWorkspace = strPtr("gh-acme")
		dao.stored.StatusExchangeEndpoint = strPtr("https://broker")
		dao.stored.StatusWorkflowHint = strPtr("hint")
		return dao
	}

	// A role-only update keeps the recorded IDs, even when the caller's copy
	// has none, and makes no forge call.
	dao := stored()
	resolver := &fakeResolver{}
	g := NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}, resolver), nil, nil)
	if _, err := g.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", Role: strPtr("openshell-admin")}); err != nil {
		t.Fatalf("role update: %v", err)
	}
	if resolver.calls != 0 || dao.stored.SubjectIDs.RepositoryID != "1" || dao.stored.StatusWorkspace == nil {
		t.Fatalf("role update: calls=%d ids=%+v status_workspace=%v", resolver.calls, dao.stored.SubjectIDs, dao.stored.StatusWorkspace)
	}
	svc := NewCITrustService(dao, subjectFakeEvents{}, resolver)
	copyWithoutIDs := *dao.stored
	copyWithoutIDs.SubjectIDs = cisubject.IDs{}
	if _, svcErr := svc.Replace(context.Background(), &copyWithoutIDs); svcErr != nil {
		t.Fatalf("replace: %v", svcErr)
	}
	if resolver.calls != 0 || dao.stored.SubjectIDs.RepositoryID != "1" {
		t.Fatalf("unchanged replace dropped ids: calls=%d ids=%+v", resolver.calls, dao.stored.SubjectIDs)
	}

	// A subject change re-resolves the IDs and clears the status.
	dao = stored()
	resolver = &fakeResolver{}
	g = NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}, resolver), nil, nil)
	if _, err := g.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", SubjectEnvironment: strPtr("prod")}); err != nil {
		t.Fatalf("subject update: %v", err)
	}
	if resolver.calls != 1 || dao.stored.SubjectIDs.RepositoryID != "123" {
		t.Fatalf("subject update: calls=%d ids=%+v", resolver.calls, dao.stored.SubjectIDs)
	}
	if dao.stored.StatusWorkspace != nil || dao.stored.StatusExchangeEndpoint != nil || dao.stored.StatusWorkflowHint != nil {
		t.Fatal("subject update did not clear the status")
	}

	// A subject change during a forge outage changes nothing.
	dao = stored()
	g = NewCITrustGRPCHandler(NewCITrustService(dao, subjectFakeEvents{}, &fakeResolver{err: &forgeid.UnavailableError{Key: "subject.repository", Detail: "down"}}), nil, nil)
	_, err := g.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", SubjectRepository: strPtr("acme/other")})
	if status.Code(err) != codes.Unavailable || dao.replaces != 0 {
		t.Fatalf("outage update: code=%v replaces=%d", status.Code(err), dao.replaces)
	}
}
