package apps

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"google.golang.org/grpc"
	"k8s.io/client-go/kubernetes/fake"
)

// scriptedFleet answers ListGateways from a script of pages and cancels the
// fleet loop once it has served the given number of lists.
type scriptedFleet struct {
	page   func(page int32) *pb.ListGatewaysResponse
	passes int
	lists  int
	cancel context.CancelFunc
}

func (f *scriptedFleet) Invoke(_ context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	if method != pb.GatewayService_ListGateways_FullMethodName {
		return errors.New("unexpected call " + method)
	}
	page := args.(*pb.ListGatewaysRequest).GetPage()
	if page == 1 {
		f.lists++
	}
	if f.lists > f.passes {
		f.cancel()
		return errors.New("script finished")
	}
	resp := f.page(page)
	out := reply.(*pb.ListGatewaysResponse)
	out.Items, out.Metadata = resp.Items, resp.Metadata
	return nil
}

func (f *scriptedFleet) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("not implemented")
}

// fillers are gateways of this cluster without a managed workspace; they
// count toward the total but start no discovery.
func fillers(from, to int) []*pb.Gateway {
	var out []*pb.Gateway
	for i := from; i < to; i++ {
		out = append(out, &pb.Gateway{Metadata: &pb.ObjectReference{Id: fmt.Sprintf("gw-%03d", i)}, Namespace: fmt.Sprintf("filler-%03d", i), ClusterId: "cluster-1"})
	}
	return out
}

func listPage(total int32, items []*pb.Gateway) *pb.ListGatewaysResponse {
	return &pb.ListGatewaysResponse{Items: items, Metadata: &pb.ListMeta{Total: total}}
}

// Offset paging skips or repeats a gateway when the set changes between page
// reads. A list whose total changes, that repeats a gateway, that ends short
// of its total or has no total is partial, and one complete list that misses
// a gateway is not enough: its application routes and controls are withdrawn
// only after two consecutive complete lists miss it.
// Verifies: OSG-SVCX-18.01
func TestFleetNeverWithdrawsOnAPartialList(t *testing.T) {
	for _, tc := range []struct {
		name      string
		passes    int
		page      func(page int32) *pb.ListGatewaysResponse
		withdrawn bool
	}{
		{"total changes between pages", 3, func(p int32) *pb.ListGatewaysResponse {
			if p == 1 {
				return listPage(150, fillers(0, 100))
			}
			return listPage(149, fillers(100, 149))
		}, false},
		{"gateway repeated across pages", 3, func(p int32) *pb.ListGatewaysResponse {
			if p == 1 {
				return listPage(150, fillers(0, 100))
			}
			return listPage(150, fillers(99, 149))
		}, false},
		{"last page short of the total", 3, func(p int32) *pb.ListGatewaysResponse {
			if p == 1 {
				return listPage(150, fillers(0, 100))
			}
			return listPage(150, fillers(100, 140))
		}, false},
		{"no total", 3, func(p int32) *pb.ListGatewaysResponse {
			return &pb.ListGatewaysResponse{Items: fillers(0, 10)}
		}, false},
		{"one complete list", 1, func(p int32) *pb.ListGatewaysResponse {
			if p == 1 {
				return listPage(150, fillers(0, 100))
			}
			return listPage(150, fillers(100, 150))
		}, false},
		{"two complete lists", 2, func(p int32) *pb.ListGatewaysResponse {
			if p == 1 {
				return listPage(150, fillers(0, 100))
			}
			return listPage(150, fillers(100, 150))
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resync := fleetResync
			t.Cleanup(func() { fleetResync = resync })
			fleetResync = time.Millisecond

			g := testGateway()
			s := testService(g, "web", "10.0.0.2")
			k := newCluster(t, trustSecret(g))
			in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
			if res, err := in.reconcileGateway(t.Context(), g, []appService{s}, true); err != nil || !res.Served[s.Host] {
				t.Fatalf("setup: %v %v", res, err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			conn := &scriptedFleet{page: tc.page, passes: tc.passes, cancel: cancel}
			c := &controller{kube: fake.NewSimpleClientset()}
			c.fleet(ctx, k, conn, "cluster-1", (*keycloak.Client)(nil), in.cfg, nil, in)
			if conn.lists <= tc.passes {
				t.Fatalf("fleet stopped after %d lists, want %d", conn.lists, tc.passes)
			}
			_, err := k.Tracker().Get(gvrHTTPRoute, g.GatewayNamespace, serviceObjectName(s.Host))
			if withdrawn := err != nil; withdrawn != tc.withdrawn {
				t.Fatalf("route withdrawn %v, want %v", withdrawn, tc.withdrawn)
			}
		})
	}
}
