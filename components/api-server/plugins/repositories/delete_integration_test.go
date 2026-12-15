package repositories_test

import (
	"context"
	"hash/fnv"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// importLockKey is the two-key advisory lock of the import of Repository id,
// as the repositories DAO and the import write path take it.
func importLockKey(s string) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int32(h.Sum32())
}

func createDeletableRepository(ctx context.Context, client *openapi.APIClient, name string) openapi.Repository {
	owner := "acme-" + strings.ToLower(api.NewID())[:10]
	repo, resp, err := client.DefaultAPI.CreateRepository(ctx).Repository(openapi.Repository{
		Name:     name,
		Url:      "https://github.com/" + owner + "/" + name,
		Provider: "github",
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), "create repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	return *repo
}

func liveCount(session *gorm.DB, table, id string) int64 {
	var n int64
	Expect(session.Raw("SELECT count(*) FROM "+table+" WHERE id = ? AND deleted_at IS NULL", id).Scan(&n).Error).To(Succeed())
	return n
}

// TestRepositoryDeleteRemovesImportedGateway runs the delete of the Kind
// Gateway through the real removal of the environment (PLAT-DATA-46,
// "Removal"): the get by ID names the gateway, and the delete removes it and
// the registration.
// Verifies: PLAT-DATA-46.01, PLAT-DATA-46.06
func TestRepositoryDeleteRemovesImportedGateway(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	repo := createDeletableRepository(ctx, client, "imported-gw")
	suffix := strings.ToLower(api.NewID())[:8]

	session := environments.Environment().Database.SessionFactory.New(context.Background())
	mode := "managed"
	gateway := &gateways.Gateway{Name: "imported-gw-" + suffix, WorkspaceMode: &mode, RepositoryId: repo.Id}
	Expect(session.Create(gateway).Error).To(Succeed())

	got, resp, err := client.DefaultAPI.GetRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(got.ImportedResources).NotTo(BeNil())
	Expect(got.ImportedResources.Total).To(Equal(int32(1)))
	Expect(got.ImportedResources.Counts).To(HaveKeyWithValue("Gateway", int32(1)))
	Expect(got.ImportedResources.Gateways).To(Equal([]string{gateway.Name}))
	Expect(got.ImportedResources.DeleteRefusal).To(BeNil())

	resp, err = client.DefaultAPI.DeleteRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "delete repository: %v (%s)", err, test.APIErrorReason(err))
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))

	Expect(liveCount(session, "gateways", gateway.ID)).To(BeZero(), "the imported Gateway should be removed")
	Expect(liveCount(session, "repositories", *repo.Id)).To(BeZero(), "the registration should be removed")
}

// TestRepositoryDeleteStopsWhenAccountCleanupUnavailable runs the delete of
// an imported PlatformServiceAccount through the real removal of the
// environment, whose service-account provisioning is not configured in the
// test environment: the delete answers 503 repository_delete_incomplete,
// names the account, and keeps the account and the registration
// (PLAT-DATA-46, "Incomplete delete").
// Verifies: PLAT-DATA-46.04, PLAT-DATA-46.06
func TestRepositoryDeleteStopsWhenAccountCleanupUnavailable(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	repo := createDeletableRepository(ctx, client, "imported-psa")
	suffix := strings.ToLower(api.NewID())[:8]

	session := environments.Environment().Database.SessionFactory.New(context.Background())
	account := &platformServiceAccounts.PlatformServiceAccount{
		Name:             "imported-bot-" + suffix,
		Status:           platformServiceAccounts.StatusReady,
		RepositoryID:     repo.Id,
		KeycloakClientID: "hs-psa-" + suffix,
	}
	Expect(session.Create(account).Error).To(Succeed())

	got, _, err := client.DefaultAPI.GetRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "get repository: %v", err)
	Expect(got.ImportedResources).NotTo(BeNil())
	Expect(got.ImportedResources.PlatformServiceAccounts).To(Equal([]string{account.Name}))

	resp, err := client.DefaultAPI.DeleteRepository(ctx, *repo.Id).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusServiceUnavailable))
	reason := test.APIErrorReason(err)
	Expect(reason).To(HavePrefix("repository_delete_incomplete: "))
	Expect(reason).To(ContainSubstring("PlatformServiceAccount " + account.Name))
	Expect(liveCount(session, "platform_service_accounts", account.ID)).To(Equal(int64(1)), "the account is kept")
	Expect(liveCount(session, "repositories", *repo.Id)).To(Equal(int64(1)), "the registration is kept")
}

// TestRepositoryDeleteWhileImportLockHeldIsBusy holds the import lock of a
// Repository exclusive in another transaction, as a running delete does: a
// second delete answers 503 repository_delete_incomplete busy and changes
// nothing, and a delete after the lock is released completes.
// Verifies: PLAT-DATA-46.09
func TestRepositoryDeleteWhileImportLockHeldIsBusy(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	repo := createDeletableRepository(ctx, client, "busy")

	factory := environments.Environment().Database.SessionFactory
	holder := factory.New(context.Background()).Begin()
	Expect(holder.Error).To(Succeed())
	var locked bool
	Expect(holder.Raw("SELECT pg_try_advisory_xact_lock(?, ?)", importLockKey(*repo.Id), importLockKey("repository-import")).
		Scan(&locked).Error).To(Succeed())
	Expect(locked).To(BeTrue())

	resp, err := client.DefaultAPI.DeleteRepository(ctx, *repo.Id).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusServiceUnavailable))
	reason := test.APIErrorReason(err)
	Expect(reason).To(HavePrefix("repository_delete_incomplete: "))
	Expect(reason).To(ContainSubstring("busy"))
	Expect(liveCount(factory.New(context.Background()), "repositories", *repo.Id)).To(Equal(int64(1)), "a busy delete changes nothing")

	Expect(holder.Rollback().Error).To(Succeed())
	resp, err = client.DefaultAPI.DeleteRepository(ctx, *repo.Id).Execute()
	Expect(err).NotTo(HaveOccurred(), "delete repository: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))
}

// TestRepositoryImportWriteRefusedWhileDeleteHoldsLock holds the import lock
// exclusive, as a running delete does: the shared try of an import write
// fails at once instead of waiting (PLAT-DATA-46, "Import writes").
// Verifies: PLAT-DATA-46.09
func TestRepositoryImportWriteRefusedWhileDeleteHoldsLock(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	repo := createDeletableRepository(ctx, client, "locked")

	factory := environments.Environment().Database.SessionFactory
	deleter := factory.New(context.Background()).Begin()
	Expect(deleter.Error).To(Succeed())
	defer deleter.Rollback()
	var locked bool
	Expect(deleter.Raw("SELECT pg_try_advisory_xact_lock(?, ?)", importLockKey(*repo.Id), importLockKey("repository-import")).
		Scan(&locked).Error).To(Succeed())
	Expect(locked).To(BeTrue())

	writer := factory.New(context.Background()).Begin()
	Expect(writer.Error).To(Succeed())
	defer writer.Rollback()
	var shared bool
	Expect(writer.Raw("SELECT pg_try_advisory_xact_lock_shared(?, ?)", importLockKey(*repo.Id), importLockKey("repository-import")).
		Scan(&shared).Error).To(Succeed())
	Expect(shared).To(BeFalse(), "an import write must not get the lock while a delete holds it")
}
