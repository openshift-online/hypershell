package apps

import (
	"context"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
	"testing"
)

type pagingClient struct {
	pb.GatewayServiceClient
	pages  []*pb.SyncServicesRequest
	change bool
}

func (c *pagingClient) SyncServices(_ context.Context, r *pb.SyncServicesRequest, _ ...grpc.CallOption) (*pb.SyncServicesResponse, error) {
	c.pages = append(c.pages, r)
	resp := &pb.SyncServicesResponse{Services: r.Services}
	if c.change && r.PageIndex == 1 {
		resp.ServiceExposureGeneration = 2
	}
	return resp, nil
}

// Verifies: OSG-SVCX-07.02
func TestSendSnapshotPages(t *testing.T) {
	req := &pb.SyncServicesRequest{Namespace: "managed", Connected: true, Services: make([]*pb.SandboxService, 4001), Result: &pb.SupervisorRestart{State: "verifying"}}
	for i := range req.Services {
		req.Services[i] = &pb.SandboxService{}
	}
	client := &pagingClient{}
	resp, err := sendSnapshot(t.Context(), client, req)
	if err != nil || len(resp.GetServices()) != 4001 || len(client.pages) != 3 {
		t.Fatalf("lost snapshot pages: %v", err)
	}
	for i, p := range client.pages {
		if p.SnapshotId == "" || p.SnapshotId != client.pages[0].SnapshotId || int(p.PageIndex) != i || p.PageCount != 3 || len(p.Services) > 2000 || p.Services[0] != req.Services[i*2000] || (p.Result != nil) != (i == 2) {
			t.Fatalf("bad page %d", i)
		}
	}
	if partial, err := sendSnapshot(t.Context(), &pagingClient{change: true}, req); err == nil || partial != nil {
		t.Fatal("accepted partial policy after a concurrent change")
	}
}
