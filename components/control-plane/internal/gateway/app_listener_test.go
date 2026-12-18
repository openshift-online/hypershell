package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

var (
	appListenerCertGVR = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	appListenerNPGVR   = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}
)

// appListenerDynamicClient returns a fake dynamic client that can serve the two
// resources the app listener owns, plus the list kinds the sweep needs.
func appListenerDynamicClient(objects ...runtime.Object) *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{
			appListenerCertGVR: "CertificateList",
			appListenerNPGVR:   "NetworkPolicyList",
		}, objects...)
}

// appListenerSecret returns the fake Secret cert-manager would have issued, so a
// test does not have to wait out the issuance window.
func appListenerSecret(namespace, name string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Type:       corev1.SecretTypeTLS,
		Data:       map[string][]byte{"tls.crt": []byte("cert"), "tls.key": []byte("key")},
	}
}

// nestedValue reads a nested map value from an unstructured object by path.
func nestedValue(t *testing.T, obj map[string]interface{}, path ...string) interface{} {
	t.Helper()
	var cur interface{} = obj
	for _, key := range path {
		m, ok := cur.(map[string]interface{})
		if !ok {
			t.Fatalf("path %v: %q is not a map", path, key)
		}
		cur, ok = m[key]
		if !ok {
			t.Fatalf("path %v: %q missing", path, key)
		}
	}
	return cur
}

// Verifies: OSG-APPL-01.01
func TestAppListenerValuesOffByDefault(t *testing.T) {
	cfg, err := AppListenerValues(false, "apps.example.com")
	if err != nil {
		t.Fatalf("AppListenerValues(disabled): %v", err)
	}
	if cfg != nil {
		t.Fatalf("AppListenerValues(disabled) = %+v, want nil", cfg)
	}
}

// Verifies: OSG-APPL-01.02
func TestAppListenerValuesResolveDeploymentConfiguration(t *testing.T) {
	cfg, err := AppListenerValues(true, "apps.example.com")
	if err != nil {
		t.Fatalf("AppListenerValues(enabled): %v", err)
	}
	if cfg == nil {
		t.Fatal("AppListenerValues(enabled) = nil, want configuration")
	}
	if cfg.BaseDomain != "apps.example.com" {
		t.Errorf("BaseDomain = %q, want apps.example.com", cfg.BaseDomain)
	}
	if cfg.Port != 9443 {
		t.Errorf("Port = %d, want 9443", cfg.Port)
	}
	if cfg.TLSSecretName != "openshell-app-tls" {
		t.Errorf("TLSSecretName = %q, want openshell-app-tls", cfg.TLSSecretName)
	}
}

// Verifies: OSG-APPL-01.03
func TestAppListenerValuesFailClosedWithoutBaseDomain(t *testing.T) {
	for _, baseDomain := range []string{"", "   "} {
		cfg, err := AppListenerValues(true, baseDomain)
		if !errors.Is(err, errAppListenerBaseDomainUnset) {
			t.Fatalf("AppListenerValues(enabled, %q) error = %v, want errAppListenerBaseDomainUnset", baseDomain, err)
		}
		if cfg != nil {
			t.Fatalf("AppListenerValues(enabled, %q) = %+v, want nil", baseDomain, cfg)
		}
	}
}

// TestAppListenerCertificate locks in the certificate shape: one certificate for
// the whole listener (the supervisor builds it with_single_cert, no SNI
// selection), issued from the gateway's own CA, covering every hashed hostname
// with the single-level wildcard.
// Verifies: OSG-APPL-02.01, OSG-APPL-02.02
func TestAppListenerCertificate(t *testing.T) {
	cert := AppListenerCertificate("openshell-abc", "apps.example.com")
	obj := cert.Object

	if got := cert.GetName(); got != "openshell-app-tls" {
		t.Errorf("name = %q, want openshell-app-tls", got)
	}
	if got := cert.GetNamespace(); got != "openshell-abc" {
		t.Errorf("namespace = %q, want openshell-abc", got)
	}
	if got := nestedValue(t, obj, "spec", "secretName"); got != AppListenerTLSSecretName {
		t.Errorf("secretName = %v, want %q", got, AppListenerTLSSecretName)
	}

	dnsNames, ok := nestedValue(t, obj, "spec", "dnsNames").([]interface{})
	if !ok || len(dnsNames) != 1 || dnsNames[0] != "*.apps.example.com" {
		t.Errorf("dnsNames = %v, want [*.apps.example.com]", nestedValue(t, obj, "spec", "dnsNames"))
	}

	issuer := nestedValue(t, obj, "spec", "issuerRef").(map[string]interface{})
	if issuer["name"] != "openshell-gateway-ca-issuer" {
		t.Errorf("issuerRef.name = %v, want openshell-gateway-ca-issuer", issuer["name"])
	}
	if issuer["kind"] != "Issuer" {
		t.Errorf("issuerRef.kind = %v, want Issuer", issuer["kind"])
	}
	if issuer["group"] != "cert-manager.io" {
		t.Errorf("issuerRef.group = %v, want cert-manager.io", issuer["group"])
	}

	// The pinned cert-manager rejects a top-level spec.rotationPolicy, so the
	// certificate must not carry one.
	if _, ok := obj["spec"].(map[string]interface{})["rotationPolicy"]; ok {
		t.Error("spec.rotationPolicy is not a cert-manager v1 field and must not be set")
	}
	labels := cert.GetLabels()
	if labels[ManagedLabel] != ManagedLabelValue {
		t.Errorf("labels[%s] = %q, want %q", ManagedLabel, labels[ManagedLabel], ManagedLabelValue)
	}
}

// TestAppListenerNetworkPolicy locks in the additive ingress policy: only
// supervisor Pods, only the app-listener port, only the namespace that holds the
// Gateway routes dial from.
// Verifies: OSG-APPL-03.01, OSG-APPL-03.02
func TestAppListenerNetworkPolicy(t *testing.T) {
	np := AppListenerNetworkPolicy("openshell-abc", "openshift-ingress")
	obj := np.Object

	selector := nestedValue(t, obj, "spec", "podSelector", "matchLabels").(map[string]interface{})
	if selector["openshell.ai/boundary-role"] != "supervisor" {
		t.Errorf("podSelector = %v, want boundary-role=supervisor", selector)
	}

	policyTypes := nestedValue(t, obj, "spec", "policyTypes").([]interface{})
	if len(policyTypes) != 1 || policyTypes[0] != "Ingress" {
		t.Errorf("policyTypes = %v, want [Ingress]", policyTypes)
	}

	ingress := nestedValue(t, obj, "spec", "ingress").([]interface{})
	if len(ingress) != 1 {
		t.Fatalf("ingress rules = %d, want 1", len(ingress))
	}
	rule := ingress[0].(map[string]interface{})
	from := rule["from"].([]interface{})
	namespaceSelector := from[0].(map[string]interface{})["namespaceSelector"].(map[string]interface{})
	matchLabels := namespaceSelector["matchLabels"].(map[string]interface{})
	if matchLabels["kubernetes.io/metadata.name"] != "openshift-ingress" {
		t.Errorf("namespaceSelector = %v, want kubernetes.io/metadata.name=openshift-ingress", matchLabels)
	}
	port := rule["ports"].([]interface{})[0].(map[string]interface{})
	if port["port"] != int64(AppListenerPort) || port["protocol"] != "TCP" {
		t.Errorf("port = %v, want TCP/%d", port, AppListenerPort)
	}

	if got := np.GetLabels()[ManagedLabel]; got != ManagedLabelValue {
		t.Errorf("labels[%s] = %q, want %q", ManagedLabel, got, ManagedLabelValue)
	}
}

// TestReconcileAppListenerResourcesCreatesCertificateAndPolicy verifies the
// enabled path converges both resources and waits for the issued Secret.
// Verifies: OSG-APPL-02.02, OSG-APPL-03.01
func TestReconcileAppListenerResourcesCreatesCertificateAndPolicy(t *testing.T) {
	const ns = "openshell-abc"
	dc := appListenerDynamicClient()
	cs := k8sfake.NewSimpleClientset(appListenerSecret(ns, AppListenerTLSSecretName))

	opts := ReconcileOpts{AppListener: &helm.AppListenerConfig{
		BaseDomain:    "apps.example.com",
		Port:          AppListenerPort,
		TLSSecretName: AppListenerTLSSecretName,
	}}
	nsConfig := NamespaceConfig{Name: ns, Gateway: GatewayConfig{WorkspaceMode: "shared"}}

	if err := reconcileAppListenerResources(context.Background(), dc, cs, nsConfig, opts); err != nil {
		t.Fatalf("reconcileAppListenerResources: %v", err)
	}

	cert, err := dc.Resource(appListenerCertGVR).Namespace(ns).Get(context.Background(), "openshell-app-tls", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get Certificate: %v", err)
	}
	if got := nestedValue(t, cert.Object, "spec", "dnsNames").([]interface{})[0]; got != "*.apps.example.com" {
		t.Errorf("certificate dnsNames[0] = %v, want *.apps.example.com", got)
	}

	np, err := dc.Resource(appListenerNPGVR).Namespace(ns).Get(context.Background(), "openshell-gateway-app-ingress", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get NetworkPolicy: %v", err)
	}
	if got := nestedValue(t, np.Object, "spec", "ingress").([]interface{})[0].(map[string]interface{})["ports"].([]interface{})[0].(map[string]interface{})["port"]; got != int64(9443) {
		t.Errorf("policy port = %v, want 9443", got)
	}
}

// TestReconcileAppListenerResourcesUsesGatewayNamespaceForDedicatedCertificate
// verifies the policy admits the namespace that actually hosts the Gateway: the
// shared Gateway's namespace normally, and the gateway's own namespace for a
// dedicated-certificate gateway whose Gateway lives there.
// Verifies: OSG-APPL-03.03
func TestReconcileAppListenerResourcesUsesGatewayNamespaceForDedicatedCertificate(t *testing.T) {
	t.Setenv("GATEWAY_API_GATEWAY_NAMESPACE", "openshift-ingress")
	const ns = "openshell-abc"

	dc := appListenerDynamicClient()
	cs := k8sfake.NewSimpleClientset(appListenerSecret(ns, AppListenerTLSSecretName))
	opts := ReconcileOpts{AppListener: &helm.AppListenerConfig{
		BaseDomain:    "apps.example.com",
		Port:          AppListenerPort,
		TLSSecretName: AppListenerTLSSecretName,
	}}
	nsConfig := NamespaceConfig{Name: ns, Gateway: GatewayConfig{Route: RouteConfig{Certificate: &RouteCertificateConfig{}}}}

	if err := reconcileAppListenerResources(context.Background(), dc, cs, nsConfig, opts); err != nil {
		t.Fatalf("reconcileAppListenerResources: %v", err)
	}
	np, err := dc.Resource(appListenerNPGVR).Namespace(ns).Get(context.Background(), "openshell-gateway-app-ingress", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get NetworkPolicy: %v", err)
	}
	matchLabels := nestedValue(t, np.Object, "spec", "ingress").([]interface{})[0].(map[string]interface{})["from"].([]interface{})[0].(map[string]interface{})["namespaceSelector"].(map[string]interface{})["matchLabels"].(map[string]interface{})
	if matchLabels["kubernetes.io/metadata.name"] != ns {
		t.Errorf("namespaceSelector = %v, want this gateway's namespace %q for a per-tenant Gateway", matchLabels, ns)
	}
}

// TestReconcileAppListenerResourcesRemovesOnDisable verifies a gateway with the
// listener off ends up without the certificate and without the open port, even
// if a previous pass created them.
// Verifies: OSG-APPL-04.01
func TestReconcileAppListenerResourcesRemovesOnDisable(t *testing.T) {
	const ns = "openshell-abc"
	dc := appListenerDynamicClient(
		AppListenerCertificate(ns, "apps.example.com"),
		AppListenerNetworkPolicy(ns, "openshift-ingress"),
	)
	cs := k8sfake.NewSimpleClientset()

	nsConfig := NamespaceConfig{Name: ns, Gateway: GatewayConfig{WorkspaceMode: "shared"}}
	if err := reconcileAppListenerResources(context.Background(), dc, cs, nsConfig, ReconcileOpts{}); err != nil {
		t.Fatalf("reconcileAppListenerResources: %v", err)
	}

	if _, err := dc.Resource(appListenerCertGVR).Namespace(ns).Get(context.Background(), "openshell-app-tls", metav1.GetOptions{}); !k8serrors.IsNotFound(err) {
		t.Errorf("Certificate still present after disable, err = %v", err)
	}
	if _, err := dc.Resource(appListenerNPGVR).Namespace(ns).Get(context.Background(), "openshell-gateway-app-ingress", metav1.GetOptions{}); !k8serrors.IsNotFound(err) {
		t.Errorf("NetworkPolicy still present after disable, err = %v", err)
	}

	// Disabling again (nothing to delete) is not an error.
	if err := reconcileAppListenerResources(context.Background(), dc, cs, nsConfig, ReconcileOpts{}); err != nil {
		t.Fatalf("second reconcileAppListenerResources: %v", err)
	}
}

// TestReconcileAppListenerResourcesFailsWithoutBaseDomain verifies an enabled
// listener with no base domain fails closed instead of provisioning a listener
// with a wrong certificate.
// Verifies: OSG-APPL-01.03
func TestReconcileAppListenerResourcesFailsWithoutBaseDomain(t *testing.T) {
	const ns = "openshell-abc"
	dc := appListenerDynamicClient()
	cs := k8sfake.NewSimpleClientset()
	opts := ReconcileOpts{AppListener: &helm.AppListenerConfig{Port: AppListenerPort, TLSSecretName: AppListenerTLSSecretName}}

	err := reconcileAppListenerResources(context.Background(), dc, cs, NamespaceConfig{Name: ns}, opts)
	if !errors.Is(err, errAppListenerBaseDomainUnset) {
		t.Fatalf("error = %v, want errAppListenerBaseDomainUnset", err)
	}
}

// TestAppListenerConditionMessage verifies unrecognised failures do not leak raw
// API errors into the user-visible condition.
// TestReconcileAppListenerResourcesFailsWhenCertificateIsNotIssued verifies the
// pass fails on the wait for the issued Secret with the issuance cause, so a
// gateway is never reported deployed behind supervisors that cannot start.
// Verifies: OSG-APPL-02.03
func TestReconcileAppListenerResourcesFailsWhenCertificateIsNotIssued(t *testing.T) {
	const ns = "openshell-abc"
	dc := appListenerDynamicClient()

	// The fake clientset's watch never closes on a context deadline, so drive the
	// wait failure through an API server that refuses the Secret list instead:
	// the pass must still fail with the issuance cause rather than hang or report
	// success.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	cs, err := kubernetes.NewForConfig(&rest.Config{Host: srv.URL})
	if err != nil {
		t.Fatalf("new clientset: %v", err)
	}

	opts := ReconcileOpts{AppListener: &helm.AppListenerConfig{
		BaseDomain:    "apps.example.com",
		Port:          AppListenerPort,
		TLSSecretName: AppListenerTLSSecretName,
	}}

	err = reconcileAppListenerResources(context.Background(), dc, cs, NamespaceConfig{Name: ns}, opts)
	if !errors.Is(err, errAppListenerCertificateNotIssued) {
		t.Fatalf("error = %v, want errAppListenerCertificateNotIssued", err)
	}
	if !strings.Contains(appListenerConditionMessage(err), "was not issued in time") {
		t.Errorf("condition message = %q, want the issuance cause", appListenerConditionMessage(err))
	}
}

// Verifies: OSG-APPL-02.03
func TestAppListenerConditionMessage(t *testing.T) {
	msg := appListenerConditionMessage(errors.New("forbidden: secrets are not allowed"))
	if strings.Contains(msg, "forbidden") {
		t.Errorf("condition message leaked the raw error: %q", msg)
	}
	if got := appListenerConditionMessage(errAppListenerBaseDomainUnset); !strings.Contains(got, "GATEWAY_API_BASE_DOMAIN") {
		t.Errorf("base-domain message = %q, want it to name GATEWAY_API_BASE_DOMAIN", got)
	}
}

// TestAppListenerResourcesAreManagedAndCollected locks in that both resources
// carry the managed label the deletion sweep selects, so a gateway teardown in a
// surviving namespace does not leak them.
// Verifies: OSG-APPL-04.02
func TestAppListenerResourcesAreManagedAndCollected(t *testing.T) {
	const ns = "shared"
	objs := []*unstructured.Unstructured{
		AppListenerCertificate(ns, "apps.example.com"),
		AppListenerNetworkPolicy(ns, "openshift-ingress"),
	}

	dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{
			appListenerCertGVR:                                                                  "CertificateList",
			appListenerNPGVR:                                                                    "NetworkPolicyList",
			{Version: "v1", Resource: "services"}:                                               "ServiceList",
			{Version: "v1", Resource: "configmaps"}:                                             "ConfigMapList",
			{Version: "v1", Resource: "serviceaccounts"}:                                        "ServiceAccountList",
			{Version: "v1", Resource: "secrets"}:                                                "SecretList",
			{Version: "v1", Resource: "persistentvolumeclaims"}:                                 "PersistentVolumeClaimList",
			{Group: "apps", Version: "v1", Resource: "deployments"}:                             "DeploymentList",
			{Group: "apps", Version: "v1", Resource: "statefulsets"}:                            "StatefulSetList",
			{Group: "batch", Version: "v1", Resource: "jobs"}:                                   "JobList",
			{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "roles"}:              "RoleList",
			{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "rolebindings"}:       "RoleBindingList",
			{Group: "cert-manager.io", Version: "v1", Resource: "issuers"}:                      "IssuerList",
			{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}:           "GatewayList",
			{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "grpcroutes"}:         "GRPCRouteList",
			{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "backendtlspolicies"}: "BackendTLSPolicyList",
		}, objs[0], objs[1])

	if err := DeleteLabeledNamespaceResources(context.Background(), dc, ns, ReconcileOpts{}); err != nil {
		t.Fatalf("DeleteLabeledNamespaceResources: %v", err)
	}
	for _, tc := range []struct {
		gvr  schema.GroupVersionResource
		name string
	}{
		{appListenerCertGVR, "openshell-app-tls"},
		{appListenerNPGVR, "openshell-gateway-app-ingress"},
	} {
		if _, err := dc.Resource(tc.gvr).Namespace(ns).Get(context.Background(), tc.name, metav1.GetOptions{}); !k8serrors.IsNotFound(err) {
			t.Errorf("%s %s still present after cleanup, err = %v", tc.gvr.Resource, tc.name, err)
		}
	}
}
