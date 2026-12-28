package reconciler

import (
	"context"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

// deleteWatchServer is an API server for the durable CITrust delete path. Its
// WatchCITrusts stream sends the events the test pushes on events, exactly as
// the api-server sends them (a delete event may have no payload). It serves the
// tombstone reads, the pending list, and the finalization from one inventory,
// so a finalized tombstone leaves the pending list as it does on the server.
type deleteWatchServer struct {
	pb.UnimplementedCITrustServiceServer
	pb.UnimplementedCIProviderServiceServer
	pb.UnimplementedGatewayServiceServer

	events     chan *pb.WatchCITrustsResponse
	connected  chan struct{}
	once       sync.Once
	seeded     chan struct{}
	seededOnce sync.Once

	mu         sync.Mutex
	tombstones map[string]*pb.CITrust
	finalized  []string
	reads      []string
	// onFinalize, when set, runs inside FinalizeCITrustDeletion before the
	// tombstone is marked finalized.
	onFinalize func(id string)
}

func newDeleteWatchServer() *deleteWatchServer {
	return &deleteWatchServer{
		events:     make(chan *pb.WatchCITrustsResponse, 8),
		connected:  make(chan struct{}),
		seeded:     make(chan struct{}),
		tombstones: map[string]*pb.CITrust{},
	}
}

// addTombstone records a delete in the inventory without any watch event.
func (s *deleteWatchServer) addTombstone(ct *pb.CITrust) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tombstones[ct.GetMetadata().GetId()] = ct
}

func (s *deleteWatchServer) snapshot() (finalized, reads []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.finalized...), append([]string(nil), s.reads...)
}

func (s *deleteWatchServer) WatchCITrusts(_ *pb.WatchCITrustsRequest, stream pb.CITrustService_WatchCITrustsServer) error {
	if err := stream.SendHeader(metadata.MD{}); err != nil {
		return err
	}
	s.once.Do(func() { close(s.connected) })
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case ev := <-s.events:
			if err := stream.Send(ev); err != nil {
				return err
			}
		}
	}
}

// ListCITrusts has no live trust: the seed queues nothing to realize, and the
// revocation finds no other live trust on the gateway.
func (s *deleteWatchServer) ListCITrusts(_ context.Context, req *pb.ListCITrustsRequest) (*pb.ListCITrustsResponse, error) {
	return &pb.ListCITrustsResponse{Metadata: &pb.ListMeta{Page: req.GetPage(), Size: req.GetSize()}}, nil
}

func (s *deleteWatchServer) GetCITrust(_ context.Context, req *pb.GetCITrustRequest) (*pb.GetCITrustResponse, error) {
	if !req.GetIncludeDeleted() {
		return nil, status.Error(codes.NotFound, "a tombstone is hidden without include_deleted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads = append(s.reads, req.GetId())
	ct, ok := s.tombstones[req.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "not found")
	}
	return &pb.GetCITrustResponse{CiTrust: proto.Clone(ct).(*pb.CITrust)}, nil
}

func (s *deleteWatchServer) ListPendingCITrustRevocations(_ context.Context, req *pb.ListPendingCITrustRevocationsRequest) (*pb.ListPendingCITrustRevocationsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.seededOnce.Do(func() { close(s.seeded) })
	var items []*pb.CITrust
	for _, ct := range s.tombstones {
		if ct.GetRevocationState() == ciTrustRevocationPending && ct.GetRevocationClusterId() == req.GetClusterId() {
			items = append(items, proto.Clone(ct).(*pb.CITrust))
		}
	}
	return &pb.ListPendingCITrustRevocationsResponse{Items: items, Metadata: &pb.ListMeta{Total: int32(len(items))}}, nil
}

func (s *deleteWatchServer) FinalizeCITrustDeletion(_ context.Context, req *pb.FinalizeCITrustDeletionRequest) (*pb.FinalizeCITrustDeletionResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ct, ok := s.tombstones[req.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "not found")
	}
	if s.onFinalize != nil {
		s.onFinalize(req.GetId())
	}
	ct.RevocationState = strptr(ciTrustRevocationFinalized)
	s.finalized = append(s.finalized, req.GetId())
	return &pb.FinalizeCITrustDeletionResponse{}, nil
}

func newDeleteWatchConn(t *testing.T, srv *deleteWatchServer) *grpc.ClientConn {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	pb.RegisterCITrustServiceServer(server, srv)
	pb.RegisterCIProviderServiceServer(server, srv)
	pb.RegisterGatewayServiceServer(server, srv)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial CI trust delete server: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// runDeleteWatch runs the real WatchCITrusts entry point with the real
// CITrustReconciler and its reconcile queue, and stops it at test end. It
// returns after the watch connected and the connect seed read the pending
// tombstones, so a tombstone added later reaches the reconciler only through a
// watch event or a periodic resync.
func runDeleteWatch(t *testing.T, srv *deleteWatchServer, kc *syncCIKeycloak, resync time.Duration) {
	t.Helper()
	conn := newDeleteWatchConn(t, srv)
	r := &CITrustReconciler{
		keycloakClient:     kc,
		ciTrustSvc:         pb.NewCITrustServiceClient(conn),
		ciProviderSvc:      pb.NewCIProviderServiceClient(conn),
		gatewaySvc:         pb.NewGatewayServiceClient(conn),
		federationClientID: defaultCIFederationClientID,
		tokenExchangeMode:  keycloak.TokenExchangeModeFGAPv1,
		clusterID:          testClusterID,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- watcher.WatchCITrusts(ctx, conn, r, 0, resync) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done: //nolint:errcheck // Only shutdown timing is under test after cancellation.
		case <-time.After(10 * time.Second):
			t.Error("WatchCITrusts did not return after cancel")
		}
	})
	select {
	case <-srv.connected:
	case <-time.After(10 * time.Second):
		t.Fatal("the CI trust watch did not connect")
	}
	select {
	case <-srv.seeded:
	case <-time.After(10 * time.Second):
		t.Fatal("the CI trust watch did not seed the pending revocations")
	}
}

// waitFinalized waits until the server has finalized id.
func waitFinalized(t *testing.T, srv *deleteWatchServer, id string) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		finalized, _ := srv.snapshot()
		if slices.Contains(finalized, id) {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("FinalizeCITrustDeletion was not called for %s; finalized=%v", id, finalized)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// The original defect of #1611: the api-server sends a delete event without a
// payload. Through the real watch stream, event conversion, and reconcile
// queue, the reconciler reads the tombstone again with include_deleted,
// removes the subject mapper and the per-trust group, and finalizes it.
// Verifies: PLAT-CITR-29.02, PLAT-CITR-29.01, CTRL-WDEL-04
func TestWatchCITrusts_DeleteEventWithoutPayloadRevokesAndFinalizes(t *testing.T) {
	srv := newDeleteWatchServer()
	kc := &syncCIKeycloak{}
	runDeleteWatch(t, srv, kc, time.Hour)

	srv.addTombstone(pendingTombstone("t1", "acme/app", testClusterID))
	srv.events <- &pb.WatchCITrustsResponse{Type: pb.EventType_EVENT_TYPE_DELETED, ResourceId: "t1"}

	waitFinalized(t, srv, "t1")
	_, reads := srv.snapshot()
	if !slices.Contains(reads, "t1") {
		t.Errorf("a delete event without a payload must be read again with include_deleted; reads=%v", reads)
	}
	mappers, groups, _ := kc.revocations()
	if !slices.Equal(mappers, []string{"github-actions/citrust-t1"}) {
		t.Errorf("revoked mappers = %v, want the trust's subject mapper", mappers)
	}
	if !slices.Equal(groups, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("deleted groups = %v, want the per-trust group", groups)
	}
}

// A delete whose event never arrives (the control plane was stopped, or the
// event was lost on a connected stream) is recovered without the event: the
// seed on connect and the periodic resync list the pending tombstones of the
// cluster and revoke them.
// Verifies: PLAT-CITR-29.03, CTRL-CORE-20.04
func TestWatchCITrusts_LostDeleteEventIsRecoveredBySeedAndResync(t *testing.T) {
	srv := newDeleteWatchServer()
	// Deleted while the control plane was stopped.
	srv.addTombstone(pendingTombstone("t1", "acme/app", testClusterID))
	// Another cluster's tombstone is never revoked here.
	srv.addTombstone(pendingTombstone("t-other", "acme/other", "cluster-other"))
	kc := &syncCIKeycloak{}
	runDeleteWatch(t, srv, kc, 25*time.Millisecond)

	waitFinalized(t, srv, "t1")

	// Deleted on a connected stream whose event is lost: only the resync sees it.
	srv.addTombstone(pendingTombstone("t2", "acme/tools", testClusterID))
	waitFinalized(t, srv, "t2")

	mappers, groups, _ := kc.revocations()
	for _, want := range []string{"gh-acme-citrust-t1", "gh-acme-citrust-t2"} {
		if !slices.Contains(groups, want) {
			t.Errorf("deleted groups = %v, want %s", groups, want)
		}
	}
	for _, m := range mappers {
		if m == "github-actions/citrust-t-other" {
			t.Errorf("another cluster's tombstone must not be revoked; mappers=%v", mappers)
		}
	}
	if finalized, _ := srv.snapshot(); slices.Contains(finalized, "t-other") {
		t.Errorf("another cluster's tombstone must not be finalized; finalized=%v", finalized)
	}
}

// A failed revocation step keeps the tombstone pending: the delete is not
// finalized until the reconcile queue retries and the step succeeds.
// Verifies: PLAT-CITR-29.04
func TestWatchCITrusts_FailedRevocationIsRetriedBeforeFinalize(t *testing.T) {
	srv := newDeleteWatchServer()
	kc := &syncCIKeycloak{groupFails: 1}
	var groupsAtFinalize []string
	srv.onFinalize = func(string) { _, groupsAtFinalize, _ = kc.revocations() }
	runDeleteWatch(t, srv, kc, time.Hour)

	srv.addTombstone(pendingTombstone("t1", "acme/app", testClusterID))
	srv.events <- &pb.WatchCITrustsResponse{Type: pb.EventType_EVENT_TYPE_DELETED, ResourceId: "t1"}

	// The first attempt fails at the group removal. Finalize must come only
	// after a retried group removal succeeded.
	waitFinalized(t, srv, "t1")
	srv.mu.Lock()
	atFinalize := slices.Clone(groupsAtFinalize)
	srv.mu.Unlock()
	if !slices.Equal(atFinalize, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("finalized before the group was removed; groups at finalize = %v", atFinalize)
	}
	_, groups, attempts := kc.revocations()
	if attempts < 2 {
		t.Errorf("group removal attempts = %d, want a retry after the failure", attempts)
	}
	if !slices.Equal(groups, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("deleted groups = %v, want the per-trust group after the retry", groups)
	}
}
