package platformServiceAccounts_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// realmDirectory stands in for the control-plane Keycloak directory
// projection. Like the real realm, it holds no service-account users.
type realmDirectory struct {
	users    []directory.User
	resolves int
}

func (d *realmDirectory) Search(_ context.Context, query string, limit int) ([]directory.User, error) {
	found := []directory.User{}
	for _, user := range d.users {
		if strings.Contains(strings.ToLower(user.Username), strings.ToLower(query)) && len(found) < limit {
			found = append(found, user)
		}
	}
	return found, nil
}

func (d *realmDirectory) Resolve(_ context.Context, username string) (directory.User, bool, error) {
	d.resolves++
	for _, user := range d.users {
		if strings.EqualFold(user.Username, username) {
			return user, true, nil
		}
	}
	return directory.User{}, false, nil
}

func (d *realmDirectory) ResolveMany(context.Context, []string) ([]directory.User, error) {
	return []directory.User{}, nil
}

func strPtr(value string) *string { return &value }

// person creates a user record with a display name and email.
func (w *world) person(username, name, email string) string {
	userID, err := w.users.UpsertByUsername(context.Background(), username, strPtr(email), strPtr(name))
	Expect(err).NotTo(HaveOccurred())
	return userID
}

func ownerIDs(owners []psa.Owner) []string {
	ids := make([]string, 0, len(owners))
	for _, owner := range owners {
		ids = append(ids, owner.UserID)
	}
	return ids
}

// Verifies: PLAT-PSA-20.01, PLAT-PSA-20.02, PLAT-PSA-20.03, PLAT-PSA-20.04
func TestOwnerDetailsInTheOwnersListAndTheAccountList(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	userA := w.human("psa-owners-a", true)
	userB := w.person("psa-owners-b", "Bea Owner", "bea@example.com")
	bare := w.human("psa-owners-bare", false)
	root := w.human("psa-owners-root", false)
	Expect(w.bindings.SyncJWTRoles(ctx, root, []string{"platform:admin"})).To(Succeed())

	fleet, problem := w.service.Create(ctx, userA, psa.CreateInput{Name: "owners-fleet-bot"})
	Expect(problem).To(BeNil())
	ci, problem := w.service.Create(ctx, userA, psa.CreateInput{Name: "owners-ci-bot"})
	Expect(problem).To(BeNil())
	_, problem = w.service.AddOwner(ctx, userA, ci.Account.ID, userB)
	Expect(problem).To(BeNil())
	_, problem = w.service.AddOwner(ctx, userA, ci.Account.ID, bare)
	Expect(problem).To(BeNil())

	// An owner who is not a platform:admin sees the details of the others.
	owners, problem := w.service.Owners(ctx, userA, ci.Account.ID)
	Expect(problem).To(BeNil())
	Expect(ownerIDs(owners)).To(Equal([]string{userA, userB, bare}), "owners are ordered by created_at, creator first")
	Expect(owners[1].Username).To(Equal("psa-owners-b"))
	Expect(owners[1].Name).To(HaveValue(Equal("Bea Owner")))
	Expect(owners[1].Email).To(HaveValue(Equal("bea@example.com")))
	Expect(owners[1].CreatedAt).NotTo(BeZero())
	// A user record without a name or email gives nil, not an empty string.
	Expect(owners[2].Username).To(Equal("psa-owners-bare"))
	Expect(owners[2].Name).To(BeNil())
	Expect(owners[2].Email).To(BeNil())

	// The account list carries the owners of each item, for an owner.
	items, _, problem := w.service.List(ctx, userA, psa.ListOptions{Page: 1, Size: 20, Search: "owners-"})
	Expect(problem).To(BeNil())
	byName := map[string]psa.PlatformServiceAccount{}
	for _, item := range items {
		byName[item.Name] = item
	}
	Expect(ownerIDs(byName["owners-fleet-bot"].Owners)).To(Equal([]string{userA}))
	Expect(ownerIDs(byName["owners-ci-bot"].Owners)).To(Equal([]string{userA, userB, bare}))
	Expect(byName["owners-ci-bot"].Owners[1].Name).To(HaveValue(Equal("Bea Owner")))

	// And for a platform:admin who owns neither account: the same owners as
	// the owners list of each account.
	items, _, problem = w.service.List(ctx, root, psa.ListOptions{Page: 1, Size: 20, Search: "owners-"})
	Expect(problem).To(BeNil())
	Expect(items).To(HaveLen(2))
	for _, item := range items {
		listed, problem := w.service.Owners(ctx, root, item.ID)
		Expect(problem).To(BeNil())
		Expect(item.Owners).To(Equal(listed))
	}

	// The single-account response carries the same owners.
	account, problem := w.service.Get(ctx, userA, fleet.Account.ID)
	Expect(problem).To(BeNil())
	Expect(ownerIDs(account.Owners)).To(Equal([]string{userA}))
}

// Verifies: PLAT-PSA-21.01, PLAT-PSA-21.02, PLAT-PSA-21.03, PLAT-PSA-21.04
func TestOwnerDirectorySearchAuthorization(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	owner := w.human("psa-dir-owner", true)
	outsider := w.human("psa-dir-outsider", true)
	root := w.human("psa-dir-root", false)
	Expect(w.bindings.SyncJWTRoles(ctx, root, []string{"platform:admin"})).To(Succeed())
	// The realm user has no HyperShell user record.
	w.directory.users = []directory.User{{Username: "psa-dir-dana", Name: "Dana Scully", Email: "dana@example.com", Subject: "sub-dana"}}

	created, problem := w.service.Create(ctx, owner, psa.CreateInput{Name: "dir-fleet-bot"})
	Expect(problem).To(BeNil())
	account := created.Account

	candidates, problem := w.service.SearchOwnerDirectory(ctx, owner, account.ID, "psa-dir-da")
	Expect(problem).To(BeNil())
	Expect(candidates).To(ConsistOf(directory.User{Username: "psa-dir-dana", Name: "Dana Scully", Email: "dana@example.com", Subject: "sub-dana"}))

	candidates, problem = w.service.SearchOwnerDirectory(ctx, root, account.ID, "psa-dir-da")
	Expect(problem).To(BeNil())
	Expect(candidates).To(HaveLen(1))

	// A gateway owner who does not own the account cannot search.
	gatewayID := w.gateway("dir-gateway")
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, outsider, gatewayID)).To(Succeed())
	_, problem = w.service.SearchOwnerDirectory(ctx, outsider, account.ID, "psa-dir-da")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusNotFound))

	_, problem = w.service.SearchOwnerDirectory(ctx, *account.UserID, account.ID, "psa-dir-da")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))
}

// Verifies: PLAT-PSA-22.01, PLAT-PSA-22.02, PLAT-PSA-22.03, PLAT-PSA-22.04
func TestAddOwnerByUsername(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	owner := w.human("psa-add-owner", true)
	other := w.person("psa-add-other", "Other Owner", "other@example.com")
	w.directory.users = []directory.User{
		{Username: "psa-add-dana", Name: "Dana Scully", Email: "dana@example.com", Subject: "sub-dana"},
		{Username: "psa-add-other", Name: "Other Owner", Email: "other@example.com", Subject: "sub-other"},
	}

	created, problem := w.service.Create(ctx, owner, psa.CreateInput{Name: "add-fleet-bot"})
	Expect(problem).To(BeNil())
	account := created.Account
	ci, problem := w.service.Create(ctx, owner, psa.CreateInput{Name: "add-ci-bot"})
	Expect(problem).To(BeNil())

	// A person who never signed in gets a user record from the directory.
	_, svcErr := w.users.GetByUsername(ctx, "psa-add-dana")
	Expect(svcErr).NotTo(BeNil(), "dana has no user record yet")
	added, isNew, problem := w.service.AddOwnerByUsername(ctx, owner, account.ID, "psa-add-dana")
	Expect(problem).To(BeNil())
	Expect(isNew).To(BeTrue())
	Expect(added.Username).To(Equal("psa-add-dana"))
	Expect(added.Name).To(HaveValue(Equal("Dana Scully")))
	Expect(added.Email).To(HaveValue(Equal("dana@example.com")))
	dana, svcErr := w.users.GetByUsername(ctx, "psa-add-dana")
	Expect(svcErr).To(BeNil())
	Expect(added.UserID).To(Equal(dana.ID))
	_, problem = w.service.Owners(ctx, dana.ID, account.ID)
	Expect(problem).To(BeNil(), "dana can manage the account")

	// Adding an existing owner succeeds and changes nothing.
	_, problem = w.service.AddOwner(ctx, owner, account.ID, other)
	Expect(problem).To(BeNil())
	before, problem := w.service.Owners(ctx, owner, account.ID)
	Expect(problem).To(BeNil())
	again, isNew, problem := w.service.AddOwnerByUsername(ctx, owner, account.ID, "psa-add-other")
	Expect(problem).To(BeNil())
	Expect(isNew).To(BeFalse())
	Expect(again.UserID).To(Equal(other))
	after, problem := w.service.Owners(ctx, owner, account.ID)
	Expect(problem).To(BeNil())
	Expect(after).To(Equal(before))

	// The account user of another account cannot become an owner, and the
	// refusal changes neither the owners nor that account user record.
	ciUser, svcErr := w.users.Get(ctx, *ci.Account.UserID)
	Expect(svcErr).To(BeNil())
	resolves := w.directory.resolves
	_, _, problem = w.service.AddOwnerByUsername(ctx, owner, account.ID, ciUser.Username)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusBadRequest))
	Expect(w.directory.resolves).To(Equal(resolves), "the account user check runs before the directory lookup")
	unchanged, svcErr := w.users.Get(ctx, *ci.Account.UserID)
	Expect(svcErr).To(BeNil())
	Expect(unchanged.Username).To(Equal(ciUser.Username))
	Expect(unchanged.Name).To(Equal(ciUser.Name))
	Expect(unchanged.Email).To(Equal(ciUser.Email))
	owners, problem := w.service.Owners(ctx, owner, account.ID)
	Expect(problem).To(BeNil())
	Expect(owners).To(Equal(after))

	// The SQL check also covers an account user whose username has no
	// service-account prefix, even when the realm lists that username.
	legacyUser := w.human("psa-add-legacy-bot", false)
	legacy := &psa.PlatformServiceAccount{
		Name: "add-legacy-bot", Status: psa.StatusReady, UserID: &legacyUser, CreatedByUserID: &owner,
		KeycloakClientID: "hs-psa-legacy-" + legacyUser, Subject: "subject-legacy",
	}
	Expect(w.session().Create(legacy).Error).NotTo(HaveOccurred())
	w.directory.users = append(w.directory.users, directory.User{Username: "psa-add-legacy-bot", Subject: "sub-legacy"})
	resolves = w.directory.resolves
	_, _, problem = w.service.AddOwnerByUsername(ctx, owner, account.ID, "psa-add-legacy-bot")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusBadRequest))
	Expect(w.directory.resolves).To(Equal(resolves))
	owners, problem = w.service.Owners(ctx, owner, account.ID)
	Expect(problem).To(BeNil())
	Expect(owners).To(Equal(after))

	// An unknown username creates no user record and no owner.
	_, _, problem = w.service.AddOwnerByUsername(ctx, owner, account.ID, "psa-add-ghost")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusNotFound))
	_, svcErr = w.users.GetByUsername(ctx, "psa-add-ghost")
	Expect(svcErr).NotTo(BeNil())
	owners, problem = w.service.Owners(ctx, owner, account.ID)
	Expect(problem).To(BeNil())
	Expect(owners).To(Equal(after))

	// Gateway roles grant nothing here, and the account cannot add owners.
	outsider := w.human("psa-add-outsider", true)
	gatewayID := w.gateway("add-gateway")
	_, svcErr = w.bindings.SetGatewayRole(ctx, outsider, gatewayID, roles.RoleGatewayOwner)
	Expect(svcErr).To(BeNil())
	_, _, problem = w.service.AddOwnerByUsername(ctx, outsider, account.ID, "psa-add-dana")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusNotFound))
	_, _, problem = w.service.AddOwnerByUsername(ctx, *account.UserID, account.ID, "psa-add-dana")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusForbidden))
}

// Verifies: PLAT-PSA-05.03, PLAT-PSA-20.05
func TestOwnerMaximumOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	owner := w.human("psa-max-owner", true)
	root := w.human("psa-max-root", false)
	Expect(w.bindings.SyncJWTRoles(ctx, root, []string{"platform:admin"})).To(Succeed())
	w.directory.users = []directory.User{{Username: "psa-max-by-name", Subject: "sub-by-name"}, {Username: "psa-max-newcomer", Subject: "sub-newcomer"}}
	created, problem := w.service.Create(ctx, owner, psa.CreateInput{Name: "max-fleet-bot"})
	Expect(problem).To(BeNil())
	id := created.Account.ID

	_, isNew, problem := w.service.AddOwnerByUsername(ctx, owner, id, "psa-max-by-name")
	Expect(problem).To(BeNil())
	Expect(isNew).To(BeTrue())
	for i := 1; i <= psa.MaxOwners-7; i++ {
		_, problem = w.service.AddOwner(ctx, owner, id, w.human(fmt.Sprintf("psa-max-seq-%02d", i), false))
		Expect(problem).To(BeNil())
	}
	// 15 owners. Eight concurrent adds of new people, each in its own request
	// transaction as over HTTP: the account lock lets exactly five through and
	// refuses the others.
	candidates := make([]string, 8)
	for i := range candidates {
		candidates[i] = w.human(fmt.Sprintf("psa-max-race-%02d", i), false)
	}
	results := make([]*psa.APIError, len(candidates))
	var wg sync.WaitGroup
	for i := range candidates {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			requestCtx, err := db.NewContext(context.Background(), environments.Environment().Database.SessionFactory)
			if err != nil {
				results[i] = &psa.APIError{Code: err.Error()}
				return
			}
			defer db.Resolve(requestCtx)
			_, results[i] = w.service.AddOwner(requestCtx, owner, id, candidates[i])
		}(i)
	}
	wg.Wait()
	accepted, refused := 0, 0
	acceptedID := ""
	for i, result := range results {
		switch {
		case result == nil:
			accepted++
			acceptedID = candidates[i]
		case result.Status == http.StatusConflict && result.Code == "service_account_owner_limit":
			refused++
		default:
			t.Fatalf("concurrent add %d = %#v", i, result)
		}
	}
	Expect(accepted).To(Equal(5))
	Expect(refused).To(Equal(3))
	owners, problem := w.service.Owners(ctx, owner, id)
	Expect(problem).To(BeNil())
	Expect(owners).To(HaveLen(psa.MaxOwners))

	// A new person is refused by username before a user record is written.
	_, _, problem = w.service.AddOwnerByUsername(ctx, owner, id, "psa-max-newcomer")
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusConflict))
	Expect(problem.Code).To(Equal("service_account_owner_limit"))
	_, svcErr := w.users.GetByUsername(ctx, "psa-max-newcomer")
	Expect(svcErr).NotTo(BeNil(), "a refused add creates no user record")

	// Current owners can be added again at the maximum, with no change.
	_, isNew, problem = w.service.AddOwnerByUsername(ctx, owner, id, "PSA-MAX-BY-NAME")
	Expect(problem).To(BeNil())
	Expect(isNew).To(BeFalse())
	_, problem = w.service.AddOwner(ctx, owner, id, acceptedID)
	Expect(problem).To(BeNil())
	unchanged, problem := w.service.Owners(ctx, owner, id)
	Expect(problem).To(BeNil())
	Expect(unchanged).To(Equal(owners))

	// An account with more owners from before the maximum keeps them all in
	// the owners list; the list item and the Get response carry the first 20.
	base := owners[len(owners)-1].CreatedAt
	for i := 1; i <= 3; i++ {
		legacy := w.human(fmt.Sprintf("psa-max-legacy-%02d", i), false)
		Expect(w.session().Create(&psa.PlatformServiceAccountOwner{ServiceAccountID: id, UserID: legacy, CreatedAt: base.Add(time.Duration(i) * time.Second)}).Error).NotTo(HaveOccurred())
	}
	all, problem := w.service.Owners(ctx, owner, id)
	Expect(problem).To(BeNil())
	Expect(all).To(HaveLen(psa.MaxOwners + 3))
	items, _, problem := w.service.List(ctx, root, psa.ListOptions{Page: 1, Size: 20, Search: "max-fleet-bot"})
	Expect(problem).To(BeNil())
	Expect(items).To(HaveLen(1))
	Expect(items[0].Owners).To(Equal(all[:psa.MaxOwners]))
	account, problem := w.service.Get(ctx, owner, id)
	Expect(problem).To(BeNil())
	Expect(account.Owners).To(Equal(all[:psa.MaxOwners]))

	// It takes no new owner until removals bring it below the maximum.
	for _, removed := range all[len(all)-4:] {
		Expect(w.service.RemoveOwner(ctx, owner, id, removed.UserID)).To(BeNil())
	}
	added, isNew, problem := w.service.AddOwnerByUsername(ctx, owner, id, "psa-max-newcomer")
	Expect(problem).To(BeNil())
	Expect(isNew).To(BeTrue())
	Expect(added.Username).To(Equal("psa-max-newcomer"))
}

// Verifies: PLAT-PSA-05.02
func TestConcurrentRemovalsKeepAnOwner(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	userA := w.human("psa-remove-race-a", true)
	userB := w.human("psa-remove-race-b", false)
	created, problem := w.service.Create(ctx, userA, psa.CreateInput{Name: "remove-race-bot"})
	Expect(problem).To(BeNil())
	id := created.Account.ID
	_, problem = w.service.AddOwner(ctx, userA, id, userB)
	Expect(problem).To(BeNil())

	// Each owner removes themself at the same time, each in a request
	// transaction: exactly one removal succeeds.
	results := make([]*psa.APIError, 2)
	var wg sync.WaitGroup
	for i, userID := range []string{userA, userB} {
		wg.Add(1)
		go func(i int, userID string) {
			defer wg.Done()
			requestCtx, err := db.NewContext(context.Background(), environments.Environment().Database.SessionFactory)
			if err != nil {
				results[i] = &psa.APIError{Code: err.Error()}
				return
			}
			defer db.Resolve(requestCtx)
			results[i] = w.service.RemoveOwner(requestCtx, userID, id, userID)
		}(i, userID)
	}
	wg.Wait()
	removed, refused := 0, 0
	for i, result := range results {
		switch {
		case result == nil:
			removed++
		case result.Status == http.StatusConflict && result.Code == "service_account_last_owner":
			refused++
		default:
			t.Fatalf("concurrent removal %d = %#v", i, result)
		}
	}
	Expect(removed).To(Equal(1))
	Expect(refused).To(Equal(1))
	var count int64
	Expect(w.session().Model(&psa.PlatformServiceAccountOwner{}).Where("service_account_id = ?", id).Count(&count).Error).NotTo(HaveOccurred())
	Expect(count).To(Equal(int64(1)))
}
