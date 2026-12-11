package reconciler

import (
	"context"
	"errors"
	"reflect"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// getCIProviderSvc answers GetCIProvider from a fixed table: an entry with a
// nil error means the provider exists.
type getCIProviderSvc struct {
	recordingCIProviderSvc
	get map[string]error
}

func (f *getCIProviderSvc) GetCIProvider(_ context.Context, req *pb.GetCIProviderRequest, _ ...grpc.CallOption) (*pb.GetCIProviderResponse, error) {
	err, ok := f.get[req.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "not found")
	}
	if err != nil {
		return nil, err
	}
	return &pb.GetCIProviderResponse{}, nil
}

func upsertNamed(t *testing.T, r *CIProviderReconciler, id, name string) {
	t.Helper()
	p := githubActionsProvider()
	p.Metadata = &pb.ObjectReference{Id: id}
	p.Name = name
	if err := r.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventUpdated, ResourceID: id, Resource: p}); err != nil {
		t.Fatalf("Handle upsert %s: %v", id, err)
	}
}

// A renamed provider drops the series of its old name; a delete event of a
// provider the reconciler never saw removes nothing.
// Verifies: PLAT-CITR-21.06
func TestBrokerOnlyExchange_RenameAndUnknownDelete(t *testing.T) {
	server, _ := newFakeExchangeKeycloak(t)
	r := brokerCheckReconciler(server, &recordingCIProviderSvc{})
	probe := &recordingBrokerProbe{}
	r.SetBrokerOnlyExchangeProbe(probe)

	upsertNamed(t, r, "prov-1", "old-name")
	upsertNamed(t, r, "prov-1", "new-name")
	if !reflect.DeepEqual(probe.removed, []string{"old-name"}) {
		t.Fatalf("removed after rename = %v, want [old-name]", probe.removed)
	}

	if err := r.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventDeleted, ResourceID: "never-seen"}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !reflect.DeepEqual(probe.removed, []string{"old-name"}) {
		t.Fatalf("removed after unknown delete = %v", probe.removed)
	}

	if err := r.Handle(t.Context(), watcher.Event[*pb.CIProvider]{Type: watcher.EventDeleted, ResourceID: "prov-1"}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !reflect.DeepEqual(probe.removed, []string{"old-name", "new-name"}) {
		t.Fatalf("removed after delete = %v", probe.removed)
	}
}

// A resync removes the series of a provider whose delete event the watch
// missed, but only after a point read returns NotFound. A provider the LIST
// missed but that still exists, and a provider whose read fails, keep theirs.
// Verifies: PLAT-CITR-21.06
func TestBrokerOnlyExchange_PruneAfterResync(t *testing.T) {
	server, _ := newFakeExchangeKeycloak(t)
	svc := &getCIProviderSvc{get: map[string]error{
		"prov-live":  nil,
		"prov-flaky": errors.New("connection reset"),
	}}
	r := brokerCheckReconciler(server, svc)
	probe := &recordingBrokerProbe{}
	r.SetBrokerOnlyExchangeProbe(probe)

	upsertNamed(t, r, "prov-listed", "listed")
	upsertNamed(t, r, "prov-live", "live")
	upsertNamed(t, r, "prov-flaky", "flaky")
	upsertNamed(t, r, "prov-gone", "gone")

	r.PruneCIProviders(t.Context(), map[string]struct{}{"prov-listed": {}})
	if !reflect.DeepEqual(probe.removed, []string{"gone"}) {
		t.Fatalf("removed = %v, want [gone]", probe.removed)
	}

	// The flaky provider is checked again on the next resync.
	svc.get["prov-flaky"] = status.Error(codes.NotFound, "not found")
	r.PruneCIProviders(t.Context(), map[string]struct{}{"prov-listed": {}})
	if !reflect.DeepEqual(probe.removed, []string{"gone", "flaky"}) {
		t.Fatalf("removed = %v, want [gone flaky]", probe.removed)
	}
}
