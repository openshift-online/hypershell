package apps

import (
	"crypto/tls"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/protobuf/types/known/timestamppb"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestDiscovery(t *testing.T) {
	const domain = "apps.hypershell.localhost"
	const host = "dylzygq3mum4frvy." + domain
	if hostname("blue", "default", "demo", "web", domain) != host {
		t.Fatal("OpenShell CLI hostname mismatch")
	}
	g := Gateway{Name: "blue", Namespace: "blue"}
	pod := &v1.Pod{ObjectMeta: meta.ObjectMeta{Name: "supervisor", Namespace: "blue", Labels: map[string]string{"openshell.ai/boundary-role": "supervisor", "openshell.ai/managed-by": "openshell"}}, Status: v1.PodStatus{PodIP: "10.0.0.2", Conditions: []v1.PodCondition{{Type: v1.PodReady, Status: v1.ConditionTrue}}}}
	c := &controller{kube: fake.NewSimpleClientset(pod), views: map[string][]route{}, public: map[string]string{}, domain: domain}
	now := time.Now()
	r := &pb.DiscoveredServiceRoute{Hostname: host, Workspace: "default", Sandbox: "demo", Name: "web", InstallationVersion: "abc", Endpoint: &pb.ServiceRouteEndpoint{Host: "10.0.0.2", Port: 9443}, ExpiresAt: timestamppb.New(now.Add(time.Minute))}
	replace := func(want int, rs ...*pb.DiscoveredServiceRoute) {
		t.Helper()
		if err := c.replace(t.Context(), g, &pb.ServiceRouteSnapshot{Routes: rs}); err != nil {
			t.Fatal(err)
		}
		if len(c.active(now)) != want {
			t.Fatalf("expected %d active routes", want)
		}
	}
	// Verifies: OSG-ROUT-18.04, OSG-ROUT-18.05
	c.managed = true
	c.enabled = map[string]bool{g.Name: true}
	c.connected = map[string]bool{}
	replace(0, r)
	if len(c.views[g.Name]) != 1 || !c.connected[g.Name] {
		t.Fatal("pending demand was lost")
	}
	c.proxies = map[string]Gateway{g.Name: g}
	c.reindexLocked(now)
	if len(c.active(now)) != 1 {
		t.Fatal("ready proxy did not publish pending route")
	}
	c.enabled[g.Name] = false
	replace(0, r)
	if len(c.views[g.Name]) != 0 {
		t.Fatal("disabled gateway retained demand")
	}
	c.enabled[g.Name] = true
	replace(1, r)
	c.public[host] = c.index[host].Version
	r.ExpiresAt = timestamppb.New(now.Add(2 * time.Minute))
	replace(1, r)
	if _, _, public := c.lookup(host); !public {
		t.Fatal("lease renewal revoked override")
	}
	if len(c.active(now.Add(2*time.Minute))) != 0 {
		t.Fatal("stale lease served")
	}
	r.DeclarationRevision++
	replace(1, r)
	if _, _, public := c.lookup(host); public {
		t.Fatal("declaration inherited public access")
	}
	replace(0, r, r)
	r.Endpoint.Host = "10.0.0.3"
	replace(0, r)
	r.Endpoint.Host = "10.0.0.2"
	r.Endpoint.Port = 8080
	replace(0, r)
	r.Endpoint.Port = 9443
	r.Hostname = hostname("green", "default", "demo", "web", domain)
	replace(0, r)
	r.Hostname = host
	replace(1, r)
	replace(0)
	replace(0, nil)
}

func TestHybrid(t *testing.T) {
	if hybridtls.Verify(tls.ConnectionState{CurveID: tls.X25519}) == nil {
		t.Fatal("accepted classical-only connection")
	}
	if err := hybridtls.Verify(tls.ConnectionState{CurveID: tls.X25519MLKEM768}); err != nil {
		t.Fatal(err)
	}
}

// Verifies: OSG-ROUT-18.08
func TestExistingGatewayDiscovery(t *testing.T) {
	const ns = "openshell-deadbeefdeadbeef"
	c := &controller{kube: fake.NewSimpleClientset()}
	for _, mode := range []string{"operator", "shared", "", "unknown"} {
		if _, ok := discoveryGateway(ns, mode); ok {
			t.Fatalf("discovery admitted %q mode", mode)
		}
	}
	g, ok := discoveryGateway(ns, "managed")
	if !ok || g.Namespace != ns+"-default" || g.Workspace != "default" {
		t.Fatal("expected managed default workspace")
	}
	cm := &v1.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: "openshell-gateway-config", Namespace: ns}, Data: map[string]string{"gateway.toml": "enable_gateway_service_routing = true"}}
	cm, err := c.kube.CoreV1().ConfigMaps(ns).Create(t.Context(), cm, meta.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if drift, err := NeedsUpdate(t.Context(), c.kube, ns, true); err != nil || !drift {
		t.Fatal("legacy workload incorrectly treated as converged")
	}
	cm.Data["gateway.toml"] = `enable_gateway_service_routing = false
 discovery_grants_file = "/run/discovery/grants.json"
 [openshell.supervisor.app_listener]`
	if _, err = c.kube.CoreV1().ConfigMaps(ns).Update(t.Context(), cm, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if drift, err := NeedsUpdate(t.Context(), c.kube, ns, true); err != nil || drift {
		t.Fatal("updated gateway would roll again")
	}
}
