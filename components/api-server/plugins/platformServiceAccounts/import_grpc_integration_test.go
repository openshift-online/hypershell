package platformServiceAccounts_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// importProvisioner gives an imported account no client secret, as the
// control plane must (PLAT-PSA-23).
type importProvisioner struct {
	stubProvisioner
	imported []bool
}

func (p *importProvisioner) Provision(ctx context.Context, spec psa.ProvisioningSpec) (*psa.Provisioned, error) {
	p.imported = append(p.imported, spec.Imported)
	provisioned, err := p.stubProvisioner.Provision(ctx, spec)
	if err == nil && spec.Imported {
		provisioned.ClientSecret = ""
	}
	return provisioned, err
}

func importContext(repositoryID string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(rbac.ImportRepositoryMetadataKey, repositoryID))
}

func importReason(err error) (codes.Code, string) {
	st := status.Convert(err)
	for _, detail := range st.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok && info.GetDomain() == psa.ImportErrorDomain {
			return st.Code(), info.GetReason()
		}
	}
	return st.Code(), ""
}

func githubProvider(t *testing.T, session *gorm.DB) string {
	t.Helper()
	var provider ciProviders.CIProvider
	err := session.Where("forge = ?", "github").Take(&provider).Error
	if err == nil {
		return provider.ID
	}
	Expect(errors.Is(err, gorm.ErrRecordNotFound)).To(BeTrue())
	provider = ciProviders.CIProvider{Name: "github-actions", Forge: "github", Issuer: "https://token.actions.githubusercontent.com",
		JwksUrl: "https://token.actions.githubusercontent.com/.well-known/jwks", Audience: "hypershell", IdpAlias: "github-actions"}
	Expect(session.Create(&provider).Error).To(Succeed())
	return provider.ID
}

func repository(t *testing.T, session *gorm.DB, url string) string {
	t.Helper()
	// A Verified Repository is the import holder of its repository, so its import
	// is allowed in both verification modes (PLAT-PSA-28 step 3).
	repo := repositories.Repository{Name: "repo-" + api.NewID(), Url: url, Provider: "github", SecretSourceId: "ss-" + api.NewID(),
		VerificationState: repoverify.StateVerified}
	Expect(session.Create(&repo).Error).To(Succeed())
	return repo.ID
}

func credential(providerID, name, repo string) *pb.PlatformServiceAccountFederatedCredential {
	return &pb.PlatformServiceAccountFederatedCredential{Name: name, CiProviderId: providerID, SubjectRepository: &repo}
}

// Verifies: PLAT-PSA-28.01, PLAT-PSA-28.02, PLAT-PSA-28.03, PLAT-PSA-28.04, PLAT-PSA-28.05, PLAT-PSA-28.06, PLAT-PSA-28.07
func TestImportWritePathOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	provisioner := &importProvisioner{}
	env := w.session
	database := environments.Environment().Database
	w.service = psa.NewService(psa.NewDao(&database.SessionFactory), w.bindings, w.users, provisioner, w.directory,
		db.NewAdvisoryLockFactory(database.SessionFactory), "https://keycloak.example/realms/hypershell")
	handler := psa.NewImportGRPCHandlerForTest(w.service)
	suffix := strings.ToLower(api.NewID())[:8]
	userA := "imp-user-a-" + suffix
	dana := "imp-dana-" + suffix
	w.directory.users = append(w.directory.users, directory.User{Username: userA}, directory.User{Username: dana})
	providerID := githubProvider(t, env())
	r1 := repository(t, env(), "https://github.com/acme-"+suffix+"/app")
	r2 := repository(t, env(), "https://github.com/acme-"+suffix+"/other")
	ctx1, ctx2 := importContext(r1), importContext(r2)
	trusted := "acme-" + suffix + "/app"

	// An import create with an invalid source_path is refused before anything
	// is written (PLAT-DATA-11.09, SEC-RBAC-09.13).
	invalidPath := ".hypershell//fullsend-hosted-psa.yaml"
	_, err := handler.CreatePlatformServiceAccount(ctx1, &pb.CreatePlatformServiceAccountRequest{
		Name: "fullsend-hosted-" + suffix, Owners: []string{userA}, SourcePath: &invalidPath,
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
	})
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "import create with source_path %q: %v", invalidPath, err)
	Expect(provisioner.imported).To(BeEmpty())

	// 28.01: create an imported account.
	sourcePath := ".hypershell/base/platform/fullsend-hosted-psa.yaml"
	created, err := handler.CreatePlatformServiceAccount(ctx1, &pb.CreatePlatformServiceAccountRequest{
		Name: "fullsend-hosted-" + suffix, Owners: []string{userA}, SourcePath: &sourcePath,
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
	})
	Expect(err).NotTo(HaveOccurred())
	account := created.GetPlatformServiceAccount()
	Expect(account.GetRepositoryId()).To(Equal(r1))
	Expect(account.GetOwners()).To(Equal([]string{userA}))
	Expect(account.GetFederatedCredentials()).To(HaveLen(1))
	Expect(account.GetFederatedCredentials()[0].GetSubjectRepository()).To(Equal(trusted))
	Expect(provisioner.imported).To(Equal([]bool{true}))
	var stored psa.PlatformServiceAccount
	Expect(env().Where("id = ?", account.GetId()).Take(&stored).Error).To(Succeed())
	Expect(stored.SecretGeneratedAt).To(BeNil())
	Expect(stored.CreatedByUserID).To(BeNil())
	Expect(account.GetSourcePath()).To(Equal(sourcePath))
	Expect(stored.SourcePath).To(Equal(&sourcePath))

	// 28.02: a credential that trusts another repository.
	_, err = handler.CreatePlatformServiceAccount(ctx1, &pb.CreatePlatformServiceAccountRequest{
		Name: "foreign-" + suffix, Owners: []string{userA},
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", "acme-"+suffix+"/other")},
	})
	code, reason := importReason(err)
	Expect(code).To(Equal(codes.PermissionDenied))
	Expect(reason).To(Equal("foreign_repository"))
	var count int64
	Expect(env().Model(&psa.PlatformServiceAccount{}).Where("name = ?", "foreign-"+suffix).Count(&count).Error).To(Succeed())
	Expect(count).To(BeZero())

	// 28.03: the name of a REST-created account.
	creator := w.human("imp-creator-"+suffix, true)
	rest, problem := w.service.Create(context.Background(), creator, psa.CreateInput{Name: "ci-bot-" + suffix})
	Expect(problem).To(BeNil())
	_, err = handler.CreatePlatformServiceAccount(ctx1, &pb.CreatePlatformServiceAccountRequest{
		Name: "ci-bot-" + suffix, Owners: []string{userA},
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
	})
	code, reason = importReason(err)
	Expect(code).To(Equal(codes.AlreadyExists))
	Expect(reason).To(Equal("name_taken"))

	// 28.06: list and get are scoped to the Repository.
	list, err := handler.ListPlatformServiceAccounts(ctx1, &pb.ListPlatformServiceAccountsRequest{})
	Expect(err).NotTo(HaveOccurred())
	Expect(list.GetItems()).To(HaveLen(1))
	Expect(list.GetItems()[0].GetId()).To(Equal(account.GetId()))
	_, err = handler.GetPlatformServiceAccount(ctx2, &pb.GetPlatformServiceAccountRequest{Id: account.GetId()})
	Expect(status.Code(err)).To(Equal(codes.NotFound))
	_, err = handler.GetPlatformServiceAccount(ctx1, &pb.GetPlatformServiceAccountRequest{Id: rest.Account.ID})
	Expect(status.Code(err)).To(Equal(codes.NotFound))
	_, err = handler.DeletePlatformServiceAccount(ctx1, &pb.DeletePlatformServiceAccountRequest{Id: rest.Account.ID})
	code, reason = importReason(err)
	Expect(code).To(Equal(codes.PermissionDenied))
	Expect(reason).To(Equal("name_taken"))
	_, err = handler.DeletePlatformServiceAccount(ctx1, &pb.DeletePlatformServiceAccountRequest{Id: "missing"})
	Expect(status.Code(err)).To(Equal(codes.NotFound))

	// An unchanged update writes nothing.
	update := &pb.UpdatePlatformServiceAccountRequest{
		Id: account.GetId(), Owners: []string{userA}, SourcePath: &sourcePath,
		FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
	}
	unchanged, err := handler.UpdatePlatformServiceAccount(ctx1, update)
	Expect(err).NotTo(HaveOccurred())
	Expect(unchanged.GetPlatformServiceAccount().GetUpdatedAt().AsTime()).To(Equal(account.GetUpdatedAt().AsTime()))
	_, err = handler.UpdatePlatformServiceAccount(ctx2, update)
	code, reason = importReason(err)
	Expect(code).To(Equal(codes.PermissionDenied))
	Expect(reason).To(Equal("name_taken"))

	// A moved declaration file changes only source_path: it is stored and the
	// generation does not advance; an invalid path is refused and writes nothing
	// (PLAT-DATA-11.09, SEC-RBAC-09.13).
	moved := ".hypershell/moved/fullsend-hosted-psa.yaml"
	generation := stored.Generation
	update.SourcePath = &moved
	relocated, err := handler.UpdatePlatformServiceAccount(ctx1, update)
	Expect(err).NotTo(HaveOccurred())
	Expect(relocated.GetPlatformServiceAccount().GetSourcePath()).To(Equal(moved))
	Expect(env().Where("id = ?", account.GetId()).Take(&stored).Error).To(Succeed())
	Expect(stored.SourcePath).To(Equal(&moved))
	Expect(stored.Generation).To(Equal(generation), "a source-path-only change must not advance generation")
	update.SourcePath = &invalidPath
	_, err = handler.UpdatePlatformServiceAccount(ctx1, update)
	Expect(status.Code(err)).To(Equal(codes.InvalidArgument), "import update with source_path %q: %v", invalidPath, err)
	Expect(env().Where("id = ?", account.GetId()).Take(&stored).Error).To(Succeed())
	Expect(stored.SourcePath).To(Equal(&moved))
	update.SourcePath = &moved

	// 28.04: an update keeps a disabled account disabled.
	disabled, err := handler.DisablePlatformServiceAccount(ctx1, &pb.DisablePlatformServiceAccountRequest{Id: account.GetId()})
	Expect(err).NotTo(HaveOccurred())
	Expect(disabled.GetPlatformServiceAccount().GetStatus()).To(Equal(psa.StatusDisabled))
	description := "hosted runs"
	update.Description = &description
	updated, err := handler.UpdatePlatformServiceAccount(ctx1, update)
	Expect(err).NotTo(HaveOccurred())
	Expect(updated.GetPlatformServiceAccount().GetDescription()).To(Equal(description))
	Expect(updated.GetPlatformServiceAccount().GetStatus()).To(Equal(psa.StatusDisabled))
	Expect(updated.GetPlatformServiceAccount().GetDisabledAt().AsTime()).To(Equal(disabled.GetPlatformServiceAccount().GetDisabledAt().AsTime()))

	// 28.05: a refused prune, then disable.
	Expect(env().Where("id = ?", account.GetId()).Take(&stored).Error).To(Succeed())
	gatewayID := w.gateway("fs-" + suffix)
	Expect(w.bindings.CreateGatewayOwnerBinding(context.Background(), *stored.UserID, gatewayID)).To(Succeed())
	_, err = handler.DeletePlatformServiceAccount(ctx1, &pb.DeletePlatformServiceAccountRequest{Id: account.GetId()})
	code, reason = importReason(err)
	Expect(code).To(Equal(codes.FailedPrecondition))
	Expect(reason).To(Equal("prune_refused"))
	_, err = handler.GetPlatformServiceAccount(ctx1, &pb.GetPlatformServiceAccountRequest{Id: account.GetId()})
	Expect(err).NotTo(HaveOccurred())
	_, err = handler.DisablePlatformServiceAccount(ctx1, &pb.DisablePlatformServiceAccountRequest{Id: account.GetId()})
	Expect(err).NotTo(HaveOccurred())

	// 28.07: an unknown owner creates no user record, not even for a valid owner.
	for _, owners := range [][]string{{"ghost-" + suffix}, {dana, "ghost-" + suffix}} {
		_, err = handler.CreatePlatformServiceAccount(ctx1, &pb.CreatePlatformServiceAccountRequest{
			Name: "ghostly-" + suffix, Owners: owners,
			FederatedCredentials: []*pb.PlatformServiceAccountFederatedCredential{credential(providerID, "main", trusted)},
		})
		code, reason = importReason(err)
		Expect(code).To(Equal(codes.InvalidArgument))
		Expect(reason).To(Equal("invalid_owner"))
		Expect(status.Convert(err).Message()).To(ContainSubstring("ghost-" + suffix))
	}
	Expect(env().Model(&users.User{}).Where("username = ?", dana).Count(&count).Error).To(Succeed())
	Expect(count).To(BeZero())

	// An account that is being deleted (a delete whose cleanup failed) is not
	// updated, so its federated credentials do not come back.
	Expect(env().Model(&psa.PlatformServiceAccount{}).Where("id = ?", account.GetId()).
		Update("status", psa.StatusDeleting).Error).To(Succeed())
	update.FederatedCredentials = append(update.FederatedCredentials, credential(providerID, "release", trusted))
	_, err = handler.UpdatePlatformServiceAccount(ctx1, update)
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition))
	var credentials int64
	Expect(env().Model(&psa.FederatedCredential{}).Where("service_account_id = ?", account.GetId()).
		Count(&credentials).Error).To(Succeed())
	Expect(credentials).To(Equal(int64(1)))
}
