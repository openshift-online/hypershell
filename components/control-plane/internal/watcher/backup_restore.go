package watcher

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// backupRestoreSeedPageSize is the page size of the GatewayBackup and
// GatewayRestore seed lists (the server caps a page at 500).
const backupRestoreSeedPageSize = 500

// WatchGatewayBackups streams GatewayBackup events for this control plane's
// cluster and drives each through a reconcile queue, seeding from
// ListGatewayBackups on every (re)connect and re-listing every resyncInterval
// while connected (CTRL-CORE-23, STD-RCON-05). The stream and the list are
// filtered to clusterID, so a controller sees only the backups it runs
// (GTW-BKP-03.02). Delete events are delivered to the handler so it can
// remove the backup's objects (GTW-BKP-15).
func WatchGatewayBackups(ctx context.Context, conn *grpc.ClientConn, handler Handler[*pb.GatewayBackup], clusterID string, idleTimeout, resyncInterval time.Duration) error {
	clusterFilter, err := ClusterFilter(clusterID)
	if err != nil {
		return err
	}
	client := pb.NewGatewayBackupServiceClient(conn)
	rq := newReconcileQueue(ctx, "GatewayBackup", handler)
	defer rq.stop()
	deletedSeeded := false
	return watchSeeded(ctx, "GatewayBackup", idleTimeout, resyncInterval,
		func(ctx context.Context) (func() (*Event[*pb.GatewayBackup], error), func() error, error) {
			stream, err := client.WatchGatewayBackups(ctx, &pb.WatchGatewayBackupsRequest{ClusterId: clusterFilter})
			if err != nil {
				return nil, nil, fmt.Errorf("starting gateway backup watch: %w", err)
			}
			recv := func() (*Event[*pb.GatewayBackup], error) {
				event, err := stream.Recv()
				if err != nil {
					return nil, err
				}
				return &Event[*pb.GatewayBackup]{Type: toEventType(event.Type), ResourceID: event.ResourceId, Resource: event.GatewayBackup}, nil
			}
			header := func() error { _, err := stream.Header(); return err }
			return recv, header, nil
		},
		func(ctx context.Context) error {
			if err := seedGatewayBackups(ctx, client, rq, clusterFilter); err != nil {
				return err
			}
			// Deleted backups are seeded once per watch, not on every
			// resync: a failed object deletion is retried by the queue, so
			// only a restart can lose one (GTW-BKP-15).
			if deletedSeeded {
				return nil
			}
			if err := seedDeletedGatewayBackups(ctx, client, rq, clusterFilter); err != nil {
				return err
			}
			deletedSeeded = true
			return nil
		},
		rq.enqueue)
}

// WatchGatewayRestores streams GatewayRestore events for restores whose
// destination is this control plane's cluster, with the same seed and resync
// as WatchGatewayBackups (CTRL-CORE-23, CTRL-CORE-23.02).
func WatchGatewayRestores(ctx context.Context, conn *grpc.ClientConn, handler Handler[*pb.GatewayRestore], clusterID string, idleTimeout, resyncInterval time.Duration) error {
	clusterFilter, err := ClusterFilter(clusterID)
	if err != nil {
		return err
	}
	client := pb.NewGatewayRestoreServiceClient(conn)
	rq := newReconcileQueue(ctx, "GatewayRestore", handler)
	defer rq.stop()
	return watchSeeded(ctx, "GatewayRestore", idleTimeout, resyncInterval,
		func(ctx context.Context) (func() (*Event[*pb.GatewayRestore], error), func() error, error) {
			stream, err := client.WatchGatewayRestores(ctx, &pb.WatchGatewayRestoresRequest{ClusterId: clusterFilter})
			if err != nil {
				return nil, nil, fmt.Errorf("starting gateway restore watch: %w", err)
			}
			recv := func() (*Event[*pb.GatewayRestore], error) {
				event, err := stream.Recv()
				if err != nil {
					return nil, err
				}
				return &Event[*pb.GatewayRestore]{Type: toEventType(event.Type), ResourceID: event.ResourceId, Resource: event.GatewayRestore}, nil
			}
			header := func() error { _, err := stream.Header(); return err }
			return recv, header, nil
		},
		func(ctx context.Context) error { return seedGatewayRestores(ctx, client, rq, clusterFilter) },
		rq.enqueue)
}

// ListAllGatewayRestores pages through the GatewayRestores whose destination
// is clusterID. The restore hold loader uses it after a restart.
func ListAllGatewayRestores(ctx context.Context, client pb.GatewayRestoreServiceClient, clusterID string) ([]*pb.GatewayRestore, error) {
	clusterFilter, err := ClusterFilter(clusterID)
	if err != nil {
		return nil, err
	}
	var all []*pb.GatewayRestore
	for page := int32(1); ; page++ {
		resp, err := client.ListGatewayRestores(ctx, &pb.ListGatewayRestoresRequest{Page: page, Size: backupRestoreSeedPageSize, ClusterId: clusterFilter})
		if err != nil {
			return nil, fmt.Errorf("listing gateway restores: %w", err)
		}
		items := resp.GetItems()
		all = append(all, items...)
		total := int(resp.GetMetadata().GetTotal())
		if len(items) == 0 || len(items) < backupRestoreSeedPageSize || (total > 0 && len(all) >= total) {
			return all, nil
		}
	}
}

// watchSeeded is the list-then-watch loop shared by the backup and restore
// watches: open the stream, wait for the subscription header, drain events
// into the queue while seeding, then re-seed every resyncInterval until the
// stream ends. It mirrors WatchCIProviders.
func watchSeeded[T any](
	ctx context.Context,
	kind string,
	idleTimeout, resyncInterval time.Duration,
	open func(ctx context.Context) (recv func() (*Event[T], error), header func() error, err error),
	seed func(ctx context.Context) error,
	enqueue func(Event[T]),
) error {
	return watchLoop(ctx, kind, idleTimeout, func(ctx context.Context, heartbeat func()) error {
		runCtx, runCancel := context.WithCancel(ctx)
		defer runCancel()

		recv, header, err := open(runCtx)
		if err != nil {
			return err
		}
		// The API server flushes the header only after it subscribed, so a
		// seed issued after it cannot miss an event (list-watch gap).
		if err := header(); err != nil {
			return fmt.Errorf("awaiting %s watch subscription header: %w", kind, err)
		}
		heartbeat()

		streamErr := make(chan error, 1)
		go func() {
			defer close(streamErr)
			for {
				event, err := recv()
				if err == io.EOF {
					runCancel()
					streamErr <- nil
					return
				}
				if err != nil {
					runCancel()
					streamErr <- fmt.Errorf("receiving %s event: %w", kind, err)
					return
				}
				heartbeat()
				enqueue(*event)
			}
		}()

		if err := seed(runCtx); err != nil {
			if runCtx.Err() != nil {
				if recvErr := <-streamErr; recvErr != nil {
					return recvErr
				}
				return err
			}
			runCancel()
			<-streamErr
			return err
		}

		resyncDone := make(chan struct{})
		go func() {
			defer close(resyncDone)
			if resyncInterval <= 0 {
				return
			}
			ticker := time.NewTicker(resyncInterval)
			defer ticker.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
					if err := seed(runCtx); err != nil && runCtx.Err() == nil {
						slog.WarnContext(runCtx, "Resync failed, retrying next interval", "kind", kind, "error", err)
					}
				}
			}
		}()

		recvErr := <-streamErr
		runCancel()
		<-resyncDone
		return recvErr
	})
}

type gatewayBackupSeedSink interface {
	enqueue(Event[*pb.GatewayBackup])
}

type gatewayRestoreSeedSink interface {
	enqueue(Event[*pb.GatewayRestore])
}

var (
	_ gatewayBackupSeedSink  = (*reconcileQueue[*pb.GatewayBackup])(nil)
	_ gatewayRestoreSeedSink = (*reconcileQueue[*pb.GatewayRestore])(nil)
)

// seedGatewayBackups lists this cluster's backups and enqueues each, so a
// Pending backup created while the controller was down, or one left Running
// by a restart, is run (CTRL-CORE-23.01, GTW-BKP-08). Like the other seeds it
// does not prune: the stream is the authority for deletions.
func seedGatewayBackups(ctx context.Context, client pb.GatewayBackupServiceClient, sink gatewayBackupSeedSink, clusterFilter *string) error {
	var seeded int
	for page := int32(1); ; page++ {
		resp, err := client.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{Page: page, Size: backupRestoreSeedPageSize, ClusterId: clusterFilter})
		if err != nil {
			return fmt.Errorf("listing gateway backups to seed reconcile queue: %w", err)
		}
		items := resp.GetItems()
		for _, item := range items {
			if item == nil {
				continue
			}
			sink.enqueue(Event[*pb.GatewayBackup]{Type: EventUpdated, ResourceID: item.GetMetadata().GetId(), Resource: item})
			seeded++
		}
		total := int(resp.GetMetadata().GetTotal())
		if len(items) == 0 || len(items) < backupRestoreSeedPageSize || (total > 0 && seeded >= total) {
			break
		}
	}
	slog.DebugContext(ctx, "Seeded gateway backups into reconcile queue", "count", seeded)
	return nil
}

// seedDeletedGatewayBackups lists this cluster's soft-deleted backups and
// enqueues a delete event for each, so the objects of a backup deleted while
// the controller was down, or whose deletion was still being retried when it
// stopped, are deleted (GTW-BKP-15). Deleting the objects of a backup whose
// objects are already gone lists its prefix and finds nothing.
func seedDeletedGatewayBackups(ctx context.Context, client pb.GatewayBackupServiceClient, sink gatewayBackupSeedSink, clusterFilter *string) error {
	var seeded int
	for page := int32(1); ; page++ {
		resp, err := client.ListGatewayBackups(ctx, &pb.ListGatewayBackupsRequest{Page: page, Size: backupRestoreSeedPageSize, ClusterId: clusterFilter, DeletedOnly: true})
		if err != nil {
			return fmt.Errorf("listing deleted gateway backups to seed reconcile queue: %w", err)
		}
		items := resp.GetItems()
		for _, item := range items {
			if item == nil {
				continue
			}
			// Confirm the deletion before deleting objects: an API server
			// that predates deleted_only ignores it and lists live backups.
			id := item.GetMetadata().GetId()
			_, err := client.GetGatewayBackup(ctx, &pb.GetGatewayBackupRequest{Id: id})
			if err == nil {
				slog.WarnContext(ctx, "The API server listed a live gateway backup as deleted; skipping deleted-backup seeding", "backup_id", id)
				return nil
			}
			if status.Code(err) != codes.NotFound {
				return fmt.Errorf("reading deleted gateway backup %s: %w", id, err)
			}
			sink.enqueue(Event[*pb.GatewayBackup]{Type: EventDeleted, ResourceID: id, Resource: item})
			seeded++
		}
		total := int(resp.GetMetadata().GetTotal())
		if len(items) == 0 || len(items) < backupRestoreSeedPageSize || (total > 0 && seeded >= total) {
			break
		}
	}
	slog.DebugContext(ctx, "Seeded deleted gateway backups into reconcile queue", "count", seeded)
	return nil
}

// seedGatewayRestores lists the restores destined for this cluster and
// enqueues each, so a restore left mid-way by a restart resumes
// (CTRL-CORE-23.02).
func seedGatewayRestores(ctx context.Context, client pb.GatewayRestoreServiceClient, sink gatewayRestoreSeedSink, clusterFilter *string) error {
	var seeded int
	for page := int32(1); ; page++ {
		resp, err := client.ListGatewayRestores(ctx, &pb.ListGatewayRestoresRequest{Page: page, Size: backupRestoreSeedPageSize, ClusterId: clusterFilter})
		if err != nil {
			return fmt.Errorf("listing gateway restores to seed reconcile queue: %w", err)
		}
		items := resp.GetItems()
		for _, item := range items {
			if item == nil {
				continue
			}
			sink.enqueue(Event[*pb.GatewayRestore]{Type: EventUpdated, ResourceID: item.GetMetadata().GetId(), Resource: item})
			seeded++
		}
		total := int(resp.GetMetadata().GetTotal())
		if len(items) == 0 || len(items) < backupRestoreSeedPageSize || (total > 0 && seeded >= total) {
			break
		}
	}
	slog.DebugContext(ctx, "Seeded gateway restores into reconcile queue", "count", seeded)
	return nil
}

// Reactivate supersedes the delete tombstone of a gateway a restore made live
// again under the same ID (GTW-DEL-12) and enqueues its current record as a
// forced reconcile, so the reactivation provisions the gateway once the
// restore's provisioning hold is released. Stale pre-deletion events stay
// blocked: the compact tombstone is replaced by this newer payload, and
// version-aware coalescing drops any event older than it. A delete whose
// teardown is still pending is not superseded; Reactivate then reports false
// and the caller retries.
func (g *GatewayReconcileQueue) Reactivate(gw *pb.Gateway) bool {
	id := gw.GetMetadata().GetId()
	if id == "" {
		return false
	}
	if !g.q.supersedeTombstone(id, func(gw *pb.Gateway) bool { return gw == nil }) {
		return false
	}
	g.q.enqueueForced(Event[*pb.Gateway]{Type: EventUpdated, ResourceID: id, Resource: gw})
	return true
}

// supersedeTombstone removes a completed delete's compact tombstone (an
// EventDeleted entry with no payload) so the next non-delete event for id is
// accepted. It refuses while a delete with a payload is still pending,
// because that teardown has not run. It reports whether id is now free of a
// delete entry.
func (q *reconcileQueue[T]) supersedeTombstone(id string, isEmpty func(T) bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	cur, ok := q.latest[id]
	if !ok || cur.Type != EventDeleted {
		return true
	}
	if !isEmpty(cur.Resource) {
		return false
	}
	delete(q.latest, id)
	delete(q.forced, id)
	delete(q.preservePayload, id)
	delete(q.notBefore, id)
	q.gen[id]++
	return true
}
