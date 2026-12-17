package apps

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

// Verifies: OSG-SVCX-06.02
func TestRotateDiscovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type source struct {
			ctx     context.Context
			updates chan *pb.ServiceRouteSnapshot
		}
		opened := make(chan source)
		applied := make(chan *pb.ServiceRouteSnapshot)
		done := make(chan error, 1)
		read := func(ctx context.Context, send func(*pb.ServiceRouteSnapshot) error) error {
			s := source{ctx, make(chan *pb.ServiceRouteSnapshot)}
			opened <- s
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case snapshot, ok := <-s.updates:
					if !ok {
						return io.EOF
					}
					if err := send(snapshot); err != nil {
						return err
					}
				}
			}
		}
		go func() {
			done <- rotateDiscovery(t.Context(), read, func(s *pb.ServiceRouteSnapshot) error { applied <- s; return nil })
		}()
		publish := func(s source) {
			snap := &pb.ServiceRouteSnapshot{}
			s.updates <- snap
			if <-applied != snap {
				t.Fatal("wrong snapshot")
			}
		}
		first := <-opened
		publish(first)
		start := time.Now()
		raced := <-opened
		if time.Since(start) >= time.Minute || first.ctx.Err() != nil {
			t.Fatal("watch not overlapped")
		}
		publish(first)
		<-raced.ctx.Done()
		next := <-opened
		publish(next)
		<-first.ctx.Done()
		pending := <-opened
		close(next.updates)
		if err := <-done; !errors.Is(err, io.EOF) {
			t.Fatalf("active disconnect: %v", err)
		}
		<-pending.ctx.Done()
	})
}
