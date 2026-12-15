package platformServiceAccounts_test

import (
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// Listed events and the environment are imported and stored sorted, a second
// pass over the same declaration (events in another order) changes nothing,
// and a refused pull_request_target keeps the stored list.
// Verifies: PLAT-PSA-24.05, PLAT-PSA-24.06, PLAT-PSA-28
func TestImportedEventsOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	env := w.session
	database := environments.Environment().Database
	w.service = psa.NewService(psa.NewDao(&database.SessionFactory), w.bindings, w.users, &importProvisioner{}, w.directory,
		db.NewAdvisoryLockFactory(database.SessionFactory), "https://keycloak.example/realms/hypershell")
	handler := psa.NewImportGRPCHandlerForTest(w.service)
	suffix := strings.ToLower(api.NewID())[:8]
	owner := "evt-user-" + suffix
	w.directory.users = append(w.directory.users, directory.User{Username: owner})
	providerID := githubProvider(t, env())
	r1 := repository(t, env(), "https://github.com/evt-"+suffix+"/app")
	ctx := importContext(r1)
	trusted := "evt-" + suffix + "/app"
	environment := "fullsend"
	declared := func(names ...string) []*pb.PlatformServiceAccountFederatedCredential {
		c := credential(providerID, "fullsend-main", trusted)
		c.SubjectEnvironment = &environment
		c.SubjectEvents = &pb.CISubjectEvents{Names: names}
		return []*pb.PlatformServiceAccountFederatedCredential{c}
	}
	sorted := []string{"issues", "push", "schedule", "workflow_dispatch", "workflow_run"}

	// 24.06: events and environment are imported, stored sorted, and shown.
	created, err := handler.CreatePlatformServiceAccount(ctx, &pb.CreatePlatformServiceAccountRequest{
		Name: "fullsend-hosted-" + suffix, Owners: []string{owner},
		FederatedCredentials: declared("workflow_run", "issues", "push", "schedule", "workflow_dispatch"),
	})
	Expect(err).NotTo(HaveOccurred())
	account := created.GetPlatformServiceAccount()
	Expect(account.GetFederatedCredentials()).To(HaveLen(1))
	Expect(account.GetFederatedCredentials()[0].GetSubjectEnvironment()).To(Equal(environment))
	Expect(account.GetFederatedCredentials()[0].GetSubjectEvents().GetNames()).To(Equal(sorted))
	var stored psa.FederatedCredential
	Expect(env().Where("service_account_id = ?", account.GetId()).Take(&stored).Error).To(Succeed())
	Expect(stored.SubjectEvents).NotTo(BeNil())
	Expect(*stored.SubjectEvents).To(Equal(sorted))
	Expect(stored.SubjectEnvironment).NotTo(BeNil())
	Expect(*stored.SubjectEnvironment).To(Equal(environment))

	// 24.06: a second pass, with the events in another order, changes nothing.
	update := &pb.UpdatePlatformServiceAccountRequest{
		Id: account.GetId(), Owners: []string{owner},
		FederatedCredentials: declared("push", "workflow_dispatch", "issues", "workflow_run", "schedule"),
	}
	unchanged, err := handler.UpdatePlatformServiceAccount(ctx, update)
	Expect(err).NotTo(HaveOccurred())
	Expect(unchanged.GetPlatformServiceAccount().GetUpdatedAt().AsTime()).To(Equal(account.GetUpdatedAt().AsTime()))
	var again psa.FederatedCredential
	Expect(env().Where("service_account_id = ?", account.GetId()).Take(&again).Error).To(Succeed())
	Expect(again.ID).To(Equal(stored.ID))

	// An update to [issues, push] replaces the list.
	update.FederatedCredentials = declared("push", "issues")
	changed, err := handler.UpdatePlatformServiceAccount(ctx, update)
	Expect(err).NotTo(HaveOccurred())
	Expect(changed.GetPlatformServiceAccount().GetFederatedCredentials()[0].GetSubjectEvents().GetNames()).To(Equal([]string{"issues", "push"}))

	// 24.05: pull_request_target is refused and the stored list is kept.
	update.FederatedCredentials = declared("issues", "pull_request_target")
	_, err = handler.UpdatePlatformServiceAccount(ctx, update)
	code, reason := importReason(err)
	Expect(code).To(Equal(codes.InvalidArgument))
	Expect(reason).To(Equal("event_not_allowed"))
	Expect(status.Convert(err).Message()).To(ContainSubstring(`"fullsend-main"`))
	// An import update replaces the credential rows, so each read uses a fresh
	// value: GORM would add a non-zero primary key of the destination as a filter.
	var kept psa.FederatedCredential
	Expect(env().Where("service_account_id = ?", account.GetId()).Take(&kept).Error).To(Succeed())
	Expect(kept.SubjectEvents).NotTo(BeNil())
	Expect(*kept.SubjectEvents).To(Equal([]string{"issues", "push"}))

	// An update that omits events clears the stored list.
	update.FederatedCredentials = []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "fullsend-main", trusted)}
	cleared, err := handler.UpdatePlatformServiceAccount(ctx, update)
	Expect(err).NotTo(HaveOccurred())
	Expect(cleared.GetPlatformServiceAccount().GetFederatedCredentials()[0].GetSubjectEvents()).To(BeNil())
	var clearedRow psa.FederatedCredential
	Expect(env().Where("service_account_id = ?", account.GetId()).Take(&clearedRow).Error).To(Succeed())
	Expect(clearedRow.SubjectEvents).To(BeNil())
}
