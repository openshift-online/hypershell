package gateways

import (
	"context"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// lockedReadDao returns the value stored when the service reads under the
// advisory lock and records what the DAO is asked to write.
type lockedReadDao struct {
	*gatewayDaoMock
	stored  Gateway
	changed any
	saved   *Gateway
}

func (d *lockedReadDao) Get(context.Context, string) (*Gateway, error) {
	current := d.stored
	return &current, nil
}

func (d *lockedReadDao) Replace(ctx context.Context, gateway *Gateway) (*Gateway, error) {
	d.changed = ctx.Value(exposureChangedKey{})
	d.saved = gateway
	return gateway, nil
}

type noLocks struct{}

func (noLocks) NewAdvisoryLock(context.Context, string, db.LockType) (string, error) {
	return "owner", nil
}
func (noLocks) NewNonBlockingLock(context.Context, string, db.LockType) (string, bool, error) {
	return "owner", true, nil
}
func (noLocks) Unlock(context.Context, string) {}

type recordedEvents struct{ services.EventService }

func (recordedEvents) Create(_ context.Context, event *api.Event) (*api.Event, *errors.ServiceError) {
	return event, nil
}

// A PATCH decides whether the exposure setting changes against the value
// stored under the gateway's advisory lock, not the handler's earlier read.
// Two concurrent PATCHes that both read false (A sends true, B sends false)
// must count B as a change once A has committed true, so B advances the
// exposure generation and runs the opt-out (review finding 4).
//
// Verifies: OSG-SVCX-03, OSG-SVXT-04
func TestExposureChangeDecidedUnderLock(t *testing.T) {
	cases := []struct {
		name     string
		stored   *bool
		incoming bool
		want     bool
	}{
		{"concurrent enable committed first, then stale disable", ptrBool(true), false, true},
		{"concurrent disable committed first, then stale enable", ptrBool(false), true, true},
		{"resend of the stored value", ptrBool(false), false, false},
		{"first choice on a never evaluated gateway", nil, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stored := *managedGateway()
			stored.ID = "gw-1"
			stored.ServiceDiscoveryEnabled = tc.stored
			dao := &lockedReadDao{gatewayDaoMock: NewMockGatewayDao(), stored: stored}
			svc := &sqlGatewayService{lockFactory: noLocks{}, gatewayDao: dao, events: recordedEvents{}}
			// The handler read the gateway before the other PATCH committed.
			incoming := stored
			incoming.ServiceDiscoveryEnabled = ptrBool(tc.incoming)
			if _, err := svc.Replace(withManager(), &incoming); err != nil {
				t.Fatalf("replace: %v", err)
			}
			if got := dao.changed == true; got != tc.want {
				t.Fatalf("exposure change = %v, want %v", got, tc.want)
			}
			if dao.saved.ServiceDiscoveryEnabled == nil || *dao.saved.ServiceDiscoveryEnabled != tc.incoming {
				t.Fatalf("stored setting = %v, want %v", dao.saved.ServiceDiscoveryEnabled, tc.incoming)
			}
		})
	}
}

// A write that is not the owner/admin exposure PATCH never reports a change.
func TestNonManagerWriteNeverChangesExposure(t *testing.T) {
	stored := *managedGateway()
	stored.ID = "gw-1"
	stored.ServiceDiscoveryEnabled = ptrBool(true)
	dao := &lockedReadDao{gatewayDaoMock: NewMockGatewayDao(), stored: stored}
	svc := &sqlGatewayService{lockFactory: noLocks{}, gatewayDao: dao, events: recordedEvents{}}
	incoming := stored
	if _, err := svc.Replace(context.Background(), &incoming); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if dao.changed == true {
		t.Fatal("a non-manager write reported an exposure change")
	}
}
