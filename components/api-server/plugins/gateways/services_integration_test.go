package gateways_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
)

// Verifies: OSG-SVCX-14.01, OSG-SVCX-16, OSG-SVCX-16.02, OSG-ROUT-13.04
func TestSandboxServicePolicyLifecycle(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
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
		// The single Gateway representation carries the same count (OSG-SVCX-16).
		one, _, err := api.GetGateway(ctx, id).Execute()
		Expect(err).NotTo(HaveOccurred())
		Expect(one.ExposedServiceCount).To(Equal(want))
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
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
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

// A restart against a missing, disconnected or stale inventory, or with
// exposure turned off, is a 409 with the inventory_unavailable reason, as for
// a policy change.
//
// Verifies: OSG-SVCX-17
func TestSupervisorRestartRejectsUnavailableInventory(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: "restart-unavailable", ClusterId: cluster})
	Expect(err).NotTo(HaveOccurred())
	id := created.Gateway.Metadata.Id
	api := client.DefaultAPI
	in := openapi.ServiceRestartRequest{Sandbox: "demo", Version: "observed", Confirm: true}
	submit := func() (int, string) {
		_, resp, err := api.RestartServiceSandbox(ctx, id).ServiceRestartRequest(in).Execute()
		Expect(resp).NotTo(BeNil())
		var body struct {
			Code string `json:"code"`
		}
		var apiErr *openapi.GenericOpenAPIError
		if errors.As(err, &apiErr) {
			_ = json.Unmarshal(apiErr.Body(), &body)
		}
		return resp.StatusCode, body.Code
	}
	expectUnavailable := func(why string) {
		code, reason := submit()
		Expect(code).To(Equal(409), why)
		Expect(reason).To(Equal("inventory_unavailable"), why)
	}
	expectUnavailable("no inventory reported yet")
	report := &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Connected: false, ExposureState: "enabled", ObservedExposureGeneration: 1, MissingListeners: []*pb.SupervisorRestart{{Sandbox: "demo", Version: "observed", RestartAllowed: true}}}
	_, err = cp.SyncServices(t.Context(), report)
	Expect(err).NotTo(HaveOccurred())
	expectUnavailable("disconnected inventory")
	report.Connected = true
	_, err = cp.SyncServices(t.Context(), report)
	Expect(err).NotTo(HaveOccurred())
	_, _, err = api.UpdateGateway(ctx, id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(false)}).Execute()
	Expect(err).NotTo(HaveOccurred())
	expectUnavailable("exposure turned off")
}

// Invalid controller input is rejected with InvalidArgument, never
// Unavailable, so the controller does not retry it forever.
//
// Verifies: OSG-SVCX-07
func TestSyncServicesRejectsInvalidFields(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: "sync-invalid", ClusterId: cluster})
	Expect(err).NotTo(HaveOccurred())
	const domain = "apps.example.test"
	valid := func() *pb.SandboxService {
		return &pb.SandboxService{Host: "abcdefghijklmnop." + domain, Workspace: "default", Sandbox: "demo", Name: "web", Version: "v1", Protocol: "http", ExpiresUnix: time.Now().Add(time.Minute).Unix()}
	}
	report := func(services []*pb.SandboxService, missing []*pb.SupervisorRestart) *pb.SyncServicesRequest {
		return &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Domain: domain, Connected: true, ExposureState: "enabled", ObservedExposureGeneration: 1, Services: services, MissingListeners: missing}
	}
	_, err = cp.SyncServices(t.Context(), report([]*pb.SandboxService{valid()}, nil))
	Expect(err).NotTo(HaveOccurred())
	long := strings.Repeat("a", 254)
	for name, mutate := range map[string]func(*pb.SandboxService){
		"long workspace":   func(s *pb.SandboxService) { s.Workspace = long },
		"long sandbox":     func(s *pb.SandboxService) { s.Sandbox = long },
		"long name":        func(s *pb.SandboxService) { s.Name = long },
		"long version":     func(s *pb.SandboxService) { s.Version = long },
		"control in name":  func(s *pb.SandboxService) { s.Name = "web\n" },
		"unknown protocol": func(s *pb.SandboxService) { s.Protocol = "grpc" },
	} {
		s := valid()
		mutate(s)
		_, err := cp.SyncServices(t.Context(), report([]*pb.SandboxService{s}, nil))
		Expect(grpcstatus.Code(err)).To(Equal(codes.InvalidArgument), name)
	}
	_, err = cp.SyncServices(t.Context(), report(nil, []*pb.SupervisorRestart{{Sandbox: long, Version: "v"}}))
	Expect(grpcstatus.Code(err)).To(Equal(codes.InvalidArgument), "invalid supervisor")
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
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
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

// serviceHostID returns a distinct 16-character service ID for index i.
func serviceHostID(prefix byte, i int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	id := []byte{prefix}
	for n := 0; n < 15; n++ {
		id = append(id, alphabet[i%32])
		i /= 32
	}
	return string(id)
}

// Search, stable order, counts and paging of the service collections run in
// the data store over the live services, with the shared search language;
// missing_listeners lists at most 100 sandboxes and reports the total.
// Verifies: OSG-SVCX-16.01, OSG-SVCX-16.04, OSG-SVCX-17.05, STD-API-01.02, STD-API-02.01, STD-API-03
func TestServiceCollectionPagesInSQL(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	api := client.DefaultAPI
	expires := time.Now().Add(time.Minute).Unix()
	ids := map[string]string{}
	for g, spec := range []struct {
		name     string
		prefix   byte
		services int
	}{{"collection-a", 'a', 100}, {"collection-b", 'b', 50}} {
		created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: spec.name, ClusterId: cluster})
		Expect(err).NotTo(HaveOccurred())
		ids[spec.name] = created.Gateway.Metadata.Id
		report := &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Domain: "apps.example.test", Connected: true, ExposureState: "enabled", ObservedExposureGeneration: 1}
		for i := 0; i < spec.services; i++ {
			report.Services = append(report.Services, &pb.SandboxService{Host: serviceHostID(spec.prefix, i) + "." + report.Domain, Workspace: "default",
				Sandbox: fmt.Sprintf("box-%d-%03d", g, i), Name: fmt.Sprintf("svc-%03d", i), Version: "v1", ExpiresUnix: expires})
		}
		// An expired service is never listed or counted.
		report.Services = append(report.Services, &pb.SandboxService{Host: serviceHostID(spec.prefix, 999) + "." + report.Domain, Workspace: "default", Sandbox: "expired", Name: "expired", Version: "v1", ExpiresUnix: time.Now().Add(-time.Minute).Unix()})
		if g == 0 {
			for i := 0; i < 120; i++ {
				report.MissingListeners = append(report.MissingListeners, &pb.SupervisorRestart{Sandbox: fmt.Sprintf("old-%03d", 119-i), Version: "v"})
			}
		}
		_, err = cp.SyncServices(t.Context(), report)
		Expect(err).NotTo(HaveOccurred())
	}

	page, _, err := api.ListSandboxServices(ctx).Size(100).Page(2).OrderBy("name asc").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(page.Total).To(BeEquivalentTo(150))
	Expect(page.Items).To(HaveLen(50))
	// name asc, then gateway ID and service ID as the stable tiebreak.
	seen := map[string]bool{}
	for i, item := range page.Items {
		Expect(seen[item.Id]).To(BeFalse())
		seen[item.Id] = true
		if i > 0 {
			prev := page.Items[i-1]
			Expect(prev.Name <= item.Name).To(BeTrue(), "order broken at %d", i)
			if prev.Name == item.Name {
				Expect(prev.GatewayId <= item.GatewayId).To(BeTrue())
			}
		}
	}
	first, _, err := api.ListSandboxServices(ctx).Size(100).OrderBy("name asc").Execute()
	Expect(err).NotTo(HaveOccurred())
	for _, item := range first.Items {
		Expect(seen[item.Id]).To(BeFalse(), "service %s on two pages", item.Id)
	}

	search, _, err := api.ListSandboxServices(ctx).Search("name ilike 'svc-04%' and gateway = 'collection-b'").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(search.Total).To(BeEquivalentTo(10))
	for _, item := range search.Items {
		Expect(item.Gateway).To(Equal("collection-b"))
	}
	filtered, _, err := api.ListSandboxServices(ctx).Gateway(ids["collection-a"]).Size(1).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(filtered.Total).To(BeEquivalentTo(100))
	beyond, _, err := api.ListSandboxServices(ctx).Page(9).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(beyond.Items).To(BeEmpty())
	Expect(beyond.Total).To(BeEquivalentTo(150))

	for search, param := range map[string]string{"svc": "search", "id = 'x'": "search"} {
		_, resp, _ := api.ListSandboxServices(ctx).Search(search).Execute()
		Expect(resp).NotTo(BeNil())
		Expect(resp.StatusCode).To(Equal(400))
		body, _ := io.ReadAll(resp.Body)
		Expect(string(body)).To(ContainSubstring(param))
	}
	_, resp, _ := api.ListSandboxServices(ctx).Size(101).Execute()
	Expect(resp.StatusCode).To(Equal(400))

	one, _, err := api.GetGatewayServices(ctx, ids["collection-a"]).Search("sandbox = 'box-0-007'").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(one.Total).To(BeEquivalentTo(1))
	Expect(one.Items[0].Name).To(Equal("svc-007"))
	Expect(one.MissingListeners).To(HaveLen(100))
	Expect(one.MissingListeners[0].Sandbox).To(Equal("old-000"))
	Expect(one.GetMissingListenersTotal()).To(BeEquivalentTo(120))

	list, _, err := api.ListGateways(ctx).Search("name in ('collection-a', 'collection-b')").Execute()
	Expect(err).NotTo(HaveOccurred())
	counts := map[string]int32{}
	for _, gw := range list.Items {
		counts[gw.GetName()] = gw.GetExposedServiceCount()
	}
	Expect(counts).To(Equal(map[string]int32{"collection-a": 100, "collection-b": 50}))

	// A hub rollout can exclude an instance with cached inventory. Filter
	// before paging so neither counts nor detail calls disclose those rows.
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", "another-cluster")
	hidden, _, err := api.ListSandboxServices(ctx).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(hidden.Items).To(BeEmpty())
	Expect(hidden.Total).To(BeZero())
	_, resp, _ = api.GetGatewayServices(ctx, ids["collection-a"]).Execute()
	Expect(resp.StatusCode).To(Equal(503))
	detail, _, err := api.GetGateway(ctx, ids["collection-a"]).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(detail.ExposedServiceCount).To(BeNil())
	Expect(detail.GetCanManageServices()).To(BeFalse())
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	visible, _, err := api.GetGatewayServices(ctx, ids["collection-a"]).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(visible.Total).To(BeEquivalentTo(100))
}

// A non-final snapshot page keeps the last complete inventory and its
// connected flag. A policy change that lands between the pages of an upload
// is kept: the final page never writes back a public grant the owner revoked
// meanwhile (OSG-SVCX-14).
//
// Verifies: OSG-SVCX-07.03, OSG-SVCX-14
func TestMultiPageSnapshotKeepsPolicyChangedMidUpload(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: "multi-page", ClusterId: cluster})
	Expect(err).NotTo(HaveOccurred())
	id := created.Gateway.Metadata.Id
	api := client.DefaultAPI
	_, _, err = api.UpdateGateway(ctx, id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(true)}).Execute()
	Expect(err).NotTo(HaveOccurred())
	const domain = "apps.example.test"
	expires := time.Now().Add(time.Minute).Unix()
	x := &pb.SandboxService{Host: "abcdefghijklmnop." + domain, Workspace: "default", Sandbox: "demo", Name: "web", Version: "v1", ExpiresUnix: expires}
	y := &pb.SandboxService{Host: "bcdefghijklmnopq." + domain, Workspace: "default", Sandbox: "demo", Name: "docs", Version: "v1", ExpiresUnix: expires}
	report := func(services ...*pb.SandboxService) *pb.SyncServicesRequest {
		return &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Domain: domain, Connected: true, ExposureState: "enabled", ObservedExposureGeneration: 1, Services: services}
	}
	publicOf := func(reply *pb.SyncServicesResponse, host string) bool {
		for _, s := range reply.Services {
			if s.Host == host {
				return s.PublicAccess
			}
		}
		return false
	}
	_, err = cp.SyncServices(t.Context(), report(x, y))
	Expect(err).NotTo(HaveOccurred())
	patch := func(access string) int {
		p := openapi.SandboxServicePatch{Access: access, Version: "v1", Confirm: openapi.PtrBool(true)}
		_, resp, _ := api.UpdateSandboxService(ctx, id, "abcdefghijklmnop").SandboxServicePatch(p).Execute()
		Expect(resp).NotTo(BeNil())
		return resp.StatusCode
	}
	Expect(patch("public")).To(Equal(202))
	reply, err := cp.SyncServices(t.Context(), report(x, y))
	Expect(err).NotTo(HaveOccurred())
	Expect(publicOf(reply, x.Host)).To(BeTrue())
	// Page 0 of a two-page upload stages x as public.
	first := report(x)
	first.PageCount, first.PageIndex, first.SnapshotId = 2, 0, "snapshot-1"
	first.Services[0].PublicAccess = true
	reply, err = cp.SyncServices(t.Context(), first)
	Expect(err).NotTo(HaveOccurred())
	Expect(publicOf(reply, x.Host)).To(BeTrue())
	// Meanwhile the inventory stays connected and complete.
	list, _, err := api.GetGatewayServices(ctx, id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.GetState()).To(Equal("enabled"))
	Expect(list.Items).To(HaveLen(2))
	// The owner revokes public access between the pages.
	Expect(patch("authenticated")).To(Equal(202))
	// The staged report is the latest observation even before the last page.
	list, _, err = api.GetGatewayServices(ctx, id).Search("name = 'web'").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(1))
	Expect(list.Items[0].GetAccess()).To(Equal("authenticated"))
	Expect(list.Items[0].GetApplied()).To(BeFalse())
	last := report(y)
	last.PageCount, last.PageIndex, last.SnapshotId = 2, 1, "snapshot-1"
	reply, err = cp.SyncServices(t.Context(), last)
	Expect(grpcstatus.Code(err)).To(Equal(codes.Aborted))
	Expect(reply.GetLeaseRevision()).To(BeEmpty())
	list, _, err = api.GetGatewayServices(ctx, id).Search("name = 'web'").Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(1))
	Expect(list.Items[0].GetAccess()).To(Equal("authenticated"))
	// The controller reported x public, so the revocation is not applied yet.
	Expect(list.Items[0].GetApplied()).To(BeFalse())
	x.PublicAccess = true
	reply, err = cp.SyncServices(t.Context(), report(x, y))
	Expect(err).NotTo(HaveOccurred())
	Expect(publicOf(reply, x.Host)).To(BeFalse())
}

// Verifies: OSG-SVCX-02.05
func TestServiceExposureClusterScope(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	scopes := []string{"unset", "", " , ", cluster + "-other", "other, " + cluster}
	for i, scope := range scopes {
		t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", scope)
		if scope == "unset" {
			Expect(os.Unsetenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS")).To(Succeed())
		}
		created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: fmt.Sprintf("scoped-%d", i), ClusterId: cluster})
		Expect(err).NotTo(HaveOccurred())
		gw := created.Gateway
		_, err = cp.SyncServices(t.Context(), &pb.SyncServicesRequest{Namespace: gw.Namespace, Domain: "apps.example.test"})
		if i == len(scopes)-1 {
			Expect(err).NotTo(HaveOccurred())
			Expect(gw.GetServiceDiscoveryEnabled()).To(BeTrue())
			Expect(gw.GetGatewayServiceRouting()).To(Equal("disabled"))
			continue
		}
		Expect(grpcstatus.Code(err)).To(Equal(codes.FailedPrecondition))
		Expect(gw.GetServiceExposureReason()).To(Equal("cluster_not_enabled"))
		Expect(gw.ServiceDiscoveryEnabled).To(BeNil())
		Expect(gw.GatewayServiceRouting).To(BeNil())
		Expect(gw.GetServiceExposureGeneration()).To(BeZero())
		_, resp, err := client.DefaultAPI.UpdateGateway(ctx, gw.Metadata.Id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(true)}).Execute()
		Expect(err).To(HaveOccurred())
		Expect(resp.StatusCode).To(Equal(409))
	}
}

// Verifies: OSG-SVCX-32.01, OSG-SVCX-32.02
func TestBatchServiceLeases(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	db := h.Env().Database.SessionFactory.New(t.Context())
	batch := &pb.SyncServiceLeasesRequest{ClusterId: cluster}
	var ids []string
	for i := range 2 {
		created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: fmt.Sprintf("leases-%d", i), ClusterId: cluster})
		Expect(err).NotTo(HaveOccurred())
		ids = append(ids, created.Gateway.Metadata.Id)
		report := &pb.SyncServicesRequest{Namespace: created.Gateway.Namespace, Domain: "apps.example.test", Connected: true, ExposureState: "enabled", ObservedExposureGeneration: 1}
		if i == 0 {
			report.Services = []*pb.SandboxService{{Host: "abcdefghijklmnop.apps.example.test", Workspace: "default", Sandbox: "demo", Name: "web", Version: "one", ExpiresUnix: time.Now().Add(time.Minute).Unix()}}
		}
		full, err := cp.SyncServices(t.Context(), report)
		Expect(err).NotTo(HaveOccurred())
		Expect(full.LeaseRevision).NotTo(BeEmpty())
		batch.Leases = append(batch.Leases, &pb.ServiceLease{Namespace: report.Namespace, Revision: full.LeaseRevision})
	}
	// The fast path keeps both service rows unchanged, even across a database
	// freshness write. The two gateways share one lease record.
	var before, after []string
	versions := func(dst *[]string) {
		Expect(db.Raw("SELECT xmin::text FROM gateway_services WHERE gateway_id IN ? ORDER BY gateway_id", ids).Scan(dst).Error).NotTo(HaveOccurred())
	}
	versions(&before)
	Expect(before).To(HaveLen(2))
	time.Sleep(4100 * time.Millisecond)
	renew := func() []string {
		response, err := cp.SyncServiceLeases(t.Context(), batch)
		Expect(err).NotTo(HaveOccurred())
		return response.Renewed
	}
	Expect(renew()).To(ConsistOf(batch.Leases[0].Namespace, batch.Leases[1].Namespace))
	versions(&after)
	Expect(after).To(Equal(before))
	var pulses int
	Expect(db.Raw("SELECT count(*) FROM gateway_service_leases WHERE cluster_id=? AND pulses->>? IS NOT NULL AND pulses->>? IS NOT NULL", cluster, ids[0], ids[1]).Scan(&pulses).Error).NotTo(HaveOccurred())
	Expect(pulses).To(Equal(1))
	_, resp, err := client.DefaultAPI.UpdateSandboxService(ctx, ids[0], "abcdefghijklmnop").SandboxServicePatch(openapi.SandboxServicePatch{Access: "public", Version: "one", Confirm: openapi.PtrBool(true)}).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(202))
	Expect(renew()).To(ConsistOf(batch.Leases[1].Namespace))
	batch.Leases[1].Revision = "stale"
	Expect(renew()).To(BeEmpty())
	batch.Leases[1].Namespace = batch.Leases[0].Namespace
	_, err = cp.SyncServiceLeases(t.Context(), batch)
	Expect(grpcstatus.Code(err)).To(Equal(codes.InvalidArgument))
}
