package apps

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc"
)

// Verifies: OSG-SVCX-21.01, OSG-SVCX-21.02
func TestSettingsRendersNothingWhileAGateIsUnmet(t *testing.T) {
	write := func(cfg Config) string {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "apps.json")
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	partial := Config{Domain: "apps.example.test", ProxyImage: "proxy:1", GatewayName: "openshift-default"}
	if domain, _, err := Settings(write(partial), "openshell-0123456789abcdef"); err == nil || domain != "" {
		t.Fatalf("unapproved TLS enforcement rendered domain %q", domain)
	}
	full := partial
	full.TLSEnforcementApproval = "SUPPORTEX-1"
	domain, name, err := Settings(write(full), "openshell-0123456789abcdef")
	if err != nil || domain != "apps.example.test" || name != "openshell-0123456789abcdef" {
		t.Fatalf("configured ingress: %q %q %v", domain, name, err)
	}
}

// fakeGateways answers ListGateways with one managed gateway and records the
// first SyncServices report.
type fakeGateways struct {
	enabled bool
	report  chan *pb.SyncServicesRequest
}

func (f *fakeGateways) Invoke(_ context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	switch method {
	case pb.GatewayService_ListGateways_FullMethodName:
		cluster := "cluster-1"
		mode := "managed"
		reply.(*pb.ListGatewaysResponse).Items = []*pb.Gateway{{Namespace: "openshell-0123456789abcdef", ClusterId: cluster, WorkspaceMode: &mode, ServiceDiscoveryEnabled: &f.enabled, ServiceExposureGeneration: 1}}
	case pb.GatewayService_SyncServices_FullMethodName:
		select {
		case f.report <- args.(*pb.SyncServicesRequest):
		default:
		}
	}
	return nil
}

func (f *fakeGateways) NewStream(context.Context, *grpc.StreamDesc, string, ...grpc.CallOption) (grpc.ClientStream, error) {
	return nil, errors.New("not implemented")
}

// Verifies: OSG-SVCX-21.01, OSG-SVCX-25
func TestMetGatesReportPendingRoutesAndCreateNothing(t *testing.T) {
	// The documented configuration has no identity-provider settings; it
	// must not crash-loop the controller once every gate is met.
	b, err := json.Marshal(Config{Domain: "apps.example.test", GatewayName: "openshift-default", TLSEnforcementApproval: "SUPPORTEX-1"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "apps.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	conn := &fakeGateways{enabled: true, report: make(chan *pb.SyncServicesRequest, 1)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Run(ctx, nil, path, conn, nil, "cluster-1", nil) }()
	select {
	case req := <-conn.report:
		if req.GetExposureState() != "enabling" || req.GetExposureReason() != ReasonRoutesPending || req.GetObservedExposureGeneration() != 1 {
			t.Fatalf("report %q %q %d", req.GetExposureState(), req.GetExposureReason(), req.GetObservedExposureGeneration())
		}
	case err := <-done:
		t.Fatalf("Run returned before reporting: %v", err)
	case <-ctx.Done():
		t.Fatal("no exposure report")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
}
