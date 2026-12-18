package psaidentity

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
)

// skippedFrames are frames a PlatformServiceAccount watch consumer must skip: a
// heartbeat, a type this control plane does not know, and an unspecified type.
// The last two carry an account, so a consumer that mapped them to a create
// would change its state.
func skippedFrames() []*pb.WatchImportedPlatformServiceAccountsResponse {
	return []*pb.WatchImportedPlatformServiceAccountsResponse{
		{Type: pb.EventType_EVENT_TYPE_HEARTBEAT},
		{Type: pb.EventType(9), ResourceId: "Unknown1", Account: account("Unknown1", 1)},
		{Type: pb.EventType_EVENT_TYPE_UNSPECIFIED, ResourceId: "Unknown2", Account: account("Unknown2", 1)},
	}
}

func requireOptIn(t *testing.T, api *fakeAPI) {
	t.Helper()
	if got := api.WatchMetadata().Get(watchheartbeat.MetadataKey); !slices.Equal(got, []string{watchheartbeat.MetadataValue}) {
		t.Fatalf("watch metadata %s = %v, want [%s]", watchheartbeat.MetadataKey, got, watchheartbeat.MetadataValue)
	}
}

// A heartbeat or an unknown frame leaves the desired-state map, the deleted
// set, and the change sequence as they were; the next resource event is still
// applied. The watch asks for heartbeats.
// Verifies: CTRL-WHB-06.01, CTRL-WHB-07.04, CTRL-WHB-08.01
func TestWatchOnceSkipsHeartbeatAndUnknownFrames(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	ctx, cancel := context.WithCancel(h.ctx)
	done := make(chan error, 1)
	go func() { done <- h.r.watchOnce(ctx) }()

	for _, frame := range skippedFrames() {
		h.api.events <- frame
	}
	// A resource event after the skipped frames marks the point where they
	// have all been read.
	h.api.events <- &pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_CREATED, ResourceId: "Second1", Account: account("Second1", 1)}

	deadline := time.Now().Add(5 * time.Second)
	for {
		h.r.mu.Lock()
		_, applied := h.r.desired["Second1"]
		h.r.mu.Unlock()
		if applied {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the resource event after the skipped frames was not applied")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done //nolint:errcheck // The stream ends because the test cancelled it.

	h.r.mu.Lock()
	defer h.r.mu.Unlock()
	if h.r.eventSeq != 1 {
		t.Fatalf("eventSeq = %d, want 1: only the resource event counts", h.r.eventSeq)
	}
	if got := slices.Sorted(maps.Keys(h.r.changedAt)); !slices.Equal(got, []string{"Second1"}) {
		t.Fatalf("changedAt keys = %v, want [Second1]", got)
	}
	if len(h.r.seenDeleted) != 0 {
		t.Fatalf("seenDeleted = %v, want empty", h.r.seenDeleted)
	}
	if got := slices.Sorted(maps.Keys(h.r.desired)); !slices.Equal(got, slices.Sorted(slices.Values([]string{"Second1", testID}))) {
		t.Fatalf("desired keys = %v, want Second1 and %s", got, testID)
	}
	requireOptIn(t, h.api)
}

// The not-configured reporter reports nothing for a heartbeat or an unknown
// frame, and still reports the next resource event. Its watch asks for
// heartbeats.
// Verifies: CTRL-WHB-06.01, CTRL-WHB-07.04, CTRL-WHB-08.01
func TestNotConfiguredReporterSkipsHeartbeatAndUnknownFrames(t *testing.T) {
	api := newFakeAPI()
	for _, frame := range skippedFrames() {
		if frame.Account != nil {
			api.put(frame.Account)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- (&NotConfiguredReporter{API: api}).watchOnce(ctx) }()

	// Wait until the initial pass has reported the stored accounts, then clear
	// their conditions so a report caused by a skipped frame is visible.
	deadline := time.Now().Add(5 * time.Second)
	for len(api.get("Unknown1").GetConditions()) == 0 || len(api.get("Unknown2").GetConditions()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("initial pass did not report")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, id := range []string{"Unknown1", "Unknown2"} {
		a := api.get(id)
		a.Conditions = nil
		a.Generation = 2
		api.put(a)
	}
	reports := len(api.Reports())

	for _, frame := range skippedFrames() {
		if frame.Account != nil {
			frame.Account = api.get(frame.ResourceId)
		}
		api.events <- frame
	}
	added := account("Added", 1)
	api.put(added)
	api.events <- &pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_CREATED, ResourceId: "Added", Account: added}
	deadline = time.Now().Add(5 * time.Second)
	for len(api.get("Added").GetConditions()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the resource event after the skipped frames was not reported")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done //nolint:errcheck // The stream ends because the test cancelled it.

	if got := len(api.Reports()) - reports; got != 1 {
		t.Fatalf("reports after the skipped frames = %d, want 1 (the resource event only)", got)
	}
	requireOptIn(t, api)
}
