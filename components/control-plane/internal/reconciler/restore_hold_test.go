package reconciler

import (
	"context"
	"errors"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/restorehold"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
)

// Verifies: GTW-BKP-11.03
// A reactivated gateway whose restore has not completed its steps 1-5 is not
// provisioned: Handle returns before touching Kubernetes, the database, or
// Keycloak (the reconciler has none of them, so any provisioning call would
// fail the test).
func TestGatewayHandleHeldByRestoreProvisionsNothing(t *testing.T) {
	hold := restorehold.New(nil)
	hold.Hold("gw-1", "restore-1")
	r := &GatewayReconciler{active: make(map[string]struct{})}
	r.SetRestoreHold(hold)

	event := watcher.Event[*pb.Gateway]{
		Type:       watcher.EventUpdated,
		ResourceID: "gw-1",
		Resource: &pb.Gateway{
			Metadata:   &pb.ObjectReference{Id: "gw-1"},
			Name:       "restored",
			Namespace:  "openshell-0011",
			Generation: 3,
		},
	}
	if err := r.Handle(t.Context(), event); err != nil {
		t.Fatalf("Handle() error = %v, want held no-op", err)
	}
}

type failingHold struct{}

func (failingHold) Held(context.Context, string) (string, bool, error) {
	return "", false, errors.New("restore records unavailable")
}

func TestGatewayHandleRetriesWhenHoldStateUnknown(t *testing.T) {
	r := &GatewayReconciler{active: make(map[string]struct{})}
	r.SetRestoreHold(failingHold{})
	event := watcher.Event[*pb.Gateway]{
		Type:       watcher.EventUpdated,
		ResourceID: "gw-1",
		Resource:   &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-1"}, Namespace: "openshell-0011", Generation: 1},
	}
	if err := r.Handle(t.Context(), event); err == nil {
		t.Fatal("an unknown hold state must be retried, not provisioned")
	}
}

// A held gateway has no workload, and a failed restore's gateway keeps the
// status naming it, so the health sweep skips it (GTW-BKP-11). The sweep has
// no clients here, so touching the gateway would fail the test.
func TestHealthSweepSkipsHeldGateways(t *testing.T) {
	hold := restorehold.New(nil)
	hold.Hold("gw-1", "restore-1")
	h := &GatewayHealthReconciler{}
	h.SetRestoreHold(hold)
	h.reconcileGateways(t.Context(), nil, []*pb.Gateway{{Metadata: &pb.ObjectReference{Id: "gw-1"}}})
}
