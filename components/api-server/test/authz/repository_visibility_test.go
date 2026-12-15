package authz_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// seedRepository writes one live Repository row directly, so a test sets the
// registrant and the owners that only a create and a verification would
// otherwise set. owners is the JSON array that the observation path stores.
func seedRepository(t *testing.T, h *test.Helper, name, registrant, state string, owners ...string) *repositories.Repository {
	t.Helper()
	encoded := ""
	if len(owners) > 0 {
		raw, err := json.Marshal(owners)
		Expect(err).NotTo(HaveOccurred())
		encoded = string(raw)
	}
	suffix := short()
	r := &repositories.Repository{
		Name: name, Url: "https://github.com/acme-" + suffix + "/app", Provider: "github",
		Registrant: registrant, Owners: encoded, VerificationState: state,
		Challenge: "hsrc_" + suffix,
	}
	if state == "Verified" {
		now := time.Now().UTC()
		r.VerifiedAt = &now
		r.ForgeRepositoryID, r.ForgeOwnerID, r.ForgeFullName, r.ForgeDefaultBranch = "41"+suffix[:4], "42"+suffix[:4], "acme-"+suffix+"/app", "main"
	}
	r.ID = api.NewID()
	Expect(h.DBFactory.New(context.Background()).Create(r).Error).NotTo(HaveOccurred())
	return r
}

// repositoryGet issues a raw GET of a Repository and returns the status and body.
func repositoryGet(t *testing.T, p principal, id string) (int, string) {
	t.Helper()
	return rawExt(t, p, http.MethodGet, "repositories/"+id, "")
}

// rawExt issues a raw authenticated request against the ext surface as p.
func rawExt(t *testing.T, p principal, method, pathSuffix, body string) (int, string) {
	t.Helper()
	return rawAPI(t, p, method, "ext/"+pathSuffix, body)
}

// rawAPI issues a raw authenticated request as p; path follows
// /api/hypershell/.
func rawAPI(t *testing.T, p principal, method, path, body string) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://localhost:8000/api/hypershell/"+path, reader)
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set("Authorization", "Bearer "+p.token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

// repositoryPage lists repositories as p with query and returns the ids in
// order and the total.
func repositoryPage(t *testing.T, p principal, query url.Values) ([]string, int) {
	t.Helper()
	code, body := rawExt(t, p, http.MethodGet, "repositories?"+query.Encode(), "")
	Expect(code).To(Equal(http.StatusOK), "list repositories as %s with %v: %s", p.name, query, body)
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total int `json:"total"`
	}
	Expect(json.Unmarshal([]byte(body), &page)).To(Succeed())
	ids := make([]string, 0, len(page.Items))
	for _, it := range page.Items {
		ids = append(ids, it.ID)
	}
	return ids, page.Total
}

// A registration is hidden from a user who holds gateway:creator,
// fleet:reader, and dashboard:viewer but is not its registrant or an owner:
// not listed, and a get is the 404 of an unknown id. A platform:admin lists
// and gets it.
// Verifies: PLAT-DATA-41.07
func TestRepositoryHiddenFromOtherUsers(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	userA := newPrincipal(t, h, "repo-vis-a-"+short(), realmRoles("gateway:creator"))
	userB := newPrincipal(t, h, "repo-vis-b-"+short(), realmRoles("gateway:creator", "fleet:reader", "dashboard:viewer"))
	admin := newPrincipal(t, h, "repo-vis-p-"+short(), realmRoles("platform:admin"))

	created, resp, err := client.DefaultAPI.CreateRepository(userA.rest).
		Repository(*openapi.NewRepository("repo-"+short(), "https://github.com/openshift-online/"+short(), "github")).Execute()
	Expect(err).NotTo(HaveOccurred(), "create as user-a: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	r1 := created.GetId()

	ids, total := repositoryPage(t, userB, url.Values{})
	Expect(ids).NotTo(ContainElement(r1))
	Expect(total).To(Equal(0))

	hiddenCode, hiddenBody := repositoryGet(t, userB, r1)
	Expect(hiddenCode).To(Equal(http.StatusNotFound))
	unknownID := api.NewID()
	unknownCode, unknownBody := repositoryGet(t, userB, unknownID)
	Expect(unknownCode).To(Equal(http.StatusNotFound))
	Expect(errorForm(t, hiddenBody, r1)).To(Equal(errorForm(t, unknownBody, unknownID)))
	Expect(hiddenBody).NotTo(ContainSubstring(userA.name))

	ids, _ = repositoryPage(t, admin, url.Values{})
	Expect(ids).To(ContainElement(r1))
	code, body := repositoryGet(t, admin, r1)
	Expect(code).To(Equal(http.StatusOK), body)

	code, body = repositoryGet(t, userA, r1)
	Expect(code).To(Equal(http.StatusOK), "the registrant gets its Pending registration: %s", body)
}

// The registrant, who is not in owners, and an owner both list and get a
// Verified registration; neither sees a registration it does not own.
// Verifies: PLAT-DATA-41.08
func TestRepositoryVisibleToOwnersAndRegistrant(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	userA := newPrincipal(t, h, "repo-vis-a-"+short(), realmRoles("gateway:creator"))
	userC := newPrincipal(t, h, "repo-vis-c-"+short(), realmRoles("gateway:creator"))
	r1 := seedRepository(t, h, "r1-"+short(), userA.name, "Verified", userC.name, "maint-1")
	other := seedRepository(t, h, "other-"+short(), "someone-else", "Verified", "maint-2")

	for _, p := range []principal{userA, userC} {
		ids, total := repositoryPage(t, p, url.Values{})
		Expect(ids).To(ConsistOf(r1.ID), "list as %s", p.name)
		Expect(ids).NotTo(ContainElement(other.ID))
		Expect(total).To(Equal(1))
		code, body := repositoryGet(t, p, r1.ID)
		Expect(code).To(Equal(http.StatusOK), "get as %s: %s", p.name, body)
	}
}

// An owner matches only the exact username: bob does not see a registration
// owned by bobby, even with a username that is a prefix or that holds LIKE
// wildcards.
// Verifies: PLAT-DATA-41.09
func TestRepositoryOwnerExactMatch(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	suffix := short()
	bob := newPrincipal(t, h, "bob"+suffix, realmRoles("gateway:creator"))
	wildcard := newPrincipal(t, h, "b_b"+suffix, realmRoles("gateway:creator"))
	r1 := seedRepository(t, h, "r1-"+short(), "alice"+suffix, "Verified", "bobby"+suffix, "bob"+suffix+"x", "bxb"+suffix)

	for _, p := range []principal{bob, wildcard} {
		ids, total := repositoryPage(t, p, url.Values{})
		Expect(ids).NotTo(ContainElement(r1.ID), "list as %s", p.name)
		Expect(total).To(Equal(0))
		code, _ := repositoryGet(t, p, r1.ID)
		Expect(code).To(Equal(http.StatusNotFound), "get as %s", p.name)
	}
}

// Paging, search, and sort act only on the registrations visible to the
// caller, and a search cannot widen the restriction.
// Verifies: PLAT-DATA-41.10, SEC-RBAC-10
func TestRepositoryListCountsOnlyVisible(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	userA := newPrincipal(t, h, "repo-vis-a-"+short(), realmRoles("gateway:creator"))

	// By name: a-1..a-5 sort before o-1, o-2.
	visible := map[string]bool{}
	var registered, owned []string
	for i := 1; i <= 5; i++ {
		id := seedRepository(t, h, fmt.Sprintf("a-%d", i), userA.name, "Pending").ID
		visible[id] = true
		registered = append(registered, id)
	}
	for i := 1; i <= 2; i++ {
		id := seedRepository(t, h, fmt.Sprintf("o-%d", i), "someone-else", "Verified", userA.name).ID
		visible[id] = true
		owned = append(owned, id)
	}
	for i := 1; i <= 23; i++ {
		seedRepository(t, h, fmt.Sprintf("x-%02d", i), "someone-else", "Verified", "maint-1")
	}

	page1, total := repositoryPage(t, userA, url.Values{"size": {"5"}, "orderBy": {"name asc"}})
	Expect(total).To(Equal(7))
	Expect(page1).To(HaveLen(5))
	page2, total := repositoryPage(t, userA, url.Values{"size": {"5"}, "page": {"2"}, "orderBy": {"name asc"}})
	Expect(total).To(Equal(7))
	Expect(page2).To(HaveLen(2))
	// The two pages are the seven visible registrations in name order, each
	// once.
	Expect(page1).To(Equal(registered), "page 1 by name")
	Expect(page2).To(Equal(owned), "page 2 by name")

	_, total = repositoryPage(t, userA, url.Values{"search": {"name like 'a-%'"}})
	Expect(total).To(Equal(5))

	ids, total := repositoryPage(t, userA, url.Values{"search": {"name like 'a-%' or name like '%'"}, "size": {"100"}})
	Expect(total).To(Equal(7))
	for _, id := range ids {
		Expect(visible[id]).To(BeTrue(), "a widened search returned %s", id)
	}

	code, body := rawExt(t, userA, http.MethodGet, "repositories?"+url.Values{"search": {"name = 'x') or (name like '%'"}}.Encode(), "")
	Expect(code).To(Equal(http.StatusBadRequest), body)
}

// A create needs gateway:creator or platform:admin: a caller with no role is
// refused and nothing is written; a gateway:creator creates a Pending
// registration with itself as the registrant.
// Verifies: PLAT-DATA-41.11, SEC-RBAC-19.07
func TestRepositoryCreateNeedsCreator(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	userN := newPrincipal(t, h, "repo-vis-n-"+short(), realmRoles())
	creator := newPrincipal(t, h, "repo-vis-a-"+short(), realmRoles("gateway:creator"))
	admin := newPrincipal(t, h, "repo-vis-p-"+short(), realmRoles("platform:admin"))
	repoURL := "https://github.com/openshift-online/" + short()

	_, resp, err := client.DefaultAPI.CreateRepository(userN.rest).
		Repository(*openapi.NewRepository("repo-"+short(), repoURL, "github")).Execute()
	Expect(err).To(HaveOccurred(), "a caller with no role created a Repository")
	Expect(statusOf(resp)).To(Equal(http.StatusForbidden))
	_, total := repositoryPage(t, admin, url.Values{})
	Expect(total).To(Equal(0), "the refused create wrote a Repository")
	code, body := rawExt(t, userN, http.MethodGet, "repositories", "")
	Expect(code).To(Equal(http.StatusForbidden), "list by a caller with no role: %s", body)

	created, resp, err := client.DefaultAPI.CreateRepository(creator.rest).
		Repository(*openapi.NewRepository("repo-"+short(), repoURL, "github")).Execute()
	Expect(err).NotTo(HaveOccurred(), "create as gateway:creator: HTTP %d %s", statusOf(resp), test.APIErrorReason(err))
	Expect(created.GetRegistrant()).To(Equal(creator.name))
	Expect(created.GetVerificationState()).To(Equal("Pending"))
}

// gRPC reads of Repositories are for a platform:admin and the control plane;
// a gateway:creator is refused with PermissionDenied and no data.
// Verifies: PLAT-DATA-41.12
func TestRepositoryGRPCReads(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	userA := newPrincipal(t, h, "repo-vis-a-"+short(), realmRoles("gateway:creator"))
	userB := newPrincipal(t, h, "repo-vis-b-"+short(), realmRoles("gateway:creator"))
	admin := newPrincipal(t, h, "repo-vis-p-"+short(), realmRoles("platform:admin"))
	r1 := seedRepository(t, h, "r1-"+short(), userA.name, "Pending")
	cp := registerSpoke(t, h, client)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	b := pb.NewRepositoryServiceClient(userB.conn)
	_, err := b.ListRepositories(ctx, &pb.ListRepositoriesRequest{})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied), "ListRepositories as user-b")
	_, err = b.GetRepository(ctx, &pb.GetRepositoryRequest{Id: r1.ID})
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied), "GetRepository as user-b")
	stream, err := b.WatchRepositories(ctx, &pb.WatchRepositoriesRequest{})
	if err == nil {
		_, err = stream.Recv()
	}
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied), "WatchRepositories as user-b")

	for _, p := range []principal{admin, cp.principal} {
		c := pb.NewRepositoryServiceClient(p.conn)
		list, err := c.ListRepositories(ctx, &pb.ListRepositoriesRequest{})
		Expect(err).NotTo(HaveOccurred(), "ListRepositories as %s", p.name)
		var ids []string
		for _, it := range list.GetItems() {
			ids = append(ids, it.GetMetadata().GetId())
		}
		Expect(ids).To(ContainElement(r1.ID), "ListRepositories as %s", p.name)
		got, err := c.GetRepository(ctx, &pb.GetRepositoryRequest{Id: r1.ID})
		Expect(err).NotTo(HaveOccurred(), "GetRepository as %s", p.name)
		Expect(got.GetRepository().GetMetadata().GetId()).To(Equal(r1.ID))
	}
}

// A PlatformServiceAccount and a CITrust that reference a registration
// hidden from the caller show its id, url, and registration state, but none
// of its registrant, owners, challenge, or forge identity; the registration
// itself stays a 404.
// Verifies: PLAT-DATA-41.13
func TestRepositoryReferenceHidesRegistration(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	suffix := short()
	userB := newPrincipal(t, h, "repo-vis-b-"+suffix, realmRoles("gateway:creator"))
	cp := registerSpoke(t, h, client)
	gw := createGateway(t, client, userB, cp.clusterID)
	registrant, maintainer := "repo-vis-a-"+suffix, "repo-vis-m-"+suffix
	r1 := seedRepository(t, h, "r1-"+suffix, registrant, "Verified", maintainer)

	provider := &ciProviders.CIProvider{
		Name: "github-" + suffix, Forge: "github", Issuer: "https://token.example.com/" + suffix,
		JwksUrl: "https://token.example.com/" + suffix + "/jwks", Audience: "hypershell",
	}
	provider.ID = api.NewID()
	Expect(session.Create(provider).Error).NotTo(HaveOccurred())
	subject := r1.ForgeFullName
	trust := &ciTrusts.CITrust{
		Name: "trust-" + suffix, CIProviderID: provider.ID, GatewayID: gw.GetId(),
		SubjectRepository: &subject, Role: "gateway:user", RegisteredRepositoryID: r1.ID,
	}
	trust.ID = api.NewID()
	Expect(session.Create(trust).Error).NotTo(HaveOccurred())

	account := &psa.PlatformServiceAccount{
		Name: "ci-bot-" + suffix, Status: psa.StatusReady, RepositoryID: &r1.ID,
		KeycloakClientID: "hs-psa-" + suffix, Subject: "subject-" + suffix,
	}
	Expect(session.Create(account).Error).NotTo(HaveOccurred())
	Expect(session.Create(&psa.PlatformServiceAccountOwner{
		ServiceAccountID: account.ID, UserID: userIDOf(t, client, userB),
	}).Error).NotTo(HaveOccurred())

	code, accountBody := rawAPI(t, userB, http.MethodGet, "v1/platform_service_accounts/"+account.ID, "")
	Expect(code).To(Equal(http.StatusOK), "get ci-bot as user-b: %s", accountBody)
	Expect(accountBody).To(ContainSubstring(r1.ID))
	Expect(accountBody).To(ContainSubstring(r1.Url))

	code, trustBody := rawExt(t, userB, http.MethodGet, "ci_trusts/"+trust.ID, "")
	Expect(code).To(Equal(http.StatusOK), "get the CITrust as user-b: %s", trustBody)
	Expect(trustBody).To(ContainSubstring(r1.ID))
	Expect(trustBody).To(MatchRegexp(`"repository_registration":\s*"verified"`))

	for name, body := range map[string]string{"ci-bot": accountBody, "the CITrust": trustBody} {
		for _, leak := range []string{registrant, maintainer, r1.Challenge, r1.ForgeRepositoryID, r1.ForgeOwnerID} {
			Expect(body).NotTo(ContainSubstring(leak), "the response for %s carries %q", name, leak)
		}
	}

	code, body := repositoryGet(t, userB, r1.ID)
	Expect(code).To(Equal(http.StatusNotFound), "get of R1 as user-b: %s", body)
}
