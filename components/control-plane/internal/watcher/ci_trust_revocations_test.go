package watcher

import (
	"context"
	"fmt"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// fakeCITrustRecoveryHandler is a CITrust handler that revokes durably.
type fakeCITrustRecoveryHandler struct {
	pending    []*pb.CITrust
	pendingErr error
	sweeps     int
}

func (h *fakeCITrustRecoveryHandler) Handle(context.Context, Event[*pb.CITrust]) error { return nil }

func (h *fakeCITrustRecoveryHandler) ListPendingRevocations(context.Context) ([]*pb.CITrust, error) {
	return h.pending, h.pendingErr
}

func (h *fakeCITrustRecoveryHandler) SweepOrphans(context.Context) error {
	h.sweeps++
	return nil
}

// Verifies: PLAT-CITR-29.03
func TestSeedCITrustsAndRevocations_QueuesPendingTombstonesAsDeletes(t *testing.T) {
	srv := &listCITrustServer{items: []*pb.CITrust{ctWithID("live-1")}}
	client := pb.NewCITrustServiceClient(newCITrustWatchConn(t, srv))
	tomb := &pb.CITrust{Metadata: &pb.ObjectReference{Id: "tomb-1"}, Deleted: true}
	handler := &fakeCITrustRecoveryHandler{pending: []*pb.CITrust{tomb}}
	sink := &recordingCTSink{}

	if err := seedCITrustsAndRevocations(t.Context(), client, handler, sink); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(sink.events) != 2 {
		t.Fatalf("enqueued %d events, want 2", len(sink.events))
	}
	if sink.events[0].Type != EventUpdated || sink.events[0].ResourceID != "live-1" {
		t.Errorf("first event = %+v, want an update of live-1", sink.events[0])
	}
	if ev := sink.events[1]; ev.Type != EventDeleted || ev.ResourceID != "tomb-1" || ev.Resource != tomb {
		t.Errorf("second event = %+v, want a delete of tomb-1 carrying the tombstone", ev)
	}
}

// Verifies: PLAT-CITR-29
func TestSeedCITrustsAndRevocations_OlderAPIServerIsSkipped(t *testing.T) {
	srv := &listCITrustServer{}
	client := pb.NewCITrustServiceClient(newCITrustWatchConn(t, srv))
	handler := &fakeCITrustRecoveryHandler{pendingErr: fmt.Errorf("list: %w", status.Error(codes.Unimplemented, "unknown method"))}
	if err := seedCITrustsAndRevocations(t.Context(), client, handler, &recordingCTSink{}); err != nil {
		t.Fatalf("an API server without ListPendingCITrustRevocations must not fail the seed: %v", err)
	}

	handler.pendingErr = status.Error(codes.Unavailable, "down")
	if err := seedCITrustsAndRevocations(t.Context(), client, handler, &recordingCTSink{}); err == nil {
		t.Fatal("a failed pending read must fail the seed so the watch retries")
	}
}

// A handler that does not revoke durably seeds only the live trusts.
func TestSeedCITrustsAndRevocations_PlainHandler(t *testing.T) {
	srv := &listCITrustServer{items: []*pb.CITrust{ctWithID("live-1")}}
	client := pb.NewCITrustServiceClient(newCITrustWatchConn(t, srv))
	sink := &recordingCTSink{}
	plain := plainCITrustHandler{}
	if err := seedCITrustsAndRevocations(t.Context(), client, plain, sink); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(sink.events) != 1 {
		t.Errorf("enqueued %d events, want 1", len(sink.events))
	}
}

type plainCITrustHandler struct{}

func (plainCITrustHandler) Handle(context.Context, Event[*pb.CITrust]) error { return nil }
