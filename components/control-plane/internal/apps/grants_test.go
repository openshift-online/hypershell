package apps

import (
	"context"
	"crypto/x509"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/yaml"
)

func grantFor(t *testing.T, k *cluster, ns, role string) *unstructured.Unstructured {
	t.Helper()
	o, err := k.Resource(gvrRoleBinding).Namespace(ns).Get(t.Context(), grantName(role, testConfig().SystemNamespace), meta.GetOptions{})
	if err != nil {
		return nil
	}
	return o
}

// The EndpointSlice grant is bound in the gateway namespace before the first
// EndpointSlice write, to the controller's own ServiceAccount, and removed
// only after the last owned EndpointSlice is gone.
// Verifies: OSG-SVCX-27.01, OSG-SVCX-27.02
func TestEndpointGrantBracketsEndpointSlices(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
	if res, err := in.reconcileGateway(t.Context(), g, []appService{s}, true); err != nil || !res.Served[s.Host] {
		t.Fatalf("setup: %v %v", res, err)
	}
	w := k.writes()
	grant := indexOf(w, "apply rolebindings/"+grantName(EndpointGrantRole, "hypershell-system"))
	slice := indexOf(w, "apply endpointslices/"+serviceObjectName(s.Host))
	if grant < 0 || slice < 0 || grant > slice {
		t.Fatalf("grant not applied before the EndpointSlice: %v", w)
	}
	o := grantFor(t, k, g.GatewayNamespace, EndpointGrantRole)
	if o == nil {
		t.Fatal("no grant in the gateway namespace")
	}
	ref, _, _ := unstructured.NestedStringMap(o.Object, "roleRef")
	subjects, _, _ := unstructured.NestedSlice(o.Object, "subjects")
	if ref["kind"] != "ClusterRole" || ref["name"] != EndpointGrantRole || len(subjects) != 1 {
		t.Fatalf("unexpected grant: %v %v", ref, subjects)
	}
	subject := subjects[0].(map[string]any)
	if subject["kind"] != "ServiceAccount" || subject["name"] != defaultControllerServiceAccount || subject["namespace"] != "hypershell-system" {
		t.Fatalf("grant names another subject: %v", subject)
	}
	if grantFor(t, k, g.Namespace, ProbeGrantRole) != nil {
		t.Fatal("route reconcile created the probe grant")
	}

	k.ClearActions()
	if _, err := in.reconcileGateway(t.Context(), g, nil, false); err != nil {
		t.Fatal(err)
	}
	w = k.writes()
	gone := indexOf(w, "delete endpointslices/"+serviceObjectName(s.Host))
	released := indexOf(w, "delete rolebindings/"+grantName(EndpointGrantRole, "hypershell-system"))
	if gone < 0 || released < 0 || released < gone {
		t.Fatalf("grant not released after the EndpointSlice: %v", w)
	}
	if grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) != nil {
		t.Fatal("grant kept after withdrawal")
	}
}

// A failed grant writes no EndpointSlice and withholds every service.
// Verifies: OSG-SVCX-27.01
func TestEndpointGrantFailureWithholds(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t, trustSecret(g))
	k.fail = func(resource, _ string) bool { return resource == "rolebindings" }
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g, s), authz: testAuthz("ca")}
	res, err := in.reconcileGateway(t.Context(), g, []appService{s}, true)
	if err == nil || len(res.Served) != 0 || res.Withheld[s.Host] != ReasonBackendApplyFailed {
		t.Fatalf("served without the grant: %v %v", res, err)
	}
	for _, w := range k.writes() {
		if strings.HasPrefix(w, "apply endpointslices/") || strings.HasPrefix(w, "apply httproutes/") {
			t.Fatalf("wrote %s without the grant", w)
		}
	}
}

// The grant is not released while an owned EndpointSlice remains, or when
// the list fails, so a later pass can still delete it.
// Verifies: OSG-SVCX-27.02
func TestEndpointGrantReleaseWaitsForSlices(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k}
	if err := in.ensureGrant(t.Context(), g, EndpointGrantRole); err != nil {
		t.Fatal(err)
	}
	if _, err := in.apply(t.Context(), gvrEndpointSlice, buildEndpointSlice(g, s)); err != nil {
		t.Fatal(err)
	}
	if err := in.releaseEndpointGrant(t.Context(), g); err == nil || grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) == nil {
		t.Fatal("grant released while an EndpointSlice remains")
	}
	if err := in.remove(t.Context(), gvrEndpointSlice, g.GatewayNamespace, serviceObjectName(s.Host)); err != nil {
		t.Fatal(err)
	}
	if err := in.releaseEndpointGrant(t.Context(), g); err != nil || grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) != nil {
		t.Fatalf("grant kept after the last EndpointSlice: %v", err)
	}
}

// Cleanup of a deleted gateway restores the grant before it deletes the
// gateway's EndpointSlices and removes every grant last.
// Verifies: OSG-SVCX-27.02
func TestCleanupGrantsBeforeDeletingSlices(t *testing.T) {
	g := testGateway()
	s := testService(g, "web", "10.0.0.2")
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k}
	if _, err := in.apply(t.Context(), gvrEndpointSlice, buildEndpointSlice(g, s)); err != nil {
		t.Fatal(err)
	}
	if err := in.ensureGrant(t.Context(), g, ProbeGrantRole); err != nil {
		t.Fatal(err)
	}
	k.ClearActions()
	if err := in.cleanup(t.Context(), map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	w := k.writes()
	grant := indexOf(w, "apply rolebindings/"+grantName(EndpointGrantRole, "hypershell-system"))
	slice := indexOf(w, "delete endpointslices/"+serviceObjectName(s.Host))
	if grant < 0 || slice < grant || !strings.HasPrefix(w[len(w)-1], "delete rolebindings/") {
		t.Fatalf("unexpected cleanup order: %v", w)
	}
	if grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) != nil || grantFor(t, k, g.Namespace, ProbeGrantRole) != nil {
		t.Fatal("cleanup kept a grant of a deleted gateway")
	}
}

// A binding with the same name that another controller instance or an
// operator owns is neither adopted nor deleted.
// Verifies: OSG-SVCX-27.04
func TestGrantLeavesUnownedBinding(t *testing.T) {
	g := testGateway()
	cfg := testConfig()
	other, err := buildGrant(cfg, g, EndpointGrantRole)
	if err != nil {
		t.Fatal(err)
	}
	labels := other.GetLabels()
	labels[labelController] = "other-system"
	other.SetLabels(labels)
	k := newCluster(t, other)
	in := &ingress{cfg: cfg, d: k}
	if err := in.ensureGrant(t.Context(), g, EndpointGrantRole); err == nil {
		t.Fatal("adopted another instance's binding")
	}
	if err := in.removeGrant(t.Context(), g, EndpointGrantRole); err == nil {
		t.Fatal("removed another instance's binding")
	}
	for _, w := range k.writes() {
		if strings.HasPrefix(w, "delete ") {
			t.Fatalf("deleted %s", w)
		}
	}
	if o := grantFor(t, k, g.GatewayNamespace, EndpointGrantRole); o == nil || o.GetLabels()[labelController] != "other-system" {
		t.Fatal("unowned binding changed")
	}
}

// Grants exist only for the namespaces of a managed gateway.
// Verifies: OSG-SVCX-27.03
func TestGrantRejectsOtherNamespaces(t *testing.T) {
	cfg := testConfig()
	g := testGateway()
	for _, tc := range []struct {
		name string
		role string
		g    Gateway
	}{
		{"system namespace", EndpointGrantRole, Gateway{GatewayNamespace: "kube-system", Namespace: "kube-system-default"}},
		{"suffix", EndpointGrantRole, Gateway{GatewayNamespace: g.GatewayNamespace + "-x", Namespace: g.Namespace}},
		{"other workspace", ProbeGrantRole, Gateway{GatewayNamespace: g.GatewayNamespace, Namespace: "openshell-fedcba9876543210-default"}},
		{"ingress namespace", ProbeGrantRole, Gateway{GatewayNamespace: g.GatewayNamespace, Namespace: "openshift-ingress"}},
		{"unknown role", "cluster-admin", g},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := buildGrant(cfg, tc.g, tc.role); err == nil {
				t.Fatal("built a grant outside the gateway's namespaces")
			}
		})
	}
	o, err := buildGrant(Config{SystemNamespace: "hs", ServiceAccountName: "custom"}, g, ProbeGrantRole)
	if err != nil || o.GetNamespace() != g.Namespace || o.GetName() != ProbeGrantRole+"-hs" {
		t.Fatalf("unexpected probe grant: %v %v", o, err)
	}
	subjects, _, _ := unstructured.NestedSlice(o.Object, "subjects")
	if subjects[0].(map[string]any)["name"] != "custom" {
		t.Fatal("ServiceAccountName ignored")
	}
}

// The probe grant follows the serving state, and a probe reaches only the
// supervisor of the gateway's own workspace: a replaced supervisor is checked
// afresh, a removed one is not probed, a disallowed pod and another gateway's
// pod are never probed.
// Verifies: OSG-SVCX-27.02, OSG-SVCX-27.06
func TestProbeGrantAndScope(t *testing.T) {
	const gid = "deadbeefdeadbeef"
	g, ns, p, _ := listenerFixture(t, gid)
	ca := newTestIssuer(t)
	served := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
	trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: listener}, Data: map[string][]byte{"tls.crt": pemCert(served.Leaf), "ca.crt": pemCert(ca.cert)}}
	// A pod in the workspace that is not a supervisor.
	plain := p.DeepCopy()
	plain.Name, plain.UID, plain.Labels = "helper", "helper", map[string]string{"app": "helper"}
	// The supervisor of another gateway.
	og, ons, op, _ := listenerFixture(t, "0123456789abcdef")
	op.UID = "neighbor"
	kube := fake.NewSimpleClientset(ns, p, plain, trust, ons, op)
	var mu sync.Mutex
	var probed []string
	c := &controller{kube: kube, listenerProbe: func(_ context.Context, pod *core.Pod, _ string, _ *x509.CertPool) ([]*x509.Certificate, error) {
		mu.Lock()
		probed = append(probed, string(pod.UID))
		mu.Unlock()
		return []*x509.Certificate{served.Leaf}, nil
	}}
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k}
	host := "web-demo." + testDomain
	r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g}

	if services, _, err := c.probeAndRelease(t.Context(), in, g, []route{r}, true, time.Now()); err != nil || len(services) != 0 {
		t.Fatal("served before the check")
	}
	writes := k.writes()
	endpoints := indexOf(writes, "apply rolebindings/"+grantName(EndpointGrantRole, in.cfg.SystemNamespace))
	probe := indexOf(writes, "apply rolebindings/"+grantName(ProbeGrantRole, in.cfg.SystemNamespace))
	if endpoints < 0 || probe <= endpoints {
		t.Fatalf("missing parent grant before probe: %v", writes)
	}
	if grantFor(t, k, g.Namespace, ProbeGrantRole) == nil {
		t.Fatal("no probe grant in the workspace namespace")
	}
	if grantFor(t, k, og.Namespace, ProbeGrantRole) != nil {
		t.Fatal("probe grant in another gateway's workspace")
	}
	waitListener(t, c, p.UID, listenerCurrent)

	// Replacement: a new pod UID under the same name is checked afresh and
	// the old result is dropped.
	replaced := p.DeepCopy()
	replaced.UID = "new"
	if _, err := kube.CoreV1().Pods(g.Namespace).Update(t.Context(), replaced, meta.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	next := r
	next.PodUID = "new"
	if services, _, err := c.probeAndRelease(t.Context(), in, g, []route{next}, true, time.Now()); err != nil || len(services) != 0 {
		t.Fatal("replacement served on the old pod's result")
	}
	waitListener(t, c, "new", listenerCurrent)
	if c.listenerChecked(p.UID) {
		t.Fatal("result of the replaced pod kept")
	}

	// Disallowed pod and another gateway's pod: never probed.
	for _, bad := range []route{
		{Host: "helper-demo." + testDomain, IP: "10.0.0.6", PodName: plain.Name, PodUID: string(plain.UID), Gateway: g},
		{Host: "other-demo." + testDomain, IP: "10.0.0.7", PodName: op.Name, PodUID: string(op.UID), Gateway: g},
	} {
		if _, _, err := c.probeAndRelease(t.Context(), in, g, []route{next, bad}, true, time.Now()); err != nil {
			t.Fatal(err)
		}
		waitListener(t, c, types.UID(bad.PodUID), listenerUnknown)
		if services, withheld, err := c.probeAndRelease(t.Context(), in, g, []route{next, bad}, true, time.Now()); err != nil || len(services) != 1 || withheld[bad.Host] != ReasonListenerCertificate {
			t.Fatalf("pod %s not withheld: %v %v", bad.PodName, services, withheld)
		}
	}
	mu.Lock()
	for _, uid := range probed {
		if uid != string(p.UID) && uid != "new" {
			t.Fatalf("probed pod %s", uid)
		}
	}
	mu.Unlock()

	// Removal: the supervisor is gone, so it is not probed and not served.
	if err := kube.CoreV1().Pods(g.Namespace).Delete(t.Context(), p.Name, meta.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	count := len(probed)
	mu.Unlock()
	recheckListener(c, "new")
	if _, _, err := c.probeAndRelease(t.Context(), in, g, []route{next}, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	waitListener(t, c, "new", listenerUnknown)
	mu.Lock()
	if len(probed) != count {
		t.Fatal("probed a removed supervisor")
	}
	mu.Unlock()

	// Not serving: the grant and every result are dropped.
	if services, withheld, err := c.probeAndRelease(t.Context(), in, g, []route{next}, false, time.Now()); err != nil || len(services) != 0 || len(withheld) != 0 {
		t.Fatal("probed while not serving")
	}
	if grantFor(t, k, g.Namespace, ProbeGrantRole) != nil {
		t.Fatal("probe grant kept while not serving")
	}
	if c.listenerChecked("new") {
		t.Fatal("listener result kept while not serving")
	}
}

// Without the probe grant no check runs and every candidate is withheld.
// Verifies: OSG-SVCX-27.01
func TestProbeGrantFailureWithholds(t *testing.T) {
	g, ns, p, _ := listenerFixture(t, "deadbeefdeadbeef")
	called := false
	c := &controller{kube: fake.NewSimpleClientset(ns, p), listenerProbe: func(context.Context, *core.Pod, string, *x509.CertPool) ([]*x509.Certificate, error) {
		called = true
		return nil, errors.New("unexpected")
	}}
	k := newCluster(t)
	k.fail = func(resource, _ string) bool { return resource == "rolebindings" }
	in := &ingress{cfg: testConfig(), d: k}
	host := "web-demo." + testDomain
	r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g}
	services, withheld, _ := c.probeAndRelease(t.Context(), in, g, []route{r}, true, time.Now())
	time.Sleep(50 * time.Millisecond)
	if len(services) != 0 || withheld[host] != ReasonListenerCertificate || called {
		t.Fatalf("checked or served without the grant: %v %v", services, withheld)
	}
}

type manifest struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
	Rules []struct {
		APIGroups     []string `json:"apiGroups"`
		Resources     []string `json:"resources"`
		ResourceNames []string `json:"resourceNames"`
		Verbs         []string `json:"verbs"`
	} `json:"rules"`
	RoleRef struct {
		Name string `json:"name"`
	} `json:"roleRef"`
	Spec struct {
		PolicyName       string                        `json:"policyName"`
		FailurePolicy    string                        `json:"failurePolicy"`
		MatchConditions  []struct{ Expression string } `json:"matchConditions"`
		Validations      []struct{ Expression string } `json:"validations"`
		ValidationAction []string                      `json:"validationActions"`
	} `json:"spec"`
}

func readManifests(t *testing.T, path string) []manifest {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []manifest
	for _, doc := range strings.Split(string(data), "\n---\n") {
		var m manifest
		if err := yaml.Unmarshal([]byte(doc), &m); err != nil {
			t.Fatal(err)
		}
		if m.Kind != "" {
			out = append(out, m)
		}
	}
	return out
}

// The deployment grants no cluster-wide EndpointSlice write or pod stream,
// binds the two grant roles nowhere, and lets the controller bind only them.
// Verifies: OSG-SVCX-27.03
func TestDeploymentHasNoClusterWideGrant(t *testing.T) {
	const dir = "../../../../deploy/components/sandbox-services/"
	roles := map[string]manifest{}
	for _, m := range readManifests(t, dir+"rbac.yaml") {
		switch m.Kind {
		case "ClusterRole":
			roles[m.Metadata.Name] = m
		case "ClusterRoleBinding":
			if m.RoleRef.Name == EndpointGrantRole || m.RoleRef.Name == ProbeGrantRole {
				t.Fatalf("cluster-wide binding of %s", m.RoleRef.Name)
			}
		case "RoleBinding":
			if m.RoleRef.Name == EndpointGrantRole || m.RoleRef.Name == ProbeGrantRole {
				t.Fatalf("static binding of %s", m.RoleRef.Name)
			}
		}
	}
	if _, ok := roles[EndpointGrantRole]; !ok {
		t.Fatal("missing EndpointSlice grant role")
	}
	if _, ok := roles[ProbeGrantRole]; !ok {
		t.Fatal("missing probe grant role")
	}
	controller, ok := roles["hypershell-services-controller"]
	if !ok {
		t.Fatal("missing controller role")
	}
	bind := false
	for _, rule := range controller.Rules {
		for _, res := range rule.Resources {
			for _, verb := range rule.Verbs {
				if res == "pods/portforward" || res == "endpointslices/restricted" || (res == "endpointslices" && verb != "get" && verb != "list" && verb != "watch") {
					t.Fatalf("cluster-wide %s %s", verb, res)
				}
				if verb == "bind" || verb == "escalate" {
					names := strings.Join(rule.ResourceNames, ",")
					if verb == "escalate" || names != EndpointGrantRole+","+ProbeGrantRole {
						t.Fatalf("%s on %q", verb, names)
					}
					bind = true
				}
			}
		}
	}
	if !bind {
		t.Fatal("controller cannot bind the grant roles")
	}
}

// Admission confines bindings of the grant roles to a RoleBinding for the
// requesting ServiceAccount in a gateway or workspace namespace.
// Verifies: OSG-SVCX-27.05
func TestGrantAdmissionPolicy(t *testing.T) {
	ms := readManifests(t, "../../../../deploy/components/sandbox-services/admission.yaml")
	var policy, binding *manifest
	for i := range ms {
		switch ms[i].Kind {
		case "ValidatingAdmissionPolicy":
			policy = &ms[i]
		case "ValidatingAdmissionPolicyBinding":
			binding = &ms[i]
		}
	}
	if policy == nil || binding == nil || binding.Spec.PolicyName != policy.Metadata.Name {
		t.Fatal("policy or binding missing")
	}
	if policy.Spec.FailurePolicy != "Fail" || strings.Join(binding.Spec.ValidationAction, ",") != "Deny" {
		t.Fatal("policy does not fail closed")
	}
	var match, rules string
	for _, c := range policy.Spec.MatchConditions {
		match += c.Expression
	}
	for _, v := range policy.Spec.Validations {
		rules += v.Expression + "\n"
	}
	for _, want := range []string{EndpointGrantRole, ProbeGrantRole} {
		if !strings.Contains(match, want) {
			t.Fatalf("policy does not match %s", want)
		}
	}
	for _, want := range []string{"'rolebindings'", gatewayNamespace.String(), workspaceNamespacePattern.String(), "hypershell.redhat.io/instance", "openshell.ai/gateway-id", "resource('endpointslices')", "check('create').allowed()", "size(object.subjects) == 1", "request.userInfo.username == 'system:serviceaccount:'"} {
		if !strings.Contains(rules, want) {
			t.Fatalf("policy lacks %s", want)
		}
	}
}

// A grant applied within the cache window is not applied again, a failed
// apply is not cached, and a removal is applied after an ensure.
// Verifies: OSG-SVCX-27.01
func TestGrantCache(t *testing.T) {
	g := testGateway()
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k}
	applies := func() int {
		n := 0
		for _, w := range k.writes() {
			if strings.HasPrefix(w, "apply rolebindings/") || strings.HasPrefix(w, "create rolebindings/") {
				n++
			}
		}
		return n
	}
	k.fail = func(resource, _ string) bool { return resource == "rolebindings" }
	if err := in.ensureGrant(t.Context(), g, EndpointGrantRole); err == nil {
		t.Fatal("failed apply reported success")
	}
	k.fail = nil
	for range 3 {
		if err := in.ensureGrant(t.Context(), g, EndpointGrantRole); err != nil {
			t.Fatal(err)
		}
	}
	// The failed create, then one create and its apply.
	if n := applies(); n != 3 {
		t.Fatalf("applied %d times, want the failed apply and one more", n)
	}
	if err := in.removeGrant(t.Context(), g, EndpointGrantRole); err != nil {
		t.Fatal(err)
	}
	if grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) != nil {
		t.Fatal("grant kept after removal")
	}
	if err := in.ensureGrant(t.Context(), g, EndpointGrantRole); err != nil {
		t.Fatal(err)
	}
	if grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) == nil {
		t.Fatal("grant not applied again after removal")
	}
}

// A candidate whose listener check keeps failing serves no host, but the
// route passes must not release the EndpointSlice grant that the pending
// probe depends on and bind it again on the next pass.
// Verifies: OSG-SVCX-27.07
func TestFailingProbeKeepsEndpointGrant(t *testing.T) {
	g, ns, p, _ := listenerFixture(t, "deadbeefdeadbeef")
	ca := newTestIssuer(t)
	served := ca.leaf(t, "*."+testDomain, time.Now().Add(60*24*time.Hour))
	trust := &core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: g.GatewayNamespace, Name: listener}, Data: map[string][]byte{"tls.crt": pemCert(served.Leaf), "ca.crt": pemCert(ca.cert)}}
	host := "web-demo." + testDomain
	r := route{Host: host, IP: "10.0.0.5", PodName: p.Name, PodUID: string(p.UID), Gateway: g, Until: time.Now().Add(time.Hour)}
	c := &controller{
		kube: fake.NewSimpleClientset(ns, p, trust),
		listenerProbe: func(context.Context, *core.Pod, string, *x509.CertPool) ([]*x509.Certificate, error) {
			return nil, errListenerVerification
		},
		clusterChecked: true,
		records:        map[string]routingRecord{g.Name: {known: true, record: routingDisabled}},
		enabled:        map[string]bool{g.Name: true},
		proxies:        map[string]Gateway{g.Name: g},
		index:          map[string]route{host: r},
		exposure:       map[string][2]string{},
		served:         map[string]bool{},
		servedBy:       map[string]string{},
	}
	k := newCluster(t)
	in := &ingress{cfg: testConfig(), d: k, confirm: confirmedFor(g), authz: testAuthz("ca")}
	for pass := 0; pass < 4; pass++ {
		c.reconcileRoutes(t.Context(), in, g, time.Now())
		if pass == 0 {
			waitListener(t, c, p.UID, listenerInvalid)
		}
		recheckListener(c, p.UID)
	}
	// The last pass started a check. Wait for it, so that it does not log
	// into a later test.
	waitListener(t, c, p.UID, listenerInvalid)
	for _, w := range k.writes() {
		if strings.HasPrefix(w, "delete rolebindings/") {
			t.Fatalf("grant released while a check is pending: %v", k.writes())
		}
	}
	if grantFor(t, k, g.GatewayNamespace, EndpointGrantRole) == nil || grantFor(t, k, g.Namespace, ProbeGrantRole) == nil {
		t.Fatal("grant missing while a check is pending")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.served[host] {
		t.Fatal("host served with a failing listener check")
	}
}
