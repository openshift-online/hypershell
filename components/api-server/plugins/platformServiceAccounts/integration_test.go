package platformServiceAccounts_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"gorm.io/gorm"
)

// stubProvisioner stands in for the control plane. Everything else in these
// tests is real: the migration, the SQL, the user and role-binding services.
type stubProvisioner struct{ deleted []string }

func (p *stubProvisioner) Configured() bool { return true }

func (p *stubProvisioner) Provision(_ context.Context, spec psa.ProvisioningSpec) (*psa.Provisioned, error) {
	return &psa.Provisioned{
		ClientUUID: "uuid-" + spec.ServiceAccountID, ClientID: spec.ClientID, ClientSecret: "one-time-secret",
		Subject: "subject-" + spec.ServiceAccountID, Username: "service-account-" + strings.ToLower(spec.ClientID),
	}, nil
}

func (p *stubProvisioner) RegenerateSecret(context.Context, string, string) (string, error) {
	return "second-secret", nil
}

func (p *stubProvisioner) SetEnabled(context.Context, string, string, bool) error { return nil }

func (p *stubProvisioner) Delete(_ context.Context, _, serviceAccountID string) error {
	p.deleted = append(p.deleted, serviceAccountID)
	return nil
}

type world struct {
	service     psa.Service
	provisioner *stubProvisioner
	directory   *realmDirectory
	bindings    roleBindings.RoleBindingService
	users       users.UserService
	session     func() *gorm.DB
}

func newWorld(t *testing.T) *world {
	t.Helper()
	test.RegisterIntegration(t)
	env := environments.Environment()
	w := &world{
		provisioner: &stubProvisioner{},
		directory:   &realmDirectory{},
		bindings:    roleBindings.Service(&env.Services),
		users:       users.Service(&env.Services),
		session:     func() *gorm.DB { return env.Database.SessionFactory.New(context.Background()) },
	}
	w.service = psa.NewService(psa.NewDao(&env.Database.SessionFactory), w.bindings, w.users, w.provisioner, w.directory,
		db.NewAdvisoryLockFactory(env.Database.SessionFactory), "https://keycloak.example/realms/hypershell")
	return w
}

// human creates a user and, when creator is true, gives it gateway:creator the
// way a login does.
func (w *world) human(username string, creator bool) string {
	userID, err := w.users.UpsertByUsername(context.Background(), username, nil, nil)
	Expect(err).NotTo(HaveOccurred())
	if creator {
		Expect(w.bindings.SyncJWTRoles(context.Background(), userID, []string{roles.RoleGatewayCreator})).To(Succeed())
	}
	return userID
}

func (w *world) gateway(name string) string {
	mode := "managed"
	gateway := &gateways.Gateway{Name: name, WorkspaceMode: &mode}
	Expect(w.session().Create(gateway).Error).NotTo(HaveOccurred())
	return gateway.ID
}

func TestPlatformServiceAccountLifecycleOnTheRealDatabase(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	dana := w.human("psa-dana", true)
	lee := w.human("psa-lee", true)

	costCenter := "cc-1042"
	created, problem := w.service.Create(ctx, dana, psa.CreateInput{Name: "fleet-bot", CostCenter: &costCenter})
	Expect(problem).To(BeNil())
	account := created.Account
	Expect(created.Credential.ClientSecret).To(Equal("one-time-secret"))
	Expect(account.Status).To(Equal(psa.StatusReady))
	Expect(account.UserID).NotTo(BeNil())

	// The account user is a real users row named after the Keycloak
	// service-account username, so a token with that preferred_username maps
	// to it on its first request.
	accountUser, svcErr := w.users.Get(ctx, *account.UserID)
	Expect(svcErr).To(BeNil())
	Expect(accountUser.Username).To(Equal("service-account-" + strings.ToLower(account.KeycloakClientID)))

	// No column of the stored row holds the secret.
	var row map[string]any
	Expect(w.session().Table("platform_service_accounts").Where("id = ?", account.ID).Take(&row).Error).NotTo(HaveOccurred())
	for column, value := range row {
		Expect(value).NotTo(Equal("one-time-secret"), "column %s holds the client secret", column)
	}

	// Visibility is filtered in SQL, before totals.
	items, total, problem := w.service.List(ctx, dana, psa.ListOptions{Page: 1, Size: 20, CostCenter: "cc-1042"})
	Expect(problem).To(BeNil())
	Expect(total).To(Equal(int64(1)))
	Expect(items).To(HaveLen(1))
	items, total, problem = w.service.List(ctx, lee, psa.ListOptions{Page: 1, Size: 20})
	Expect(problem).To(BeNil())
	Expect(total).To(Equal(int64(0)))
	Expect(items).To(BeEmpty())
	items, _, problem = w.service.List(ctx, *account.UserID, psa.ListOptions{Page: 1, Size: 20})
	Expect(problem).To(BeNil())
	Expect(items).To(HaveLen(1), "the account sees its own record")

	// A second live account cannot take the name, in any letter case.
	_, problem = w.service.Create(ctx, lee, psa.CreateInput{Name: "FLEET-BOT"})
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusConflict))

	// Owners: the last one cannot be removed.
	problem = w.service.RemoveOwner(ctx, dana, account.ID, dana)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Code).To(Equal("service_account_last_owner"))
	_, problem = w.service.AddOwner(ctx, dana, account.ID, lee)
	Expect(problem).To(BeNil())
	_, problem = w.service.AddOwner(ctx, dana, account.ID, lee)
	Expect(problem).To(BeNil(), "adding an owner twice is idempotent")
	owners, problem := w.service.Owners(ctx, dana, account.ID)
	Expect(problem).To(BeNil())
	Expect(owners).To(HaveLen(2))
	Expect(w.service.RemoveOwner(ctx, dana, account.ID, dana)).To(BeNil())
	_, problem = w.service.Get(ctx, dana, account.ID)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusNotFound))

	// The account solely owns gw-auto, so it cannot be deleted.
	gatewayID := w.gateway("gw-auto")
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, *account.UserID, gatewayID)).To(Succeed())
	_, _, problem = w.service.Delete(ctx, lee, account.ID)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Code).To(Equal("service_account_sole_gateway_owner"))
	// lee cannot access gw-auto, so the refusal only counts it (PLAT-PSA-13).
	Expect(problem.Message).NotTo(ContainSubstring(gatewayID))
	Expect(problem.Fields).To(HaveKeyWithValue("gateway_ids", []string{}))
	Expect(problem.Fields).To(HaveKeyWithValue("hidden_count", int64(1)))

	// A viewer on the gateway is not an owner, so the delete stays refused.
	_, svcErr = w.bindings.SetGatewayRole(ctx, dana, gatewayID, roles.RoleGatewayViewer)
	Expect(svcErr).To(BeNil())
	_, _, problem = w.service.Delete(ctx, lee, account.ID)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Code).To(Equal("service_account_sole_gateway_owner"))

	// Once a person co-owns the gateway, the delete goes through.
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, lee, gatewayID)).To(Succeed())
	_, complete, problem := w.service.Delete(ctx, lee, account.ID)
	Expect(problem).To(BeNil())
	Expect(complete).To(BeTrue())
	Expect(w.provisioner.deleted).To(Equal([]string{account.ID}))

	remaining, svcErr := w.bindings.FindByUserID(ctx, *account.UserID)
	Expect(svcErr).To(BeNil())
	Expect(remaining).To(BeEmpty(), "the account user keeps no RoleBinding")
	_, problem = w.service.Get(ctx, lee, account.ID)
	Expect(problem).NotTo(BeNil())
	Expect(problem.Status).To(Equal(http.StatusNotFound))
	_, svcErr = w.users.Get(ctx, *account.UserID)
	Expect(svcErr).To(BeNil(), "the account user record is kept for audit and past billing")

	// The name is free again after the delete.
	_, problem = w.service.Create(ctx, lee, psa.CreateInput{Name: "fleet-bot"})
	Expect(problem).To(BeNil())
}

func TestPlatformServiceAccountRoutesAreRegisteredAndGated(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	base := client.GetConfig().Servers[0].URL

	// status sends one request and returns only its status code.
	status := func(method, path, body string) int {
		request, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		Expect(err).NotTo(HaveOccurred())
		token, ok := ctx.Value(openapi.ContextAccessToken).(string)
		Expect(ok).To(BeTrue(), "the test context carries no access token")
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Body.Close()).To(Succeed())
		return response.StatusCode
	}

	Expect(status(http.MethodGet, "/api/hypershell/v1/platform_service_accounts", "")).To(Equal(http.StatusOK))

	// No provisioner is configured in the test server, so a create is refused
	// before any record is stored.
	Expect(status(http.MethodPost, "/api/hypershell/v1/platform_service_accounts", `{"name":"fleet-bot"}`)).
		To(BeElementOf(http.StatusForbidden, http.StatusServiceUnavailable))

	Expect(status(http.MethodGet, "/api/hypershell/v1/platform_service_accounts/does-not-exist", "")).To(Equal(http.StatusNotFound))
	Expect(status(http.MethodGet, "/api/hypershell/v1/platform_service_accounts/does-not-exist/gateways", "")).To(Equal(http.StatusNotFound))
	// The owner directory search and add-by-username routes exist and check
	// visibility before anything else (PLAT-PSA-21, PLAT-PSA-22).
	Expect(status(http.MethodGet, "/api/hypershell/v1/platform_service_accounts/does-not-exist/owners/directory?search=da", "")).To(Equal(http.StatusNotFound))
	Expect(status(http.MethodPost, "/api/hypershell/v1/platform_service_accounts/does-not-exist/owners", `{"username":"dana"}`)).To(Equal(http.StatusNotFound))
	Expect(status(http.MethodPost, "/api/hypershell/v1/platform_service_accounts/does-not-exist/owners", `{"username":"dana","extra":true}`)).To(Equal(http.StatusBadRequest))
}
