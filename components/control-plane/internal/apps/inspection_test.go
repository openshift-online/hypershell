package apps

import (
	"context"
	"errors"
	"io"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	"testing"
	"time"
)

func inspectionFixture(t *testing.T) (*activeConfirmer, route, func(string, error), *EnvoyState) {
	t.Helper()
	cfg := testConfig()
	g := testGateway()
	r := route{Gateway: g, Host: testService(g, "web", "10.0.0.2").Host, Generation: "original"}
	good := confirmedFor(g, appService{Host: r.Host}).state
	good.Routes = map[string]bool{r.Host: true}
	k := fake.NewSimpleClientset()
	for _, name := range []string{"one", "two"} {
		p := &core.Pod{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: cfg.GatewayNamespace, UID: types.UID(name), Labels: map[string]string{labelGatewayName: cfg.GatewayName}}, Status: core.PodStatus{Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}, ContainerStatuses: []core.ContainerStatus{{Name: "istio-proxy", Ready: true, ContainerID: name, State: core.ContainerState{Running: &core.ContainerStateRunning{}}}}}}
		if _, err := k.CoreV1().Pods(cfg.GatewayNamespace).Create(t.Context(), p, meta.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	failures := map[string]error{}
	i := &activeConfirmer{kube: k, read: func(_ context.Context, p *core.Pod, _ Config) (EnvoyState, error) {
		if err := failures[p.Name]; err != nil {
			return EnvoyState{}, err
		}
		return good, nil
	}}
	return i, r, func(name string, err error) { failures[name] = err }, &good
}

// Verifies: OSG-SVCX-28.04
func TestInspectionTransportFailureCannotRenewProof(t *testing.T) {
	i, r, fail, _ := inspectionFixture(t)
	cfg := testConfig()
	fail("one", io.EOF)
	if _, err := i.Confirm(t.Context(), cfg); err == nil {
		t.Fatal("accepted cold outage")
	}
	fail("one", nil)
	if _, err := i.Confirm(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	until := i.latest.Load().until
	fail("one", errors.New("unable to upgrade connection: error dialing backend: EOF"))
	for range 3 {
		state, err := i.Confirm(t.Context(), cfg)
		if err != nil || !state.retained || !i.latest.Load().until.Equal(until) {
			t.Fatalf("retained observation changed deadline: %v", err)
		}
	}
	in := &ingress{}
	in.proofs.Store(r.Host, routeProof{generation: r.Generation})
	c := &controller{inspection: i, ingress: in, served: map[string]bool{r.Host: true}, index: map[string]route{r.Host: r}}
	if !c.routeVerifiedLocked(r.Host, time.Now()) || c.routeVerifiedLocked(r.Host, until) {
		t.Fatal("invalid authorization deadline")
	}
	r.Generation = "changed"
	c.index[r.Host] = r
	if c.routeVerifiedLocked(r.Host, time.Now()) {
		t.Fatal("replacement inherited original proof")
	}
	expired := *i.latest.Load()
	expired.until = time.Now().Add(-time.Second)
	i.latest.Store(&expired)
	if _, err := i.Confirm(t.Context(), cfg); err == nil {
		t.Fatal("expired proof renewed")
	}
	fail("one", nil)
	if _, err := i.Confirm(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
}

// Verifies: OSG-SVCX-28.05
func TestInspectionRejectsChangedReplicaOrNegativeEvidence(t *testing.T) {
	for _, mode := range []string{"restarted", "invalid", "client", "upstream"} {
		t.Run(mode, func(t *testing.T) {
			i, r, fail, good := inspectionFixture(t)
			cfg := testConfig()
			if _, err := i.Confirm(t.Context(), cfg); err != nil {
				t.Fatal(err)
			}
			fail("one", io.EOF)
			switch mode {
			case "restarted":
				pods := i.kube.CoreV1().Pods(cfg.GatewayNamespace)
				p, err := pods.Get(t.Context(), "one", meta.GetOptions{})
				if err != nil {
					t.Fatal(err)
				}
				p.Status.ContainerStatuses[0].ContainerID = "new"
				if _, err = pods.UpdateStatus(t.Context(), p, meta.UpdateOptions{}); err != nil {
					t.Fatal(err)
				}
			case "invalid":
				fail("two", errors.New("invalid Envoy configuration"))
			case "client":
				good.Client = false
			case "upstream":
				good.Upstreams = map[string]bool{}
			}
			_, err := i.Confirm(t.Context(), cfg)
			if (mode == "invalid" || mode == "restarted") && err == nil {
				t.Fatal("expected rejection")
			}
			if i.permits(r, time.Now()) {
				t.Fatal("negative evidence ignored during partial outage")
			}
		})
	}
}

// Verifies: OSG-SVCX-28.04, OSG-SVCX-28.05
func TestRetainedInspectionCannotAttachOrProveWithdrawal(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	s.Generation = "same"
	k := newCluster(t, trustSecret(g))
	f := confirmedFor(g, s)
	f.state.Routes = map[string]bool{s.Host: true}
	in := &ingress{cfg: testConfig(), d: k, confirm: f, authz: testAuthz("ca")}
	check := func(want bool) {
		t.Helper()
		result, err := in.reconcileGateway(t.Context(), g, []appService{s}, true)
		if err != nil || result.Served[s.Host] != want {
			t.Fatalf("served=%v want=%v err=%v", result.Served, want, err)
		}
	}
	f.state.retained = true
	check(false)
	f.state.retained = false
	check(true)
	f.state.retained = true
	check(true)
	s.Generation = "replacement"
	check(false)
	f.state.Routes = nil
	if _, err := in.reconcileGateway(t.Context(), g, nil, false); err == nil {
		t.Fatal("teardown accepted a retained inspection")
	}
}

// Verifies: OSG-SVCX-28.05
func TestCancelIsLocalAndMissingUpstreamRevokesOwner(t *testing.T) {
	i, r, _, good := inspectionFixture(t)
	if _, err := i.Confirm(t.Context(), testConfig()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := i.Confirm(ctx, testConfig()); !errors.Is(err, context.Canceled) || !i.permits(r, time.Now()) {
		t.Fatal("cancellation invalidated another gateway")
	}
	c := &controller{inspection: i, ingress: &ingress{}, index: map[string]route{r.Host: r}, served: map[string]bool{r.Host: true}, servedBy: map[string]string{r.Host: r.Gateway.Name}}
	ev := c.events(r.Gateway.Name)
	idle := c.events("other")
	good.Upstreams = map[string]bool{}
	if _, err := i.Confirm(t.Context(), testConfig()); err != nil {
		t.Fatal(err)
	}
	c.checkServed(time.Now(), false)
	if c.served[r.Host] || len(ev.routes) != 1 || len(idle.routes) != 0 {
		t.Fatal("lost upstream not isolated and requeued")
	}
}
