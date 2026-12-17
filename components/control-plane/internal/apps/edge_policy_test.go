package apps

import (
	"context"
	"errors"
	core "k8s.io/api/core/v1"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
)

type recordingPublisher struct {
	calls atomic.Int64
	fail  atomic.Bool
}

func (p *recordingPublisher) Publish(context.Context, string, appsverifier.Workload, appsverifier.Publication) error {
	p.calls.Add(1)
	if p.fail.Load() {
		return errors.New("offline")
	}
	return nil
}

// Verifies: OSG-SVCX-33.01
func TestPolicyDeliveryQuiescesAfterCompleteWithdrawal(t *testing.T) {
	p := &recordingPublisher{}
	d := policyDelivery{client: p}
	c := &controller{inspection: &activeConfirmer{}}
	snap := &inspection{ready: []*core.Pod{{}, {}}, replicas: map[string]bool{"a": true, "b": true}, until: time.Now().Add(time.Minute)}
	send := func(want int64, failed bool) {
		t.Helper()
		err := d.send(t.Context(), c, snap, appsverifier.Publication{})
		if (err != nil) != failed || p.calls.Load() != want {
			t.Fatalf("calls=%d error=%v", p.calls.Load(), err)
		}
	}
	send(0, false)
	c.inspection.latest.Store(snap)
	p.fail.Store(true)
	send(2, true)
	p.fail.Store(false)
	send(4, false)
	for range 1000 {
		send(4, false)
	}
	next := *snap
	next.replicas = map[string]bool{"a": true, "c": true}
	c.inspection.latest.Store(&next)
	send(4, false)
	snap = &next
	send(6, false)
}
