package watcher

import (
	"context"
	"sync"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type gatewayEventRecorder struct {
	mu     sync.Mutex
	events []Event[*pb.Gateway]
}

func (r *gatewayEventRecorder) Handle(_ context.Context, ev Event[*pb.Gateway]) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
	return nil
}

func (r *gatewayEventRecorder) snapshot() []Event[*pb.Gateway] {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event[*pb.Gateway](nil), r.events...)
}

func (r *gatewayEventRecorder) waitFor(t *testing.T, n int) []Event[*pb.Gateway] {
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

func gatewayAt(id string, at time.Time, phase string) *pb.Gateway {
	return &pb.Gateway{
		Metadata: &pb.ObjectReference{Id: id, UpdatedAt: timestamppb.New(at)},
		Phase:    &phase,
	}
}

// Verifies: GTW-DEL-12.01
// A gateway reactivated by a restore supersedes its delete tombstone and is
// reconciled, while stale pre-deletion events stay blocked, for it and for a
// gateway that was not reactivated.
func TestGatewayQueueReactivateSupersedesTombstone(t *testing.T) {
	rec := &gatewayEventRecorder{}
	queue := NewGatewayReconcileQueue(context.Background(), rec, 1)
	defer queue.Stop()

	base := time.Now()
	for _, id := range []string{"gw-restored", "gw-other"} {
		queue.q.enqueue(Event[*pb.Gateway]{Type: EventDeleted, ResourceID: id, Resource: gatewayAt(id, base, "Running")})
	}
	rec.waitFor(t, 2)
	for _, id := range []string{"gw-restored", "gw-other"} {
		deadline := time.Now().Add(2 * time.Second)
		for {
			queue.q.mu.Lock()
			cur := queue.q.latest[id]
			queue.q.mu.Unlock()
			if cur.Type == EventDeleted && cur.Resource == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s never collapsed to a tombstone", id)
			}
			time.Sleep(time.Millisecond)
		}
	}

	stale := base.Add(-time.Minute)
	queue.q.enqueue(Event[*pb.Gateway]{Type: EventUpdated, ResourceID: "gw-other", Resource: gatewayAt("gw-other", stale, "Running")})
	queue.q.enqueue(Event[*pb.Gateway]{Type: EventUpdated, ResourceID: "gw-restored", Resource: gatewayAt("gw-restored", stale, "Running")})
	time.Sleep(50 * time.Millisecond)
	if n := len(rec.snapshot()); n != 2 {
		t.Fatalf("stale events reached the handler (%d events)", n)
	}

	if !queue.Reactivate(gatewayAt("gw-restored", base.Add(time.Minute), "Pending")) {
		t.Fatal("Reactivate must supersede a completed delete's tombstone")
	}
	events := rec.waitFor(t, 3)
	got := events[2]
	if got.ResourceID != "gw-restored" || got.Type == EventDeleted {
		t.Fatalf("reactivated event = %+v", got)
	}
	if got.Resource.Phase != nil {
		t.Fatal("the reactivation must be forced past the phase gate")
	}

	// A stale pre-deletion event is still older than the reactivated payload.
	queue.q.enqueue(Event[*pb.Gateway]{Type: EventUpdated, ResourceID: "gw-restored", Resource: gatewayAt("gw-restored", stale, "Running")})
	queue.q.enqueue(Event[*pb.Gateway]{Type: EventUpdated, ResourceID: "gw-other", Resource: gatewayAt("gw-other", stale, "Running")})
	time.Sleep(50 * time.Millisecond)
	if n := len(rec.snapshot()); n != 3 {
		t.Fatalf("stale events after reactivation reached the handler (%d events)", n)
	}
	queue.q.mu.Lock()
	other := queue.q.latest["gw-other"]
	queue.q.mu.Unlock()
	if other.Type != EventDeleted {
		t.Fatal("a gateway that was not reactivated must keep its tombstone")
	}
}

func TestGatewayQueueReactivateRefusesPendingDelete(t *testing.T) {
	q := newReconcileQueue(context.Background(), "Gateway", &gatewayEventRecorder{}, withWorkers[*pb.Gateway](0))
	defer q.stop()
	queue := &GatewayReconcileQueue{q: q}
	q.enqueue(Event[*pb.Gateway]{Type: EventDeleted, ResourceID: "gw-1", Resource: gatewayAt("gw-1", time.Now(), "Running")})
	if queue.Reactivate(gatewayAt("gw-1", time.Now().Add(time.Minute), "Pending")) {
		t.Fatal("a pending teardown must not be superseded")
	}
}
