package gateways_test

import (
	. "github.com/onsi/gomega"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"testing"
	"time"
)

// Verifies: OSG-SVCX-14.01, OSG-SVCX-16.02, OSG-ROUT-13.04
func TestSandboxServicePolicyLifecycle(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: "service-policy", ClusterId: cluster})
	Expect(err).NotTo(HaveOccurred())
	id := created.Gateway.Metadata.Id
	report := &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Domain: "apps.example.test"}
	snapshot, err := cp.SyncServices(t.Context(), report)
	Expect(err).NotTo(HaveOccurred())
	// A new managed gateway defaults on at exposure generation 1 (OSG-SVCX-02.01).
	Expect(snapshot.GetServiceDiscoveryEnabled()).To(BeTrue())
	Expect(snapshot.ServiceExposureGeneration).To(Equal(int64(1)))
	api := client.DefaultAPI
	gw, _, err := api.UpdateGateway(ctx, id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(true)}).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(gw.GetServiceDiscoveryEnabled()).To(BeTrue())
	// A new managed gateway stores the routing record disabled, so it never
	// gets gateway-mediated service routing (OSG-ROUT-13.04, OSG-SVXT-01).
	Expect(gw.GetGatewayServiceRouting()).To(Equal("disabled"))
	Expect(gw.HasServiceRoutingCutoverPhase()).To(BeFalse())
	// Re-sending the stored value changes nothing.
	Expect(gw.GetServiceExposureGeneration()).To(Equal(int64(1)))
	// The controller acknowledges the exposure generation it applied.
	report.ExposureState = "enabled"
	report.ObservedExposureGeneration = 1
	const sid = "abcdefghijklmnop"
	report.Connected = true
	report.Services = []*pb.SandboxService{{Host: sid + "." + report.Domain, Workspace: "default", Sandbox: "demo", Name: "web", Version: "initial", ExpiresUnix: time.Now().Add(time.Minute).Unix()}}
	sync := func() bool {
		reply, err := cp.SyncServices(t.Context(), report)
		Expect(err).NotTo(HaveOccurred())
		Expect(reply.Services).To(HaveLen(1))
		return reply.Services[0].PublicAccess
	}
	// acknowledge reports the current exposure generation as applied.
	acknowledge := func() {
		reply, err := cp.SyncServices(t.Context(), report)
		Expect(err).NotTo(HaveOccurred())
		report.ObservedExposureGeneration = reply.ServiceExposureGeneration
	}
	checkCount := func(want *int32) {
		page, _, err := api.ListGateways(ctx).Search("id = '" + id + "'").Execute()
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(1))
		Expect(page.Items[0].ExposedServiceCount).To(Equal(want))
	}
	checkCount(nil)
	Expect(sync()).To(BeFalse())
	checkCount(openapi.PtrInt32(1))
	patch := openapi.SandboxServicePatch{Access: "public", Version: "initial"}
	update := func() int {
		_, resp, _ := api.UpdateSandboxService(ctx, id, sid).SandboxServicePatch(patch).Execute()
		Expect(resp).NotTo(BeNil())
		return resp.StatusCode
	}
	Expect(update()).To(Equal(400))
	patch.Confirm = openapi.PtrBool(true)
	Expect(update()).To(Equal(202))
	Expect(sync()).To(BeTrue())
	checkCount(openapi.PtrInt32(1))
	report.Services[0].Version = "replacement"
	Expect(sync()).To(BeFalse())
	Expect(update()).To(Equal(409))
	// A disable and re-enable between heartbeats must still revoke public access.
	patch.Version = "replacement"
	Expect(update()).To(Equal(202))
	Expect(sync()).To(BeTrue())
	for _, enabled := range []bool{false, true} {
		changed, _, err := api.UpdateGateway(ctx, id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(enabled)}).Execute()
		Expect(err).NotTo(HaveOccurred())
		// The exposure change never advances generation (OSG-SVCX-02).
		Expect(changed.GetGeneration()).To(Equal(gw.GetGeneration()))
	}
	acknowledge()
	Expect(sync()).To(BeFalse())
	report.Services = append(report.Services, &pb.SandboxService{Host: "bcdefghijklmnopq." + report.Domain, Workspace: "default", Sandbox: "demo", Name: "docs", Version: "docs", ExpiresUnix: time.Now().Add(time.Minute).Unix()})
	_, err = cp.SyncServices(t.Context(), report)
	Expect(err).NotTo(HaveOccurred())
	checkCount(openapi.PtrInt32(2))
	report.Services = nil
	_, err = cp.SyncServices(t.Context(), report)
	Expect(err).NotTo(HaveOccurred())
	list, _, err := api.GetGatewayServices(ctx, id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(BeEmpty())
	checkCount(openapi.PtrInt32(0))
	off, _, err := api.UpdateGateway(ctx, id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(false)}).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(off.GetServiceExposureState()).To(Equal("disabling"))
	report.ExposureState = "disabled"
	acknowledge()
	snapshot, err = cp.SyncServices(t.Context(), report)
	Expect(err).NotTo(HaveOccurred())
	Expect(snapshot.GetServiceDiscoveryEnabled()).To(BeFalse())
	checkCount(openapi.PtrInt32(0))
	Expect(update()).To(Equal(409))
}

// Verifies: OSG-SVCX-17, SEC-RBAC-40.03
func TestSupervisorRestartAdmission(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: "legacy-supervisor", ClusterId: cluster})
	Expect(err).NotTo(HaveOccurred())
	id := created.Gateway.Metadata.Id
	report := &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Connected: true, ExposureState: "enabled", ObservedExposureGeneration: 1, MissingListeners: []*pb.SupervisorRestart{{Sandbox: "demo", Version: "observed"}}}
	sync := func() *pb.SyncServicesResponse {
		resp, err := cp.SyncServices(t.Context(), report)
		Expect(err).NotTo(HaveOccurred())
		return resp
	}
	Expect(sync().Restart).To(BeNil())
	api := client.DefaultAPI
	in := openapi.ServiceRestartRequest{Sandbox: "demo", Version: "observed"}
	submit := func() int {
		_, resp, _ := api.RestartServiceSandbox(ctx, id).ServiceRestartRequest(in).Execute()
		Expect(resp).NotTo(BeNil())
		return resp.StatusCode
	}
	Expect(submit()).To(Equal(400))
	in.Confirm = true
	in.Version = "stale"
	Expect(submit()).To(Equal(409))
	in.Version = "observed"
	Expect(submit()).To(Equal(409))
	report.MissingListeners[0].RestartAllowed = true
	Expect(sync().Restart).To(BeNil())
	Expect(submit()).To(Equal(202))
	Expect(submit()).To(Equal(202))
	cmd := sync().Restart
	Expect(cmd.Version).To(Equal("observed"))
	Expect(cmd.Operation).NotTo(BeEmpty())
	Expect(sync().GetRestart().GetOperation()).To(Equal(cmd.Operation))
	report.Result = &pb.SupervisorRestart{Sandbox: "demo", Version: "observed", State: "starting", Operation: cmd.Operation}
	Expect(sync().Restart.State).To(Equal("starting"))
	report.Result = nil
	Expect(sync().Restart.State).To(Equal("starting"))
	report.Result = &pb.SupervisorRestart{Sandbox: "demo", Version: "observed", State: "ready", Operation: cmd.Operation}
	report.MissingListeners = nil
	Expect(sync().Restart).To(BeNil())
	list, _, err := api.GetGatewayServices(ctx, id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.MissingListeners).To(BeEmpty())
	Expect(list.Restart.GetState()).To(Equal("ready"))
	Expect(submit()).To(Equal(409))
}

// Turning exposure off while a restart has already stopped its sandbox keeps
// the operation, with the same operation ID and reviewed version, until the
// controller reports it ready or failed. A restart that was never dispatched
// is dropped (review finding 1).
//
// Verifies: OSG-SVCX-17.03
func TestDisableExposureKeepsDispatchedRestart(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	api := client.DefaultAPI
	for _, phase := range []string{"queued", "restarting", "starting", "verifying"} {
		created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: "restart-off-" + phase, ClusterId: cluster})
		Expect(err).NotTo(HaveOccurred())
		id := created.Gateway.Metadata.Id
		report := &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Connected: true, ExposureState: "enabled", ObservedExposureGeneration: 1, MissingListeners: []*pb.SupervisorRestart{{Sandbox: "demo", Version: "observed", RestartAllowed: true}}}
		sync := func() *pb.SyncServicesResponse {
			resp, err := cp.SyncServices(t.Context(), report)
			Expect(err).NotTo(HaveOccurred())
			return resp
		}
		sync()
		_, resp, _ := api.RestartServiceSandbox(ctx, id).ServiceRestartRequest(openapi.ServiceRestartRequest{Sandbox: "demo", Version: "observed", Confirm: true}).Execute()
		Expect(resp.StatusCode).To(Equal(202), "phase %s", phase)
		var operation string
		if phase != "queued" {
			cmd := sync().Restart
			Expect(cmd).NotTo(BeNil(), "phase %s", phase)
			operation = cmd.Operation
			if phase != "restarting" {
				report.Result = &pb.SupervisorRestart{Sandbox: "demo", Version: "observed", State: phase, Operation: operation}
				Expect(sync().Restart.State).To(Equal(phase))
			}
		}

		off, _, err := api.UpdateGateway(ctx, id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(false)}).Execute()
		Expect(err).NotTo(HaveOccurred())
		// The controller applies the disable and reports the gateway inactive
		// with no prior result.
		report.Connected = false
		report.ExposureState = "disabled"
		report.ObservedExposureGeneration = off.GetServiceExposureGeneration()
		report.MissingListeners = nil
		report.Result = nil
		cmd := sync().Restart
		if phase == "queued" {
			Expect(cmd).To(BeNil(), "an undispatched restart must not run after the opt-out")
			continue
		}
		Expect(cmd).NotTo(BeNil(), "phase %s: the stopped sandbox must still be started", phase)
		Expect(cmd.Operation).To(Equal(operation), "phase %s", phase)
		Expect(cmd.Sandbox).To(Equal("demo"))
		Expect(cmd.Version).To(Equal("observed"))
		Expect(cmd.State).To(Equal(phase))
		// A repeated inactive heartbeat keeps returning the same operation.
		Expect(sync().GetRestart().GetOperation()).To(Equal(operation))
		// The controller completes the restart it started.
		report.Result = &pb.SupervisorRestart{Sandbox: "demo", Version: "observed", State: "ready", Operation: operation}
		Expect(sync().Restart).To(BeNil(), "phase %s", phase)
		report.Result = nil
		Expect(sync().Restart).To(BeNil(), "phase %s", phase)
	}
}
