package gateways_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/golang-jwt/jwt/v4"
	. "github.com/onsi/gomega"
	"gopkg.in/resty.v1"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

func TestGatewayGet(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	_, _, err := client.DefaultAPI.GetGateway(context.Background(), "foo").Execute()
	Expect(err).To(HaveOccurred(), "Expected 401 but got nil error")

	_, resp, err := client.DefaultAPI.GetGateway(ctx, "foo").Execute()
	Expect(err).To(HaveOccurred(), "Expected 404")
	Expect(resp.StatusCode).To(Equal(http.StatusNotFound))

	gatewayModel, err := newGateway(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	gatewayOutput, resp, err := client.DefaultAPI.GetGateway(ctx, gatewayModel.ID).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))

	Expect(*gatewayOutput.Id).To(Equal(gatewayModel.ID), "found object does not match test object")
	Expect(*gatewayOutput.Kind).To(Equal("Gateway"))
	Expect(*gatewayOutput.Href).To(Equal(fmt.Sprintf("/api/hypershell/v1/gateways/%s", gatewayModel.ID)))
	Expect(*gatewayOutput.CreatedAt).To(BeTemporally("~", gatewayModel.CreatedAt))
	Expect(*gatewayOutput.UpdatedAt).To(BeTemporally("~", gatewayModel.UpdatedAt))
	Expect(gatewayOutput.GetGatewayVersion()).To(Equal("0.0.109"))
}

func TestGatewayGetIncludesCreatedBy(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayModel, err := newGateway(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	envServices := &environments.Environment().Services
	userService := users.Service(envServices)
	bindingService := roleBindings.Service(envServices)
	creatorName := "gateway-detail-creator"
	userID, createErr := userService.UpsertByUsername(context.Background(), creatorName, nil, nil)
	Expect(createErr).NotTo(HaveOccurred())
	Expect(bindingService.CreateGatewayOwnerBinding(context.Background(), userID, gatewayModel.ID)).To(Succeed())

	gatewayOutput, resp, err := client.DefaultAPI.GetGateway(ctx, gatewayModel.ID).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(gatewayOutput.GetCreatedBy()).To(Equal(creatorName))
}

// Verifies: PLAT-DATA-02.02
func TestGatewayPost(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	clusterID := registerTestCluster(t)
	// A user create carries only the user-writable allowlist: name + placement/cluster_id
	// (PLAT-DATA-23). Platform-managed fields are not part of the create contract.
	gatewayInput := openapi.GatewayCreateRequest{Name: "test-name", ClusterId: openapi.PtrString(clusterID)}

	gatewayOutput, resp, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(gatewayInput).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error posting object:  %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(*gatewayOutput.Id).NotTo(BeEmpty(), "Expected ID assigned on creation")
	Expect(*gatewayOutput.Kind).To(Equal("Gateway"))
	Expect(*gatewayOutput.Href).To(Equal(fmt.Sprintf("/api/hypershell/v1/gateways/%s", *gatewayOutput.Id)))
	Expect(gatewayOutput.ClusterId).To(Equal(clusterID))
	Expect(gatewayOutput.Namespace).To(MatchRegexp(`^openshell-[0-9a-f]{16}$`))
	// The platform-managed fields are control-plane-only and unset on a bare create.
	Expect(gatewayOutput.GetImage()).To(BeEmpty())
	Expect(gatewayOutput.GetExternalDns()).To(BeEmpty())

	jwtToken := ctx.Value(openapi.ContextAccessToken)
	restyResp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwtToken)).
		SetBody(`{ this is invalid }`).
		Post(h.RestURL("/gateways"))

	Expect(err).NotTo(HaveOccurred())
	Expect(restyResp.StatusCode()).To(Equal(http.StatusBadRequest))
}

// Verifies: PLAT-DATA-02.02
func TestGatewayPostMinimalFields(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	clusterID := registerTestCluster(t)
	gatewayInput := managedGatewayCreateRequest("local-gateway")

	gatewayOutput, resp, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(gatewayInput).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error posting gateway with minimal fields: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(gatewayOutput.ClusterId).To(Equal(clusterID))
	Expect(gatewayOutput.Namespace).To(MatchRegexp(`^openshell-[0-9a-f]{16}$`))
}

// Gateway creation takes exactly one of cluster_id (pinned) or placement
// (late-bound). Supplying BOTH is rejected (data-model.spec.md, "Gateway Placement
// and Late Binding"). The pinned-only and placement-only shapes are accepted; see
// TestGatewayPostAcceptsPinnedClusterID and TestGatewayPostLateBindsWhenNoClusterMatches.
func TestGatewayPostRejectsDirectClusterID(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	registerTestCluster(t)
	jwToken := ctx.Value(openapi.ContextAccessToken)
	resp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwToken)).
		SetBody(`{"name":"direct-cluster","placement":{"selector":["network/public","provider/aws"]},"cluster_id":"legacy-cluster"}`).
		Post(h.RestURL("/gateways"))
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode()).To(Equal(http.StatusBadRequest))
	Expect(string(resp.Body())).To(ContainSubstring("cluster_id"))
	expectNoGatewayNamed(ctx, client, "direct-cluster")
}

// The REST PATCH contract exposes only name (PLAT-DATA-23): cluster_id and every
// platform-managed field are no longer user-writable on update. A rename is accepted and
// leaves the control-plane-managed fields untouched.
func TestGatewayPatchRenameOnly(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	registerTestCluster(t)
	created, _, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(managedGatewayCreateRequest("patch-rename")).Execute()
	Expect(err).NotTo(HaveOccurred())

	patched, resp, err := client.DefaultAPI.UpdateGateway(ctx, *created.Id).GatewayPatchRequest(openapi.GatewayPatchRequest{
		Name: openapi.PtrString("renamed-gateway"),
	}).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(patched.Name).To(Equal("renamed-gateway"))
	Expect(patched.ClusterId).To(Equal(created.ClusterId))
}

// A user PATCH that carries a control-plane-only field (for example phase) is rejected
// at the REST boundary with 400 naming the field, rather than being silently dropped and
// returning 200. GatewayPatchRequest has no required property, so the OpenAPI generator
// emits no strict decoder for it; the plugin's strict PATCH decode supplies the
// rejection, matching the strict create contract (PLAT-DATA-23, SEC-RBAC-18).
func TestGatewayPatchRejectsLockedField(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	registerTestCluster(t)
	created, _, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(managedGatewayCreateRequest("patch-locked")).Execute()
	Expect(err).NotTo(HaveOccurred())

	jwToken := ctx.Value(openapi.ContextAccessToken)
	resp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwToken)).
		SetBody(`{"name":"patch-locked","phase":"Running"}`).
		Patch(h.RestURL("/gateways/" + *created.Id))
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode()).To(Equal(http.StatusBadRequest))
	Expect(string(resp.Body())).To(ContainSubstring("phase"))

	// The stored phase is unchanged by the rejected write.
	after, _, err := client.DefaultAPI.GetGateway(ctx, *created.Id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(after.GetPhase()).To(Equal(created.GetPhase()))
}

func expectNoGatewayNamed(ctx context.Context, client *openapi.APIClient, name string) {
	list, _, err := client.DefaultAPI.ListGateways(ctx).Search(fmt.Sprintf("name = '%s'", name)).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(BeEmpty(), "no gateway named %s may be created", name)
}

func TestGatewayPostWithoutRouteRemainsUnrouted(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	registerTestCluster(t)
	gatewayInput := managedGatewayCreateRequest("route-default-test")

	gatewayOutput, resp, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(gatewayInput).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(gatewayOutput.GetRoute()).To(BeEmpty())
}

func TestGatewayPatch(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayModel, err := newGateway(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	gatewayOutput, resp, err := client.DefaultAPI.UpdateGateway(ctx, gatewayModel.ID).GatewayPatchRequest(openapi.GatewayPatchRequest{}).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error posting object:  %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(*gatewayOutput.Id).To(Equal(gatewayModel.ID))
	Expect(*gatewayOutput.CreatedAt).To(BeTemporally("~", gatewayModel.CreatedAt))
	Expect(*gatewayOutput.Kind).To(Equal("Gateway"))
	Expect(*gatewayOutput.Href).To(Equal(fmt.Sprintf("/api/hypershell/v1/gateways/%s", *gatewayOutput.Id)))

	jwtToken := ctx.Value(openapi.ContextAccessToken)
	restyResp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwtToken)).
		SetBody(`{ this is invalid }`).
		Patch(h.RestURL("/gateways/foo"))

	Expect(err).NotTo(HaveOccurred())
	Expect(restyResp.StatusCode()).To(Equal(http.StatusBadRequest))
}

func TestGatewayDelete(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gatewayModel, err := newGateway(h.NewID())
	Expect(err).NotTo(HaveOccurred())

	resp, err := client.DefaultAPI.DeleteGateway(ctx, gatewayModel.ID).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusNoContent))

	_, resp, err = client.DefaultAPI.GetGateway(ctx, gatewayModel.ID).Execute()
	Expect(err).To(HaveOccurred(), "Expected deleted gateway to return 404")
	Expect(resp.StatusCode).To(Equal(http.StatusNotFound))
}

func TestGatewayPaging(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	_, err := newGatewayList("Bronto", 20)
	Expect(err).NotTo(HaveOccurred())

	list, _, err := client.DefaultAPI.ListGateways(ctx).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gateway list: %v", err)
	Expect(len(list.Items)).To(Equal(20))
	Expect(list.GetSize()).To(Equal(int32(20)))
	Expect(list.GetTotal()).To(Equal(int32(20)))
	Expect(list.GetPage()).To(Equal(int32(1)))

	list, _, err = client.DefaultAPI.ListGateways(ctx).Page(2).Size(5).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gateway list: %v", err)
	Expect(len(list.Items)).To(Equal(5))
	Expect(list.GetSize()).To(Equal(int32(5)))
	Expect(list.GetTotal()).To(Equal(int32(20)))
	Expect(list.GetPage()).To(Equal(int32(2)))
}

func TestGatewayPagingSortedByCreator(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gateways, err := newGatewayList("creator-sort", 2)
	Expect(err).NotTo(HaveOccurred())

	envServices := &environments.Environment().Services
	userService := users.Service(envServices)
	bindingService := roleBindings.Service(envServices)
	creatorNames := []string{"zulu-creator", "alpha-creator"}
	for i, creatorName := range creatorNames {
		userID, createErr := userService.UpsertByUsername(context.Background(), creatorName, nil, nil)
		Expect(createErr).NotTo(HaveOccurred())
		Expect(bindingService.CreateGatewayOwnerBinding(context.Background(), userID, gateways[i].ID)).To(Succeed())
	}

	search := fmt.Sprintf("id in ('%s', '%s')", gateways[0].ID, gateways[1].ID)
	list, _, err := client.DefaultAPI.ListGateways(ctx).
		Search(search).
		OrderBy("created_by asc").
		Execute()
	Expect(err).NotTo(HaveOccurred(), "Error sorting gateway list by creator: %v", err)
	Expect(list.Items).To(HaveLen(2))
	Expect(list.Items[0].GetCreatedBy()).To(Equal("alpha-creator"))
	Expect(list.Items[1].GetCreatedBy()).To(Equal("zulu-creator"))
}

func TestGatewayListSearchCreatedByForPlatformAdmin(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	claims := jwt.MapClaims{
		"realm_access": map[string]interface{}{
			"roles": []interface{}{"platform:admin"},
		},
	}
	token := h.CreateJWTStringWithClaims(account, claims)
	adminCtx := context.WithValue(
		context.Background(),
		openapi.ContextAccessToken,
		token,
	)

	gateways, err := newGatewayList("creator-search", 2)
	Expect(err).NotTo(HaveOccurred())

	envServices := &environments.Environment().Services
	userService := users.Service(envServices)
	bindingService := roleBindings.Service(envServices)
	creatorNames := []string{"alpha-creator", "zulu-creator"}
	for i, creatorName := range creatorNames {
		userID, createErr := userService.UpsertByUsername(context.Background(), creatorName, nil, nil)
		Expect(createErr).NotTo(HaveOccurred())
		Expect(bindingService.CreateGatewayOwnerBinding(context.Background(), userID, gateways[i].ID)).To(Succeed())
	}

	search := "gateway_creators.username ilike '%alpha-creator%'"
	list, _, err := client.DefaultAPI.ListGateways(adminCtx).
		Search(search).
		Execute()
	Expect(err).NotTo(HaveOccurred(), "Error searching gateway list by creator: %v", err)
	Expect(list.Items).To(HaveLen(1))
	Expect(list.Items[0].GetCreatedBy()).To(Equal("alpha-creator"))

}

func TestGatewayListSearch(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gateways, err := newGatewayList("bronto", 20)
	Expect(err).NotTo(HaveOccurred())

	search := fmt.Sprintf("id in ('%s')", gateways[0].ID)
	list, _, err := client.DefaultAPI.ListGateways(ctx).Search(search).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gateway list: %v", err)
	Expect(len(list.Items)).To(Equal(1))
	Expect(list.GetTotal()).To(Equal(int32(1)))
	Expect(*list.Items[0].Id).To(Equal(gateways[0].ID))
}

// TestGatewayListDefaultsToNewestFirst asserts WEB-ARCH-02/WEB-API-01: with no
// explicit sort the list is ordered by creation time descending (newest first),
// applied before pagination across the whole result set.
func TestGatewayListDefaultsToNewestFirst(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	_, err := newGatewayList("newest-first", 5)
	Expect(err).NotTo(HaveOccurred())

	list, _, err := client.DefaultAPI.ListGateways(ctx).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error getting gateway list: %v", err)
	Expect(list.Items).To(HaveLen(5))
	for i := 0; i+1 < len(list.Items); i++ {
		current := list.Items[i].GetCreatedAt()
		next := list.Items[i+1].GetCreatedAt()
		Expect(current.Before(next)).To(BeFalse(),
			"gateways should default to newest-first ordering by creation time")
	}
}

// TestGatewayListCreatedSortOrdersSameDayBySecond asserts WEB-GLIS-02.11: the
// Created sort orders gateways by the full created_at timestamp on the server,
// so gateways created on the same day appear in creation order, down to the
// second, in both directions. Gateways with equal created_at values keep the
// stable gateway id order in both directions (WEB-ARCH-02).
func TestGatewayListCreatedSortOrdersSameDayBySecond(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	createdAt := map[string]string{
		"gw-early": "2026-12-16T09:00:00Z",
		"gw-next":  "2026-12-16T09:00:05Z",
		"gw-tie-1": "2026-12-16T12:00:00Z",
		"gw-tie-2": "2026-12-16T12:00:00Z",
		"gw-late":  "2026-12-16T15:30:00Z",
	}
	// Insert in an order that differs from the creation times, then pin each
	// created_at so the result does not depend on how fast the test runs.
	sessionFactory := environments.Environment().Database.SessionFactory
	nameByID := map[string]string{}
	for _, name := range []string{"gw-late", "gw-tie-1", "gw-early", "gw-tie-2", "gw-next"} {
		gw, err := newGateway(name)
		Expect(err).NotTo(HaveOccurred())
		Expect(sessionFactory.New(context.Background()).Exec(
			`UPDATE gateways SET created_at = ? WHERE id = ?`, createdAt[name], gw.ID,
		).Error).To(Succeed())
		nameByID[gw.ID] = name
	}

	listOrder := func(orderBy string) []string {
		list, _, err := client.DefaultAPI.ListGateways(ctx).OrderBy(orderBy).Execute()
		Expect(err).NotTo(HaveOccurred(), "Error listing gateways by %q: %v", orderBy, err)
		names := make([]string, 0, len(list.Items))
		for _, item := range list.Items {
			names = append(names, nameByID[item.GetId()])
		}
		return names
	}

	ascending := listOrder("created_at asc")
	descending := listOrder("created_at desc")
	Expect(ascending).To(HaveLen(5))
	Expect(descending).To(HaveLen(5))

	// Distinct timestamps on the same day follow the creation time, to the
	// second, in both directions.
	Expect(ascending[0:2]).To(Equal([]string{"gw-early", "gw-next"}))
	Expect(ascending[4]).To(Equal("gw-late"))
	Expect(descending[0]).To(Equal("gw-late"))
	Expect(descending[3:5]).To(Equal([]string{"gw-next", "gw-early"}))

	// Equal timestamps sit together and keep the same id order in both
	// directions; the database collation decides that id order.
	Expect(ascending[2:4]).To(ConsistOf("gw-tie-1", "gw-tie-2"))
	Expect(descending[1:3]).To(Equal(ascending[2:4]))
}

// TestGatewayListOnlyMineFilter asserts WEB-UIEX-07/WEB-API-01: the response
// advertises whether the authorized list contains a gateway the caller does not
// own (so a console can decide whether to show the toggle), and the `mine`
// ownership filter is plumbed through to the server and applied before
// pagination. This integration binary does not provision a caller identity, so
// the request runs on the platform-admin (non-scoped) path with no owned
// gateways; it exercises the admin existence-flag branch and the filter
// plumbing. The scoped-caller flag and the positive "returns my gateways" case
// are covered by the handler logic and the RBAC-aware suites.
func TestGatewayListOnlyMineFilter(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	gateways, err := newGatewayList("only-mine", 2)
	Expect(err).NotTo(HaveOccurred())

	envServices := &environments.Environment().Services
	userService := users.Service(envServices)
	bindingService := roleBindings.Service(envServices)

	otherID, createErr := userService.UpsertByUsername(context.Background(), "only-mine-other-owner", nil, nil)
	Expect(createErr).NotTo(HaveOccurred())
	for _, gw := range gateways {
		Expect(bindingService.CreateGatewayOwnerBinding(context.Background(), otherID, gw.ID)).To(Succeed())
	}

	// Every gateway is owned by another user, so the existence flag is true.
	all, _, err := client.DefaultAPI.ListGateways(ctx).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error listing gateways: %v", err)
	Expect(all.GetTotal()).To(Equal(int32(2)))
	Expect(all.GetHasOtherOwnedGateways()).To(BeTrue())

	// The caller owns none of them, so the ownership filter returns an empty set
	// with an accurate total.
	mine, _, err := client.DefaultAPI.ListGateways(ctx).Mine(true).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error listing owned gateways: %v", err)
	Expect(mine.Items).To(HaveLen(0))
	Expect(mine.GetTotal()).To(Equal(int32(0)))
}
