package authz_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestCIProviderStatusWriteAndPatchDoNotOverwriteEachOther covers the
// concurrent writers of one CIProvider row on the real database: the
// control-plane status write (gRPC UpdateCIProvider) and the
// ci-federation:admin REST PATCH of idp_alias. The status write is a locked
// read-merge-write of only the status columns; the PATCH write never writes the
// status columns.
// Verifies: PLAT-DATA-24
func TestCIProviderStatusWriteAndPatchDoNotOverwriteEachOther(t *testing.T) {
	RegisterTestingT(t)
	test.RegisterIntegration(t)
	ctx := context.Background()
	env := environments.Environment()
	svc := ciProviders.Service(&env.Services)
	Expect(svc).NotTo(BeNil())

	created, svcErr := svc.Create(ctx, &ciProviders.CIProvider{
		Name: "cip-status-" + short(), Forge: "github", Issuer: "https://issuer.example/" + short(),
		JwksUrl: "https://example.test/jwks", Audience: "hypershell", IdpAlias: "github-actions",
	})
	Expect(svcErr).To(BeNil())
	id := created.ID
	t.Cleanup(func() { _ = svc.Delete(ctx, id) })

	condition := func(conditionType string) ciProviders.Condition {
		return ciProviders.Condition{Type: conditionType, Status: ciProviders.ConditionStatusTrue, Reason: "Observed", Message: "observed"}
	}

	t.Run("a PATCH built from a stale read keeps the newer status", func(t *testing.T) {
		RegisterTestingT(t)
		stale, svcErr := svc.Get(ctx, id)
		Expect(svcErr).To(BeNil())

		alias := "github-actions"
		_, svcErr = svc.UpdateStatus(ctx, id, ciProviders.CIProviderStatusUpdate{
			StatusIdpAlias: &alias,
			Conditions:     []ciProviders.Condition{condition("BrokerOnlyExchange")},
		})
		Expect(svcErr).To(BeNil())

		stale.IdpAlias = "github-actions-v2"
		_, svcErr = svc.Replace(ctx, stale)
		Expect(svcErr).To(BeNil())

		got, svcErr := svc.Get(ctx, id)
		Expect(svcErr).To(BeNil())
		Expect(got.IdpAlias).To(Equal("github-actions-v2"))
		Expect(got.StatusIdpAlias).NotTo(BeNil())
		Expect(*got.StatusIdpAlias).To(Equal("github-actions"))
		Expect(got.Conditions).To(ContainSubstring("BrokerOnlyExchange"))
	})

	t.Run("a status write keeps a patched idp_alias", func(t *testing.T) {
		RegisterTestingT(t)
		found, svcErr := svc.Get(ctx, id)
		Expect(svcErr).To(BeNil())
		found.IdpAlias = "github-actions-v3"
		_, svcErr = svc.Replace(ctx, found)
		Expect(svcErr).To(BeNil())

		alias := "github-actions-v3"
		updated, svcErr := svc.UpdateStatus(ctx, id, ciProviders.CIProviderStatusUpdate{StatusIdpAlias: &alias})
		Expect(svcErr).To(BeNil())
		Expect(updated.IdpAlias).To(Equal("github-actions-v3"))

		got, svcErr := svc.Get(ctx, id)
		Expect(svcErr).To(BeNil())
		Expect(got.IdpAlias).To(Equal("github-actions-v3"))
		Expect(*got.StatusIdpAlias).To(Equal("github-actions-v3"))
	})

	t.Run("concurrent status writers keep every condition", func(t *testing.T) {
		RegisterTestingT(t)
		var wg sync.WaitGroup
		errs := make(chan error, 6)
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				if _, svcErr := svc.UpdateStatus(ctx, id, ciProviders.CIProviderStatusUpdate{
					Conditions: []ciProviders.Condition{condition(fmt.Sprintf("Concurrent%d", i))},
				}); svcErr != nil {
					errs <- svcErr
				}
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			Expect(err).NotTo(HaveOccurred())
		}
		got, svcErr := svc.Get(ctx, id)
		Expect(svcErr).To(BeNil())
		for i := 0; i < 6; i++ {
			Expect(got.Conditions).To(ContainSubstring(fmt.Sprintf("Concurrent%d", i)))
		}
		Expect(got.Conditions).To(ContainSubstring("BrokerOnlyExchange"))
	})

	t.Run("a status write waits for the row lock", func(t *testing.T) {
		RegisterTestingT(t)
		g2 := env.Database.SessionFactory.New(ctx)
		tx := g2.Begin()
		Expect(tx.Error).NotTo(HaveOccurred())
		var locked ciProviders.CIProvider
		Expect(tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&locked, "id = ?", id).Error).To(Succeed())

		done := make(chan error, 1)
		go func() {
			_, svcErr := svc.UpdateStatus(ctx, id, ciProviders.CIProviderStatusUpdate{
				Conditions: []ciProviders.Condition{condition("AfterLock")},
			})
			if svcErr != nil {
				done <- svcErr
				return
			}
			done <- nil
		}()
		Consistently(done, 300*time.Millisecond).ShouldNot(Receive(), "the status write must wait for the row lock")

		Expect(tx.Model(&ciProviders.CIProvider{}).Where("id = ?", id).
			UpdateColumn("idp_alias", "github-actions-locked").Error).To(Succeed())
		Expect(tx.Commit().Error).To(Succeed())
		Eventually(done, 5*time.Second).Should(Receive(BeNil()))

		got, svcErr := svc.Get(ctx, id)
		Expect(svcErr).To(BeNil())
		Expect(got.IdpAlias).To(Equal("github-actions-locked"))
		Expect(got.Conditions).To(ContainSubstring("AfterLock"))
	})
}
