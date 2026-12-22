package apps

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// Verifies: OSG-SVCX-33.01, OSG-SVCX-26.02, OSG-SVCX-28.01, OSG-SVCX-29.01
func TestEdgeSupervisorSharedWatches(t *testing.T) {
	g, _, p, _ := listenerFixture(t, "deadbeefdeadbeef")
	g, _ = workspaceGateway(g, "team-a")
	ns := listenerNamespace(g, g.Workspace)
	ns.ResourceVersion = "10"
	p.Namespace, p.ResourceVersion = ns.Name, "11"
	p.Status.PodIP = "10.0.0.2"
	p.Status.ContainerStatuses[0].State.Running = &core.ContainerStateRunning{}
	p.Status.ContainerStatuses[0].ContainerID = "cri-o://exact"
	route1 := route{Gateway: g, IP: p.Status.PodIP, Workspace: g.Workspace, workspaceUID: ns.UID, PodUID: string(p.UID), PodName: p.Name, Sandbox: "demo", SandboxID: "stable", Host: "test." + testDomain, Generation: "gen", Until: time.Now().Add(time.Minute)}
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		m := meta.ObjectMeta{Name: ns.Name, ResourceVersion: "10"}
		if path.Base(req.URL.Path) == "pods" {
			m = meta.ObjectMeta{Name: p.Name, Namespace: p.Namespace, ResourceVersion: "11"}
		}
		if !strings.Contains(req.Header.Get("Accept"), "PartialObjectMetadataList") || req.URL.Query().Get("labelSelector") == "" {
			t.Error("expected only filtered metadata reads")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(meta.PartialObjectMetadataList{TypeMeta: meta.TypeMeta{Kind: "PartialObjectMetadataList", APIVersion: "meta.k8s.io/v1"}, ListMeta: meta.ListMeta{ResourceVersion: "12"}, Items: []meta.PartialObjectMetadata{{ObjectMeta: m}}})
	}))
	defer server.Close()
	k := kubernetes.NewForConfigOrDie(&rest.Config{Host: server.URL})
	c := &controller{managed: true, kube: k, inspection: &activeConfirmer{mode: "enforce"}, readyWorkspaces: map[string]map[string]types.UID{g.Name: {g.Namespace: ns.UID}}}
	proof := &listenerCheck{gateway: g.Name, podUID: p.UID, containerID: "cri-o://exact", verifiedAt: time.Now(), state: listenerCurrent}
	c.listenerChecks = map[types.UID]*listenerCheck{c.listenerKey(route1): proof}
	kinds := maps.Clone(listKinds)
	pods := schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	namespaces := schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}
	kinds[pods], kinds[namespaces] = "PodList", "NamespaceList"
	kinds[schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}] = "CertificateList"
	d := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kinds)
	project := func(obj runtime.Object) *unstructured.Unstructured {
		t.Helper()
		m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
		if err != nil {
			t.Fatal(err)
		}
		return &unstructured.Unstructured{Object: m}
	}
	if err := d.Tracker().Create(pods, project(p), p.Namespace); err != nil {
		t.Fatal(err)
	}
	if err := d.Tracker().Create(namespaces, project(ns), ""); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.LocalAuthorization = true
	if err := c.watchResources(t.Context(), &ingress{cfg: cfg, d: d}); err != nil {
		t.Fatal(err)
	}
	allowed := func(r route, now time.Time) bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		return c.edgeSupervisorLocked(r, now)
	}
	await := func(ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if ok() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("watch condition not met after %d metadata reads", calls.Load())
	}
	await(func() bool { return len(c.edgePods.store.List()) == 1 && len(c.edgeNamespaces.store.List()) == 1 })
	if calls.Load() != 0 || allowed(route1, time.Now()) {
		t.Fatal("idle controller issued metadata calls or authorized")
	}
	c.mu.Lock()
	c.index = map[string]route{route1.Host: route1}
	c.signalLocked(g.Name)
	c.mu.Unlock()
	await(func() bool { return allowed(route1, time.Now()) })
	c.mu.RLock()
	deadline := c.edgeSupervisorDeadlineLocked()
	c.mu.RUnlock()
	if deadline.After(time.Now().Add(10*time.Second)) || allowed(route1, deadline) {
		t.Fatal("stale watch authorized")
	}
	for i := 0; i < 1000; i++ {
		if !allowed(route1, time.Now()) {
			t.Fatal("valid route rejected")
		}
	}
	if calls.Load() != 2 {
		t.Fatal("request rate changed API demand")
	}
	// Downstream renewal cannot extend a grant or the shared audit.
	now := time.Now()
	snap := &inspection{until: now.Add(time.Minute), state: EnvoyState{Client: true, Upstreams: map[string]bool{
		upstreamCluster(proxy, g.GatewayNamespace, 4443):                                    true,
		upstreamCluster(serviceObjectName(route1.Host), g.GatewayNamespace, supervisorPort): true,
	}}}
	c.mu.Lock()
	c.inspection.latest.Store(snap)
	c.ingress = &ingress{}
	c.ingress.proofs.Store(route1.Host, routeProof{generation: route1.Generation})
	c.served = map[string]bool{route1.Host: true}
	route1.Version = "v1"
	c.index[route1.Host] = route1
	c.public = map[string]string{route1.Host: route1.Version}
	c.syncExpiry = map[string]time.Time{g.Name: now.Add(time.Second)}
	c.mu.Unlock()
	if policy := c.edgePolicy("hyp0", snap, now); len(policy.Routes) != 1 || !policy.Routes[0].Public || !policy.Routes[0].Until.Equal(now.Add(time.Second)) {
		t.Fatal("publication did not preserve the absolute grant deadline")
	}
	c.edgeApplied = map[string]string{}
	policy := c.edgePolicy("hyp0", snap, now)
	c.acknowledgePolicy(&inspection{until: snap.until}, policy)
	if c.appliedPublicLocked(route1) {
		t.Fatal("stale replica set acknowledged a public switch")
	}
	c.acknowledgePolicy(snap, policy)
	if !c.appliedPublicLocked(route1) {
		t.Fatal("current replicas did not acknowledge the public switch")
	}
	policy.Routes[0].Public = false
	c.acknowledgePolicy(snap, policy)
	if c.appliedPublicLocked(route1) {
		t.Fatal("still reporting public after withdrawal")
	}
	if len(c.edgePolicy("hyp0", snap, now.Add(time.Second)).Routes) != 0 {
		t.Fatal("expired grant published")
	}
	for _, change := range []func(*route){
		func(r *route) { r.PodUID = "other" }, func(r *route) { r.SandboxID = "other" }, func(r *route) { r.Sandbox = "other" },
		func(r *route) { r.Generation = "other" }, func(r *route) { r.IP = "10.0.0.3" }, func(r *route) { r.workspaceUID = "other" },
		func(r *route) { r.Gateway.Name = "other" }, func(r *route) { r.Workspace = "default" },
	} {
		r := route1
		change(&r)
		if allowed(r, time.Now()) {
			t.Fatal("wrong route authorized")
		}
	}
	updatePod := func(rv string, ready bool, id string) {
		t.Helper()
		q := p.DeepCopy()
		q.ResourceVersion = rv
		q.Status.ContainerStatuses[0].Ready = ready
		q.Status.ContainerStatuses[0].ContainerID = id
		if err := d.Tracker().Update(pods, project(q), q.Namespace); err != nil {
			t.Fatal(err)
		}
	}
	updatePod("13", false, "cri-o://exact")
	await(func() bool { return !allowed(route1, time.Now()) })
	updatePod("14", true, "cri-o://new")
	await(func() bool { return c.edgePods.store.List()[0].(*edgeIdentity).ResourceVersion == "14" })
	if allowed(route1, time.Now()) {
		t.Fatal("restarted supervisor inherited proof")
	}
	updatePod("15", true, "cri-o://exact")
	await(func() bool { return allowed(route1, time.Now()) })
	foreign := ns.DeepCopy()
	foreign.ResourceVersion = "16"
	foreign.Labels["openshell.ai/gateway-id"] = "0123456789abcdef"
	if err := d.Tracker().Update(namespaces, project(foreign), ""); err != nil {
		t.Fatal(err)
	}
	await(func() bool { return !allowed(route1, time.Now()) })
	fixed := ns.DeepCopy()
	fixed.ResourceVersion = "17"
	if err := d.Tracker().Update(namespaces, project(fixed), ""); err != nil {
		t.Fatal(err)
	}
	await(func() bool { return allowed(route1, time.Now()) })
	c.mu.Lock()
	c.edgePods.versions = nil
	c.edgePods.revision = "18"
	c.mu.Unlock()
	if allowed(route1, time.Now()) {
		t.Fatal("missed delete authorized after metadata audit")
	}
	updatePod("19", true, "cri-o://exact")
	await(func() bool { return allowed(route1, time.Now()) })
	if err := d.Tracker().Delete(pods, p.Namespace, p.Name); err != nil {
		t.Fatal(err)
	}
	await(func() bool { return !allowed(route1, time.Now()) })
}
