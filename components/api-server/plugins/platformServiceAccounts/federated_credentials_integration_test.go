package platformServiceAccounts_test

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// Verifies: PLAT-PSA-24, PLAT-CITR-05.01
func TestImportedAccountRepresentationAndProviderGuardOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	dana := w.human("psa-fc-dana", true)

	provider := &ciProviders.CIProvider{Name: "github-actions-fc", Forge: "github", Issuer: "https://token.actions.example/fc", JwksUrl: "https://token.actions.example/fc/jwks", Audience: "hypershell", IdpAlias: "github-actions-fc"}
	Expect(w.session().Create(provider).Error).NotTo(HaveOccurred())
	repository := &repositories.Repository{Name: "hypershell-fc", Url: "https://github.com/openshift-online/hypershell", Provider: "github", SecretSourceId: "secret-source-fc"}
	Expect(w.session().Create(repository).Error).NotTo(HaveOccurred())

	rest, problem := w.service.Create(ctx, dana, psa.CreateInput{Name: "fc-rest"})
	Expect(problem).To(BeNil())
	imported, problem := w.service.Create(ctx, dana, psa.CreateInput{Name: "fc-imported"})
	Expect(problem).To(BeNil())
	Expect(w.session().Model(&psa.PlatformServiceAccount{}).Where("id = ?", imported.Account.ID).
		Updates(map[string]any{"repository_id": repository.ID, "created_by_user_id": nil}).Error).NotTo(HaveOccurred())
	repo, environment, workflowRef := "openshift-online/hypershell", "fullsend", "openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main"
	for _, name := range []string{"zz-last", "fullsend-main"} {
		credential := &psa.FederatedCredential{ServiceAccountID: imported.Account.ID, Name: name, CIProviderID: provider.ID, SubjectRepository: &repo, SubjectEnvironment: &environment, SubjectWorkflowRef: &workflowRef}
		Expect(w.session().Create(credential).Error).NotTo(HaveOccurred())
	}

	account, problem := w.service.Get(ctx, dana, imported.Account.ID)
	Expect(problem).To(BeNil())
	Expect(account.IsImported()).To(BeTrue())
	Expect(account.CreatedByUserID).To(BeNil())
	Expect(account.RepositoryURL).NotTo(BeNil())
	Expect(*account.RepositoryURL).To(Equal(repository.Url))
	Expect(account.FederatedCredentials).To(HaveLen(2))
	Expect(account.FederatedCredentials[0].Name).To(Equal("fullsend-main"))
	Expect(account.FederatedCredentials[0].ProviderName).To(Equal("github-actions-fc"))
	Expect(*account.FederatedCredentials[0].SubjectWorkflowRef).To(Equal(workflowRef))

	items, _, problem := w.service.List(ctx, dana, psa.ListOptions{Page: 1, Size: 20, Sort: "created_at", Order: "desc"})
	Expect(problem).To(BeNil())
	Expect(items).To(HaveLen(2))
	for _, item := range items {
		if item.ID == rest.Account.ID {
			Expect(item.FederatedCredentials).To(BeEmpty())
			Expect(item.RepositoryURL).To(BeNil())
		} else {
			Expect(item.FederatedCredentials).To(HaveLen(2))
		}
	}

	_, problem = w.service.Update(ctx, dana, imported.Account.ID, psa.UpdateInput{Name: &repo})
	Expect(problem).NotTo(BeNil())
	Expect(problem.Code).To(Equal("service_account_managed_by_repository"))

	// The CIProvider cannot be deleted while a live account's credential
	// references it.
	env := environments.Environment()
	providerDao := ciProviders.NewCIProviderDao(&env.Database.SessionFactory)
	referencing, err := providerDao.ReferencingServiceAccountIDs(ctx, provider.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(referencing).To(Equal([]string{imported.Account.ID}))

	// A deleted Repository leaves repository_id and a null repository_url.
	Expect(w.session().Delete(repository).Error).NotTo(HaveOccurred())
	account, problem = w.service.Get(ctx, dana, imported.Account.ID)
	Expect(problem).To(BeNil())
	Expect(account.RepositoryID).NotTo(BeNil())
	Expect(account.RepositoryURL).To(BeNil())
}
