package platformServiceAccounts_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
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
		Name: "add-legacy-bot", Status: psa.StatusReady, UserID: &legacyUser, CreatedByUserID: owner,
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
