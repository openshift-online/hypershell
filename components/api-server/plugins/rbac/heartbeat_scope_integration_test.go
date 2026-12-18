package rbac_test

import (
	"context"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// A control plane's opted-in WatchGateways stream delivers the same gateway
// events as its plain stream, scoped to its own cluster; heartbeat frames are
// the only extra frames, and only on the opted-in stream.
// Verifies: CTRL-WHB-02.03
func TestGRPCWatchGatewaysHeartbeatOptInKeepsClusterScope(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	h.StartControllersServer()
	t.Cleanup(watchheartbeat.SetIntervalForTest(200 * time.Millisecond))

	ownID, subject := registerTestClusterWithSubject(t)
	foreignID := registerTestCluster(t)
	cpAccount := h.NewAccount("service-account-cp-"+subject, "cp", "")
	cpToken := h.CreateJWTStringWithClaims(cpAccount, test.ControlPlaneClaims(subject))
	cp := pb.NewGatewayServiceClient(dialGRPC(t, h, cpToken))

	watchCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	open := func(ctx context.Context) grpc.ServerStreamingClient[pb.WatchGatewaysResponse] {
		stream, err := cp.WatchGateways(ctx, &pb.WatchGatewaysRequest{ClusterId: strPtr(ownID)})
		Expect(err).NotTo(HaveOccurred())
		_, err = stream.Header()
		Expect(err).NotTo(HaveOccurred(), "own cluster watch must be accepted")
		return stream
	}
	optedIn := open(metadata.AppendToOutgoingContext(watchCtx, watchheartbeat.MetadataKey, watchheartbeat.MetadataValue))
	plain := open(watchCtx)

	userCtx := h.NewAuthenticatedContext(h.NewRandAccount())
	service := gateways.Service(&environments.Environment().Services)
	foreignGw, svcErr := service.Create(userCtx, &gateways.Gateway{Name: "heartbeat-scope-foreign", ClusterId: foreignID})
	Expect(svcErr).NotTo(HaveOccurred())
	// Let the opted-in stream go quiet for a few heartbeat intervals.
	time.Sleep(time.Second)
	ownGw, svcErr := service.Create(userCtx, &gateways.Gateway{Name: "heartbeat-scope-own", ClusterId: ownID})
	Expect(svcErr).NotTo(HaveOccurred())

	// readUntilOwn returns the resource events the stream delivered up to and
	// including the own gateway's create, and the number of heartbeat frames.
	readUntilOwn := func(name string, stream grpc.ServerStreamingClient[pb.WatchGatewaysResponse]) ([]string, int) {
		var events []string
		heartbeats := 0
		for {
			evt, err := stream.Recv()
			Expect(err).NotTo(HaveOccurred(), "%s stream closed before the own-cluster event", name)
			if evt.GetType() == pb.EventType_EVENT_TYPE_HEARTBEAT {
				Expect(evt.GetResourceId()).To(BeEmpty())
				Expect(evt.GetGateway()).To(BeNil())
				heartbeats++
				continue
			}
			Expect(evt.GetResourceId()).NotTo(Equal(foreignGw.ID), "%s stream delivered a foreign cluster's gateway", name)
			if evt.GetGateway() != nil {
				Expect(evt.GetGateway().GetClusterId()).To(Equal(ownID))
			}
			events = append(events, evt.GetType().String()+"/"+evt.GetResourceId())
			if evt.GetResourceId() == ownGw.ID && evt.GetType() == pb.EventType_EVENT_TYPE_CREATED {
				return events, heartbeats
			}
		}
	}
	optedInEvents, optedInHeartbeats := readUntilOwn("opted-in", optedIn)
	plainEvents, plainHeartbeats := readUntilOwn("plain", plain)

	Expect(optedInHeartbeats).To(BeNumerically(">=", 1), "the quiet opted-in stream received no heartbeat")
	Expect(plainHeartbeats).To(BeZero(), "the plain stream received heartbeat frames")
	Expect(optedInEvents).To(Equal(plainEvents), "the opt-in changed the delivered resource events")
}
