package apps

import (
	"context"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"

	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func scalingFixture(t *testing.T, mode string) (*activeConfirmer, route, time.Time) {
	t.Helper()
	cfg := testConfig()
	ctx := t.Context()
	ns := cfg.GatewayNamespace
	i, r, fail, good := inspectionFixture(t)
	if _, err := i.Confirm(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	until := i.latest.Load().until
	now := meta.Now()
	labels := map[string]string{labelGatewayName: cfg.GatewayName}
	p := &core.Pod{ObjectMeta: meta.ObjectMeta{Name: "third", UID: "three", Namespace: ns, CreationTimestamp: now, Labels: labels}, Status: core.PodStatus{
		Phase: core.PodRunning, PodIP: "10.0.0.3",
		Conditions:        []core.PodCondition{{Type: core.PodReady, Status: core.ConditionFalse, LastTransitionTime: now}},
		ContainerStatuses: []core.ContainerStatus{{Name: "istio-proxy", ContainerID: "third", State: core.ContainerState{Running: &core.ContainerStateRunning{StartedAt: now}}}},
	}}
	svc := &core.Service{ObjectMeta: meta.ObjectMeta{Name: "ingress", Labels: labels}, Spec: core.ServiceSpec{Selector: labels}}
	yes, no := true, false
	eps := &discovery.EndpointSlice{ObjectMeta: meta.ObjectMeta{Name: "gateway", Labels: map[string]string{discovery.LabelServiceName: svc.Name, discovery.LabelManagedBy: "endpointslice-controller.k8s.io"}},
		Endpoints: []discovery.Endpoint{
			{TargetRef: &core.ObjectReference{Kind: "Pod", Namespace: ns, Name: "one", UID: "one"}, Conditions: discovery.EndpointConditions{Ready: &yes, Serving: &yes, Terminating: &no}},
			{TargetRef: &core.ObjectReference{Kind: "Pod", Namespace: ns, Name: p.Name, UID: p.UID}, Addresses: []string{p.Status.PodIP}, Conditions: discovery.EndpointConditions{Ready: &no, Serving: &no, Terminating: &no}},
		}}
	switch mode {
	case "existing unready", "existing unknown", "missing condition":
		pods := i.kube.CoreV1().Pods(ns)
		old, err := pods.Get(ctx, "two", meta.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		old.Status.Conditions[0].Status = core.ConditionFalse
		if mode == "existing unknown" {
			old.Status.Conditions[0].Status = core.ConditionUnknown
		}
		if mode == "missing condition" {
			old.Status.Conditions = nil
		}
		if _, err := pods.UpdateStatus(ctx, old, meta.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	case "restarted":
		p.Status.ContainerStatuses[0].RestartCount = 1
	case "terminating":
		p.DeletionTimestamp = &now
	case "old":
		p.CreationTimestamp = meta.NewTime(now.Add(-time.Minute))
	case "readiness loss":
		p.Status.Conditions[0].LastTransitionTime = meta.NewTime(now.Add(time.Second))
	case "ready endpoint":
		eps.Endpoints[1].Conditions.Ready = &yes
	case "serving address":
		eps.Endpoints[1].TargetRef = nil
		eps.Endpoints[1].Conditions.Serving = &yes
	case "unknown":
		eps.Endpoints[1].Conditions.Ready = nil
	case "publish":
		svc.Spec.PublishNotReadyAddresses = true
	case "missing service":
		svc.Spec.Selector = nil
	case "no serving backend":
		eps.Endpoints = eps.Endpoints[1:]
	case "unreachable":
		fail("one", io.EOF)
	case "negative":
		good.Client = false
	case "cold":
		i.latest.Store(nil)
	case "expired":
		snapshot := *i.latest.Load()
		snapshot.until = time.Now().Add(-time.Second)
		i.latest.Store(&snapshot)
	case "pending":
		p.Status = core.PodStatus{Phase: core.PodPending}
		eps.Endpoints = eps.Endpoints[:1]
	}
	if _, err := i.kube.CoreV1().Pods(ns).Create(ctx, p, meta.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := i.kube.CoreV1().Services(ns).Create(ctx, svc, meta.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := i.kube.DiscoveryV1().EndpointSlices(ns).Create(ctx, eps, meta.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	return i, r, until
}

// Verifies: OSG-SVCX-28.06
func TestStartingReplicaCannotRenewProof(t *testing.T) {
	for _, mode := range []string{"pending", "running"} {
		t.Run(mode, func(t *testing.T) {
			i, r, until := scalingFixture(t, mode)
			cfg := testConfig()
			for range 2 {
				state, err := i.Confirm(t.Context(), cfg)
				if err != nil || !state.retained || !i.latest.Load().until.Equal(until) || !i.permits(r, time.Now()) {
					t.Fatalf("lost or renewed proof during startup: %v", err)
				}
			}
			pods := i.kube.CoreV1().Pods(cfg.GatewayNamespace)
			p, err := pods.Get(t.Context(), "third", meta.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			p.Status.Conditions = []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}
			p.Status.ContainerStatuses = []core.ContainerStatus{{Name: "istio-proxy", Ready: true, ContainerID: "third", State: core.ContainerState{Running: &core.ContainerStateRunning{}}}}
			if _, err := pods.UpdateStatus(t.Context(), p, meta.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			state, err := i.Confirm(t.Context(), cfg)
			if err != nil || state.retained || len(i.latest.Load().replicas) != 3 {
				t.Fatalf("missing fresh inspection: %v", err)
			}
		})
	}
}

// Verifies: OSG-SVCX-28.06
func TestStartingReplicaRejectsUncertainPublication(t *testing.T) {
	for _, mode := range []string{"existing unready", "existing unknown", "missing condition", "restarted", "terminating", "old", "readiness loss", "ready endpoint", "serving address", "unknown", "publish", "missing service", "no serving backend", "unreachable", "negative", "cold", "expired"} {
		t.Run(mode, func(t *testing.T) {
			i, r, _ := scalingFixture(t, mode)
			state, err := i.Confirm(t.Context(), testConfig())
			if (err == nil && state.Client) || i.permits(r, time.Now()) {
				t.Fatal("accepted unreliable scale-up")
			}
		})
	}
}

// Verifies: OSG-SVCX-28.06
func TestCoalesceOnlyQueuedInspections(t *testing.T) {
	i, _, _, good := inspectionFixture(t)
	var calls atomic.Int32
	i.read = func(context.Context, *core.Pod, Config) (EnvoyState, error) { calls.Add(1); return *good, nil }
	done := make(chan error, 4)
	i.mu.Lock()
	for range 4 {
		go func() { _, err := i.Confirm(t.Context(), testConfig()); done <- err }()
	}
	deadline := time.Now().Add(5 * time.Second)
	for i.requested.Load() < 4 && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	i.mu.Unlock()
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("got %d reads, want 2", calls.Load())
	}
	if _, err := i.Confirm(t.Context(), testConfig()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 4 {
		t.Fatal("later request reused a stale inspection")
	}
}

// Verifies: OSG-SVCX-28.05, OSG-SVCX-28.06, OSG-SVCX-31.01
func TestReplicaPublishedDuringInspection(t *testing.T) {
	for _, mode := range []string{"legacy", "shadow", "enforce", "unready", "replaced", "draining", "restart", "old changed", "unreachable", "missing controls", "unknown endpoint", "bad reference", "old negative"} {
		t.Run(mode, func(t *testing.T) {
			i, r, _ := scalingFixture(t, "running")
			cfg := testConfig()
			switch mode {
			case "legacy":
			case "shadow":
				i.mode = "shadow"
			default:
				i.mode = "enforce"
			}
			ctx := t.Context()
			ns := cfg.GatewayNamespace
			slices := i.kube.DiscoveryV1().EndpointSlices(ns)
			eps, err := slices.Get(ctx, "gateway", meta.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			ep := &eps.Endpoints[1]
			yes := true
			ep.Conditions.Ready, ep.Conditions.Serving = &yes, &yes
			if mode == "unknown endpoint" {
				ep.Conditions.Terminating = nil
			}
			if mode == "bad reference" {
				ep.TargetRef.UID = "foreign"
			}
			if _, err = slices.Update(ctx, eps, meta.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}
			var once sync.Once
			transition := func() {
				once.Do(func() {
					pods := i.kube.CoreV1().Pods(ns)
					p, err := pods.Get(ctx, "third", meta.GetOptions{})
					if err != nil {
						t.Error(err)
						return
					}
					p.Status.Conditions[0].Status = core.ConditionTrue
					p.Status.ContainerStatuses[0].Ready = true
					switch mode {
					case "unready":
						return
					case "draining":
						now := meta.Now()
						p.DeletionTimestamp = &now
					case "replaced":
						p.UID = "other"
					case "restart":
						p.Status.ContainerStatuses[0].RestartCount = 1
					case "old changed":
						old, err := pods.Get(ctx, "one", meta.GetOptions{})
						if err != nil {
							t.Error(err)
							return
						}
						old.Status.ContainerStatuses[0].ContainerID = "replacement"
						if _, err := pods.UpdateStatus(ctx, old, meta.UpdateOptions{}); err != nil {
							t.Error(err)
							return
						}
					}
					if _, err := pods.Update(ctx, p, meta.UpdateOptions{}); err != nil {
						t.Error(err)
					}
				})
			}
			var legacy, verifier atomic.Int32
			read := i.read
			i.read = func(ctx context.Context, p *core.Pod, cfg Config) (EnvoyState, error) {
				if p.Name == "third" {
					legacy.Add(1)
				} else {
					transition()
				}
				return read(ctx, p, cfg)
			}
			i.verifier = func(_ context.Context, p *core.Pod, scope appsverifier.EnvoyScope) (appsverifier.EnvoyEvidence, error) {
				if scope != envoyScope(cfg) {
					t.Error("wrong verifier scope")
				}
				if p.Name == "third" {
					verifier.Add(1)
					if i.latest.Load() != nil {
						t.Error("partial fleet remains authorized during verification")
					}
					if mode == "unreachable" {
						return appsverifier.EnvoyEvidence{}, appsverifier.ErrInterrupted
					}
				} else {
					transition()
				}
				missing := mode == "missing controls" && p.Name == "third" || mode == "old negative" && p.Name == "one"
				return appsverifier.EnvoyEvidence{Client: !missing, Routes: []string{r.Host}, Upstreams: []string{upstreamCluster(proxy, r.Gateway.GatewayNamespace, 4443), upstreamCluster(serviceObjectName(r.Host), r.Gateway.GatewayNamespace, supervisorPort)}}, nil
			}
			s, err := i.Confirm(ctx, cfg)
			switch mode {
			case "legacy", "shadow", "enforce":
				if err != nil || !s.Client || s.retained || !i.permits(r, time.Now()) || len(i.latest.Load().ready) != 3 || !i.latest.Load().replicas["three/third"] {
					t.Fatalf("missing full confirmation: %v", err)
				}
				if (legacy.Load() == 1) != (i.mode != "enforce") || (verifier.Load() == 1) != (i.mode != "") {
					t.Error("newly serving pod did not participate in configured inspections")
				}
			default:
				if err == nil && s.Client || i.permits(r, time.Now()) {
					t.Error("uncertain or negative observation accepted")
				}
			}
		})
	}
}
