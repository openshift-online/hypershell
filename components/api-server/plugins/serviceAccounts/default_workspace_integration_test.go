package serviceAccounts

import (
	"context"
	"errors"
	"flag"
	"os"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestMain starts the integration database for the membership DAO tests in
// this file. The service tests in this package use in-memory fakes and do not
// touch it.
func TestMain(m *testing.M) {
	flag.Parse()
	helper := test.NewHelper(&testing.T{})
	exitCode := m.Run()
	helper.Teardown()
	os.Exit(exitCode)
}

func membershipDAO() *sqlServiceAccountDao {
	return &sqlServiceAccountDao{sessionFactory: &environments.Environment().Database.SessionFactory}
}

func membershipSession() *gorm.DB {
	return environments.Environment().Database.SessionFactory.New(context.Background())
}

// inMembershipRequest runs fn in a request transaction, the way the HTTP
// transaction middleware does, and commits or rolls back when fn returns.
func inMembershipRequest(fn func(ctx context.Context)) {
	ctx, err := db.NewContext(context.Background(), environments.Environment().Database.SessionFactory)
	Expect(err).NotTo(HaveOccurred())
	defer db.Resolve(ctx)
	fn(ctx)
}

// storedGateway stores the gateway and creator rows that the foreign keys of a
// service account need.
func storedGateway(gatewayID string) {
	Expect(membershipSession().Exec(
		`INSERT INTO users (id, username, created_at, updated_at)
		VALUES ('creator', 'creator', now(), now()) ON CONFLICT (id) DO NOTHING`,
	).Error).NotTo(HaveOccurred())
	Expect(membershipSession().Exec(
		`INSERT INTO gateways (id, name, workspace_mode, created_at, updated_at)
		VALUES (?, ?, 'managed', now(), now()) ON CONFLICT (id) DO NOTHING`, gatewayID, gatewayID,
	).Error).NotTo(HaveOccurred())
}

// storedAccount stores a ready openshell-user account on gatewayID, and the
// rows its foreign keys need.
func storedAccount(gatewayID string) *OpenShellGatewayServiceAccount {
	storedGateway(gatewayID)
	id := api.NewID()
	account := &OpenShellGatewayServiceAccount{
		GatewayID: gatewayID, Name: "bot-" + id, CredentialType: CredentialTypeClientSecret,
		Role: RoleUser, Status: StatusReady, CreatedByUserID: "creator",
		KeycloakClientID: "client-" + id, ExpiresAt: time.Now().Add(time.Hour),
	}
	account.ID = id
	Expect(membershipSession().Create(account).Error).NotTo(HaveOccurred())
	return account
}

func membershipRows(accountID string) int64 {
	var count int64
	Expect(membershipSession().Table("service_account_default_workspace_memberships").
		Where("service_account_id = ?", accountID).Count(&count).Error).NotTo(HaveOccurred())
	return count
}

func stateOf(accountID string) (defaultWorkspaceBootstrap.MembershipState, bool) {
	states, err := membershipDAO().defaultWorkspaceStates(context.Background(), []string{accountID})
	Expect(err).NotTo(HaveOccurred())
	state, ok := states[accountID]
	return state, ok
}

func makeMembershipsDue() {
	Expect(membershipSession().Exec(
		"UPDATE service_account_default_workspace_memberships SET next_attempt_at = now()",
	).Error).NotTo(HaveOccurred())
}

func claimAll(token string) []defaultWorkspaceClaim {
	claims, err := membershipDAO().claimDefaultWorkspaces(context.Background(), 100, time.Minute, token)
	Expect(err).NotTo(HaveOccurred())
	return claims
}

// Verifies: GTW-BOOT-04.05
func TestDefaultWorkspaceMembershipCommitsWithTheRequest(t *testing.T) {
	test.RegisterIntegration(t)
	dao := membershipDAO()
	committed := storedAccount("gw-sa-dw-commit")
	rolledBack := storedAccount("gw-sa-dw-commit")

	inMembershipRequest(func(ctx context.Context) {
		Expect(dao.enqueueDefaultWorkspace(ctx, committed.ID, committed.GatewayID, "op-commit")).To(Succeed())
	})
	inMembershipRequest(func(ctx context.Context) {
		Expect(dao.enqueueDefaultWorkspace(ctx, rolledBack.ID, rolledBack.GatewayID, "op-rollback")).To(Succeed())
		db.MarkForRollback(ctx, errors.New("the request failed after the membership was recorded"))
	})

	state, ok := stateOf(committed.ID)
	Expect(ok).To(BeTrue())
	Expect(state).To(Equal(defaultWorkspaceBootstrap.MembershipState{Status: defaultWorkspaceBootstrap.MembershipPending}))
	Expect(membershipRows(rolledBack.ID)).To(BeZero())

	states, err := dao.defaultWorkspaceStates(context.Background(), []string{committed.ID, rolledBack.ID, "missing"})
	Expect(err).NotTo(HaveOccurred())
	Expect(states).To(HaveLen(1))
	Expect(states).To(HaveKey(committed.ID))
}

// Verifies: GTW-BOOT-04.03, GTW-BOOT-04.07
func TestDefaultWorkspaceClaimsAreExclusiveAndRetried(t *testing.T) {
	test.RegisterIntegration(t)
	dao := membershipDAO()
	first := storedAccount("gw-sa-dw-claim")
	second := storedAccount("gw-sa-dw-claim")
	inMembershipRequest(func(ctx context.Context) {
		Expect(dao.enqueueDefaultWorkspace(ctx, first.ID, first.GatewayID, "op-first")).To(Succeed())
		Expect(dao.enqueueDefaultWorkspace(ctx, second.ID, second.GatewayID, "op-second")).To(Succeed())
	})

	// Two replicas claiming at once get different rows.
	var wg sync.WaitGroup
	claimed := make([][]defaultWorkspaceClaim, 2)
	for i, token := range []string{"replica-a", "replica-b"} {
		wg.Add(1)
		go func(i int, token string) {
			defer wg.Done()
			claimed[i] = mustClaim(dao, 1, token)
		}(i, token)
	}
	wg.Wait()
	ids := map[string]string{}
	for i, token := range []string{"replica-a", "replica-b"} {
		Expect(claimed[i]).To(HaveLen(1), token)
		ids[claimed[i][0].ServiceAccountID] = claimed[i][0].ID
	}
	Expect(ids).To(HaveLen(2))
	Expect(claimed[0][0].CorrelationID).To(BeElementOf("op-first", "op-second"))

	// A leased row is not claimed again until the lease ends.
	Expect(claimAll("replica-c")).To(BeEmpty())

	// An outcome from a stale claim changes nothing.
	firstRow := ids[first.ID]
	Expect(dao.finishDefaultWorkspace(context.Background(), firstRow, "stale", defaultWorkspaceOutcome{ready: true})).To(Succeed())
	state, _ := stateOf(first.ID)
	Expect(state.Status).To(Equal(defaultWorkspaceBootstrap.MembershipPending))

	// A failed attempt shows its reason and waits for its backoff.
	firstToken := "replica-a"
	if claimed[1][0].ServiceAccountID == first.ID {
		firstToken = "replica-b"
	}
	Expect(dao.finishDefaultWorkspace(context.Background(), firstRow, firstToken, defaultWorkspaceOutcome{
		reason: "openshell_unavailable", message: "The gateway did not answer.", retryAfter: time.Hour,
	})).To(Succeed())
	state, _ = stateOf(first.ID)
	Expect(state).To(Equal(defaultWorkspaceBootstrap.MembershipState{
		Status: defaultWorkspaceBootstrap.MembershipFailed, Reason: "openshell_unavailable", Message: "The gateway did not answer.",
	}))
	Expect(claimAll("replica-c")).To(BeEmpty())

	// After the backoff the failed row is claimed again, and a ready row is
	// never claimed.
	makeMembershipsDue()
	retried := claimAll("replica-d")
	Expect(retried).To(HaveLen(2))
	for _, claim := range retried {
		if claim.ServiceAccountID == first.ID {
			Expect(claim.Attempts).To(Equal(1))
		}
		Expect(dao.finishDefaultWorkspace(context.Background(), claim.ID, "replica-d", defaultWorkspaceOutcome{ready: true})).To(Succeed())
	}
	state, _ = stateOf(first.ID)
	Expect(state).To(Equal(defaultWorkspaceBootstrap.MembershipState{Status: defaultWorkspaceBootstrap.MembershipReady}))
	makeMembershipsDue()
	Expect(claimAll("replica-e")).To(BeEmpty())

	// Recording the membership again starts it over.
	inMembershipRequest(func(ctx context.Context) {
		Expect(dao.enqueueDefaultWorkspace(ctx, first.ID, first.GatewayID, "op-again")).To(Succeed())
	})
	state, _ = stateOf(first.ID)
	Expect(state.Status).To(Equal(defaultWorkspaceBootstrap.MembershipPending))
	Expect(membershipRows(first.ID)).To(Equal(int64(1)))
}

func mustClaim(dao *sqlServiceAccountDao, limit int, token string) []defaultWorkspaceClaim {
	claims, err := dao.claimDefaultWorkspaces(context.Background(), limit, time.Minute, token)
	Expect(err).NotTo(HaveOccurred())
	return claims
}

// Verifies: GTW-BOOT-04.06
func TestDefaultWorkspaceMembershipIsRemovedWithTheAccount(t *testing.T) {
	test.RegisterIntegration(t)
	dao := membershipDAO()
	dropped := storedAccount("gw-sa-dw-remove")
	deleted := storedAccount("gw-sa-dw-remove")
	inMembershipRequest(func(ctx context.Context) {
		Expect(dao.enqueueDefaultWorkspace(ctx, dropped.ID, dropped.GatewayID, "op-drop")).To(Succeed())
		Expect(dao.enqueueDefaultWorkspace(ctx, deleted.ID, deleted.GatewayID, "op-delete")).To(Succeed())
	})

	for _, claim := range claimAll("dropper") {
		if claim.ServiceAccountID == dropped.ID {
			Expect(dao.dropDefaultWorkspace(context.Background(), claim.ID, "other")).To(Succeed())
			Expect(membershipRows(dropped.ID)).To(Equal(int64(1)))
			Expect(dao.dropDefaultWorkspace(context.Background(), claim.ID, "dropper")).To(Succeed())
		}
	}
	Expect(membershipRows(dropped.ID)).To(BeZero())

	inMembershipRequest(func(ctx context.Context) {
		Expect(dao.SoftDelete(ctx, deleted)).To(Succeed())
	})
	Expect(membershipRows(deleted.ID)).To(BeZero())
	_, ok := stateOf(deleted.ID)
	Expect(ok).To(BeFalse())
}
