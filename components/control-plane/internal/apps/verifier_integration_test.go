package apps

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	v "github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	core "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

type supervisorVerifierFunc func(context.Context, string, v.Workload, v.Target, string, *x509.CertPool) ([]*x509.Certificate, error)

func (f supervisorVerifierFunc) Probe(ctx context.Context, ip string, w v.Workload, q v.Target, sni string, pool *x509.CertPool) ([]*x509.Certificate, error) {
	return f(ctx, ip, w, q, sni, pool)
}

type verifierFixture struct {
	c      *controller
	in     *ingress
	k      *cluster
	r      route
	pod    *core.Pod
	chain  []*x509.Certificate
	legacy atomic.Int32
}

func newVerifierFixture(t *testing.T, mode string) *verifierFixture {
	t.Helper()
	g, ns, p, _ := listenerFixture(t, "0123456789abcdef")
	ns.UID = "workspace-uid"
	p.Status.PodIP = "10.0.0.2"
	status := &p.Status.ContainerStatuses[0]
	status.ContainerID = "running-supervisor"
	status.State.Running = &core.ContainerStateRunning{}
	ca := newTestIssuer(t)
	leaf := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour)).Leaf
	trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Name: listener, Namespace: g.GatewayNamespace}, Data: map[string][]byte{"ca.crt": pemCert(ca.cert), "tls.crt": pemCert(leaf)}}
	s := testService(g, "web", p.Status.PodIP)
	r := route{Host: s.Host, IP: s.IP, Gateway: g, Workspace: g.Workspace, workspaceUID: ns.UID, Sandbox: "demo", SandboxID: "stable", Service: "web", Generation: "original", PodUID: string(p.UID), PodName: p.Name, Until: time.Now().Add(time.Hour)}
	root := trustSecret(g)
	root.Object["data"] = map[string]any{"ca.crt": base64.StdEncoding.EncodeToString(pemCert(ca.cert))}
	f := &verifierFixture{r: r, pod: p, k: newCluster(t, root), chain: []*x509.Certificate{leaf, ca.cert}}
	inspect, _, _, expected := inspectionFixture(t)
	expected.Routes = map[string]bool{}
	cfg := testConfig()
	pods := inspect.kube.CoreV1().Pods(cfg.GatewayNamespace)
	for n, name := range []string{"one", "two"} {
		replica, err := pods.Get(t.Context(), name, meta.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		replica.Status.PodIP = []string{"10.0.1.1", "10.0.1.2"}[n]
		if _, err := pods.UpdateStatus(t.Context(), replica, meta.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	inspect.mode = mode
	inspect.verifier = func(context.Context, *core.Pod, v.EnvoyScope) (v.EnvoyEvidence, error) {
		return v.EnvoyEvidence{Client: true, Routes: []string{}, Upstreams: []string{
			upstreamCluster(proxy, g.GatewayNamespace, 4443), upstreamCluster(serviceObjectName(s.Host), g.GatewayNamespace, supervisorPort),
		}}, nil
	}
	if _, err := inspect.Confirm(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	f.in = &ingress{cfg: cfg, d: f.k, confirm: inspect, authz: testAuthz("ca")}
	f.c = &controller{
		inspection: inspect, ingress: f.in, domain: testDomain, kube: fake.NewSimpleClientset(ns, p, trust), clusterChecked: true,
		records: map[string]routingRecord{g.Name: {known: true, record: routingDisabled}},
		enabled: map[string]bool{g.Name: true}, proxies: map[string]Gateway{g.Name: g},
		index: map[string]route{s.Host: r}, exposure: map[string][2]string{}, served: map[string]bool{}, servedBy: map[string]string{},
		listenerProbe: func(context.Context, *core.Pod, string, *x509.CertPool) ([]*x509.Certificate, error) {
			f.legacy.Add(1)
			return f.chain, nil
		},
	}
	f.c.events(g.Name)
	return f
}

// Verifies: OSG-SVCX-31.02, OSG-SVCX-31.04
func TestVerifierPolicyPrecedesProbeAndEndpointGrantSurvives(t *testing.T) {
	for _, mode := range []string{"shadow", "enforce"} {
		t.Run(mode, func(t *testing.T) {
			f := newVerifierFixture(t, mode)
			g := f.r.Gateway
			if mode == "enforce" {
				// A previous shadow pass left this binding in Kubernetes.
				if err := f.in.ensureGrant(t.Context(), g, ProbeGrantRole); err != nil {
					t.Fatal(err)
				}
				f.k.ClearActions()
			}
			entered, release := make(chan struct{}), make(chan struct{})
			f.c.inspection.sidecar = supervisorVerifierFunc(func(ctx context.Context, ip string, w v.Workload, q v.Target, sni string, pool *x509.CertPool) ([]*x509.Certificate, error) {
				if (ip != "10.0.1.1" && ip != "10.0.1.2") || w.UID == "" || w.ContainerID == "" || q.Revision != f.r.Generation || q.Supervisor != workload(f.pod, "supervisor") || q.WorkspaceUID != string(f.r.workspaceUID) || q.Host(testDomain) != sni || pool == nil {
					t.Error("probe not bound to selected replica, service and supervisor")
				}
				if _, err := f.k.Resource(gvrNetworkPolicy).Namespace(g.Namespace).Get(ctx, appNetworkPolicy, meta.GetOptions{}); err != nil {
					t.Error("network policy missing when listener probe started")
				}
				close(entered)
				select {
				case <-release:
					return f.chain, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			})
			reconcile := func() { f.c.reconcileRoutes(t.Context(), f.in, g, time.Now()) }
			reconcile()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("listener was never checked")
			}
			if _, err := f.k.Resource(gvrNetworkPolicy).Namespace(g.Namespace).Get(t.Context(), appNetworkPolicy, meta.GetOptions{}); err != nil {
				t.Error("pending check lost network policy")
			}
			ca, err := f.k.Resource(gvrConfigMap).Namespace(g.GatewayNamespace).Get(t.Context(), appCAConfigMap, meta.GetOptions{})
			if err != nil || nested(ca.Object, "data", "ca.crt") != string(pemCert(f.chain[1])) {
				t.Error("pending check lost gateway application root")
			}
			if _, err := f.k.Resource(gvrHTTPRoute).Namespace(g.GatewayNamespace).Get(t.Context(), serviceObjectName(f.r.Host), meta.GetOptions{}); !apierrors.IsNotFound(err) {
				t.Error("route attached before verification")
			}
			if (grantFor(t, f.k, g.Namespace, ProbeGrantRole) != nil) != (mode == "shadow") || grantFor(t, f.k, g.GatewayNamespace, EndpointGrantRole) == nil {
				t.Error("incorrect grants during listener probe")
			}
			close(release)
			waitListener(t, f.c, f.c.listenerKey(f.r), listenerCurrent)
			reconcile()
			if !f.c.served[f.r.Host] || (f.legacy.Load() != 0) != (mode == "shadow") {
				t.Fatal("incorrect verification authority")
			}
			writes := f.k.writes()
			parent := indexOf(writes, "apply rolebindings/"+grantName(EndpointGrantRole, f.in.cfg.SystemNamespace))
			slice := indexOf(writes, "apply endpointslices/"+serviceObjectName(f.r.Host))
			if parent < 0 || slice <= parent {
				t.Fatal("endpoint written without prior grant")
			}
			if mode == "enforce" {
				for _, verb := range []string{"create", "apply"} {
					if indexOf(writes, verb+" rolebindings/"+grantName(ProbeGrantRole, f.in.cfg.SystemNamespace)) >= 0 {
						t.Fatal("enforcement renewed probe grant")
					}
				}
			}
		})
	}
}

// Verifies: OSG-SVCX-31.02, OSG-SVCX-31.04
func TestVerifierBootstrapFailureWithholds(t *testing.T) {
	for _, deny := range []string{"networkpolicies", "rolebindings", "configmaps"} {
		t.Run(deny, func(t *testing.T) {
			f := newVerifierFixture(t, "enforce")
			f.k.fail = func(resource, _ string) bool { return resource == deny }
			f.c.inspection.sidecar = supervisorVerifierFunc(func(context.Context, string, v.Workload, v.Target, string, *x509.CertPool) ([]*x509.Certificate, error) {
				t.Error("probe after failed bootstrap")
				return nil, errVerificationDenied
			})
			services, withheld, err := f.c.probeAndRelease(t.Context(), f.in, f.r.Gateway, []route{f.r}, true, time.Now())
			if err == nil || len(services) != 0 || withheld[f.r.Host] == "" || len(f.c.listenerChecks) != 0 || f.legacy.Load() != 0 {
				t.Fatal("bootstrap failure did not withhold candidate")
			}
		})
	}
}

// Verifies: OSG-SVCX-31.02, OSG-SVCX-31.04
func TestVerifierStaleEvidenceAndDeniedProbesNeverFallback(t *testing.T) {
	for _, change := range []string{"generation", "workspace", "replica", "expired", "unconfirmed", "retained", "denied", "shadow denial"} {
		t.Run(change, func(t *testing.T) {
			mode := "enforce"
			if change == "shadow denial" {
				mode = "shadow"
			}
			f := newVerifierFixture(t, mode)
			f.c.inspection.sidecar = supervisorVerifierFunc(func(_ context.Context, _ string, _ v.Workload, _ v.Target, _ string, _ *x509.CertPool) ([]*x509.Certificate, error) {
				next := *f.c.inspection.latest.Load()
				r := f.r
				switch change {
				case "generation":
					r.Generation = "replacement"
				case "workspace":
					r.workspaceUID = "replacement"
				case "replica":
					next.replicas = map[string]bool{"replacement": true}
				case "expired":
					next.until = time.Now().Add(-time.Second)
				case "unconfirmed":
					next.state.Client = false
				case "retained":
					next.state.retained = true
				case "denied", "shadow denial":
					return nil, errors.New("inventory rejected target")
				}
				f.c.inspection.latest.Store(&next)
				f.c.mu.Lock()
				f.c.index[r.Host] = r
				f.c.mu.Unlock()
				return f.chain, nil
			})
			got, err := f.c.listenerHandshake(t.Context(), f.pod, f.r.Gateway, f.r.Host, x509.NewCertPool(), pemCert(f.chain[1]))
			if mode == "shadow" {
				if err != nil || len(got) == 0 || f.legacy.Load() != 1 {
					t.Fatal("shadow failure overrode authoritative check")
				}
				return
			}
			if !errors.Is(err, errVerificationDenied) || len(got) != 0 || f.legacy.Load() != 0 {
				t.Fatalf("stale or denied evidence authorized supervisor: %v", err)
			}
		})
	}
}

// Verifies: OSG-SVCX-31.02, OSG-SVCX-31.04
func TestVerifierRequiresFreshEvidenceForHostAndGeneration(t *testing.T) {
	f := newVerifierFixture(t, "enforce")
	f.c.listenerProbe = nil
	var calls atomic.Int32
	f.c.inspection.sidecar = supervisorVerifierFunc(func(_ context.Context, _ string, _ v.Workload, q v.Target, _ string, _ *x509.CertPool) ([]*x509.Certificate, error) {
		calls.Add(1)
		if q.Service != "web" || q.Revision != "original" {
			return nil, errors.New("not authorized")
		}
		return f.chain, nil
	})
	probe := func(candidates ...route) []appService {
		t.Helper()
		got, _, err := f.c.probeAndRelease(t.Context(), f.in, f.r.Gateway, candidates, true, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if len(probe(f.r)) > 0 {
		t.Fatal("first attachment skipped verification")
	}
	key := f.c.listenerKey(f.r)
	waitListener(t, f.c, key, listenerCurrent)
	other := f.r
	other.Service = "other"
	other.Host = hostname(other.Gateway.Name, other.Workspace, other.Sandbox, other.Service, testDomain)
	f.c.index[other.Host] = other
	if services := probe(f.r, other); len(services) != 1 || services[0].Host != f.r.Host {
		t.Fatal("second service inherited proof")
	}
	waitListener(t, f.c, f.c.listenerKey(other), listenerUnknown)
	replaced := f.r
	replaced.Generation = "replacement"
	f.c.index[replaced.Host] = replaced
	if len(probe(replaced, other)) > 0 {
		t.Fatal("new generation inherited proof")
	}
	waitListener(t, f.c, f.c.listenerKey(replaced), listenerUnknown)
	if calls.Load() != 3 || f.c.listenerStateOf(key) != listenerUnknown || f.c.listenerChecked(f.pod.UID) {
		t.Fatal("replaced proof survived or denied inventory suggested a restart")
	}
}
