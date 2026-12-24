package serviceAccounts

import (
	"context"
	"errors"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestOrphanSweepWaitsForAnUncommittedCreate runs the orphan sweep while a
// create has provisioned its Keycloak client but its request transaction, which
// holds the account row, is still open. The sweep must decide only after that
// transaction ends: keep the client when it commits, remove it when it rolls back.
//
// Verifies: OSG-SACC-10.02, OSG-SACC-10.03
func TestOrphanSweepWaitsForAnUncommittedCreate(t *testing.T) {
	test.RegisterIntegration(t)
	sessionFactory := environments.Environment().Database.SessionFactory
	gateway := testGateway()
	storedGateway(gateway.ID)

	for _, tc := range []struct {
		name        string
		account     string
		rollBack    bool
		wantDeleted []string
	}{
		{name: "the client of a committed create is kept", account: "sweep-committed"},
		{name: "the client of a rolled back create is removed", account: "sweep-rolled-back", rollBack: true, wantDeleted: []string{"client-uuid"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			RegisterTestingT(t)
			sweepCtx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			kc := &fakeKeycloak{configured: true}
			svc := NewService(membershipDAO(), fakeGateway{gateway: gateway}, testBindings("creator", "gateway:owner"), kc,
				&fakeDefaultWorkspaceBootstrap{}, db.NewAdvisoryLockFactory(sessionFactory)).(*service)

			swept := make(chan error, 1)
			inMembershipRequest(func(ctx context.Context) {
				var requestPID int
				Expect(sessionFactory.New(ctx).Raw("SELECT pg_backend_pid()").Scan(&requestPID).Error).NotTo(HaveOccurred())
				created, problem := svc.Create(ctx, gateway.ID, "creator", CreateInput{Name: tc.account})
				Expect(problem).To(BeNil())
				kc.managedClients = []ManagedClient{{
					UUID: created.Account.KeycloakClientUUID, ClientID: created.Account.KeycloakClientID,
					GatewayID: gateway.ID, ServiceAccountID: created.Account.ID,
				}}

				go func() { swept <- svc.cleanupOrphanedClients(sweepCtx) }()
				// Keep the request open until the sweep has either finished or
				// is waiting for this transaction.
				Eventually(func() (bool, error) {
					if len(swept) > 0 {
						return true, nil
					}
					var waiting bool
					err := membershipSession().Raw(
						"SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid)))", requestPID,
					).Scan(&waiting).Error
					return waiting, err
				}, 20*time.Second, 20*time.Millisecond).Should(BeTrue())

				if tc.rollBack {
					db.MarkForRollback(ctx, errors.New("the request failed after the client was provisioned"))
				}
			})

			var sweepErr error
			Eventually(swept, 20*time.Second).Should(Receive(&sweepErr))
			Expect(sweepErr).NotTo(HaveOccurred())
			Expect(kc.deletedUUIDs).To(Equal(tc.wantDeleted))
		})
	}
}
