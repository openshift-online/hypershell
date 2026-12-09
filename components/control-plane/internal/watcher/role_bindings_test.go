package watcher

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestIsMissingKeycloakClient(t *testing.T) {
	notFound := fmt.Errorf("assign role: %w", &keycloak.ClientNotFoundError{ClientID: "gateway-1"})
	if !isMissingKeycloakClient(notFound) {
		t.Fatal("a wrapped client-not-found error must be retried")
	}
	if isMissingKeycloakClient(errors.New("permission denied")) {
		t.Fatal("a permanent error must not be retried")
	}
}

func TestIsMissingKeycloakUser(t *testing.T) {
	notFound := fmt.Errorf("resolve user: %w", &keycloak.UserNotFoundError{Username: "user-a"})
	if !isMissingKeycloakUser(notFound) {
		t.Fatal("a wrapped user-not-found error must be retried")
	}
	if isMissingKeycloakUser(errors.New("permission denied")) {
		t.Fatal("a permanent error must not be retried")
	}
}

func TestIsRoleBindingRetryable(t *testing.T) {
	notFound := fmt.Errorf("assign role: %w", &keycloak.ClientNotFoundError{ClientID: "gateway-1"})
	if !isRoleBindingRetryable(notFound) {
		t.Fatal("a missing Keycloak client must be retried")
	}
	if !isRoleBindingRetryable(errors.New("role binding rb-1: username not yet resolved")) {
		t.Fatal("an unresolved username must be retried")
	}
	if !isRoleBindingRetryable(fmt.Errorf("get role UUID: keycloak GET returned 404")) {
		t.Fatal("a half-provisioned Keycloak client (role 404) must be retried")
	}
	if !isRoleBindingRetryable(errors.New("role binding rb-1: role name not yet resolved")) {
		t.Fatal("an unresolved role name must be retried")
	}
	userNotFound := fmt.Errorf("assign role: %w", &keycloak.UserNotFoundError{Username: "user-a"})
	if !isRoleBindingRetryable(userNotFound) {
		t.Fatal("an unresolvable bound user (provisioning race) must be retried")
	}

	gatewayMissing := status.Error(codes.NotFound, "Gateway with id='gw-1' not found")
	wrappedGateway := fmt.Errorf("get gateway gw-1: %w", gatewayMissing)
	if isRoleBindingRetryable(wrappedGateway) {
		t.Fatal("a missing gateway must not be retried")
	}
	if isRoleBindingRetryable(nil) {
		t.Fatal("a nil error must not be retried")
	}
	if isRoleBindingRetryable(errors.New("permission denied")) {
		t.Fatal("an auth error must not be retried")
	}
	if isRoleBindingRetryable(fmt.Errorf("authenticate to keycloak: %w", errors.New("invalid client credentials"))) {
		t.Fatal("a Keycloak credential error must not be retried")
	}
}

// recordingRoleBindingServer records the cluster_id each WatchRoleBindings
// stream is opened with, then holds the stream open until the client leaves.
type recordingRoleBindingServer struct {
	pb.UnimplementedRoleBindingServiceServer
	opened chan *string
}

func (s *recordingRoleBindingServer) WatchRoleBindings(req *pb.WatchRoleBindingsRequest, stream pb.RoleBindingService_WatchRoleBindingsServer) error {
	s.opened <- req.ClusterId
	<-stream.Context().Done()
	return stream.Context().Err()
}

func newRoleBindingWatchConn(t *testing.T, srv pb.RoleBindingServiceServer) *grpc.ClientConn {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	pb.RegisterRoleBindingServiceServer(server, srv)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial role binding server: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

type noopRoleBindingHandler struct{}

func (noopRoleBindingHandler) Handle(context.Context, Event[*pb.RoleBinding]) error { return nil }

// The RoleBinding watch is scoped server-side to this control plane's cluster:
// the stream must be opened with its registered cluster_id.
func TestWatchRoleBindings_SendsClusterID(t *testing.T) {
	srv := &recordingRoleBindingServer{opened: make(chan *string, 1)}
	conn := newRoleBindingWatchConn(t, srv)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- WatchRoleBindings(ctx, conn, NewRoleBindingReconcileQueue(ctx, noopRoleBindingHandler{}, conn, "cluster-x"), "cluster-x", 0, 0)
	}()

	select {
	case got := <-srv.opened:
		if got == nil || *got != "cluster-x" {
			t.Fatalf("WatchRoleBindings cluster_id = %v, want %q", got, "cluster-x")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("WatchRoleBindings never opened the stream")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("WatchRoleBindings did not return after cancel")
	}
}

// listRoleBindingServer serves a fixed ListRoleBindings response and records the
// cluster_id each call carried, so seedRoleBindings can be exercised without a
// real API server.
type listRoleBindingServer struct {
	pb.UnimplementedRoleBindingServiceServer
	items     []*pb.RoleBinding
	listErr   error
	gotFilter chan *string
}

func (s *listRoleBindingServer) ListRoleBindings(_ context.Context, req *pb.ListRoleBindingsRequest) (*pb.ListRoleBindingsResponse, error) {
	if s.gotFilter != nil {
		s.gotFilter <- req.ClusterId
	}
	if s.listErr != nil {
		return nil, s.listErr
	}
	return &pb.ListRoleBindingsResponse{Items: s.items}, nil
}

// recordingRBSink captures the events seedRoleBindings enqueues.
type recordingRBSink struct {
	events []Event[*pb.RoleBinding]
}

func (s *recordingRBSink) enqueue(ev Event[*pb.RoleBinding]) { s.events = append(s.events, ev) }

func rbWithID(id string) *pb.RoleBinding {
	return &pb.RoleBinding{Metadata: &pb.ObjectReference{Id: id}}
}

// seedRoleBindings is the LIST half of the role binding list-then-watch: it must
// enqueue every listed binding as an update so the owner grant is recovered even
// when the watch stream missed the create event.
func TestSeedRoleBindings_EnqueuesEveryBinding(t *testing.T) {
	srv := &listRoleBindingServer{
		items:     []*pb.RoleBinding{rbWithID("rb-1"), rbWithID("rb-2"), rbWithID("rb-3")},
		gotFilter: make(chan *string, 1),
	}
	conn := newRoleBindingWatchConn(t, srv)
	client := pb.NewRoleBindingServiceClient(conn)
	sink := &recordingRBSink{}

	if err := seedRoleBindings(context.Background(), client, sink, "cluster-x"); err != nil {
		t.Fatalf("seedRoleBindings: %v", err)
	}

	// Every listed binding is enqueued as an update.
	wantIDs := []string{"rb-1", "rb-2", "rb-3"}
	if len(sink.events) != len(wantIDs) {
		t.Fatalf("enqueued %d events, want %d", len(sink.events), len(wantIDs))
	}
	for i, ev := range sink.events {
		if ev.Type != EventUpdated {
			t.Errorf("event %d type = %v, want EventUpdated", i, ev.Type)
		}
		if ev.ResourceID != wantIDs[i] {
			t.Errorf("event %d id = %q, want %q", i, ev.ResourceID, wantIDs[i])
		}
	}

	select {
	case got := <-srv.gotFilter:
		if got == nil || *got != "cluster-x" {
			t.Errorf("list cluster_id = %v, want %q", got, "cluster-x")
		}
	default:
		t.Error("ListRoleBindings was never called")
	}
}

// The resync is cluster-scoped and mandatory: an empty identity is refused before
// any list, so it can never issue an unfiltered fleet-wide list.
// Verifies: CTRL-CORE-08.03
func TestSeedRoleBindings_RequiresClusterID(t *testing.T) {
	srv := &listRoleBindingServer{gotFilter: make(chan *string, 1)}
	conn := newRoleBindingWatchConn(t, srv)
	client := pb.NewRoleBindingServiceClient(conn)

	err := seedRoleBindings(context.Background(), client, &recordingRBSink{}, "")
	if !errors.Is(err, ErrMissingClusterID) {
		t.Fatalf("seedRoleBindings with empty cluster id: err = %v, want ErrMissingClusterID", err)
	}
	select {
	case got := <-srv.gotFilter:
		t.Fatalf("list issued with cluster_id %v; an empty identity must never list", got)
	default:
	}
}

// A list failure is propagated so the caller (initial seed) aborts the attempt and
// reconnects rather than treating an empty result as authoritative.
func TestSeedRoleBindings_ListErrorPropagates(t *testing.T) {
	srv := &listRoleBindingServer{listErr: status.Error(codes.Unavailable, "boom")}
	conn := newRoleBindingWatchConn(t, srv)
	client := pb.NewRoleBindingServiceClient(conn)
	sink := &recordingRBSink{}

	if err := seedRoleBindings(context.Background(), client, sink, "cluster-x"); err == nil {
		t.Fatal("seedRoleBindings should propagate a list error")
	}
	if len(sink.events) != 0 {
		t.Fatalf("no bindings should be enqueued on a list error, got %d", len(sink.events))
	}
}

// There is no unfiltered mode: an empty identity is refused before any stream
// is opened.
func TestWatchRoleBindings_RequiresClusterID(t *testing.T) {
	srv := &recordingRoleBindingServer{opened: make(chan *string, 1)}
	conn := newRoleBindingWatchConn(t, srv)

	queue := NewRoleBindingReconcileQueue(context.Background(), noopRoleBindingHandler{}, conn, "")
	defer queue.Stop()
	err := WatchRoleBindings(context.Background(), conn, queue, "", 0, 0)
	if !errors.Is(err, ErrMissingClusterID) {
		t.Fatalf("WatchRoleBindings with empty cluster id: err = %v, want ErrMissingClusterID", err)
	}
	select {
	case got := <-srv.opened:
		t.Fatalf("stream opened with cluster_id %v; an empty identity must never watch", got)
	default:
	}
}

type roleBindingEventRecorder struct {
	mu     sync.Mutex
	events []Event[*pb.RoleBinding]
}

func (r *roleBindingEventRecorder) Handle(_ context.Context, ev Event[*pb.RoleBinding]) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
	return nil
}

func (r *roleBindingEventRecorder) snapshot() []Event[*pb.RoleBinding] {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event[*pb.RoleBinding](nil), r.events...)
}

func (r *roleBindingEventRecorder) waitFor(t *testing.T, n int) []Event[*pb.RoleBinding] {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if events := r.snapshot(); len(events) >= n {
			return events
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("handler saw %d events, want %d", len(r.snapshot()), n)
	return nil
}

func gatewayBinding(id, gatewayID string) *pb.RoleBinding {
	return &pb.RoleBinding{Metadata: &pb.ObjectReference{Id: id}, GatewayId: &gatewayID, RoleName: "gateway:owner", Username: "owner"}
}

func waitForRoleBindingTombstone(t *testing.T, q *reconcileQueue[*pb.RoleBinding], id string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		q.mu.Lock()
		cur := q.latest[id]
		q.mu.Unlock()
		if cur.Type == EventDeleted && cur.Resource == nil {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("%s never collapsed to a tombstone", id)
}

// Verifies: GTW-BKP-11.05
// The gateway's deletion leaves a delete tombstone for each of its bindings,
// and the restore undeletes the bindings under the same IDs. Without
// ReactivateGateway every later event for those IDs (the reactivation's create
// events and every resync) is dropped and the owners never get their roles on
// the recreated gateway client. ReactivateGateway re-drives only the
// reactivated gateway's bindings; other tombstones keep blocking stale events.
func TestRoleBindingQueueReactivateGatewaySupersedesTombstones(t *testing.T) {
	restored, other := gatewayBinding("rb-restored", "gw-restored"), gatewayBinding("rb-other", "gw-other")
	srv := &listRoleBindingServer{items: []*pb.RoleBinding{restored, other}, gotFilter: make(chan *string, 1)}
	conn := newRoleBindingWatchConn(t, srv)
	rec := &roleBindingEventRecorder{}
	queue := NewRoleBindingReconcileQueue(context.Background(), rec, conn, "cluster-x")
	defer queue.Stop()

	for _, rb := range []*pb.RoleBinding{restored, other} {
		queue.q.enqueue(Event[*pb.RoleBinding]{Type: EventDeleted, ResourceID: rb.GetMetadata().GetId(), Resource: rb})
	}
	rec.waitFor(t, 2)
	waitForRoleBindingTombstone(t, queue.q, "rb-restored")
	waitForRoleBindingTombstone(t, queue.q, "rb-other")

	// The reactivation's create event and a resync both arrive while the
	// tombstones are in place: they are dropped.
	queue.q.enqueue(Event[*pb.RoleBinding]{Type: EventCreated, ResourceID: "rb-restored", Resource: restored})
	if err := seedRoleBindings(context.Background(), queue.client, queue.q, "cluster-x"); err != nil {
		t.Fatal(err)
	}
	<-srv.gotFilter
	time.Sleep(50 * time.Millisecond)
	if n := len(rec.snapshot()); n != 2 {
		t.Fatalf("events for tombstoned bindings reached the handler (%d events)", n)
	}

	if err := queue.ReactivateGateway(context.Background(), "gw-restored"); err != nil {
		t.Fatalf("ReactivateGateway: %v", err)
	}
	if got := <-srv.gotFilter; got == nil || *got != "cluster-x" {
		t.Fatalf("ReactivateGateway list cluster_id = %v, want %q", got, "cluster-x")
	}
	events := rec.waitFor(t, 3)
	if got := events[2]; got.ResourceID != "rb-restored" || got.Type == EventDeleted || got.Resource.GetGatewayId() != "gw-restored" {
		t.Fatalf("re-driven event = %+v, want the restored binding", got)
	}

	// Once superseded, the restored binding's later events are reconciled; the
	// other gateway's binding stays blocked.
	queue.q.enqueue(Event[*pb.RoleBinding]{Type: EventUpdated, ResourceID: "rb-restored", Resource: restored})
	queue.q.enqueue(Event[*pb.RoleBinding]{Type: EventUpdated, ResourceID: "rb-other", Resource: other})
	rec.waitFor(t, 4)
	time.Sleep(50 * time.Millisecond)
	for _, ev := range rec.snapshot()[2:] {
		if ev.ResourceID != "rb-restored" {
			t.Fatalf("event for %s reached the handler; a binding of a gateway that was not reactivated must keep its tombstone", ev.ResourceID)
		}
	}
}

// A binding whose delete has not been reconciled is not superseded: the
// caller retries.
func TestRoleBindingQueueReactivateGatewayRefusesPendingDelete(t *testing.T) {
	rb := gatewayBinding("rb-1", "gw-1")
	conn := newRoleBindingWatchConn(t, &listRoleBindingServer{items: []*pb.RoleBinding{rb}})
	q := newReconcileQueue(context.Background(), "RoleBinding", &roleBindingEventRecorder{}, withWorkers[*pb.RoleBinding](0))
	defer q.stop()
	queue := &RoleBindingReconcileQueue{q: q, client: pb.NewRoleBindingServiceClient(conn), clusterID: "cluster-x"}
	q.enqueue(Event[*pb.RoleBinding]{Type: EventDeleted, ResourceID: "rb-1", Resource: rb})
	if err := queue.ReactivateGateway(context.Background(), "gw-1"); err == nil {
		t.Fatal("a pending delete must not be superseded")
	}
}
