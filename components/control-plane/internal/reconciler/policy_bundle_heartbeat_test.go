package reconciler

import (
	"context"
	"io"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
)

// watchPolicyClient serves WatchPlatformGatewayPolicies from a channel and
// records the outgoing metadata of the watch call.
type watchPolicyClient struct {
	pb.PlatformGatewayPolicyServiceClient
	frames chan *pb.WatchPlatformGatewayPoliciesResponse
	recvs  atomic.Int32

	mu sync.Mutex
	md metadata.MD
}

func (c *watchPolicyClient) WatchPlatformGatewayPolicies(ctx context.Context, _ *pb.WatchPlatformGatewayPoliciesRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[pb.WatchPlatformGatewayPoliciesResponse], error) {
	md, _ := metadata.FromOutgoingContext(ctx)
	c.mu.Lock()
	c.md = md
	c.mu.Unlock()
	return &watchPolicyStream{ctx: ctx, client: c}, nil
}

type watchPolicyStream struct {
	grpc.ClientStream
	ctx    context.Context
	client *watchPolicyClient
}

func (s *watchPolicyStream) Recv() (*pb.WatchPlatformGatewayPoliciesResponse, error) {
	s.client.recvs.Add(1)
	select {
	case <-s.ctx.Done():
		return nil, io.EOF
	case frame := <-s.client.frames:
		return frame, nil
	}
}

func (s *watchPolicyStream) Context() context.Context { return s.ctx }

// A heartbeat or an unknown frame on the policy watch does not nudge the
// bundle reconciler; a resource event does. The watch asks for heartbeats.
// Verifies: CTRL-WHB-06.01, CTRL-WHB-07.03, CTRL-WHB-08.01
func TestWatchPoliciesSkipsHeartbeatAndUnknownFrames(t *testing.T) {
	client := &watchPolicyClient{frames: make(chan *pb.WatchPlatformGatewayPoliciesResponse)}
	r := &PolicyBundleReconciler{policies: client, nudge: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.watchPolicies(ctx) }()
	defer func() { cancel(); <-done }()

	waitForRecvs := func(n int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for client.recvs.Load() < n {
			if time.Now().After(deadline) {
				t.Fatalf("watch read %d frames, want %d", client.recvs.Load()-1, n-1)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	client.frames <- &pb.WatchPlatformGatewayPoliciesResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	client.frames <- &pb.WatchPlatformGatewayPoliciesResponse{Type: pb.EventType(9), ResourceId: "p1"}
	client.frames <- &pb.WatchPlatformGatewayPoliciesResponse{Type: pb.EventType_EVENT_TYPE_UNSPECIFIED, ResourceId: "p1"}
	// The fourth Recv call starts after the third frame has been handled.
	waitForRecvs(4)
	if len(r.nudge) != 0 {
		t.Fatal("a heartbeat or unknown frame nudged the policy bundle reconciler")
	}

	client.frames <- &pb.WatchPlatformGatewayPoliciesResponse{Type: pb.EventType_EVENT_TYPE_UPDATED, ResourceId: "p1"}
	waitForRecvs(5)
	if len(r.nudge) != 1 {
		t.Fatal("a resource event did not nudge the policy bundle reconciler")
	}

	client.mu.Lock()
	got := client.md.Get(watchheartbeat.MetadataKey)
	client.mu.Unlock()
	if !slices.Equal(got, []string{watchheartbeat.MetadataValue}) {
		t.Fatalf("watch metadata %s = %v, want [%s]", watchheartbeat.MetadataKey, got, watchheartbeat.MetadataValue)
	}
}
