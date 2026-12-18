package apps

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const leaseBatchSize = 256

// One cluster heartbeat covers all current revisions, including empty and
// disconnected inventories. A positive answer also tells the controller that
// no policy change or restart command is waiting (OSG-SVCX-32).
func (c *controller) renewLeases(ctx context.Context, client pb.GatewayServiceClient, clusterID string) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitterDelay(3 * time.Second)):
		}
		c.renewFleet(ctx, client, clusterID)
	}
}

func (c *controller) renewFleet(ctx context.Context, client pb.GatewayServiceClient, clusterID string) {
	c.mu.RLock()
	leases := make([]*pb.ServiceLease, 0, len(c.pending))
	for _, e := range c.pending {
		if e.lease != nil {
			leases = append(leases, e.lease)
		}
	}
	c.mu.RUnlock()
	// Random map order distributes slow calls across the fleet. One deadline
	// and no overlapping cycles bound API load even during a hub outage.
	call, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	defer wg.Wait()
	for batch := range slices.Chunk(leases, leaseBatchSize) {
		select {
		case <-call.Done():
			return
		case slots <- struct{}{}:
		}
		wg.Go(func() {
			defer func() { <-slots }()
			started := time.Now()
			reply, err := client.SyncServiceLeases(call, &pb.SyncServiceLeasesRequest{ClusterId: clusterID, Leases: batch})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				cpotel.ServiceEvent(ctx, "inventory_error", 1)
				slog.WarnContext(ctx, "Service lease renewal failed", "code", status.Code(err))
				// No snapshot fan-out on transport errors. Each gateway's last
				// confirmed deadline remains the hard limit for requests and streams.
				if transientSync(err) {
					return
				}
			}
			c.acceptLeases(batch, reply.GetRenewed(), started, err)
		})
	}
}

func (c *controller) acceptLeases(batch []*pb.ServiceLease, renewed []string, started time.Time, err error) {
	accepted := make(map[string]bool, len(renewed))
	for _, name := range renewed {
		accepted[name] = true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, lease := range batch {
		name := lease.Namespace
		ev := c.pending[name]
		// A full snapshot, disconnect or gateway replacement supersedes an
		// in-flight pulse even if the same opaque revision appears again.
		if ev == nil || ev.lease != lease {
			continue
		}
		if err == nil && accepted[name] {
			c.syncExpiry[name] = started.Add(syncLifetime)
			continue
		}
		// A mixed-version hub can route this call to an old peer. Keep
		// only the original deadline while requesting a compatibility report.
		legacy := status.Code(err) == codes.Unimplemented
		if !legacy {
			delete(c.syncExpiry, name)
			notify(c.edgeChanged)
		}
		if err == nil || legacy {
			ev.lease = nil
			notify(ev.refresh)
		}
	}
}
