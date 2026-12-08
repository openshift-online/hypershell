package authz_test

import (
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// Verifies: GTW-ACC-17.02, GTW-ACC-17.06
// The automation workspace collection lives on the access facade, so it keeps the
// facade's authorization boundary: a caller with no binding on the gateway never
// reaches it (404, existence not disclosed), and a caller with a binding but no
// workspace creator grant is refused (403).
func TestAutomationWorkspaceCollectionKeepsTheAccessFacadeBoundary(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	RegisterTestingT(t)
	cluster := registerSpoke(t, h, client)
	owner := newPrincipal(t, h, "ws-owner-"+strings.ToLower(api.NewID()), realmRoles("gateway:creator"))
	plain := newPrincipal(t, h, "ws-plain-"+strings.ToLower(api.NewID()), nil)
	gw := createGateway(t, client, owner, cluster.clusterID)

	// The owner's own grant exists (the creator), so the collection is readable
	// and reports no workspace creator flag.
	access, httpResp, err := client.DefaultAPI.ListGatewayAccess(owner.rest, gw.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "owner access list: HTTP %d %s", statusOf(httpResp), test.APIErrorReason(err))
	Expect(access.Items).NotTo(BeEmpty())
	for _, item := range access.Items {
		Expect(item.WorkspaceCreator).To(BeFalse(), "an owner row never carries the workspace creator flag")
	}

	list, httpResp, err := client.DefaultAPI.ListOwnedWorkspaces(owner.rest, gw.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "owner owned-workspace list: HTTP %d %s", statusOf(httpResp), test.APIErrorReason(err))
	Expect(list.Items).To(BeEmpty())

	_, httpResp, err = client.DefaultAPI.GetOwnedWorkspace(owner.rest, gw.GetId(), "oce-team-a").Execute()
	Expect(err).To(HaveOccurred(), "an unknown workspace must not be returned")
	Expect(statusOf(httpResp)).To(Equal(http.StatusNotFound))

	create := openapi.NewGatewayOwnedWorkspaceCreateRequest("oce-team-a")
	_, httpResp, err = client.DefaultAPI.CreateOwnedWorkspace(owner.rest, gw.GetId()).GatewayOwnedWorkspaceCreateRequest(*create).Execute()
	Expect(err).To(HaveOccurred(), "a gateway owner without the workspace creator grant must not create workspaces")
	Expect(statusOf(httpResp)).To(Equal(http.StatusForbidden))

	// A caller with no binding on the gateway cannot see the collection at all.
	_, httpResp, err = client.DefaultAPI.ListOwnedWorkspaces(plain.rest, gw.GetId()).Execute()
	Expect(err).To(HaveOccurred())
	Expect(statusOf(httpResp)).To(Equal(http.StatusNotFound))
	_, httpResp, err = client.DefaultAPI.CreateOwnedWorkspace(plain.rest, gw.GetId()).GatewayOwnedWorkspaceCreateRequest(*create).Execute()
	Expect(err).To(HaveOccurred())
	Expect(statusOf(httpResp)).To(Equal(http.StatusNotFound))
	_, httpResp, err = client.DefaultAPI.GetOwnedWorkspace(plain.rest, gw.GetId(), "oce-team-a").Execute()
	Expect(err).To(HaveOccurred())
	Expect(statusOf(httpResp)).To(Equal(http.StatusNotFound))

	// A name outside the workspace grammar is rejected before any gateway call.
	invalid := openapi.NewGatewayOwnedWorkspaceCreateRequest("Not Allowed")
	_, httpResp, err = client.DefaultAPI.CreateOwnedWorkspace(owner.rest, gw.GetId()).GatewayOwnedWorkspaceCreateRequest(*invalid).Execute()
	Expect(err).To(HaveOccurred())
	Expect(statusOf(httpResp)).To(BeElementOf(http.StatusBadRequest, http.StatusForbidden))
}
