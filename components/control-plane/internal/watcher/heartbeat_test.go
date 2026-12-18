package watcher

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"
)

// lockedBuffer is a bytes.Buffer that is safe for concurrent writes.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Split(strings.TrimSpace(b.buf.String()), "\n")
}

// captureLogs sends the default slog logger to a buffer at DEBUG level until
// the test ends.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return buf
}

func matchingLines(lines []string, parts ...string) []string {
	var out []string
	for _, line := range lines {
		ok := true
		for _, part := range parts {
			if !strings.Contains(line, part) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, line)
		}
	}
	return out
}

// testBearer attaches a fixed bearer token to every call, like the control
// plane's auth.GRPCCredentials.
type testBearer struct{}

func (testBearer) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer cp-token"}, nil
}

func (testBearer) RequireTransportSecurity() bool { return false }

// newWatchTestConn serves the registered services on an in-memory listener and
// dials it with the test bearer token.
func newWatchTestConn(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	register(server)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(testBearer{}),
	)
	if err != nil {
		t.Fatalf("dial watch test server: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// mdRecorder records the incoming metadata of the first stream of each kind.
type mdRecorder struct {
	mu   sync.Mutex
	seen map[string]metadata.MD
}

func (r *mdRecorder) record(kind string, ctx context.Context) {
	md, _ := metadata.FromIncomingContext(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.seen[kind]; !ok {
		r.seen[kind] = md
	}
}

func (r *mdRecorder) snapshot() map[string]metadata.MD {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]metadata.MD, len(r.seen))
	for k, v := range r.seen {
		out[k] = v
	}
	return out
}

// holdStream records the stream's metadata, sends the subscription header that
// the seeded watches wait for, and holds the stream open until the client
// leaves.
func holdStream(rec *mdRecorder, kind string, stream grpc.ServerStream) error {
	rec.record(kind, stream.Context())
	if err := stream.SendHeader(metadata.MD{}); err != nil {
		return err
	}
	<-stream.Context().Done()
	return nil
}

type mdManagedClusterServer struct {
	pb.UnimplementedManagedClusterServiceServer
	rec *mdRecorder
}

func (s mdManagedClusterServer) WatchManagedClusters(_ *pb.WatchManagedClustersRequest, stream pb.ManagedClusterService_WatchManagedClustersServer) error {
	return holdStream(s.rec, "ManagedCluster", stream)
}

type mdRepositoryServer struct {
	pb.UnimplementedRepositoryServiceServer
	rec *mdRecorder
}

func (s mdRepositoryServer) WatchRepositories(_ *pb.WatchRepositoriesRequest, stream pb.RepositoryService_WatchRepositoriesServer) error {
	return holdStream(s.rec, "Repository", stream)
}

type mdGatewayServer struct {
	pb.UnimplementedGatewayServiceServer
	rec *mdRecorder
}

func (s mdGatewayServer) ListGateways(context.Context, *pb.ListGatewaysRequest) (*pb.ListGatewaysResponse, error) {
	return &pb.ListGatewaysResponse{}, nil
}

func (s mdGatewayServer) WatchGateways(_ *pb.WatchGatewaysRequest, stream pb.GatewayService_WatchGatewaysServer) error {
	return holdStream(s.rec, "Gateway", stream)
}

type mdRoleBindingServer struct {
	pb.UnimplementedRoleBindingServiceServer
	rec *mdRecorder
}

func (s mdRoleBindingServer) ListRoleBindings(context.Context, *pb.ListRoleBindingsRequest) (*pb.ListRoleBindingsResponse, error) {
	return &pb.ListRoleBindingsResponse{}, nil
}

func (s mdRoleBindingServer) WatchRoleBindings(_ *pb.WatchRoleBindingsRequest, stream pb.RoleBindingService_WatchRoleBindingsServer) error {
	return holdStream(s.rec, "RoleBinding", stream)
}

type mdAgentRuntimeServer struct {
	pb.UnimplementedAgentRuntimeServiceServer
	rec *mdRecorder
}

func (s mdAgentRuntimeServer) WatchAgentRuntimes(_ *pb.WatchAgentRuntimesRequest, stream pb.AgentRuntimeService_WatchAgentRuntimesServer) error {
	return holdStream(s.rec, "AgentRuntime", stream)
}

type mdCIProviderServer struct {
	pb.UnimplementedCIProviderServiceServer
	rec *mdRecorder
}

func (s mdCIProviderServer) WatchCIProviders(_ *pb.WatchCIProvidersRequest, stream pb.CIProviderService_WatchCIProvidersServer) error {
	return holdStream(s.rec, "CIProvider", stream)
}

type mdCITrustServer struct {
	pb.UnimplementedCITrustServiceServer
	rec *mdRecorder
}

func (s mdCITrustServer) WatchCITrusts(_ *pb.WatchCITrustsRequest, stream pb.CITrustService_WatchCITrustsServer) error {
	return holdStream(s.rec, "CITrust", stream)
}

type noopHandler[T any] struct{}

func (noopHandler[T]) Handle(context.Context, Event[T]) error { return nil }

// Every typed watch in this package opens its stream with the heartbeat opt-in
// entry, next to the connection's bearer token.
// Verifies: CTRL-WHB-06.01
func TestWatchStreamsCarryHeartbeatOptIn(t *testing.T) {
	rec := &mdRecorder{seen: map[string]metadata.MD{}}
	conn := newWatchTestConn(t, func(s *grpc.Server) {
		pb.RegisterManagedClusterServiceServer(s, mdManagedClusterServer{rec: rec})
		pb.RegisterRepositoryServiceServer(s, mdRepositoryServer{rec: rec})
		pb.RegisterGatewayServiceServer(s, mdGatewayServer{rec: rec})
		pb.RegisterRoleBindingServiceServer(s, mdRoleBindingServer{rec: rec})
		pb.RegisterAgentRuntimeServiceServer(s, mdAgentRuntimeServer{rec: rec})
		pb.RegisterCIProviderServiceServer(s, mdCIProviderServer{rec: rec})
		pb.RegisterCITrustServiceServer(s, mdCITrustServer{rec: rec})
	})
	queue := NewGatewayReconcileQueue(context.Background(), noopHandler[*pb.Gateway]{}, 1)
	defer queue.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	watches := []func() error{
		func() error { return WatchManagedClusters(ctx, conn, noopHandler[*pb.ManagedCluster]{}, 0) },
		func() error { return WatchRepositories(ctx, conn, noopHandler[*pb.Repository]{}, 0) },
		func() error { return WatchGateways(ctx, conn, queue, "cluster-x", 0) },
		func() error { return WatchRoleBindings(ctx, conn, noopHandler[*pb.RoleBinding]{}, "cluster-x", 0, 0) },
		func() error { return WatchAgentRuntimes(ctx, conn, noopHandler[*pb.AgentRuntime]{}, "cluster-x", 0) },
		func() error { return WatchCIProviders(ctx, conn, noopHandler[*pb.CIProvider]{}, 0, 0) },
		func() error { return WatchCITrusts(ctx, conn, noopHandler[*pb.CITrust]{}, 0, 0) },
	}
	var wg sync.WaitGroup
	for _, watch := range watches {
		wg.Add(1)
		go func() { defer wg.Done(); _ = watch() }()
	}
	defer func() { cancel(); wg.Wait() }()

	kinds := []string{"AgentRuntime", "CIProvider", "CITrust", "Gateway", "ManagedCluster", "Repository", "RoleBinding"}
	deadline := time.Now().Add(10 * time.Second)
	for len(rec.snapshot()) < len(kinds) {
		if time.Now().After(deadline) {
			t.Fatalf("watch streams opened: %d of %d", len(rec.snapshot()), len(kinds))
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, kind := range kinds {
		md := rec.snapshot()[kind]
		if got := md.Get(watchheartbeat.MetadataKey); !slices.Equal(got, []string{watchheartbeat.MetadataValue}) {
			t.Errorf("%s watch %s = %v, want [%s]", kind, watchheartbeat.MetadataKey, got, watchheartbeat.MetadataValue)
		}
		if got := md.Get("authorization"); !slices.Equal(got, []string{"Bearer cp-token"}) {
			t.Errorf("%s watch authorization = %v, want the bearer token", kind, got)
		}
	}
}

// heartbeatRoleBindingServer sends heartbeat frames on every WatchRoleBindings
// stream at a fixed period and never sends a resource event. It counts how many
// streams were opened.
type heartbeatRoleBindingServer struct {
	pb.UnimplementedRoleBindingServiceServer
	period time.Duration
	opens  atomic.Int32
	sent   atomic.Int32
}

func (s *heartbeatRoleBindingServer) ListRoleBindings(context.Context, *pb.ListRoleBindingsRequest) (*pb.ListRoleBindingsResponse, error) {
	return &pb.ListRoleBindingsResponse{}, nil
}

func (s *heartbeatRoleBindingServer) WatchRoleBindings(_ *pb.WatchRoleBindingsRequest, stream pb.RoleBindingService_WatchRoleBindingsServer) error {
	s.opens.Add(1)
	if err := stream.SendHeader(metadata.MD{}); err != nil {
		return err
	}
	ticker := time.NewTicker(s.period)
	defer ticker.Stop()
	for {
		select {
		case <-stream.Context().Done():
			return nil
		case <-ticker.C:
			if err := stream.Send(&pb.WatchRoleBindingsResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}); err != nil {
				return err
			}
			s.sent.Add(1)
		}
	}
}

// countingHandler counts handler calls.
type countingHandler[T any] struct {
	mu     sync.Mutex
	events []Event[T]
}

func (h *countingHandler[T]) Handle(_ context.Context, ev Event[T]) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, ev)
	return nil
}

func (h *countingHandler[T]) snapshot() []Event[T] {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Event[T](nil), h.events...)
}

// Heartbeats on a quiet RoleBinding stream keep it open across many idle
// intervals, reach no handler, and log nothing above DEBUG. The idle timeout
// and heartbeat period are scaled down from 10m and 2m.
// Verifies: CTRL-WHB-07.01
func TestWatchRoleBindingsHeartbeatsKeepQuietStreamOpen(t *testing.T) {
	logs := captureLogs(t)
	srv := &heartbeatRoleBindingServer{period: 30 * time.Millisecond}
	conn := newWatchTestConn(t, func(s *grpc.Server) { pb.RegisterRoleBindingServiceServer(s, srv) })
	handler := &countingHandler[*pb.RoleBinding]{}

	const idleTimeout = 150 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- WatchRoleBindings(ctx, conn, handler, "cluster-x", idleTimeout, 0) }()

	// Five idle intervals with heartbeats only.
	time.Sleep(5 * idleTimeout)
	cancel()
	select {
	case <-done: //nolint:errcheck // The watch ends because the test cancelled it.
	case <-time.After(10 * time.Second):
		t.Fatal("WatchRoleBindings did not return after cancel")
	}

	if srv.sent.Load() < 5 {
		t.Fatalf("server sent %d heartbeats, want at least 5", srv.sent.Load())
	}
	if got := srv.opens.Load(); got != 1 {
		t.Fatalf("WatchRoleBindings opened %d streams, want 1: heartbeats must keep the stream open", got)
	}
	if got := handler.snapshot(); len(got) != 0 {
		t.Fatalf("RoleBinding handler called %d times for heartbeat frames, want 0", len(got))
	}
	lines := logs.lines()
	if got := matchingLines(lines, "level=DEBUG", "Watch stream heartbeat received", "kind=RoleBinding"); len(got) == 0 {
		t.Fatal("no DEBUG record for the received heartbeat frames")
	}
	for _, line := range lines {
		if strings.Contains(line, "level=DEBUG") {
			continue
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, "heartbeat") || strings.Contains(lower, "idle") {
			t.Errorf("log record above DEBUG about heartbeats or an idle stream: %s", line)
		}
	}
}

// scriptedManagedClusterServer sends a fixed list of frames on the first
// WatchManagedClusters stream and then holds it open.
type scriptedManagedClusterServer struct {
	pb.UnimplementedManagedClusterServiceServer
	frames []*pb.WatchManagedClustersResponse
	opens  atomic.Int32
}

func (s *scriptedManagedClusterServer) WatchManagedClusters(_ *pb.WatchManagedClustersRequest, stream pb.ManagedClusterService_WatchManagedClustersServer) error {
	if s.opens.Add(1) == 1 {
		for _, frame := range s.frames {
			if err := stream.Send(frame); err != nil {
				return err
			}
		}
	}
	<-stream.Context().Done()
	return nil
}

// A frame with an event type the control plane does not know is skipped with a
// WARN record, and the same stream goes on to deliver the next resource event.
// Verifies: CTRL-WHB-08.01
func TestWatchManagedClustersSkipsUnknownEventType(t *testing.T) {
	logs := captureLogs(t)
	srv := &scriptedManagedClusterServer{frames: []*pb.WatchManagedClustersResponse{
		{Type: pb.EventType(9), ResourceId: "mc-unknown", ManagedCluster: &pb.ManagedCluster{Name: "unknown"}},
		{Type: pb.EventType_EVENT_TYPE_HEARTBEAT},
		{Type: pb.EventType_EVENT_TYPE_CREATED, ResourceId: "mc-1", ManagedCluster: &pb.ManagedCluster{Name: "one"}},
	}}
	conn := newWatchTestConn(t, func(s *grpc.Server) { pb.RegisterManagedClusterServiceServer(s, srv) })
	handler := &countingHandler[*pb.ManagedCluster]{}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- WatchManagedClusters(ctx, conn, handler, time.Minute) }()
	deadline := time.Now().Add(10 * time.Second)
	for len(handler.snapshot()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the resource event after the unknown frame was not handled")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done //nolint:errcheck // The watch ends because the test cancelled it.

	events := handler.snapshot()
	if len(events) != 1 || events[0].ResourceID != "mc-1" || events[0].Type != EventCreated {
		t.Fatalf("handled events = %+v, want only the create of mc-1", events)
	}
	if got := srv.opens.Load(); got != 1 {
		t.Fatalf("WatchManagedClusters opened %d streams, want 1: the unknown frame must not end the stream", got)
	}
	if got := matchingLines(logs.lines(), "level=WARN", "unknown event type", "kind=ManagedCluster", "type=9", "resource_id=mc-unknown"); len(got) != 1 {
		t.Fatalf("WARN records for the unknown frame = %d, want 1", len(got))
	}
}

// scriptedGatewayServer sends a fixed list of frames on the first WatchGateways
// stream after the subscription header and then holds it open. Its inventory is
// empty, so the startup seed enqueues nothing.
type scriptedGatewayServer struct {
	pb.UnimplementedGatewayServiceServer
	frames []*pb.WatchGatewaysResponse
	opens  atomic.Int32
}

func (s *scriptedGatewayServer) ListGateways(context.Context, *pb.ListGatewaysRequest) (*pb.ListGatewaysResponse, error) {
	return &pb.ListGatewaysResponse{}, nil
}

func (s *scriptedGatewayServer) WatchGateways(_ *pb.WatchGatewaysRequest, stream pb.GatewayService_WatchGatewaysServer) error {
	if err := stream.SendHeader(metadata.MD{}); err != nil {
		return err
	}
	if s.opens.Add(1) == 1 {
		for _, frame := range s.frames {
			if err := stream.Send(frame); err != nil {
				return err
			}
		}
	}
	<-stream.Context().Done()
	return nil
}

// A gateway frame with EVENT_TYPE_UNSPECIFIED queues no reconcile for its
// gateway, unlike the old mapping of every unknown type to a create.
// Verifies: CTRL-WHB-08.02
func TestWatchGatewaysSkipsUnspecifiedEventType(t *testing.T) {
	logs := captureLogs(t)
	srv := &scriptedGatewayServer{frames: []*pb.WatchGatewaysResponse{
		{Type: pb.EventType_EVENT_TYPE_UNSPECIFIED, ResourceId: "gw-unspecified", Gateway: gw("gw-unspecified", "")},
		{Type: pb.EventType_EVENT_TYPE_CREATED, ResourceId: "gw-created", Gateway: gw("gw-created", "")},
	}}
	conn := newWatchTestConn(t, func(s *grpc.Server) { pb.RegisterGatewayServiceServer(s, srv) })
	h := &gatewayRecordingHandler{}
	queue := NewGatewayReconcileQueue(context.Background(), h, 1)
	defer queue.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- WatchGateways(ctx, conn, queue, "cluster-x", time.Minute) }()
	waitForGatewayCalls(t, h, 1)
	// Give a wrongly queued reconcile for the first frame time to run too.
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done //nolint:errcheck // The watch ends because the test cancelled it.

	for _, g := range h.snapshot() {
		if g.GetMetadata().GetId() == "gw-unspecified" {
			t.Fatal("a frame with EVENT_TYPE_UNSPECIFIED queued a gateway reconcile")
		}
	}
	if got := matchingLines(logs.lines(), "level=WARN", "unknown event type", "kind=Gateway", "type=0", "resource_id=gw-unspecified"); len(got) != 1 {
		t.Fatalf("WARN records for the unspecified frame = %d, want 1", len(got))
	}
}

// toEventType maps only the three resource event types; resourceEventType
// rejects a heartbeat and any other value.
// Verifies: CTRL-WHB-07.01, CTRL-WHB-08.01, CTRL-WHB-08.02
func TestResourceEventType(t *testing.T) {
	captureLogs(t)
	cases := []struct {
		in     pb.EventType
		want   EventType
		wantOK bool
	}{
		{pb.EventType_EVENT_TYPE_CREATED, EventCreated, true},
		{pb.EventType_EVENT_TYPE_UPDATED, EventUpdated, true},
		{pb.EventType_EVENT_TYPE_DELETED, EventDeleted, true},
		{pb.EventType_EVENT_TYPE_HEARTBEAT, 0, false},
		{pb.EventType_EVENT_TYPE_UNSPECIFIED, 0, false},
		{pb.EventType(9), 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.in.String(), func(t *testing.T) {
			got, ok := resourceEventType(context.Background(), "Test", tc.in, "id-1")
			if ok != tc.wantOK || (ok && got != tc.want) {
				t.Fatalf("resourceEventType(%v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.wantOK)
			}
			if got, ok := toEventType(tc.in); ok != tc.wantOK || (ok && got != tc.want) {
				t.Fatalf("toEventType(%v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// silentRoleBindingServer ignores the heartbeat opt-in, like an API server built
// before heartbeats existed or one with HYPERSHELL_WATCH_HEARTBEAT_INTERVAL=0:
// it sends the subscription header and then no frame at all. It counts stream
// opens and seed LISTs.
type silentRoleBindingServer struct {
	pb.UnimplementedRoleBindingServiceServer
	opens  atomic.Int32
	lists  atomic.Int32
	optIns atomic.Int32
}

func (s *silentRoleBindingServer) ListRoleBindings(context.Context, *pb.ListRoleBindingsRequest) (*pb.ListRoleBindingsResponse, error) {
	s.lists.Add(1)
	return &pb.ListRoleBindingsResponse{}, nil
}

func (s *silentRoleBindingServer) WatchRoleBindings(_ *pb.WatchRoleBindingsRequest, stream pb.RoleBindingService_WatchRoleBindingsServer) error {
	s.opens.Add(1)
	if md, _ := metadata.FromIncomingContext(stream.Context()); slices.Equal(md.Get(watchheartbeat.MetadataKey), []string{watchheartbeat.MetadataValue}) {
		s.optIns.Add(1)
	}
	if err := stream.SendHeader(metadata.MD{}); err != nil {
		return err
	}
	<-stream.Context().Done()
	return nil
}

// An opted-in stream to an API server that sends no heartbeats is torn down by
// the idle watchdog, reconnected, and seeded again, as before heartbeats.
// Verifies: CTRL-WHB-07.02, CTRL-WHB-07.05
func TestWatchRoleBindingsSilentStreamStillReconnects(t *testing.T) {
	logs := captureLogs(t)
	srv := &silentRoleBindingServer{}
	conn := newWatchTestConn(t, func(s *grpc.Server) { pb.RegisterRoleBindingServiceServer(s, srv) })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- WatchRoleBindings(ctx, conn, noopHandler[*pb.RoleBinding]{}, "cluster-x", 100*time.Millisecond, 0)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for srv.opens.Load() < 2 || srv.lists.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("opens = %d, seed lists = %d; want the silent stream reconnected and seeded again", srv.opens.Load(), srv.lists.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done //nolint:errcheck // The watch ends because the test cancelled it.

	if srv.optIns.Load() != srv.opens.Load() {
		t.Fatalf("%d of %d streams carried the opt-in, want all", srv.optIns.Load(), srv.opens.Load())
	}
	if got := matchingLines(logs.lines(), "level=WARN", "Watch stream idle", "kind=RoleBinding"); len(got) == 0 {
		t.Fatal("no WARN record for the idle stream")
	}
}
