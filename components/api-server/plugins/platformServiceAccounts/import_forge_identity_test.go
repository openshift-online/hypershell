package platformServiceAccounts

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/forgeid"
)

type fakeForgeResolver struct {
	calls []string
	err   error
}

func (r *fakeForgeResolver) Resolve(_ context.Context, forge, issuer string, s cisubject.Subject) (cisubject.IDs, error) {
	name := ""
	if s.Repository != nil {
		name = *s.Repository
	}
	r.calls = append(r.calls, forge+"|"+issuer+"|"+name)
	if r.err != nil {
		return cisubject.IDs{}, r.err
	}
	return cisubject.IDs{RepositoryID: "123", RepositoryOwnerID: "456"}, nil
}

func forgeProviders() providerRefs {
	return providerRefs{
		forges:  map[string]string{"cp-gh": "github"},
		issuers: map[string]string{"cp-gh": "https://token.actions.githubusercontent.com"},
	}
}

// PLAT-PSA-28 step 7 resolves the forge identity of new and changed credentials.
// Verifies: PLAT-PSA-28, PLAT-DATA-25.07
func TestResolveForgeIdentity_NewAndChangedCredentialsAreResolved(t *testing.T) {
	_, _, decl := importFixture()
	decl.FederatedCredentials = append(decl.FederatedCredentials,
		FederatedCredential{Name: "kept", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"), SubjectRef: ptr("refs/heads/main")},
		FederatedCredential{Name: "changed", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"), SubjectRef: ptr("refs/heads/new")},
	)
	stored := []FederatedCredential{
		{Name: "kept", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"), SubjectRef: ptr("refs/heads/main"),
			SubjectIDs: cisubject.IDs{RepositoryID: "1", RepositoryOwnerID: "2"}},
		{Name: "changed", CIProviderID: "cp-gh", SubjectRepository: ptr("acme/app"), SubjectRef: ptr("refs/heads/old"),
			SubjectIDs: cisubject.IDs{RepositoryID: "1", RepositoryOwnerID: "2"}},
	}
	resolver := &fakeForgeResolver{}
	if problem := resolveForgeIdentity(context.Background(), resolver, decl.Name, &decl, stored, forgeProviders()); problem != nil {
		t.Fatalf("unexpected refusal: %v", problem)
	}
	if len(resolver.calls) != 2 {
		t.Fatalf("forge calls = %v, want 2 (the new and the changed credential)", resolver.calls)
	}
	if resolver.calls[0] != "github|https://token.actions.githubusercontent.com|acme/app" {
		t.Fatalf("call = %q", resolver.calls[0])
	}
	got := map[string]cisubject.IDs{}
	for _, c := range decl.FederatedCredentials {
		got[c.Name] = c.SubjectIDs
	}
	if got["kept"].RepositoryID != "1" || got["main"].RepositoryID != "123" || got["changed"].RepositoryID != "123" {
		t.Fatalf("subject_ids = %+v", got)
	}
}

// Verifies: PLAT-DATA-25.08, PLAT-DATA-25.09
func TestResolveForgeIdentity_RefusalAndOutage(t *testing.T) {
	_, _, decl := importFixture()
	problem := resolveForgeIdentity(context.Background(),
		&fakeForgeResolver{err: &forgeid.NotFoundError{Key: "subject.repository", Value: "acme/app", Detail: "the forge does not report it"}},
		decl.Name, &decl, nil, forgeProviders())
	if problem == nil {
		t.Fatal("refusal expected")
	}
	code, reason := reasonOf(t, problem)
	if code != codes.InvalidArgument || reason != ReasonInvalidContent {
		t.Fatalf("code=%v reason=%q", code, reason)
	}
	if !strings.Contains(problem.Error(), `"fullsend-hosted"`) || !strings.Contains(problem.Error(), `"main"`) ||
		!strings.Contains(problem.Error(), "subject.repository") {
		t.Fatalf("message %q must name the account, the credential, and the subject key", problem.Error())
	}

	_, _, decl = importFixture()
	problem = resolveForgeIdentity(context.Background(),
		&fakeForgeResolver{err: &forgeid.UnavailableError{Key: "subject.repository", Detail: "down"}},
		decl.Name, &decl, nil, forgeProviders())
	if problem == nil {
		t.Fatal("outage expected")
	}
	code, reason = reasonOf(t, problem)
	if code != codes.Unavailable || reason != "" {
		t.Fatalf("code=%v reason=%q", code, reason)
	}
}
