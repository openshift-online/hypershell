package authz_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// Verifies: SEC-RBAC-37
// A caller holding only dashboard:viewer (JWT-synced on first request) reads
// the whole fleet's gateways, any gateway's access grants, and ManagedClusters,
// but cannot write, manage access, or use the gRPC fleet list.
func TestDashboardViewerReadsFleetButCannotWrite(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	RegisterTestingT(t)
	s := registerSpoke(t, h, client)
	owner := newPrincipal(t, h, "owner-"+strings.ToLower(api.NewID()), realmRoles("gateway:creator"))
	viewer := newPrincipal(t, h, "viewer-"+strings.ToLower(api.NewID()), realmRoles("dashboard:viewer"))
	plain := newPrincipal(t, h, "plain-"+strings.ToLower(api.NewID()), nil)
	gw := createGateway(t, client, owner, s.clusterID)
	search := "id = '" + gw.GetId() + "'"

	list, httpResp, err := client.DefaultAPI.ListGateways(viewer.rest).Search(search).Execute()
	Expect(err).NotTo(HaveOccurred(), "viewer list: HTTP %d %s", statusOf(httpResp), test.APIErrorReason(err))
	Expect(list.Items).To(HaveLen(1), "dashboard:viewer must see another user's gateway in the unfiltered list")

	list, httpResp, err = client.DefaultAPI.ListGateways(plain.rest).Search(search).Execute()
	Expect(err).NotTo(HaveOccurred(), "plain list: HTTP %d", statusOf(httpResp))
	Expect(list.Items).To(BeEmpty(), "a role-less caller must stay scoped to its own gateways")

	_, httpResp, err = client.DefaultAPI.GetGateway(viewer.rest, gw.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "viewer get: HTTP %d", statusOf(httpResp))

	access, httpResp, err := client.DefaultAPI.ListGatewayAccess(viewer.rest, gw.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), "viewer access list: HTTP %d %s", statusOf(httpResp), test.APIErrorReason(err))
	Expect(access.Items).NotTo(BeEmpty(), "the owner grant must be listed for billing attribution")

	_, httpResp, err = client.DefaultAPI.ListManagedClusters(viewer.rest).Execute()
	Expect(err).NotTo(HaveOccurred(), "viewer managed cluster list: HTTP %d", statusOf(httpResp))

	httpResp, err = client.DefaultAPI.DeleteGateway(viewer.rest, gw.GetId()).Execute()
	Expect(err).To(HaveOccurred(), "dashboard:viewer must not delete a gateway")
	Expect(statusOf(httpResp)).To(BeElementOf(http.StatusForbidden, http.StatusNotFound))

	grant := openapi.NewGatewayAccessGrantRequest(openapi.USER)
	grant.SetUsername(plain.name)
	_, httpResp, err = client.DefaultAPI.GrantGatewayAccess(viewer.rest, gw.GetId()).GatewayAccessGrantRequest(*grant).Execute()
	Expect(err).To(HaveOccurred(), "dashboard:viewer must not grant gateway access")
	Expect(statusOf(httpResp)).To(BeElementOf(http.StatusForbidden, http.StatusNotFound))

	_, err = pb.NewGatewayServiceClient(viewer.conn).ListGateways(context.Background(), &pb.ListGatewaysRequest{})
	Expect(err).To(HaveOccurred(), "dashboard:viewer must not use the gRPC fleet list")
}
