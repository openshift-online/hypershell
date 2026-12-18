package apps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

type recoveryConfirmer struct {
	*fakeConfirmer
	calls int
}

func (f *recoveryConfirmer) Confirm(ctx context.Context, cfg Config) (EnvoyState, error) {
	f.calls++
	return f.fakeConfirmer.Confirm(ctx, cfg)
}

func recoveryFixture(t *testing.T) (*controller, *ingress, *cluster, *recoveryConfirmer, Gateway, route) {
	t.Helper()
	g, ns, p, _ := listenerFixture(t, "deadbeefdeadbeef")
	s := testService(g, "web", "10.0.0.2")
	r := route{Host: s.Host, IP: s.IP, Gateway: g, Generation: "original", PodUID: string(p.UID), PodName: p.Name, Until: time.Now().Add(time.Hour)}
	c := &controller{
		kube: fake.NewSimpleClientset(ns, p), clusterChecked: true,
		records: map[string]routingRecord{g.Name: {known: true, record: routingDisabled}},
		enabled: map[string]bool{g.Name: true}, proxies: map[string]Gateway{g.Name: g},
		index: map[string]route{s.Host: r}, exposure: map[string][2]string{},
		served: map[string]bool{}, servedBy: map[string]string{},
		listenerChecks: map[types.UID]*listenerCheck{p.UID: {gateway: g.Name, state: listenerCurrent}},
	}
	c.events(g.Name)
	k := newCluster(t, trustSecret(g))
	f := &recoveryConfirmer{fakeConfirmer: confirmedFor(g, s)}
	in := &ingress{cfg: testConfig(), d: k, confirm: f, authz: testAuthz("ca")}
	return c, in, k, f, g, r
}

// Verifies: OSG-SVCX-28.07, OSG-SVCX-27.02
func TestTemporaryTLSLossDetachesWithoutBackendChurn(t *testing.T) {
	c, in, k, f, g, r := recoveryFixture(t)
	step := func(served bool, calls int) {
		t.Helper()
		f.calls = 0
		c.reconcileRoutes(t.Context(), in, g, time.Now())
		_, err := k.Resource(gvrHTTPRoute).Namespace(g.GatewayNamespace).Get(t.Context(), serviceObjectName(r.Host), meta.GetOptions{})
		if c.served[r.Host] != served || (served && err != nil) || (!served && !apierrors.IsNotFound(err)) || f.calls != calls {
			t.Fatalf("served=%v route err=%v inspections=%d want %v/%d", c.served[r.Host], err, f.calls, served, calls)
		}
	}
	step(true, 1)
	k.ClearActions()
	c.publishGate(ReasonClientTLSUnconfirmed)
	step(false, 0)
	if grantFor(t, k, g.Namespace, ProbeGrantRole) != nil || grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) == nil || c.listenerChecks[types.UID(r.PodUID)] != nil {
		t.Fatal("incorrect grants or listener evidence during suspension")
	}
	c.publishGate("")
	c.listenerChecks[types.UID(r.PodUID)] = &listenerCheck{gateway: g.Name, running: true}
	step(false, 0)
	c.listenerChecks[types.UID(r.PodUID)] = &listenerCheck{gateway: g.Name, state: listenerCurrent}
	f.state.retained = true
	step(false, 1)
	f.state.retained = false
	step(true, 1)
	for _, w := range k.writes() {
		if strings.HasPrefix(w, "delete ") && !strings.HasPrefix(w, "delete httproutes/") && !strings.HasPrefix(w, "delete rolebindings/") {
			t.Fatalf("unexpected teardown during recovery: %s", w)
		}
	}
	c.publishGate(ReasonClientTLSUnconfirmed)
	step(false, 0)
	r.Generation = "replacement"
	c.index[r.Host] = r
	c.reconcileRoutes(t.Context(), in, g, time.Now())
	if _, err := k.Resource(gvrEndpointSlice).Namespace(g.GatewayNamespace).Get(t.Context(), serviceObjectName(r.Host), meta.GetOptions{}); !apierrors.IsNotFound(err) || grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) != nil {
		t.Fatal("stale endpoint or parent grant survived generation change")
	}
}

// Verifies: OSG-SVCX-28.07
func TestInspectReadyBoundedConcurrency(t *testing.T) {
	i, _, _, good := inspectionFixture(t)
	pods := make([]*core.Pod, 10)
	for n := range pods {
		pods[n] = &core.Pod{}
	}
	var active, peak, calls atomic.Int32
	release := make(chan struct{})
	started := make(chan struct{}, len(pods))
	i.read = func(ctx context.Context, _ *core.Pod, _ Config) (EnvoyState, error) {
		n := active.Add(1)
		defer active.Add(-1)
		calls.Add(1)
		for prev := peak.Load(); n > prev && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
		}
		started <- struct{}{}
		select {
		case <-ctx.Done():
			return EnvoyState{}, ctx.Err()
		case <-release:
			return *good, nil
		}
	}
	done := make(chan []replicaResult, 1)
	go func() { done <- i.inspectReady(t.Context(), pods, testConfig()) }()
	for range replicaReaders {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("inspections serialized")
		}
	}
	close(release)
	for _, r := range <-done {
		if r.err != nil || !r.state.Client {
			t.Fatal("incomplete snapshot")
		}
	}
	if peak.Load() != replicaReaders || calls.Load() != int32(len(pods)) {
		t.Fatalf("peak=%d calls=%d", peak.Load(), calls.Load())
	}
}

// Verifies: OSG-SVCX-28.04, OSG-SVCX-28.05
func TestStreamInterruptionExcludesInvalidReports(t *testing.T) {
	var raw bytes.Buffer
	read := func() error {
		_, err := appsverifier.InspectStreams(t.Context(), envoyScope(testConfig()), func(int) (io.ReadWriteCloser, error) {
			return struct {
				io.ReadCloser
				io.Writer
			}{io.NopCloser(&raw), io.Discard}, nil
		})
		return err
	}
	raw.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 200\r\n\r\n{")
	err := read()
	if !errors.Is(err, io.ErrUnexpectedEOF) || !inspectionInterrupted(err) || !inspectionInterrupted(fmt.Errorf("read stream: %w", net.ErrClosed)) {
		t.Fatalf("lost transport error: %v", err)
	}
	for _, response := range []string{"200 OK\r\nContent-Length: 1\r\n\r\n{", "403 Forbidden\r\nContent-Length: 0\r\n\r\n"} {
		raw.Reset()
		raw.WriteString("HTTP/1.1 " + response)
		err = read()
		if err == nil || inspectionInterrupted(err) {
			t.Fatalf("invalid report permitted retention: %v", err)
		}
	}
}

// Verifies: OSG-SVCX-28.07
func TestCoalescedGateTransitionsInvalidateQueuedAndInFlightWork(t *testing.T) {
	for _, mode := range []string{"queued", "applying"} {
		t.Run(mode, func(t *testing.T) {
			c, in, k, _, g, r := recoveryFixture(t)
			ev := c.events(g.Name)
			reconcile := func() { c.reconcileRoutes(t.Context(), in, g, time.Now()) }
			reconcile()
			if !c.served[r.Host] {
				t.Fatal("service was never authorized")
			}
			outage := func() {
				c.publishGate(ReasonClientTLSUnconfirmed)
				c.signalAllRoutes()
				if len(c.served) != 0 || len(c.servedBy) != 0 || len(c.listenerChecks) != 0 {
					t.Fatal("gate loss did not invalidate evidence synchronously")
				}
				c.publishGate("")
				c.signalAllRoutes()
			}
			if mode == "queued" {
				outage()
				if _, err := in.detachRoutes(t.Context(), labelAppIngress+"=true", nil); err != nil {
					t.Fatal(err)
				}
			} else {
				// The API accepts a stale write after both transitions.
				// The cluster sweep may already have seen the route absent.
				if _, err := in.detachRoutes(t.Context(), labelAppIngress+"=true", nil); err != nil {
					t.Fatal(err)
				}
				triggered := false
				k.fail = func(resource, _ string) bool {
					if resource == "httproutes" && !triggered {
						triggered = true
						outage()
					}
					return false
				}
				reconcile()
				if !triggered {
					t.Fatal("expected in-flight route write")
				}
			}
			if len(ev.routes) != 1 || c.served[r.Host] || len(c.listenerChecks) > 0 {
				t.Fatal("stale evidence survived gate recovery")
			}
			if _, err := k.Resource(gvrHTTPRoute).Namespace(g.GatewayNamespace).Get(t.Context(), serviceObjectName(r.Host), meta.GetOptions{}); !apierrors.IsNotFound(err) {
				t.Fatal("stale route survived gate recovery")
			}
			<-ev.routes
			reconcile()
			if c.served[r.Host] || c.listenerStateOf(types.UID(r.PodUID)).serves() {
				t.Fatal("reattached without fresh listener confirmation")
			}
			c.listenerChecks[types.UID(r.PodUID)] = &listenerCheck{gateway: g.Name, state: listenerCurrent}
			reconcile()
			if !c.served[r.Host] {
				t.Fatal("fresh evidence did not restore service")
			}
		})
	}
}
