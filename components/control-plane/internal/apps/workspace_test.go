package apps

import (
	"strings"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/protobuf/types/known/timestamppb"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

// Verifies: OSG-SVCX-29.01, OSG-SVCX-29.02, OSG-SVCX-29.03
func TestManagedWorkspaceRouteOwnership(t *testing.T) {
	ctx := t.Context()
	g, home, p, _ := listenerFixture(t, "deadbeefdeadbeef")
	if discoveryScope(g).GetAllWorkspaces() == nil {
		t.Fatal("managed discovery restricted to default")
	}
	team := listenerNamespace(g, "team-a")
	p.Status.PodIP = "10.0.0.2"
	q := p.DeepCopy()
	q.Namespace = team.Name
	q.UID = "team-supervisor"
	q.Labels["openshell.ai/sandbox-id"] = "team-id"
	q.Labels["openshell.ai/sandbox-workspace"] = "team-a"
	q.Status.PodIP = "10.0.0.3"
	k := fake.NewSimpleClientset(home, p, team, q)
	c := &controller{managed: true, domain: testDomain, kube: k, views: map[string][]route{}, public: map[string]string{}, connected: map[string]bool{}, enabled: map[string]bool{g.Name: true}, proxies: map[string]Gateway{g.Name: g}}
	if err := c.provisionWorkspaces(ctx, &provisioner{Interface: newCluster(t)}, g, workspaceListenerFixture()); err != nil {
		t.Fatal(err)
	}
	service := func(ws, ip string) *pb.DiscoveredServiceRoute {
		return &pb.DiscoveredServiceRoute{Workspace: ws, Sandbox: "demo", Name: "web", Hostname: hostname(g.Name, ws, "demo", "web", testDomain), Endpoint: &pb.ServiceRouteEndpoint{Host: ip, Port: 9443}, InstallationVersion: "v1", ExpiresAt: timestamppb.New(time.Now().Add(time.Minute))}
	}
	a, b := service("default", p.Status.PodIP), service("team-a", q.Status.PodIP)
	snapshot := func(routes ...*pb.DiscoveredServiceRoute) {
		t.Helper()
		if err := c.replace(ctx, g, &pb.ServiceRouteSnapshot{Routes: routes}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot(a, b)
	ra, rb := c.index[a.Hostname], c.index[b.Hostname]
	if len(c.index) != 2 || ra.Gateway.Namespace != home.Name || rb.Gateway.Namespace != team.Name || !c.currentSupervisor(ctx, rb) {
		t.Fatalf("workspaces not mapped: %d routes", len(c.index))
	}
	c.public[b.Hostname] = rb.Version
	if _, ok, public := c.lookup(a.Hostname); !ok || public {
		t.Fatal("sibling inherited public access")
	}
	snapshot(a, service("team-a", p.Status.PodIP))
	if len(c.index) != 1 || c.index[a.Hostname].Host == "" {
		t.Fatal("cross-workspace IP accepted")
	}
	snapshot(a, b)
	if _, _, public := c.lookup(b.Hostname); public {
		t.Fatal("recreated service inherited public access")
	}
	team.Labels["openshell.ai/gateway-id"] = "0123456789abcdef"
	if _, err := k.CoreV1().Namespaces().Update(ctx, team, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if c.currentSupervisor(ctx, rb) {
		t.Fatal("foreign workspace authorized on existing route")
	}
	snapshot(a, b)
	if len(c.index) != 1 || c.index[a.Hostname].Host == "" {
		t.Fatal("foreign workspace retained or sibling lost")
	}
}

// Verifies: OSG-SVCX-29.02, OSG-SVCX-29.03
func TestWorkspaceGrantAndPolicyLifecycle(t *testing.T) {
	ctx := t.Context()
	g, home, _, _ := listenerFixture(t, "deadbeefdeadbeef")
	team := listenerNamespace(g, "team-a")
	h, ok := workspaceGateway(g, "team-a")
	if !ok {
		t.Fatal("managed name rejected")
	}
	c := &controller{kube: fake.NewSimpleClientset(home, team), listenerChecks: map[types.UID]*listenerCheck{}}
	d := newCluster(t, trustSecret(g))
	in := &ingress{cfg: testConfig(), d: d}
	var candidates []route
	for _, gw := range []Gateway{g, h} {
		uid := types.UID(gw.Namespace)
		c.listenerChecks[uid] = &listenerCheck{gateway: g.Name, at: time.Now(), state: listenerCurrent}
		candidates = append(candidates, route{Gateway: gw, Workspace: gw.Workspace, Host: hostname(g.Name, gw.Workspace, "demo", "web", testDomain), IP: "10.0.0.2", PodUID: string(uid), PodName: "supervisor"})
	}
	check := func(rs []route) {
		t.Helper()
		svc, withheld, err := c.probeAndRelease(ctx, in, g, rs, true, time.Now())
		if err != nil || len(withheld) > 0 || len(svc) != len(rs) {
			t.Fatalf("grant: %v %v", err, withheld)
		}
		in.confirm = confirmedFor(g, svc...)
		result, err := in.reconcileGateway(ctx, g, svc, true)
		if err != nil || len(result.Served) != len(rs) {
			t.Fatalf("reconcile: %v %v", err, result)
		}
		for i, gw := range []Gateway{g, h} {
			want := i < len(rs)
			if (grantFor(t, d, gw.Namespace, ProbeGrantRole) != nil) != want {
				t.Fatalf("probe grant %s want %t", gw.Namespace, want)
			}
			_, err := d.Tracker().Get(gvrNetworkPolicy, gw.Namespace, appNetworkPolicy)
			if (err == nil) != want {
				t.Fatalf("network policy %s want %t", gw.Namespace, want)
			}
		}
		if (grantFor(t, d, g.GatewayNamespace, EndpointGrantRole) != nil) != (len(rs) > 0) {
			t.Fatal("wrong parent grant lifetime")
		}
	}
	check(candidates)
	check(candidates[:1])
	check(candidates[:1])
	check(nil)
}

// Verifies: OSG-SVCX-29.01, OSG-SVCX-29.02
func TestWorkspaceNamespaceEvents(t *testing.T) {
	g := testGateway()
	c := &controller{}
	e := c.events(g.Name)
	for _, w := range []string{"", "-bad", "bad-", "UP", "alpha.beta", "a/b", strings.Repeat("a", 37)} {
		if _, ok := workspaceGateway(g, w); ok {
			t.Fatalf("accepted %q", w)
		}
	}
	for _, w := range []string{"a", "team-a", "9", strings.Repeat("a", 36)} {
		scope, ok := workspaceGateway(g, w)
		if !ok || workspaceOwner(scope.Namespace) != g.Name {
			t.Fatal("valid workspace rejected")
		}
		c.observed(&ingress{}, schema.GroupVersionResource{Resource: "namespaces"}, &meta.PartialObjectMetadata{ObjectMeta: meta.ObjectMeta{Name: scope.Namespace}})
		if len(e.routes) != 1 || len(e.manage) != 1 {
			t.Fatal("missing workspace notification")
		}
		<-e.routes
		<-e.manage
	}
}

// Verifies: OSG-SVCX-29.01, OSG-SVCX-29.02, OSG-SVCX-29.03
func TestWorkspacePreparationFailureIsIsolated(t *testing.T) {
	ctx := t.Context()
	g := testGateway()
	h, _ := workspaceGateway(g, "team-a")
	home, team := listenerNamespace(g, "default"), listenerNamespace(g, "team-a")
	k := fake.NewSimpleClientset(home, team)
	d := newCluster(t)
	p := &provisioner{Interface: d}
	c := &controller{managed: true, kube: k, proxies: map[string]Gateway{g.Name: g}, views: map[string][]route{g.Name: {
		{Gateway: g, Host: "home", Workspace: g.Workspace, workspaceUID: home.UID, Until: time.Now().Add(time.Minute)},
		{Gateway: h, Host: "team", Workspace: h.Workspace, workspaceUID: team.UID, Until: time.Now().Add(time.Minute)},
	}}}
	conflict := func() {
		t.Helper()
		if _, err := k.CoreV1().Secrets(team.Name).Create(ctx, &core.Secret{ObjectMeta: meta.ObjectMeta{Name: workspaceTLSSecret}}, meta.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		err := c.provisionWorkspaces(ctx, p, g, workspaceListenerFixture())
		if _, partial := err.(workspaceFailures); !partial {
			t.Fatalf("wanted a retryable workspace-only error, got %v", err)
		}
		urls := callbackURLs(c.active(time.Now()), g.Name)
		if len(c.index) != 1 || c.index["home"].Host != "home" || len(urls) != 1 || urls[0] != "https://home/oauth2/callback" {
			t.Fatalf("wrong hosts after failed preparation: %v", urls)
		}
	}
	conflict()
	generation := c.index["home"].Generation
	if err := k.CoreV1().Secrets(team.Name).Delete(ctx, workspaceTLSSecret, meta.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := c.provisionWorkspaces(ctx, p, g, workspaceListenerFixture()); err != nil {
		t.Fatal(err)
	}
	if len(c.index) != 2 || c.index["home"].Generation != generation {
		t.Fatal("retry did not restore only the failed workspace")
	}
	if err := k.CoreV1().Secrets(team.Name).Delete(ctx, workspaceTLSSecret, meta.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	conflict()
	if c.index["home"].Generation != generation {
		t.Fatal("sibling service changed on withdrawal")
	}
}
