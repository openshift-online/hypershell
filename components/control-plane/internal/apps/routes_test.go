package apps

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

const testDomain = "apps.example.test"

func testConfig() Config {
	cfg := Config{Domain: testDomain, GatewayName: "hypershell-apps", TLSEnforcementApproval: "SUPPORTEX-1", SystemNamespace: "hypershell-system"}
	cfg.applyIngressDefaults()
	return cfg
}

func testGateway() Gateway {
	g, _ := discoveryGateway("openshell-0123456789abcdef", "managed")
	return g
}

// cluster is a fake dynamic client that implements server-side apply as
// create-or-replace and lets a test stamp the controller status of applied
// policies and routes.
type cluster struct {
	*dynamicfake.FakeDynamicClient
	acceptPolicies, acceptRoutes bool
	// rejectRoutes stamps an explicit Accepted=False decision on routes.
	rejectRoutes bool
	fail         func(resource, name string) bool
}

var listKinds = map[schema.GroupVersionResource]string{
	gvrHTTPRoute: "HTTPRouteList", gvrBackendTLS: "BackendTLSPolicyList", gvrGateway: "GatewayList", gvrEnvoyFilter: "EnvoyFilterList",
	gvrService: "ServiceList", gvrConfigMap: "ConfigMapList", gvrSecret: "SecretList", gvrEndpointSlice: "EndpointSliceList", gvrRoleBinding: "RoleBindingList",
	gvrNetworkPolicy: "NetworkPolicyList", gvrDeployment: "DeploymentList",
}

func newCluster(t *testing.T, objs ...runtime.Object) *cluster {
	t.Helper()
	c := &cluster{FakeDynamicClient: dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds), acceptPolicies: true, acceptRoutes: true}
	// Seed through Create with the real resource: the tracker's plural guess
	// for Add turns Gateway into "gatewaies".
	for _, obj := range objs {
		u := obj.(*unstructured.Unstructured)
		gvr := schema.GroupVersionResource{}
		for r := range listKinds {
			if listKinds[r] == u.GetKind()+"List" {
				gvr = r
			}
		}
		if err := c.Tracker().Create(gvr, u, u.GetNamespace()); err != nil {
			t.Fatalf("seed %s/%s: %v", u.GetKind(), u.GetName(), err)
		}
	}
	// apply creates an absent object first, then applies it.
	c.PrependReactor("create", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		a := action.(k8stesting.CreateAction)
		if o, ok := a.GetObject().(*unstructured.Unstructured); ok && c.fail != nil && c.fail(a.GetResource().Resource, o.GetName()) {
			return true, nil, errors.New("injected apply failure")
		}
		return false, nil, nil
	})
	c.PrependReactor("patch", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		p := action.(k8stesting.PatchAction)
		if c.fail != nil && c.fail(p.GetResource().Resource, p.GetName()) {
			return true, nil, errors.New("injected apply failure")
		}
		var o unstructured.Unstructured
		if err := json.Unmarshal(p.GetPatch(), &o.Object); err != nil {
			return true, nil, err
		}
		gvr := p.GetResource()
		ref := map[string]any{"name": "hypershell-apps", "namespace": "openshift-ingress", "sectionName": "https"}
		if gvr == gvrBackendTLS && c.acceptPolicies {
			o.Object["status"] = map[string]any{"ancestors": []any{map[string]any{"ancestorRef": ref, "controllerName": "openshift.io/gateway-controller/v1", "conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "ResolvedRefs", "status": "True"}}}}}
		}
		if gvr == gvrHTTPRoute && c.acceptRoutes {
			o.Object["status"] = map[string]any{"parents": []any{map[string]any{"parentRef": ref, "controllerName": "openshift.io/gateway-controller/v1", "conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "ResolvedRefs", "status": "True"}}}}}
		}
		if gvr == gvrHTTPRoute && !c.acceptRoutes && c.rejectRoutes {
			o.Object["status"] = map[string]any{"parents": []any{map[string]any{"parentRef": ref, "controllerName": "openshift.io/gateway-controller/v1", "conditions": []any{map[string]any{"type": "Accepted", "status": "False", "reason": "NotAllowedByListeners"}}}}}
		}
		tracker := c.Tracker()
		if _, err := tracker.Get(gvr, p.GetNamespace(), p.GetName()); apierrors.IsNotFound(err) {
			return true, &o, tracker.Create(gvr, &o, p.GetNamespace())
		}
		return true, &o, tracker.Update(gvr, &o, p.GetNamespace())
	})
	return c
}

// writes lists the create, patch and delete actions in order as
// "verb resource/name".
func (c *cluster) writes() []string {
	var out []string
	for _, a := range c.Actions() {
		switch a := a.(type) {
		case k8stesting.CreateAction:
			name := ""
			if o, ok := a.GetObject().(*unstructured.Unstructured); ok {
				name = o.GetName()
			}
			out = append(out, "create "+a.GetResource().Resource+"/"+name)
		case k8stesting.PatchAction:
			out = append(out, "apply "+a.GetResource().Resource+"/"+a.GetName())
		case k8stesting.DeleteAction:
			out = append(out, "delete "+a.GetResource().Resource+"/"+a.GetName())
		}
	}
	return out
}

func indexOf(list []string, item string) int {
	for i, v := range list {
		if v == item {
			return i
		}
	}
	return -1
}

type fakeConfirmer struct {
	state EnvoyState
	err   error
}

func (f *fakeConfirmer) Confirm(context.Context, Config) (EnvoyState, error) { return f.state, f.err }

func confirmedFor(g Gateway, services ...appService) *fakeConfirmer {
	f := &fakeConfirmer{state: EnvoyState{Client: true, Upstreams: map[string]bool{upstreamCluster(proxy, g.GatewayNamespace, 4443): true}}}
	for _, s := range services {
		f.state.Upstreams[upstreamCluster(serviceObjectName(s.Host), g.GatewayNamespace, supervisorPort)] = true
	}
	return f
}

func trustSecret(g Gateway) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": listener, "namespace": g.GatewayNamespace}, "data": map[string]any{"ca.crt": base64.StdEncoding.EncodeToString([]byte("-----BEGIN CERTIFICATE-----\nAA==\n-----END CERTIFICATE-----\n"))}}}
}

func testService(g Gateway, name, ip string) appService {
	return appService{Host: hostname(g.Name, "default", "demo", name, testDomain), IP: ip}
}

// Verifies: OSG-SVCX-22.05, OSG-SVCX-23.02, OSG-SVCX-24.02, OSG-SVCX-25.04
func TestRouteAttachedOnlyAfterControlsAreConfirmed(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
	res, err := in.reconcileGateway(t.Context(), g, []appService{s}, true)
	if err != nil || !res.Served[s.Host] || len(res.Withheld) != 0 {
		t.Fatalf("served %v withheld %v err %v", res.Served, res.Withheld, err)
	}
	w := k.writes()
	route := indexOf(w, "apply httproutes/"+serviceObjectName(s.Host))
	if route < 0 {
		t.Fatalf("route not attached: %v", w)
	}
	for _, control := range []string{"apply networkpolicies/" + appNetworkPolicy, "apply configmaps/" + appCAConfigMap, "apply backendtlspolicies/" + proxyPolicyName, "apply services/" + serviceObjectName(s.Host), "apply endpointslices/" + serviceObjectName(s.Host), "apply backendtlspolicies/" + serviceObjectName(s.Host), "apply envoyfilters/" + gatewayFilterName(g.GatewayNamespace)} {
		if i := indexOf(w, control); i < 0 || i > route {
			t.Errorf("%s not applied before the route: %v", control, w)
		}
	}
	if indexOf(w, "apply configmaps/"+appCAConfigMap) > indexOf(w, "apply backendtlspolicies/"+serviceObjectName(s.Host)) {
		t.Error("trust material written after the backend policy")
	}

	for name, tc := range map[string]struct {
		edit   func(*cluster, *fakeConfirmer)
		auth   bool
		reason string
	}{
		"backend policy not accepted": {func(k *cluster, _ *fakeConfirmer) { k.acceptPolicies = false }, true, ReasonBackendTLSRejected},
		"client enforcement missing":  {func(_ *cluster, f *fakeConfirmer) { f.state.Client = false }, true, ReasonClientTLSUnconfirmed},
		"upstream enforcement missing": {func(_ *cluster, f *fakeConfirmer) {
			delete(f.state.Upstreams, upstreamCluster(serviceObjectName(s.Host), g.GatewayNamespace, supervisorPort))
		}, true, ReasonUpstreamTLSMissing},
		"authorization not ready": {func(*cluster, *fakeConfirmer) {}, false, ReasonAuthorizationPending},
		"route not accepted":      {func(k *cluster, _ *fakeConfirmer) { k.acceptRoutes = false }, true, ReasonRouteNotAccepted},
	} {
		k := newCluster(t, trustSecret(g))
		f := confirmedFor(g, s)
		tc.edit(k, f)
		in := &ingress{cfg: testConfig(), d: k, confirm: f, authz: testAuthz("ca")}
		res, _ := in.reconcileGateway(t.Context(), g, []appService{s}, tc.auth)
		if res.Served[s.Host] || res.Withheld[s.Host] != tc.reason {
			t.Errorf("%s: served %v withheld %v", name, res.Served, res.Withheld)
		}
		attached := indexOf(k.writes(), "apply httproutes/"+serviceObjectName(s.Host)) >= 0
		if attached != (tc.reason == ReasonRouteNotAccepted) {
			t.Errorf("%s: route attached=%v: %v", name, attached, k.writes())
		}
	}
}

// Verifies: OSG-SVCX-25.05, OSG-SVCX-05.01
func TestWithdrawalDetachesRouteBeforeControls(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
	if res, err := in.reconcileGateway(t.Context(), g, []appService{s}, true); err != nil || !res.Served[s.Host] {
		t.Fatalf("setup: %v %v", res, err)
	}
	k.ClearActions()
	if _, err := in.reconcileGateway(t.Context(), g, nil, false); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	w := k.writes()
	route := indexOf(w, "delete httproutes/"+serviceObjectName(s.Host))
	if route < 0 {
		t.Fatalf("route not detached: %v", w)
	}
	for _, control := range []string{"delete backendtlspolicies/" + serviceObjectName(s.Host), "delete endpointslices/" + serviceObjectName(s.Host), "delete services/" + serviceObjectName(s.Host), "delete envoyfilters/" + gatewayFilterName(g.GatewayNamespace), "delete backendtlspolicies/" + proxyPolicyName, "delete configmaps/" + appCAConfigMap, "delete networkpolicies/" + appNetworkPolicy} {
		if i := indexOf(w, control); i < route {
			t.Errorf("%s not removed after the route: %v", control, w)
		}
	}
	// Orphans of a deleted gateway are removed by label, routes first.
	k = newCluster(t, trustSecret(g))
	in.d = k
	if _, err := in.reconcileGateway(t.Context(), g, []appService{s}, true); err != nil {
		t.Fatal(err)
	}
	k.ClearActions()
	if err := in.cleanup(t.Context(), map[string]bool{}); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	w = k.writes()
	if indexOf(w, "delete httproutes/"+serviceObjectName(s.Host)) != 0 || indexOf(w, "delete services/"+serviceObjectName(s.Host)) < 0 {
		t.Fatalf("orphan cleanup order: %v", w)
	}
}

// Verifies: OSG-SVCX-25
func TestPartialFailureWithholdsOnlyTheAffectedService(t *testing.T) {
	g := testGateway()
	good, bad := testService(g, "web", "10.0.0.2"), testService(g, "api", "10.0.0.3")
	k := newCluster(t, trustSecret(g))
	k.fail = func(resource, name string) bool {
		return resource == "endpointslices" && name == serviceObjectName(bad.Host)
	}
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, good, bad), authz: testAuthz("ca")}
	res, err := in.reconcileGateway(t.Context(), g, []appService{good, bad}, true)
	if err == nil || !strings.Contains(err.Error(), "injected apply failure") {
		t.Fatalf("partial failure not reported: %v", err)
	}
	if !res.Served[good.Host] || res.Withheld[bad.Host] != ReasonBackendApplyFailed {
		t.Fatalf("served %v withheld %v", res.Served, res.Withheld)
	}
	if indexOf(k.writes(), "apply httproutes/"+serviceObjectName(bad.Host)) >= 0 {
		t.Fatal("route attached for a service with a failed control")
	}
}

func testCertificate(t *testing.T, dns string, notAfter time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{dns}, NotBefore: notAfter.Add(-48 * time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// applicationGateway returns an application Gateway whose listener admits
// HTTPRoutes from namespaces selected by from. A Selector listener pins the
// control plane's management label, as gate 3 of OSG-SVCX-21 requires.
func applicationGateway(from string) *unstructured.Unstructured {
	admission := map[string]any{"namespaces": map[string]any{"from": from}, "kinds": []any{map[string]any{"group": "gateway.networking.k8s.io", "kind": "HTTPRoute"}}}
	if from == "Selector" {
		admission["namespaces"] = map[string]any{"from": from, "selector": map[string]any{"matchLabels": map[string]any{"hypershell.redhat.io/managed": "true"}}}
	}
	return applicationGatewayAdmitting(admission)
}

func applicationGatewayAdmitting(allowedRoutes map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "gateway.networking.k8s.io/v1", "kind": "Gateway",
		"metadata": map[string]any{"name": "hypershell-apps", "namespace": "openshift-ingress"},
		"spec": map[string]any{"gatewayClassName": "openshift-default", "listeners": []any{map[string]any{
			"name": "https", "port": int64(443), "protocol": "HTTPS", "hostname": "*." + testDomain,
			"tls":           map[string]any{"mode": "Terminate", "certificateRefs": []any{map[string]any{"kind": "Secret", "name": "apps-wildcard"}}},
			"allowedRoutes": allowedRoutes,
		}}},
		"status": map[string]any{"conditions": []any{map[string]any{"type": "Accepted", "status": "True"}, map[string]any{"type": "Programmed", "status": "True"}}},
	}}
}

func wildcardSecret(cert []byte) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "apps-wildcard", "namespace": "openshift-ingress"}, "data": map[string]any{"tls.crt": base64.StdEncoding.EncodeToString(cert)}}}
}

func envoyDeployment(rev string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": map[string]any{"name": "hypershell-apps-openshift-default", "namespace": "openshift-ingress", "labels": map[string]any{labelGatewayName: "hypershell-apps", labelIstioRev: rev}}}}
}

// Verifies: OSG-SVCX-21.03, OSG-SVCX-21.04
func TestClusterGates(t *testing.T) {
	now := time.Now()
	valid := testCertificate(t, "*."+testDomain, now.Add(24*time.Hour))
	for name, tc := range map[string]struct {
		objs []runtime.Object
		want string
	}{
		"all gates met":           {[]runtime.Object{applicationGateway("Selector"), wildcardSecret(valid), envoyDeployment(istioRevision)}, ""},
		"no gateway":              {nil, ReasonGatewayNotFound},
		"admits every namespace":  {[]runtime.Object{applicationGateway("All"), wildcardSecret(valid), envoyDeployment(istioRevision)}, ReasonListenerRouteAdmission},
		"expired certificate":     {[]runtime.Object{applicationGateway("Selector"), wildcardSecret(testCertificate(t, "*."+testDomain, now.Add(-time.Hour))), envoyDeployment(istioRevision)}, ReasonCertificateInvalid},
		"certificate for a host":  {[]runtime.Object{applicationGateway("Selector"), wildcardSecret(testCertificate(t, "other."+testDomain, now.Add(time.Hour))), envoyDeployment(istioRevision)}, ReasonCertificateInvalid},
		"other Istio revision":    {[]runtime.Object{applicationGateway("Selector"), wildcardSecret(valid), envoyDeployment("default")}, ReasonGatewayRevision},
		"no Envoy deployment yet": {[]runtime.Object{applicationGateway("Selector"), wildcardSecret(valid)}, ReasonGatewayRevision},
	} {
		k := newCluster(t, tc.objs...)
		if got := clusterGate(t.Context(), k, testConfig(), now); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
		if w := k.writes(); len(w) != 0 {
			t.Errorf("%s: gate evaluation wrote %v", name, w)
		}
	}
	if clusterGate(t.Context(), nil, testConfig(), now) != ReasonGatewayUnverified {
		t.Fatal("no cluster client must leave the gate unmet")
	}
}

// Verifies: OSG-SVCX-22.01, OSG-SVCX-22.04, OSG-SVCX-23.01, OSG-SVCX-24.04
func TestBuilders(t *testing.T) {
	cfg, g := testConfig(), testGateway()
	s := testService(g, "web", "10.0.0.2")
	name := serviceObjectName(s.Host)

	route := buildHTTPRoute(cfg, g, s)
	hosts, _, _ := unstructured.NestedStringSlice(route.Object, "spec", "hostnames")
	parents, _, _ := unstructured.NestedSlice(route.Object, "spec", "parentRefs")
	parent := parents[0].(map[string]any)
	if len(hosts) != 1 || hosts[0] != s.Host || parent["name"] != cfg.GatewayName || parent["namespace"] != "openshift-ingress" || parent["sectionName"] != "https" || route.GetNamespace() != g.GatewayNamespace {
		t.Fatalf("route: %v", route.Object)
	}
	if route.GetLabels()[labelAppGateway] != g.GatewayNamespace || route.GetLabels()[labelAppHost] != hostLabel(s.Host) || route.GetLabels()[labelManagedBy] != appManagedBy {
		t.Fatalf("route labels: %v", route.GetLabels())
	}

	policy := buildBackendTLSPolicy(g, s)
	sans, _, _ := unstructured.NestedSlice(policy.Object, "spec", "validation", "subjectAltNames")
	host, _, _ := unstructured.NestedString(policy.Object, "spec", "validation", "hostname")
	cas, _, _ := unstructured.NestedSlice(policy.Object, "spec", "validation", "caCertificateRefs")
	if host != s.Host || len(sans) != 1 || sans[0].(map[string]any)["type"] != "Hostname" || sans[0].(map[string]any)["hostname"] != s.Host || len(cas) != 1 || cas[0].(map[string]any)["name"] != appCAConfigMap {
		t.Fatalf("backend policy: %v", policy.Object)
	}
	if _, wk, _ := unstructured.NestedFieldNoCopy(policy.Object, "spec", "validation", "wellKnownCACertificates"); wk {
		t.Fatal("backend policy trusts a system store")
	}

	svc := buildService(g, s)
	if _, found, _ := unstructured.NestedFieldNoCopy(svc.Object, "spec", "selector"); found {
		t.Fatal("service has a selector")
	}
	slice := buildEndpointSlice(g, s)
	eps, _, _ := unstructured.NestedSlice(slice.Object, "endpoints")
	ports, _, _ := unstructured.NestedSlice(slice.Object, "ports")
	if slice.GetLabels()["kubernetes.io/service-name"] != name || eps[0].(map[string]any)["addresses"].([]any)[0] != "10.0.0.2" || ports[0].(map[string]any)["port"] != int64(9443) {
		t.Fatalf("endpoint slice: %v", slice.Object)
	}

	np := buildNetworkPolicy(cfg, g)
	if np.GetNamespace() != g.Namespace || !strings.Contains(mustJSON(t, np.Object), `"gateway.networking.k8s.io/gateway-name":"hypershell-apps"`) || !strings.Contains(mustJSON(t, np.Object), `"port":9443`) {
		t.Fatalf("network policy: %v", np.Object)
	}

	for _, f := range []*unstructured.Unstructured{buildClusterEnvoyFilter(cfg), buildGatewayEnvoyFilter(cfg, g, []appService{s})} {
		sel, _, _ := unstructured.NestedStringMap(f.Object, "spec", "workloadSelector", "labels")
		if f.GetNamespace() != "openshift-ingress" || f.GetLabels()[labelIstioRev] != istioRevision || len(sel) != 1 || sel[labelGatewayName] != cfg.GatewayName {
			t.Fatalf("envoy filter scope: %v", f.Object)
		}
		raw := mustJSON(t, f.Object)
		if !strings.Contains(raw, `"tls_minimum_protocol_version":"TLSv1_3"`) || !strings.Contains(raw, `"ecdh_curves":["X25519MLKEM768"]`) {
			t.Fatalf("envoy filter TLS parameters: %s", raw)
		}
	}
	client := mustJSON(t, buildClusterEnvoyFilter(cfg).Object)
	if !strings.Contains(client, `"sni":"*.`+testDomain+`"`) || !strings.Contains(client, `"failure_mode_allow":false`) || !strings.Contains(client, `"portNumber":443`) {
		t.Fatalf("client filter: %s", client)
	}
	upstream := mustJSON(t, buildGatewayEnvoyFilter(cfg, g, []appService{s}).Object)
	if !strings.Contains(upstream, `"service":"`+fqdn(name, g.GatewayNamespace)+`"`) || !strings.Contains(upstream, `"portNumber":9443`) || strings.Contains(upstream, "validation_context") {
		t.Fatalf("upstream filter must merge only TLS parameters for the exact backend: %s", upstream)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Verifies: OSG-SVCX-21.03, OSG-SVCX-21.04
func TestOpenShiftGatewayRevisionAnnotation(t *testing.T) {
	now := time.Now()
	cert := wildcardSecret(testCertificate(t, "*."+testDomain, now.Add(time.Hour)))
	for _, tc := range []struct{ name, label, annotation, want string }{
		{"operator pod annotation", "", "openshift-gateway", ""},
		{"absent", "", "", ReasonGatewayRevision},
		{"conflicting declaration", "openshift-gateway", "other", ReasonGatewayRevision},
		{"wrong revision", "", "default", ReasonGatewayRevision},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dep := envoyDeployment(tc.label)
			if tc.label == "" {
				dep.SetLabels(map[string]string{labelGatewayName: testConfig().GatewayName})
			}
			if tc.annotation != "" {
				if err := unstructured.SetNestedStringMap(dep.Object, map[string]string{labelIstioRev: tc.annotation}, "spec", "template", "metadata", "annotations"); err != nil {
					t.Fatal(err)
				}
			}
			k := newCluster(t, applicationGateway("Selector"), cert, dep)
			if got := clusterGate(t.Context(), k, testConfig(), now); got != tc.want {
				t.Fatalf("gate=%q, want %q", got, tc.want)
			}
		})
	}
}

// Verifies: OSG-SVCX-25.05, OSG-SVCX-05.01
func TestSiblingControllerWithdrawal(t *testing.T) {
	ctx := t.Context()
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	hub := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("hub-ca")}
	if res, err := hub.reconcileGateway(ctx, g, []appService{s}, true); err != nil || !res.Served[s.Host] {
		t.Fatalf("setup: %v %v", res, err)
	}
	peer := &ingress{cfg: testConfig(), d: k}
	peer.cfg.SystemNamespace = "sibling"
	peer.cfg.Domain = "apps.sibling.example.test"
	if reason, err := hub.ensureCluster(ctx); err != nil || reason != "" {
		t.Fatalf("initialize hub filters: %s, %v", reason, err)
	}
	if authzCASecret(hub.cfg) == authzCASecret(peer.cfg) || clusterFilterName(hub.cfg) == clusterFilterName(peer.cfg) {
		t.Fatal("colliding authorization resources")
	}
	if _, err := peer.apply(ctx, gvrHTTPRoute, buildHTTPRoute(peer.cfg, g, s)); err == nil {
		t.Fatal("sibling adopted another controller's route")
	}
	if err := peer.remove(ctx, gvrHTTPRoute, g.GatewayNamespace, serviceObjectName(s.Host)); err == nil {
		t.Fatal("sibling could delete another controller's route")
	}
	k.ClearActions()
	if err := peer.cleanup(ctx, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	if err := peer.withdrawAll(ctx); err != nil {
		t.Fatal(err)
	}
	if w := k.writes(); len(w) != 0 {
		t.Fatalf("sibling changed live objects: %v", w)
	}
}

// Verifies: OSG-SVCX-23.02, OSG-SVCX-25.04
func TestPolicyAcceptanceBeforeAndAfterAttachment(t *testing.T) {
	g := testGateway()
	cfg := testConfig()
	s := testService(g, "api", "10.0.0.7")
	policy := buildBackendTLSPolicy(g, s)
	policy.SetGeneration(3)
	for _, tc := range []struct {
		name, service string
		observed      int64
		gateway       string
		before, after bool
	}{
		{"before attachment", serviceObjectName(s.Host), 3, "", true, false},
		{"different service", "unrelated", 3, "", false, false},
		{"stale generation", serviceObjectName(s.Host), 2, "", false, false},
		{"gateway rejected", serviceObjectName(s.Host), 3, "False", false, false},
		{"gateway confirmed", serviceObjectName(s.Host), 3, "True", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conditions := func(accepted string) []any {
				return []any{
					map[string]any{"type": "Accepted", "status": accepted, "observedGeneration": tc.observed},
					map[string]any{"type": "ResolvedRefs", "status": "True", "observedGeneration": tc.observed},
				}
			}
			ancestors := []any{map[string]any{"controllerName": "istio.io/mesh-controller", "ancestorRef": map[string]any{"group": "", "kind": "Service", "name": tc.service}, "conditions": conditions("True")}}
			if tc.gateway != "" {
				ancestors = append(ancestors, map[string]any{"controllerName": "openshift.io/gateway-controller/v1", "ancestorRef": map[string]any{"kind": "Gateway", "name": cfg.GatewayName}, "conditions": conditions(tc.gateway)})
			}
			policy.Object["status"] = map[string]any{"ancestors": ancestors}
			in := &ingress{d: newCluster(t, policy), cfg: cfg}
			if in.policyAccepted(t.Context(), policy, false) != tc.before || in.policyAccepted(t.Context(), policy, true) != tc.after {
				t.Fatal("incorrect admission decision")
			}
		})
	}
}

// Verifies: OSG-SVCX-25.01, OSG-SVCX-25.03, OSG-SVCX-25.05
func TestWaitForAppliedWithdrawal(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	f := confirmedFor(g, s)
	in := &ingress{cfg: testConfig(), d: k, confirm: f, authz: testAuthz("ca")}
	ctx := t.Context()
	if res, err := in.reconcileGateway(ctx, g, []appService{s}, true); err != nil || !res.Served[s.Host] {
		t.Fatalf("setup: %v %v", res, err)
	}
	f.state.Routes = map[string]bool{s.Host: true}
	k.ClearActions()
	if _, err := in.reconcileGateway(ctx, g, nil, false); err == nil {
		t.Fatal("removed controls before replica drained")
	}
	if err := in.cleanup(ctx, map[string]bool{}); err == nil {
		t.Fatal("orphan cleanup skipped active replica")
	}
	if w := k.writes(); len(w) != 1 || w[0] != "delete httproutes/"+serviceObjectName(s.Host) {
		t.Fatalf("unexpected writes while draining: %v", w)
	}
	f.state.Routes = nil
	if _, err := in.reconcileGateway(ctx, g, nil, false); err != nil {
		t.Fatal(err)
	}
	if indexOf(k.writes(), "delete envoyfilters/"+gatewayFilterName(g.GatewayNamespace)) < 0 {
		t.Fatal("did not resume filter release")
	}
}

// Verifies: OSG-SVCX-09.01
func TestSupervisorHasNoImplicitControllerGrant(t *testing.T) {
	k := newCluster(t)
	ns := testGateway().Namespace
	if err := isolateSupervisor(t.Context(), &provisioner{Interface: k}, ns); err != nil {
		t.Fatal(err)
	}
	obj, err := k.Tracker().Get(gvrNetworkPolicy, ns, "hypershell-services")
	if err != nil {
		t.Fatal(err)
	}
	spec := obj.(*unstructured.Unstructured).Object["spec"]
	if nested(spec, "podSelector", "matchLabels", "openshell.ai/boundary-role") != "supervisor" || only(spec, "policyTypes") != "Ingress" || len(entries(spec, "ingress")) != 0 {
		t.Fatal("workspace setup must isolate supervisors before adding the Envoy policy")
	}
}

// Verifies: OSG-SVCX-13
func TestRoutePreservesFilteredCookies(t *testing.T) {
	route := buildHTTPRoute(Config{}, Gateway{}, appService{Host: "service.apps.invalid"})
	rules, _, err := unstructured.NestedSlice(route.Object, "spec", "rules")
	if err != nil || len(rules) != 2 {
		t.Fatal("missing routes")
	}
	path := nested(only(rules[0], "matches"), "path")
	if nested(path, "type") != "PathPrefix" || nested(path, "value") != "/oauth2" || nested(only(rules[0], "backendRefs"), "name") != proxy {
		t.Fatal("OAuth prefix must match the authorization check and route to the proxy")
	}
	if _, filtered := rules[0].(object)["filters"]; filtered {
		t.Fatal("blocked proxy session cookies")
	}
	if _, filtered := rules[1].(object)["filters"]; filtered {
		t.Fatal("route must preserve application cookies allowed by ext_proc")
	}
}

// honorFinalizers makes deletes of gvr behave like the API server: an object
// with finalizers is marked for deletion and kept until they are released.
func (c *cluster) honorFinalizers(t *testing.T, gvr schema.GroupVersionResource) {
	t.Helper()
	c.PrependReactor("delete", gvr.Resource, func(action k8stesting.Action) (bool, runtime.Object, error) {
		d := action.(k8stesting.DeleteAction)
		obj, err := c.Tracker().Get(gvr, d.GetNamespace(), d.GetName())
		if err != nil {
			return false, nil, nil
		}
		u := obj.(*unstructured.Unstructured)
		if len(u.GetFinalizers()) == 0 {
			return false, nil, nil
		}
		now := meta.Now()
		u.SetDeletionTimestamp(&now)
		return true, nil, c.Tracker().Update(gvr, u, d.GetNamespace())
	})
}

// A deleted BackendTLSPolicy detaches the routes that depend on it, and the
// policy stays in force until every Envoy replica has dropped them: the
// per-service policy for its host, the proxy policy for every host of the
// gateway.
// Verifies: OSG-SVCX-25.05, OSG-SVCX-23.02
func TestDeletedBackendPolicyDetachesRouteBeforeItIsRemoved(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy func(appService) string
	}{
		{"service policy", func(s appService) string { return serviceObjectName(s.Host) }},
		{"proxy policy", func(appService) string { return proxyPolicyName }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			g := testGateway()
			s := testService(g, "web", "10.0.0.2")
			k := newCluster(t, trustSecret(g))
			k.honorFinalizers(t, gvrBackendTLS)
			f := confirmedFor(g, s)
			in := &ingress{cfg: testConfig(), d: k, confirm: f, authz: testAuthz("ca")}
			if res, err := in.reconcileGateway(ctx, g, []appService{s}, true); err != nil || !res.Served[s.Host] {
				t.Fatalf("setup: %v %v", res, err)
			}
			name := tc.policy(s)
			present := func(gvr schema.GroupVersionResource, name string) bool {
				_, err := k.Tracker().Get(gvr, g.GatewayNamespace, name)
				return err == nil
			}
			// Someone deletes the policy while Envoy still routes the host.
			f.state.Routes = map[string]bool{s.Host: true}
			if err := k.Resource(gvrBackendTLS).Namespace(g.GatewayNamespace).Delete(ctx, name, meta.DeleteOptions{}); err != nil {
				t.Fatal(err)
			}
			if !present(gvrBackendTLS, name) {
				t.Fatal("backend policy removed without detaching its route")
			}
			res, err := in.reconcileGateway(ctx, g, []appService{s}, true)
			if err == nil || res.Served[s.Host] {
				t.Fatalf("served a host whose backend policy is being deleted: %v %v", res, err)
			}
			if present(gvrHTTPRoute, serviceObjectName(s.Host)) {
				t.Fatal("route still attached to a deleted backend policy")
			}
			if !present(gvrBackendTLS, name) {
				t.Fatal("backend policy released while an Envoy replica still routes the host")
			}
			// Once every replica dropped the route the policy is released and
			// the service is provisioned again, controls first.
			f.state.Routes = nil
			if _, err := in.reconcileGateway(ctx, g, []appService{s}, true); err == nil {
				t.Fatal("expected the pass that releases the policy to wait for its deletion")
			}
			if res, err := in.reconcileGateway(ctx, g, []appService{s}, true); err != nil || !res.Served[s.Host] {
				t.Fatalf("not restored after the policy was released: %v %v", res, err)
			}
			obj, err := k.Tracker().Get(gvrBackendTLS, g.GatewayNamespace, name)
			if err != nil || obj.(*unstructured.Unstructured).GetDeletionTimestamp() != nil {
				t.Fatalf("policy not recreated: %v", err)
			}
		})
	}
}

// Verifies: OSG-SVCX-23
func TestPolicyApplyRetriesStatusConflict(t *testing.T) {
	c := newCluster(t)
	in := &ingress{cfg: testConfig(), d: c}
	attempts := 0
	c.PrependReactor("patch", gvrBackendTLS.Resource, func(a k8stesting.Action) (bool, runtime.Object, error) {
		attempts++
		if attempts == 1 {
			return true, nil, apierrors.NewConflict(gvrBackendTLS.GroupResource(), "hsapp-auth", errors.New("status changed"))
		}
		return false, nil, nil
	})
	policy := buildProxyBackendTLSPolicy(Gateway{GatewayNamespace: "openshell-test"})
	if _, err := in.apply(t.Context(), gvrBackendTLS, policy); err != nil || attempts != 2 {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}
}

// Verifies: OSG-SVCX-24.02, OSG-SVCX-25.06
func TestLocalAuthorizationDeployment(t *testing.T) {
	for _, tc := range []struct {
		flag, mode            string
		managed, valid, local bool
	}{
		{"", "enforce", true, true, false},
		{"false", "shadow", true, true, false},
		{"true", "enforce", true, true, true},
		{"true", "shadow", true, false, false},
		{"true", "", true, false, false},
		{"true", "enforce", false, false, false},
		{"typo", "enforce", true, false, false},
	} {
		t.Run(tc.flag+"-"+tc.mode, func(t *testing.T) {
			t.Setenv("HYPERSHELL_APPS_LOCAL_AUTHORIZATION", tc.flag)
			t.Setenv("HYPERSHELL_APPS_VERIFIER_MODE", tc.mode)
			cfg := testConfig()
			if err := json.Unmarshal([]byte(`{"LocalAuthorization":true}`), &cfg); err != nil || cfg.LocalAuthorization {
				t.Fatal("local authorization must not be configurable from JSON")
			}
			err := cfg.configureLocalAuthorization(tc.managed)
			if (err == nil) != tc.valid || envoyScope(cfg).LocalAuthorization != tc.local {
				t.Fatalf("local=%t error=%v", cfg.LocalAuthorization, err)
			}
			if !tc.valid {
				return
			}
			raw := mustJSON(t, buildClusterEnvoyFilter(cfg).Object)
			kind, peer, addr, port := "STRICT_DNS", "hypershell-service-authz.hypershell-system.svc.cluster.local", "hypershell-service-authz.hypershell-system.svc.cluster.local", "19001"
			if tc.local {
				kind, peer, addr, port = "STATIC", "apps-verifier.hypershell-apps.svc.cluster.local", "127.0.0.1", "9446"
			}
			for _, want := range []string{`"type":"` + kind + `"`, `"sni":"` + peer + `"`, `"exact":"` + peer + `"`, `"socket_address":{"address":"` + addr + `","port_value":` + port + `}`, authzClientSecret(cfg), authzCASecret(cfg), "X25519MLKEM768", "envoy.filters.http.ext_authz", "envoy.filters.http.ext_proc"} {
				if !strings.Contains(raw, want) {
					t.Errorf("missing %q", want)
				}
			}
		})
	}
}
