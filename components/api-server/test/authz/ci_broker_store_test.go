package authz_test

import (
	"context"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/ciBroker"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// The broker store reads a live Repository with its verification state and
// forge identity, and reads a soft-deleted Repository as missing, on both
// the CITrust path and the account path. The broker then refuses the
// exchange with repository_not_verified (the Repository is not registered).
// Verifies: PLAT-CITR-17, PLAT-PSA-27
func TestCIBrokerStoreDropsDeletedRepository(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	session := h.DBFactory.New(ctx)
	suffix := strings.ToLower(api.NewID())

	provider := &ciProviders.CIProvider{
		Name: "github-" + suffix, Forge: "github", Issuer: "https://token.example.com/" + suffix,
		JwksUrl: "https://token.example.com/" + suffix + "/jwks", Audience: "hypershell",
	}
	provider.ID = api.NewID()
	Expect(session.Create(provider).Error).NotTo(HaveOccurred())

	owner := "acme-" + suffix[:10]
	verifiedAt := time.Now().UTC()
	repo := &repositories.Repository{
		Name: owner + "/app", Url: "https://github.com/" + owner + "/app", Provider: "github",
		Registrant: "user-a", Owners: `["user-a"]`, VerificationState: "Verified", Challenge: "challenge-" + suffix,
		ForgeRepositoryID: "4100" + suffix[:4], ForgeOwnerID: "4200" + suffix[:4], ForgeFullName: owner + "/app",
		ForgeDefaultBranch: "main", VerifiedAt: &verifiedAt,
	}
	repo.ID = api.NewID()
	Expect(session.Create(repo).Error).NotTo(HaveOccurred())

	subject := owner + "/app"
	gatewayID := "gw-" + suffix
	trust := &ciTrusts.CITrust{
		Name: "trust-" + suffix, CIProviderID: provider.ID, GatewayID: gatewayID,
		SubjectRepository: &subject, Role: "gateway:user", RegisteredRepositoryID: repo.ID,
	}
	trust.ID = api.NewID()
	Expect(session.Create(trust).Error).NotTo(HaveOccurred())

	account := &psa.PlatformServiceAccount{
		Name: "ci-bot-" + suffix[:10], Status: psa.StatusReady, RepositoryID: &repo.ID,
		KeycloakClientID: "hs-psa-" + suffix, Subject: "subject-" + suffix,
	}
	Expect(session.Create(account).Error).NotTo(HaveOccurred())

	store := ciBroker.NewGormStore(h.DBFactory)
	want := &ciBroker.RepositoryRef{
		ID: repo.ID, State: "Verified", ForgeRepositoryID: repo.ForgeRepositoryID, ForgeOwnerID: repo.ForgeOwnerID,
	}

	trusts, err := store.CITrusts(ctx, provider.ID, gatewayID)
	Expect(err).NotTo(HaveOccurred())
	Expect(trusts).To(HaveLen(1))
	Expect(trusts[0].Registered).To(Equal(want))
	got, err := store.AccountByName(ctx, account.Name)
	Expect(err).NotTo(HaveOccurred())
	Expect(got).NotTo(BeNil())
	Expect(got.Repository).To(Equal(want))
	Expect(got.RepositoryURL).To(Equal(repo.Url))

	Expect(session.Exec("UPDATE repositories SET deleted_at = NOW() WHERE id = ?", repo.ID).Error).NotTo(HaveOccurred())

	trusts, err = store.CITrusts(ctx, provider.ID, gatewayID)
	Expect(err).NotTo(HaveOccurred())
	Expect(trusts).To(HaveLen(1))
	Expect(trusts[0].Registered).To(BeNil())
	got, err = store.AccountByName(ctx, account.Name)
	Expect(err).NotTo(HaveOccurred())
	Expect(got).NotTo(BeNil())
	Expect(got.Imported).To(BeTrue())
	Expect(got.Repository).To(BeNil())
	Expect(got.RepositoryURL).To(BeEmpty())
}
