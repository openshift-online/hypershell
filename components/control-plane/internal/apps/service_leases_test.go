package apps

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type leaseHub struct {
	grpc.ClientConnInterface
	mu             sync.Mutex
	snapshots      []*pb.SyncServicesRequest
	pulses         []*pb.SyncServiceLeasesRequest
	legacy, public bool
	reject         string
	restart        bool
	snapshotErr    error
	err            error
}

func (h *leaseHub) Invoke(_ context.Context, method string, args, out any, _ ...grpc.CallOption) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch method {
	case pb.GatewayService_SyncServices_FullMethodName:
		req := args.(*pb.SyncServicesRequest)
		h.snapshots = append(h.snapshots, proto.CloneOf(req))
		if h.snapshotErr != nil {
			return h.snapshotErr
		}
		resp := out.(*pb.SyncServicesResponse)
		enabled := true
		resp.ServiceDiscoveryEnabled = &enabled
		if h.restart && req.Result == nil {
			resp.Restart = &pb.SupervisorRestart{Operation: "op", State: "restarting", Version: "stale", Sandbox: "test"}
		} else if !h.legacy {
			resp.LeaseRevision = "current"
		}
		for _, item := range req.Services {
			resp.Services = append(resp.Services, &pb.SandboxService{Host: item.Host, Version: item.Version, PublicAccess: h.public})
		}
	case pb.GatewayService_SyncServiceLeases_FullMethodName:
		req := args.(*pb.SyncServiceLeasesRequest)
		h.pulses = append(h.pulses, proto.CloneOf(req))
		resp := out.(*pb.SyncServiceLeasesResponse)
		if h.err != nil {
			return h.err
		}
		for _, lease := range req.Leases {
			if lease.Namespace != h.reject {
				resp.Renewed = append(resp.Renewed, lease.Namespace)
			}
		}
	default:
		return fmt.Errorf("unexpected method %s", method)
	}
	return nil
}

func (h *leaseHub) reports() []*pb.SyncServicesRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.snapshots)
}

func inventoryController(g Gateway) *controller {
	return &controller{managed: true, enabled: map[string]bool{g.Name: true}, disabled: map[string]bool{}, connected: map[string]bool{g.Name: true}, public: map[string]string{}, index: map[string]route{}, views: map[string][]route{}, syncExpiry: map[string]time.Time{}, exposure: map[string][2]string{}}
}

// Verifies: OSG-SVCX-32.01
func TestIdleInventoryUsesOnlyBatchedLeases(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		c := inventoryController(g)
		hub := &leaseHub{}
		ev := c.events(g.Name)
		go c.sync(ctx, hub, g)
		go c.renewLeases(ctx, pb.NewGatewayServiceClient(hub), "cluster")
		synctest.Wait()
		for range 10 {
			notify(ev.supervisors)
			notify(ev.inventory)
			time.Sleep(6 * time.Second)
			synctest.Wait()
		}
		if len(hub.reports()) != 1 || len(hub.pulses) < 19 || len(hub.pulses) > 27 || !time.Now().Before(c.syncExpiry[g.Name]) {
			t.Fatalf("idle gateway issued %d snapshots, %d pulses", len(hub.reports()), len(hub.pulses))
		}
		c.prepared(g.Name, "")
		c.mu.Lock()
		c.exposure[g.Name] = [2]string{"enabled", ""}
		c.inventoryChangedLocked(g.Name)
		c.mu.Unlock()
		synctest.Wait()
		if len(hub.reports()) != 2 || hub.reports()[1].ExposureState != "enabled" {
			t.Fatal("observation delayed")
		}
		c.prepared(g.Name, "preparation_failed")
		synctest.Wait()
		if len(hub.reports()) != 3 || hub.reports()[2].ExposureReason != "preparation_failed" {
			t.Fatal("preparation error delayed")
		}
		notify(ev.refresh)
		synctest.Wait()
		if len(hub.reports()) != 4 {
			t.Fatal("drift repair missed")
		}
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-32.02, OSG-SVCX-14
func TestRenewalsCoalesceButEarlierExpiryAndPolicyApplyImmediately(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		c := inventoryController(g)
		hub := &leaseHub{}
		now := time.Now()
		const host = "test.example"
		c.index[host] = route{Host: host, Gateway: g, Generation: "gen", Version: "v", Until: now.Add(30 * time.Second)}
		ev := c.events(g.Name)
		go c.sync(ctx, hub, g)
		go c.renewLeases(ctx, pb.NewGatewayServiceClient(hub), "cluster")
		synctest.Wait()
		renew := func(until time.Time) {
			c.mu.Lock()
			r := c.index[host]
			r.Until = until
			c.index[host] = r
			c.inventoryChangedLocked(g.Name)
			c.mu.Unlock()
			synctest.Wait()
		}
		for range 4 {
			time.Sleep(5 * time.Second)
			renew(time.Now().Add(30 * time.Second))
			if len(hub.reports()) != 1 {
				t.Fatal("sent unchanged snapshot on five-second renewal")
			}
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if len(hub.reports()) != 2 || hub.reports()[1].Services[0].ExpiresUnix != now.Add(50*time.Second).Unix() {
			t.Fatal("missed deadline refresh")
		}
		renew(now.Add(47 * time.Second))
		if len(hub.reports()) != 3 {
			t.Fatal("ignored shortened lease")
		}
		hub.mu.Lock()
		hub.public = true
		hub.reject = g.Name
		hub.mu.Unlock()
		c.renewFleet(ctx, pb.NewGatewayServiceClient(hub), "cluster")
		synctest.Wait()
		if len(hub.reports()) != 5 || !hub.reports()[4].Services[0].PublicAccess || c.public[host] != "v" {
			t.Fatal("policy update not acknowledged")
		}
		hub.mu.Lock()
		hub.reject = ""
		hub.mu.Unlock()
		notify(ev.inventory)
		synctest.Wait()
		if len(hub.reports()) != 5 {
			t.Fatal("policy echo loop")
		}
		c.mu.Lock()
		c.reindexLocked(time.Now())
		c.mu.Unlock()
		synctest.Wait()
		if len(hub.reports()) != 6 || len(hub.reports()[5].Services) != 0 {
			t.Fatal("withdrawal not sent immediately")
		}
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-32.02, OSG-SVCX-05
func TestPartialLeasesFenceStaleRepliesAndHonorDeadline(t *testing.T) {
	c := &controller{syncExpiry: map[string]time.Time{}}
	hub := &leaseHub{reject: "g1"}
	for i := range 513 {
		name := fmt.Sprintf("g%d", i)
		c.events(name).lease = &pb.ServiceLease{Namespace: name, Revision: "current"}
	}
	client := pb.NewGatewayServiceClient(hub)
	before := time.Now()
	c.renewFleet(t.Context(), client, "cluster")
	if len(hub.pulses) != 3 || len(c.syncExpiry) != 512 {
		t.Fatalf("expected three batches, 512 accepted, got %d and %d", len(hub.pulses), len(c.syncExpiry))
	}
	for _, p := range hub.pulses {
		if p.ClusterId != "cluster" || len(p.Leases) > 256 {
			t.Fatal("invalid cluster or batch size")
		}
	}
	if len(c.pending["g1"].refresh) != 1 || c.pending["g1"].lease != nil {
		t.Fatal("missing revision did not trigger resync")
	}
	live := c.pending["g2"]
	deadline := c.syncExpiry["g2"]
	if deadline.Before(before.Add(syncLifetime)) || deadline.After(time.Now().Add(syncLifetime)) {
		t.Fatal("renewal deadline exceeded")
	}
	stale := live.lease
	live.lease = proto.CloneOf(stale)
	c.acceptLeases([]*pb.ServiceLease{stale}, []string{"g2"}, before.Add(time.Minute), nil)
	c.acceptLeases([]*pb.ServiceLease{stale}, nil, before, nil)
	if c.syncExpiry["g2"] != deadline || len(live.refresh) != 0 {
		t.Fatal("stale renewal superseded a full report")
	}
	hub.err = status.Error(codes.Unavailable, "unavailable")
	c.renewFleet(t.Context(), client, "cluster")
	if c.syncExpiry["g2"] != deadline || len(live.refresh) != 0 {
		t.Fatal("transport failure renewed or triggered fan-out")
	}
	c.acceptLeases([]*pb.ServiceLease{live.lease}, nil, before, status.Error(codes.Unimplemented, "legacy"))
	if c.syncExpiry["g2"] != deadline || live.lease != nil || len(live.refresh) != 1 {
		t.Fatal("rolling upgrade lost original deadline or missed fallback")
	}
	hub.err = status.Error(codes.PermissionDenied, "denied")
	c.renewFleet(t.Context(), client, "cluster")
	if !c.syncExpiry["g3"].IsZero() {
		t.Fatal("denied renewal retained access")
	}
}

// Verifies: OSG-SVCX-32.03
func TestUpgradeStopsCompatibilityHeartbeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		c := inventoryController(g)
		hub := &leaseHub{legacy: true}
		go c.sync(ctx, hub, g)
		synctest.Wait()
		time.Sleep(2200 * time.Millisecond)
		synctest.Wait()
		if len(hub.reports()) != 2 {
			t.Fatal("compatibility timer missing")
		}
		hub.mu.Lock()
		hub.legacy = false
		hub.mu.Unlock()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if len(hub.reports()) != 3 {
			t.Fatalf("legacy timer kept running after upgrade: %d", len(hub.reports()))
		}
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-32
func TestRestartResultWakesSyncAndDisarmsPendingTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		c := inventoryController(g)
		hub := &leaseHub{restart: true}
		go c.sync(ctx, hub, g)
		synctest.Wait()
		// A stale command is rejected locally. Report that terminal result
		// without waiting for the compatibility timer.
		reports := hub.reports()
		if len(reports) != 2 || reports[1].Result.GetOperation() != "op" || reports[1].Result.GetState() != "failed" {
			t.Fatal("restart result not reported immediately")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(hub.reports()) != 2 {
			t.Fatal("restart timer continued after completion")
		}
		cancel()
		synctest.Wait()
	})
}

// Verifies: OSG-SVCX-32
func TestUnchangedUnmetGateSkipsInventoryWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		record := "disabled"
		conn := &observedGate{fakeGateways: &fakeGateways{enabled: true, record: &record, report: make(chan *pb.SyncServicesRequest, 2)}}
		in := &ingress{cfg: testConfig()}
		go func() { _ = reportUnmet(ctx, conn, in, "cluster-1", ReasonTLSNotApproved) }()
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(conn.report) != 0 {
			t.Fatal("unchanged unavailable gateway repeatedly reported")
		}
		cancel()
		synctest.Wait()
	})
}

type observedGate struct{ *fakeGateways }

func (f *observedGate) Invoke(ctx context.Context, method string, args, out any, opts ...grpc.CallOption) error {
	err := f.fakeGateways.Invoke(ctx, method, args, out, opts...)
	if result, ok := out.(*pb.ListGatewaysResponse); ok {
		g := result.Items[0]
		g.ServiceExposureState = "unavailable"
		g.ServiceExposureReason = ReasonTLSNotApproved
		g.ObservedServiceExposureGeneration = g.ServiceExposureGeneration
	}
	return err
}

// Verifies: OSG-SVCX-32.02
func TestInventoryOutageCoalescesMaterialChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		g := testGateway()
		c := inventoryController(g)
		hub := &leaseHub{}
		ev := c.events(g.Name)
		go c.sync(ctx, hub, g)
		synctest.Wait()
		hub.mu.Lock()
		hub.snapshotErr = status.Error(codes.Unavailable, "offline")
		hub.mu.Unlock()
		notify(ev.refresh)
		synctest.Wait()
		for i := range 100 {
			c.mu.Lock()
			c.exposure[g.Name] = [2]string{"enabling", fmt.Sprintf("state%d", i)}
			c.mu.Unlock()
			notify(ev.inventory)
			synctest.Wait()
		}
		if len(hub.reports()) != 2 {
			t.Fatalf("retried during backoff: %d calls", len(hub.reports()))
		}
		hub.mu.Lock()
		hub.snapshotErr = nil
		hub.mu.Unlock()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		reports := hub.reports()
		if len(reports) != 3 || reports[2].ExposureReason != "state99" {
			t.Fatal("latest state did not converge after recovery")
		}
	})
}
