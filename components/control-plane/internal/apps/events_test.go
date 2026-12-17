package apps

import (
	"context"
	"k8s.io/apimachinery/pkg/runtime"
	kt "k8s.io/client-go/testing"
	"testing"
	"time"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Verifies: OSG-SVCX-28.01
func TestGatewayWakeCoalescesAndIgnoresIdlePeers(t *testing.T) {
	g := testGateway()
	c := &controller{clusterChecked: true, exposure: map[string][2]string{}, views: map[string][]route{}}
	e := c.events(g.Name)
	idle := c.events("other")
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k}
	for i := 0; i < 20; i++ {
		c.reconcileRoutes(t.Context(), in, g, time.Now())
	}
	if len(k.Actions()) != 0 {
		t.Fatalf("idle gateway made %d requests", len(k.Actions()))
	}
	now := time.Now()
	c.views[g.Name] = []route{{Host: "one", Gateway: g, Until: now.Add(time.Minute), Version: "1"}}
	c.reindexLocked(now)
	c.reindexLocked(now)
	if len(e.routes) != 1 || len(e.manage) != 1 || len(idle.routes)+len(idle.manage) != 0 {
		t.Fatal("inventory did not wake only affected gateway")
	}
	<-e.routes
	<-e.manage
	c.views[g.Name][0].Until = now.Add(2 * time.Minute)
	c.reindexLocked(now)
	if len(e.routes)+len(e.manage) != 0 {
		t.Fatal("lease renewal triggered reconciliation")
	}
	for i := 0; i < 10; i++ {
		c.signalRoutes(g.Name)
	}
	if len(e.routes) != 1 {
		t.Fatal("expected exactly one follow-up")
	}
	<-e.routes
	c.reindexLocked(now.Add(3 * time.Minute))
	if len(e.routes) != 1 {
		t.Fatal("expiry did not wake route removal")
	}
}

// Verifies: OSG-SVCX-28.02
func TestIngressApplyRequiresSameDesiredAndFreshVersion(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	obj := buildService(g, s)
	obj.SetResourceVersion("42")
	labels := obj.GetLabels()
	labels[labelController] = testConfig().SystemNamespace
	obj.SetLabels(labels)
	k := newCluster(t, obj)
	in := &ingress{cfg: testConfig(), d: k}
	apply := func(o *unstructured.Unstructured) {
		t.Helper()
		if _, err := in.apply(t.Context(), gvrService, o); err != nil {
			t.Fatal(err)
		}
	}
	apply(buildService(g, s))
	k.ClearActions()
	apply(buildService(g, s))
	if len(k.writes()) != 0 || len(k.Actions()) != 1 {
		t.Fatalf("second pass must recheck ownership but skip PATCH: %v", k.writes())
	}
	obj.SetResourceVersion("43")
	if err := k.Tracker().Update(gvrService, obj, g.GatewayNamespace); err != nil {
		t.Fatal(err)
	}
	apply(buildService(g, s))
	if len(k.writes()) != 1 {
		t.Fatal("drift ignored")
	}
	changed := buildService(g, s)
	changed.SetAnnotations(map[string]string{"example": "new"})
	apply(changed)
	if len(k.writes()) != 2 {
		t.Fatal("new intent ignored")
	}
}

// Verifies: OSG-SVCX-28.03
func TestFleetAuditRequeuesStaleResourcesAfterMissedEvent(t *testing.T) {
	g := testGateway()
	k := newCluster(t)
	c := &controller{clusterChecked: true, exposure: map[string][2]string{}}
	ev := c.events(g.Name)
	in := &ingress{cfg: testConfig(), d: k, observedOwner: c.controlObserved, confirm: confirmedFor(g)}
	s := testService(g, "web", "10.0.0.2")
	if _, err := in.apply(t.Context(), gvrService, buildService(g, s)); err != nil {
		t.Fatal(err)
	}
	if err := in.cleanup(t.Context(), map[string]bool{g.Name: true}); err != nil {
		t.Fatal(err)
	}
	if len(ev.routes) != 1 || !ev.owned.Load() {
		t.Fatal("missed event not recovered")
	}
	if c.reconcileRoutes(t.Context(), in, g, time.Now()) {
		t.Fatal("unexpected retry")
	}
	if _, err := k.Resource(gvrService).Namespace(g.GatewayNamespace).Get(t.Context(), serviceObjectName(s.Host), meta.GetOptions{}); err == nil {
		t.Fatal("stale service survived cleanup")
	}
}

// Verifies: OSG-SVCX-28.03
func TestProbeReleaseFailureRetainsParentAndRetries(t *testing.T) {
	g := testGateway()
	c := &controller{clusterChecked: true, exposure: map[string][2]string{}}
	e := c.events(g.Name)
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g)}
	for _, role := range []string{EndpointGrantRole, ProbeGrantRole} {
		if err := in.ensureGrant(t.Context(), g, role); err != nil {
			t.Fatal(err)
		}
	}
	c.observed(in, gvrRoleBinding, &meta.PartialObjectMetadata{ObjectMeta: meta.ObjectMeta{Name: grantName(ProbeGrantRole, in.cfg.SystemNamespace), Namespace: g.Namespace, Labels: map[string]string{labelController: in.cfg.SystemNamespace, labelAppGateway: g.Name}}})
	if in.cachedGrant(g.Namespace+"/"+ProbeGrantRole, true) {
		t.Fatal("event left stale grant cache")
	}
	fail := true
	k.PrependReactor("delete", "rolebindings", func(a kt.Action) (bool, runtime.Object, error) {
		if fail && a.GetNamespace() == g.Namespace {
			return true, nil, context.DeadlineExceeded
		}
		return false, nil, nil
	})
	if !c.reconcileRoutes(t.Context(), in, g, time.Now()) || !e.owned.Load() || grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) == nil {
		t.Fatal("failed cleanup lost parent or retry")
	}
	fail = false
	if c.reconcileRoutes(t.Context(), in, g, time.Now()) || grantFor(t, k, g.Namespace, ProbeGrantRole) != nil || grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) != nil {
		t.Fatal("retry did not finish cleanup")
	}
}
