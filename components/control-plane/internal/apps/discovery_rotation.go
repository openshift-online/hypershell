package apps

import (
	"context"
	"time"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

type discoveryReader func(context.Context, func(*pb.ServiceRouteSnapshot) error) error
type discoveryEvent struct {
	snapshot *pb.ServiceRouteSnapshot
	err      error
}

func openDiscovery(ctx context.Context, read discoveryReader) (<-chan discoveryEvent, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	events := make(chan discoveryEvent)
	go func() {
		err := read(ctx, func(snapshot *pb.ServiceRouteSnapshot) error {
			select {
			case events <- discoveryEvent{snapshot: snapshot}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		select {
		case events <- discoveryEvent{err: err}:
		case <-ctx.Done():
		}
	}()
	return events, cancel
}

// OpenShell caps WatchServiceRoutes at one minute. Open one replacement
// early enough for its ten-second snapshot deadline. Only this loop applies
// snapshots. A lost active stream still fails closed immediately.
func rotateDiscovery(ctx context.Context, read discoveryReader, apply func(*pb.ServiceRouteSnapshot) error) error {
	const renewAfter = 45 * time.Second
	active, stop := openDiscovery(ctx, read)
	var pending <-chan discoveryEvent
	var abort context.CancelFunc
	defer func() {
		stop()
		if abort != nil {
			abort()
		}
	}()
	timer := time.NewTimer(renewAfter)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			pending, abort = openDiscovery(ctx, read)
		case e := <-active:
			if e.err != nil {
				return e.err
			}
			// An update raced the initial read. Discard that read so it
			// cannot restore a withdrawn route after this snapshot.
			if pending != nil {
				abort()
				pending, abort = nil, nil
				timer.Reset(time.Second)
			}
			if err := apply(e.snapshot); err != nil {
				return err
			}
		case e := <-pending:
			if e.err != nil {
				return e.err
			}
			stop()
			active, stop = pending, abort
			pending, abort = nil, nil
			if err := apply(e.snapshot); err != nil {
				return err
			}
			timer.Reset(renewAfter)
		}
	}
}
