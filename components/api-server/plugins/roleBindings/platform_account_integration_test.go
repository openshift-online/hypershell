package roleBindings_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// platformAdminREST returns a REST context whose token carries the
// platform:admin realm role, and the caller's local user id.
func platformAdminREST(h *test.Helper, username string) (context.Context, string) {
	account := h.NewAccount(username, username, "")
	token := h.CreateJWTStringWithClaims(account, jwt.MapClaims{
		"realm_access": map[string]interface{}{"roles": []interface{}{roles.RolePlatformAdmin}},
	})
	userService := users.Service(&environments.Environment().Services)
	id, err := userService.UpsertByUsername(context.Background(), strings.ToLower(account.Username), nil, nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(roleBindings.Service(&environments.Environment().Services).
		SyncJWTRoles(context.Background(), id, []string{roles.RolePlatformAdmin})).To(Succeed())
	return context.WithValue(context.Background(), openapi.ContextAccessToken, token), id
}

func accountUser(username string) string {
	id, err := users.Service(&environments.Environment().Services).
		UpsertByUsername(context.Background(), rbac.PlatformServiceAccountUsernamePrefix+username, nil, nil)
	Expect(err).NotTo(HaveOccurred())
	return id
}

func roleID(name string) string {
	role, err := roles.Service(&environments.Environment().Services).GetByName(context.Background(), name)
	Expect(err).NotTo(HaveOccurred())
	return role.ID
}

// A platform:admin caller cannot grant a global role to the account user of a
// PlatformServiceAccount through the RoleBinding API. platform:admin itself is
// refused by the Keycloak-owned-role rule; the API-assignable global roles
// reach the account guard. Every case answers 403.
func TestPlatformServiceAccountGlobalGrantRefused(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	adminCtx, _ := platformAdminREST(h, "psa-guard-admin")
	targetID := accountUser("guard-target")

	for _, roleName := range []string{roles.RolePlatformAdmin, roles.RoleCIFederationAdmin, roles.RolePlatformPolicyAdmin} {
		t.Run(roleName, func(t *testing.T) {
			_, resp, err := client.DefaultAPI.CreateRoleBinding(adminCtx).RoleBinding(openapi.RoleBinding{
				RoleId: roleID(roleName),
				Scope:  "global",
				UserId: &targetID,
			}).Execute()
			Expect(err).To(HaveOccurred())
			Expect(resp).NotTo(BeNil())
			Expect(resp.StatusCode).To(Equal(http.StatusForbidden))
		})
	}

	bindings, err := roleBindings.Service(&environments.Environment().Services).FindBindingsByUserID(context.Background(), targetID)
	Expect(err).NotTo(HaveOccurred())
	Expect(bindings).To(BeEmpty(), "no global binding may be written for the account user")
}

// Verifies: PLAT-PSA-02.03
func TestPlatformServiceAccountPlatformAdminGrantRefused(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	adminCtx, _ := platformAdminREST(h, "psa-0203-admin")
	targetID := accountUser("fleet-bot")

	_, resp, err := client.DefaultAPI.CreateRoleBinding(adminCtx).RoleBinding(openapi.RoleBinding{
		RoleId: roleID(roles.RolePlatformAdmin),
		Scope:  "global",
		UserId: &targetID,
	}).Execute()
	Expect(err).To(HaveOccurred())
	Expect(resp).NotTo(BeNil())
	Expect(resp.StatusCode).To(Equal(http.StatusForbidden))
}

// The same API-assignable global role still goes to an ordinary user, and a
// gateway owner can still give an account user a per-gateway role, so the
// guard refuses only what PLAT-PSA-02 forbids.
func TestPlatformServiceAccountGuardDoesNotOverBlock(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	adminCtx, adminID := platformAdminREST(h, "psa-guard-owner")
	userService := users.Service(&environments.Environment().Services)

	humanID, err := userService.UpsertByUsername(context.Background(), "psa-guard-human", nil, nil)
	Expect(err).NotTo(HaveOccurred())
	_, resp, createErr := client.DefaultAPI.CreateRoleBinding(adminCtx).RoleBinding(openapi.RoleBinding{
		RoleId: roleID(roles.RoleCIFederationAdmin),
		Scope:  "global",
		UserId: &humanID,
	}).Execute()
	Expect(createErr).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))

	gatewayID := "gw-psa-guard"
	Expect(roleBindings.Service(&environments.Environment().Services).
		CreateGatewayOwnerBinding(context.Background(), adminID, gatewayID)).To(Succeed())
	targetID := accountUser("guard-gateway")
	created, resp, createErr := client.DefaultAPI.CreateRoleBinding(adminCtx).RoleBinding(openapi.RoleBinding{
		RoleId:    roleID(roles.RoleGatewayViewer),
		Scope:     "gateway",
		UserId:    &targetID,
		GatewayId: &gatewayID,
	}).Execute()
	Expect(createErr).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(*created.UserId).To(Equal(targetID))
}

// A token for an account that carries a global role beyond gateway:creator
// (for example a realm role added to its Keycloak client by hand) must not
// become a binding. gateway:creator is kept.
func TestSyncJWTRolesKeepsOnlyGatewayCreatorForAccount(t *testing.T) {
	test.RegisterIntegration(t)
	rbService := roleBindings.Service(&environments.Environment().Services)
	targetID := accountUser("sync-target")

	Expect(rbService.SyncJWTRoles(context.Background(), targetID,
		[]string{roles.RoleGatewayCreator, roles.RolePlatformAdmin})).To(Succeed())

	bindings, err := rbService.FindBindingsByUserID(context.Background(), targetID)
	Expect(err).NotTo(HaveOccurred())
	names := []string{}
	for _, b := range bindings {
		names = append(names, b.RoleName)
	}
	Expect(names).To(ConsistOf(roles.RoleGatewayCreator))
}
