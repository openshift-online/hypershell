package psaidentity

import (
	"context"
	"errors"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// Without the namespace setting every imported account reports
// IdentityReady=False/NotConfigured, once per generation, and no Keycloak
// call is made.
// Verifies: PLAT-PSA-29.20
func TestNotConfiguredReporter(t *testing.T) {
	deleting := account("Leaving", 1)
	deleting.Status = statusDeleting
	api := newFakeAPI(account(testID, 1), account("Second", 3), deleting)
	reporter := &NotConfiguredReporter{API: api}
	if err := reporter.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{testID, "Second"} {
		c := lastCondition(t, api, id)
		if c.GetStatus() != "False" || c.GetReason() != ReasonNotConfigured || c.GetMessage() != NotConfiguredMessage ||
			c.GetObservedGeneration() != api.get(id).GetGeneration() {
			t.Fatalf("%s condition = %+v", id, c)
		}
	}
	if len(api.get("Leaving").GetConditions()) != 0 {
		t.Fatal("a deleting account was reported")
	}
	reports := len(api.Reports())
	if err := reporter.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(api.Reports()) != reports {
		t.Fatal("an unchanged condition was written again")
	}
	// A new generation is reported again.
	bumped := api.get(testID)
	bumped.Generation = 2
	api.put(bumped)
	if err := reporter.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := lastCondition(t, api, testID).GetObservedGeneration(); got != 2 {
		t.Fatalf("observed generation = %d, want 2", got)
	}
}

// A watch event is reported without waiting for the resync.
// Verifies: PLAT-PSA-29.20
func TestNotConfiguredReporterFollowsWatch(t *testing.T) {
	api := newFakeAPI()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); (&NotConfiguredReporter{API: api, Resync: time.Hour}).Run(ctx) }()
	added := account("Added", 1)
	api.put(added)
	api.events <- &pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_CREATED, ResourceId: "Added", Account: added}
	deadline := time.Now().Add(5 * time.Second)
	for len(api.get("Added").GetConditions()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("watch event not reported")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

// A failed report of one account does not stop the others and is returned.
func TestNotConfiguredReporterCollectsFailures(t *testing.T) {
	api := newFakeAPI(account(testID, 1))
	api.listErr = errors.New("api down")
	if err := (&NotConfiguredReporter{API: api}).Pass(context.Background()); err == nil {
		t.Fatal("a failed list must be returned")
	}
}

// The reporter never replaces a condition that a control plane with the
// namespace setting wrote, so a spoke and the hub cannot flip it forever.
// Verifies: PLAT-PSA-29.20
func TestNotConfiguredReporterKeepsTheHubCondition(t *testing.T) {
	ready := account(testID, 1)
	ready.Conditions = []*pb.PlatformServiceAccountCondition{newCondition("True", ReasonReady, "match", 1)}
	stale := account("Stale", 2)
	stale.Conditions = []*pb.PlatformServiceAccountCondition{newCondition("False", ReasonNotConfigured, NotConfiguredMessage, 1)}
	api := newFakeAPI(ready, stale)
	if err := (&NotConfiguredReporter{API: api}).Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := lastCondition(t, api, testID).GetReason(); got != ReasonReady {
		t.Fatalf("hub condition replaced by %s", got)
	}
	if got := lastCondition(t, api, "Stale").GetObservedGeneration(); got != 2 {
		t.Fatalf("NotConfigured observed generation = %d, want 2", got)
	}
}
