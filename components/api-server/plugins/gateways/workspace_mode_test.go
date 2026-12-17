package gateways_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/resty.v1"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/test"
	rhtrexdb "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestGatewayPostDefaultsWorkspaceModeToManaged proves the create path applies
// the managed default (openshell-gateway.spec.md, "OSG-CORE-18 -- Gateway
// Workspace Mode"): a gateway created through the user allowlist (name +
// placement) is persisted with workspace_mode "managed" and the value is
// readable back through REST, even though no caller can supply it.
func TestGatewayPostDefaultsWorkspaceModeToManaged(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	registerTestCluster(t)
	gatewayInput := managedGatewayCreateRequest("default-managed")

	gatewayOutput, resp, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(gatewayInput).Execute()
	Expect(err).NotTo(HaveOccurred(), "Error posting gateway without workspace_mode: %v", err)
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))
	Expect(gatewayOutput.WorkspaceMode).NotTo(BeNil())
	Expect(*gatewayOutput.WorkspaceMode).To(Equal("managed"))

	retrieved, resp, err := client.DefaultAPI.GetGateway(ctx, *gatewayOutput.Id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(retrieved.WorkspaceMode).NotTo(BeNil())
	Expect(*retrieved.WorkspaceMode).To(Equal("managed"))
}

// TestGatewayPostRejectsNonOperatorWorkspaceMode proves only "operator" is
// caller-settable (OSG-OPWS-01.04): a user create declaring shared or managed is
// rejected with a 403 naming the field by the service funnel, and nothing is
// persisted. ("operator" itself is accepted for an entitled caller; see the
// operator-workspace entitlement tests.)
func TestGatewayPostRejectsNonOperatorWorkspaceMode(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	registerTestCluster(t)
	jwToken := ctx.Value(openapi.ContextAccessToken)

	for _, mode := range []string{"shared", "managed"} {
		name := "ws-mode-create-" + mode
		resp, err := resty.R().
			SetHeader("Content-Type", "application/json").
			SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwToken)).
			SetBody(fmt.Sprintf(`{"name":%q,"placement":{"selector":["network/public","provider/aws"]},"workspace_mode":%q}`, name, mode)).
			Post(h.RestURL("/gateways"))
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.StatusCode()).To(Equal(http.StatusForbidden), "workspace_mode=%s must be rejected", mode)
		Expect(string(resp.Body())).To(ContainSubstring("workspace_mode"))
		expectNoGatewayNamed(ctx, client, name)
	}
}

// TestGatewayPatchRejectsWorkspaceMode proves the PATCH contract (name only)
// rejects a workspace_mode write with a 400 naming the field.
func TestGatewayPatchRejectsWorkspaceMode(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)

	registerTestCluster(t)
	created, resp, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(managedGatewayCreateRequest("ws-mode-patch")).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusCreated))

	jwToken := ctx.Value(openapi.ContextAccessToken)
	patchResp, err := resty.R().
		SetHeader("Content-Type", "application/json").
		SetHeader("Authorization", fmt.Sprintf("Bearer %s", jwToken)).
		SetBody(`{"workspace_mode":"shared"}`).
		Patch(h.RestURL(fmt.Sprintf("/gateways/%s", *created.Id)))
	Expect(err).NotTo(HaveOccurred())
	Expect(patchResp.StatusCode()).To(Equal(http.StatusBadRequest))
	Expect(string(patchResp.Body())).To(ContainSubstring("workspace_mode"))
}

// TestGRPCGatewayWorkspaceMode proves the gRPC boundary holds the same policy:
// a user create or update carrying workspace_mode is rejected naming the field
// (PermissionDenied), and a create without it gets the managed default.
// Verifies: SEC-RBAC-18, PLAT-DATA-23, OSG-CORE-18
func TestGRPCGatewayWorkspaceMode(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	h.StartControllersServer()

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	grpcClient := newGRPCGatewayClient(t, h)

	// A user create with workspace_mode is rejected naming the field.
	shared := "shared"
	_, err := grpcClient.CreateGateway(ctx, &pb.CreateGatewayRequest{
		Name:          "grpc-ws-reject",
		ClusterId:     registerTestCluster(t),
		WorkspaceMode: &shared,
	})
	Expect(err).To(HaveOccurred(), "user create with workspace_mode must be rejected")
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied))
	Expect(err.Error()).To(ContainSubstring("workspace_mode"))

	// A user create without it gets the managed default.
	created, err := grpcClient.CreateGateway(ctx, &pb.CreateGatewayRequest{
		Name:      "grpc-ws-default",
		ClusterId: registerTestCluster(t),
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(created.Gateway.GetWorkspaceMode()).To(Equal("managed"))

	// A user update carrying workspace_mode is rejected naming the field.
	_, err = grpcClient.UpdateGateway(ctx, &pb.UpdateGatewayRequest{
		Id:            created.Gateway.Metadata.Id,
		WorkspaceMode: &shared,
	})
	Expect(err).To(HaveOccurred(), "user update with workspace_mode must be rejected")
	Expect(status.Code(err)).To(Equal(codes.PermissionDenied))
	Expect(err.Error()).To(ContainSubstring("workspace_mode"))
}

// TestGatewayWorkspaceModeServiceSemantics proves the value contract the
// service funnel enforces for every writer class (the control plane included,
// since only a control-plane internal write can carry the field at all): the
// managed default is applied on create, the vocabulary is enforced, a stored
// value is immutable, and re-sending the stored value is a no-op.
// Verifies: OSG-CORE-18, OSG-CORE-18.04, OSG-CORE-18.08
func TestGatewayWorkspaceModeServiceSemantics(t *testing.T) {
	test.RegisterIntegration(t)

	gatewayService := gateways.Service(&environments.Environment().Services)

	// Create applies the managed default.
	created, err := gatewayService.Create(controlPlaneWriteContext(), &gateways.Gateway{
		Name:      "ws-semantics",
		ClusterId: "test-cluster_id",
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(created.WorkspaceMode).NotTo(BeNil())
	Expect(*created.WorkspaceMode).To(Equal("managed"))

	// An invalid vocabulary value is rejected even for a control-plane write.
	bad := "combined"
	_, err = gatewayService.Create(controlPlaneWriteContext(), &gateways.Gateway{
		Name: "ws-semantics-bad", ClusterId: "test-cluster_id", WorkspaceMode: &bad,
	})
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("workspace_mode"))

	// A control-plane update cannot change the stored value.
	changed := "shared"
	replacement := &gateways.Gateway{Name: created.Name, ClusterId: created.ClusterId, WorkspaceMode: &changed}
	replacement.ID = created.ID
	replacement.Namespace = created.Namespace
	_, err = gatewayService.Replace(controlPlaneWriteContext(), replacement)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("workspace mode cannot be changed"))

	// Re-sending the stored value is accepted (idempotent).
	same := "managed"
	resend := &gateways.Gateway{Name: created.Name, ClusterId: created.ClusterId, WorkspaceMode: &same}
	resend.ID = created.ID
	resend.Namespace = created.Namespace
	updated, err := gatewayService.Replace(controlPlaneWriteContext(), resend)
	Expect(err).NotTo(HaveOccurred(), "re-sending the stored workspace_mode must be accepted")
	Expect(updated.WorkspaceMode).NotTo(BeNil())
	Expect(*updated.WorkspaceMode).To(Equal("managed"))

	// Omitting the mode keeps the stored value: a whole-row save never clears
	// the required column.
	omitted := &gateways.Gateway{Name: created.Name, ClusterId: created.ClusterId}
	omitted.ID = created.ID
	omitted.Namespace = created.Namespace
	kept, err := gatewayService.Replace(controlPlaneWriteContext(), omitted)
	Expect(err).NotTo(HaveOccurred(), "an update without workspace_mode must be accepted")
	Expect(kept.WorkspaceMode).NotTo(BeNil())
	Expect(*kept.WorkspaceMode).To(Equal("managed"))
	stored, err := gatewayService.Get(controlPlaneWriteContext(), created.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(stored.WorkspaceMode).NotTo(BeNil())
	Expect(*stored.WorkspaceMode).To(Equal("managed"))
}

// TestGatewayWorkspaceModeBackfillMigration reproduces a database that still
// holds gateways created before the workspace_mode column existed (NULL or
// empty), then re-runs the migration suite with only the backfill migration
// unrecorded, as a redeploy of the new image would. The legacy rows must get
// "shared" -- the chart default they were provisioned with -- a stored
// "managed" row must be untouched, and the column must reject NULL afterwards.
// Verifies: OSG-CORE-18
func TestGatewayWorkspaceModeBackfillMigration(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	ctx := context.Background()
	g2 := h.Env().Database.SessionFactory.New(ctx)
	gatewayService := gateways.Service(&environments.Environment().Services)

	create := func(name string) *gateways.Gateway {
		gw, err := gatewayService.Create(controlPlaneWriteContext(), &gateways.Gateway{Name: name, ClusterId: "test-cluster_id"})
		Expect(err).NotTo(HaveOccurred())
		return gw
	}
	legacyNull := create("ws-backfill-null")
	legacyEmpty := create("ws-backfill-empty")
	current := create("ws-backfill-managed")

	// Seed the pre-backfill state: nullable column, legacy rows without a mode,
	// and the backfill migration not yet recorded.
	Expect(g2.Exec("ALTER TABLE gateways ALTER COLUMN workspace_mode DROP NOT NULL").Error).To(Succeed())
	Expect(g2.Exec("UPDATE gateways SET workspace_mode = NULL WHERE id = ?", legacyNull.ID).Error).To(Succeed())
	Expect(g2.Exec("UPDATE gateways SET workspace_mode = '' WHERE id = ?", legacyEmpty.ID).Error).To(Succeed())
	Expect(g2.Exec("DELETE FROM migrations WHERE id = '2026110212000001'").Error).To(Succeed())

	Expect(rhtrexdb.Migrate(g2)).To(Succeed(), "migration suite failed on the seeded legacy state")

	mode := func(id string) *string {
		var m *string
		Expect(g2.Raw("SELECT workspace_mode FROM gateways WHERE id = ?", id).Row().Scan(&m)).To(Succeed())
		return m
	}
	for _, id := range []string{legacyNull.ID, legacyEmpty.ID} {
		got := mode(id)
		Expect(got).NotTo(BeNil(), "legacy gateway %s was not backfilled", id)
		Expect(*got).To(Equal("shared"), "legacy gateway %s must keep the shared mode it runs in", id)
	}
	Expect(*mode(current.ID)).To(Equal("managed"), "a stored mode must not be rewritten")

	err := g2.Exec("UPDATE gateways SET workspace_mode = NULL WHERE id = ?", current.ID).Error
	Expect(err).To(HaveOccurred(), "workspace_mode must be NOT NULL after the backfill")
}

// Verifies: OSG-SVCX-02.01, OSG-SVCX-02.02, OSG-SVCX-02.03
func TestServiceDiscoveryUpgrade(t *testing.T) {
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", "test-cluster_id")
	h, _ := test.RegisterIntegration(t)
	db := h.Env().Database.SessionFactory.New(context.Background())
	service := gateways.Service(&environments.Environment().Services)
	type legacy struct {
		ID, Mode   string
		Generation int64
	}
	var existing []legacy
	for _, mode := range []string{"shared", "managed", "operator"} {
		gw, err := service.Create(controlPlaneWriteContext(), &gateways.Gateway{Name: "upgrade-" + mode, ClusterId: "test-cluster_id", WorkspaceMode: &mode})
		Expect(err).NotTo(HaveOccurred())
		if mode == "managed" {
			Expect(gw.ServiceDiscoveryEnabled).NotTo(BeNil())
			Expect(*gw.ServiceDiscoveryEnabled).To(BeTrue(), "a new managed gateway defaults on")
			Expect(gw.ServiceExposureGeneration).To(Equal(int64(1)))
		} else {
			Expect(gw.ServiceDiscoveryEnabled).To(BeNil())
		}
		existing = append(existing, legacy{gw.ID, mode, gw.Generation})
	}
	// Reproduce the last schema before the feature without replacing gateways.
	Expect(db.Exec(`DROP TABLE gateway_services;
		ALTER TABLE gateways DROP COLUMN service_discovery_enabled, DROP COLUMN service_exposure_generation,
			DROP COLUMN observed_service_exposure_generation, DROP COLUMN service_exposure_state, DROP COLUMN service_exposure_reason;
		DELETE FROM migrations WHERE id IN ('2026121415000001','2026121415000002')`).Error).To(Succeed())
	Expect(rhtrexdb.Migrate(db)).To(Succeed())
	for _, prev := range existing {
		var got gateways.Gateway
		Expect(db.First(&got, "id = ?", prev.ID).Error).To(Succeed())
		Expect(*got.WorkspaceMode).To(Equal(prev.Mode))
		// The migration adds nullable columns only: it records no choice
		// and does not advance generation or reopen provisioning.
		Expect(got.ServiceDiscoveryEnabled).To(BeNil())
		Expect(got.ServiceExposureGeneration).To(BeZero())
		Expect(got.Generation).To(Equal(prev.Generation))
	}
	Expect(db.Exec("UPDATE gateways SET service_discovery_enabled=false WHERE id=?", existing[1].ID).Error).To(Succeed())
	Expect(rhtrexdb.Migrate(db)).To(Succeed())
	var enabled bool
	Expect(db.Raw("SELECT service_discovery_enabled FROM gateways WHERE id=?", existing[1].ID).Row().Scan(&enabled)).To(Succeed())
	Expect(enabled).To(BeFalse(), "an explicit opt-out survives a repeated migration")
}
