package managedClusters_test

import (
	"context"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// recvFrames reads a watch stream into a channel until the stream ends.
func recvFrames(stream grpc.ServerStreamingClient[pb.WatchManagedClustersResponse]) <-chan *pb.WatchManagedClustersResponse {
	frames := make(chan *pb.WatchManagedClustersResponse, 64)
	go func() {
		defer close(frames)
		for {
			frame, err := stream.Recv()
			if err != nil {
				return
			}
			frames <- frame
		}
	}()
	return frames
}

// A stream opened with x-hypershell-watch-heartbeat: 1 receives heartbeat
// frames while quiet and still receives resource events. A stream opened
// without the entry receives only resource events.
// Verifies: CTRL-WHB-01.01, CTRL-WHB-02.01, CTRL-WHB-02.02, CTRL-WHB-03.03
func TestGRPCWatchManagedClustersHeartbeats(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	h.StartControllersServer()
	t.Cleanup(watchheartbeat.SetIntervalForTest(200 * time.Millisecond))

	account := h.NewRandAccount()
	ctx := h.NewAuthenticatedContext(account)
	jwtToken := h.CreateJWTString(account)

	conn, err := grpc.NewClient(
		h.GRPCAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(&bearerToken{token: jwtToken}),
	)
	Expect(err).NotTo(HaveOccurred())
	t.Cleanup(func() {
		Expect(conn.Close()).To(Succeed())
	})
	grpcClient := pb.NewManagedClusterServiceClient(conn)

	watchCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	optedInStream, err := grpcClient.WatchManagedClusters(
		metadata.AppendToOutgoingContext(watchCtx, watchheartbeat.MetadataKey, watchheartbeat.MetadataValue),
		&pb.WatchManagedClustersRequest{})
	Expect(err).NotTo(HaveOccurred())
	plainStream, err := grpcClient.WatchManagedClusters(watchCtx, &pb.WatchManagedClustersRequest{})
	Expect(err).NotTo(HaveOccurred())
	optedIn := recvFrames(optedInStream)
	plain := recvFrames(plainStream)

	// The quiet opted-in stream carries heartbeat frames with no resource.
	heartbeats := 0
	deadline := time.After(10 * time.Second)
	for heartbeats < 2 {
		select {
		case frame, ok := <-optedIn:
			Expect(ok).To(BeTrue(), "opted-in stream ended before any heartbeat")
			Expect(frame.GetType()).To(Equal(pb.EventType_EVENT_TYPE_HEARTBEAT))
			Expect(frame.GetResourceId()).To(BeEmpty())
			Expect(frame.GetManagedCluster()).To(BeNil())
			heartbeats++
		case <-deadline:
			t.Fatalf("opted-in stream received %d heartbeat frames in 10s, want at least 2", heartbeats)
		}
	}

	// A resource event after the heartbeats still reaches both streams.
	created, resp, err := client.DefaultAPI.CreateManagedCluster(ctx).
		ManagedCluster(openapi.ManagedCluster{Name: "heartbeat_watch_test"}).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(201))
	createdID := created.GetId()

	waitForCreate := func(name string, frames <-chan *pb.WatchManagedClustersResponse, allowHeartbeats bool) {
		t.Helper()
		deadline := time.After(20 * time.Second)
		for {
			select {
			case frame, ok := <-frames:
				Expect(ok).To(BeTrue(), "%s stream ended before the create event", name)
				if frame.GetType() == pb.EventType_EVENT_TYPE_HEARTBEAT {
					Expect(allowHeartbeats).To(BeTrue(), "%s stream received a heartbeat frame", name)
					continue
				}
				if frame.GetType() == pb.EventType_EVENT_TYPE_CREATED && frame.GetResourceId() == createdID {
					Expect(frame.GetManagedCluster().GetName()).To(Equal("heartbeat_watch_test"))
					return
				}
			case <-deadline:
				t.Fatalf("%s stream did not receive the create event for %s", name, createdID)
			}
		}
	}
	waitForCreate("opted-in", optedIn, true)
	// The plain stream has been open for several intervals by now; it must
	// have received no heartbeat before or after the event.
	waitForCreate("plain", plain, false)

	// The plain stream stays free of heartbeats while quiet.
	select {
	case frame, ok := <-plain:
		if ok {
			Expect(frame.GetType()).NotTo(Equal(pb.EventType_EVENT_TYPE_HEARTBEAT), "plain stream received a heartbeat frame")
		}
	case <-time.After(time.Second):
	}
}
