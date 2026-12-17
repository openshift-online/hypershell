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
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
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
	record  *string
	report  chan *pb.SyncServicesRequest
}

func (f *fakeGateways) Invoke(_ context.Context, method string, args, reply any, _ ...grpc.CallOption) error {
	switch method {
	case pb.GatewayService_ListGateways_FullMethodName:
		cluster := "cluster-1"
		mode := "managed"
		reply.(*pb.ListGatewaysResponse).Items = []*pb.Gateway{{Namespace: "openshell-0123456789abcdef", ClusterId: cluster, WorkspaceMode: &mode, ServiceDiscoveryEnabled: &f.enabled, ServiceExposureGeneration: 1, GatewayServiceRouting: f.record}}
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

// The documented configuration has no identity-provider settings or
// authorization listener; once every ingress gate is met the controller must
// not crash-loop. It reports exposure unavailable with the authorization
// reason for a gateway on the direct path, legacy_routing for a legacy
// gateway (OSG-SVXT-01), and nothing for a gateway whose routing record the
// gateway reconciler has not yet established.
// Verifies: OSG-SVCX-21.01, OSG-SVCX-25, OSG-SVXT-01.04
func TestMetGatesWithoutAuthorizationReportAndCreateNothing(t *testing.T) {
	b, err := json.Marshal(Config{Domain: "apps.example.test", GatewayName: "openshift-default", TLSEnforcementApproval: "SUPPORTEX-1", AuthorizationTLSDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "apps.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, disabled := "legacy", "disabled"
	for _, tc := range []struct {
		name          string
		record        *string
		state, reason string
	}{
		{"direct path", &disabled, "unavailable", ReasonAuthorizationUnavailable},
		{"legacy gateway", &legacy, stateLegacyRouting, ReasonAuthorizationUnavailable},
		{"record not established", nil, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeGateways{enabled: true, record: tc.record, report: make(chan *pb.SyncServicesRequest, 1)}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- Run(ctx, nil, path, conn, nil, "cluster-1", nil) }()
			select {
			case req := <-conn.report:
				if tc.state == "" || req.GetExposureState() != tc.state || req.GetExposureReason() != tc.reason || req.GetObservedExposureGeneration() != 1 {
					t.Fatalf("report %q %q %d, want %q %q", req.GetExposureState(), req.GetExposureReason(), req.GetObservedExposureGeneration(), tc.state, tc.reason)
				}
			case err := <-done:
				t.Fatalf("Run returned before reporting: %v", err)
			case <-ctx.Done():
				if tc.state != "" {
					t.Fatal("no exposure report")
				}
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatalf("Run: %v", err)
			}
		})
	}
}

// While a gate is unmet the controller withdraws every route and control.
// An EnvoyFilter is released, and the authorization CA Secret removed, only
// after every Envoy replica is confirmed to have dropped the routes; while a
// replica still routes, both stay in place.
// Verifies: OSG-SVCX-21.01, OSG-SVCX-25.05
func TestUnmetGateWithdrawalReleasesFiltersOnlyAfterEnvoyConfirms(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	f := confirmedFor(g, s)
	hub := &ingress{cfg: testConfig(), d: k, confirm: f, authz: testAuthz("ca")}
	if res, err := hub.reconcileGateway(t.Context(), g, []appService{s}, true); err != nil || !res.Served[s.Host] {
		t.Fatalf("setup: %v %v", res, err)
	}
	if reason, err := hub.ensureCluster(t.Context()); err != nil || reason != "" {
		t.Fatalf("setup cluster controls: %s %v", reason, err)
	}
	built := newEnvoyConfirmer
	t.Cleanup(func() { newEnvoyConfirmer = built })
	newEnvoyConfirmer = func(kubernetes.Interface) (EnvoyConfirmer, error) { return f, nil }

	cfg := testConfig()
	cfg.TLSEnforcementApproval = ""
	ns := cfg.GatewayNamespace
	present := func(gvr schema.GroupVersionResource, namespace, name string) bool {
		_, err := k.Tracker().Get(gvr, namespace, name)
		return err == nil
	}
	// pass runs one pass of the unmet-gate loop; in each pass the report to
	// the gateway follows the withdrawal.
	pass := func() {
		t.Helper()
		disabled := "disabled"
		conn := &fakeGateways{enabled: true, record: &disabled, report: make(chan *pb.SyncServicesRequest, 1)}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- runManaged(ctx, nil, cfg, conn, &ingress{cfg: cfg, d: k}, "cluster-1", nil) }()
		select {
		case <-conn.report:
		case <-ctx.Done():
			t.Fatal("no withdrawal pass")
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	f.state.Routes = map[string]bool{s.Host: true}
	pass()
	if present(gvrHTTPRoute, g.GatewayNamespace, serviceObjectName(s.Host)) {
		t.Fatal("route not detached while the gate is unmet")
	}
	if !present(gvrEnvoyFilter, ns, gatewayFilterName(g.GatewayNamespace)) || !present(gvrEnvoyFilter, ns, clusterFilterName(cfg)) || !present(gvrSecret, ns, authzCASecret(cfg)) {
		t.Fatal("released a filter while an Envoy replica still routes the service")
	}

	f.state.Routes = nil
	pass()
	for _, item := range []struct {
		gvr  schema.GroupVersionResource
		name string
	}{{gvrEnvoyFilter, gatewayFilterName(g.GatewayNamespace)}, {gvrEnvoyFilter, clusterFilterName(cfg)}, {gvrSecret, authzCASecret(cfg)}} {
		if present(item.gvr, ns, item.name) {
			t.Fatalf("%s %s left behind after confirmed withdrawal", item.gvr.Resource, item.name)
		}
	}
}
