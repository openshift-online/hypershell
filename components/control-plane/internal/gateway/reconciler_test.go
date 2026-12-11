package gateway

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes"
	k8sfake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// labeledResource builds an unstructured namespaced object, optionally carrying
// the hypershell.redhat.io/managed label the gateway stamps on everything it
// creates.
func labeledResource(apiVersion, kind, namespace, name string, managed bool) *unstructured.Unstructured {
	meta := map[string]interface{}{
		"name":      name,
		"namespace": namespace,
	}
	if managed {
		meta["labels"] = map[string]interface{}{ManagedLabel: ManagedLabelValue}
	}
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": apiVersion,
		"kind":       kind,
		"metadata":   meta,
	}}
}

// TestDeleteLabeledNamespaceResources verifies the surviving-namespace fallback
// reclaims only this gateway's labeled resources and leaves co-tenant workloads
// (and the namespace itself) untouched - the same no-collateral guarantee that
// keeps GC from reaping a shared namespace.
// Verifies: GTW-DEL-02.01
func TestDeleteLabeledNamespaceResources(t *testing.T) {
	const ns = "shared"

	depGVR := schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	stsGVR := schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "statefulsets"}
	svcGVR := schema.GroupVersionResource{Version: "v1", Resource: "services"}
	secretGVR := schema.GroupVersionResource{Version: "v1", Resource: "secrets"}

	// The helper lists every GVR in its default set (including the cert-manager
	// and Gateway API resources, which are always swept and skipped per-GVR when
	// absent), so register a list kind for each even though only a few are
	// populated; an unregistered GVR would make the fake client's List return an
	// error.
	gvrToListKind := map[schema.GroupVersionResource]string{
		depGVR: "DeploymentList",
		stsGVR: "StatefulSetList",
		svcGVR: "ServiceList",
		{Group: "cert-manager.io", Version: "v1", Resource: "issuers"}:      "IssuerList",
		{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}: "CertificateList",
		secretGVR:                                                                           "SecretList",
		{Version: "v1", Resource: "configmaps"}:                                             "ConfigMapList",
		{Version: "v1", Resource: "serviceaccounts"}:                                        "ServiceAccountList",
		{Version: "v1", Resource: "persistentvolumeclaims"}:                                 "PersistentVolumeClaimList",
		{Group: "batch", Version: "v1", Resource: "jobs"}:                                   "JobList",
		{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}:            "NetworkPolicyList",
		{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "roles"}:              "RoleList",
		{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "rolebindings"}:       "RoleBindingList",
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}:           "GatewayList",
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "grpcroutes"}:         "GRPCRouteList",
		{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "backendtlspolicies"}: "BackendTLSPolicyList",
	}

	dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), gvrToListKind,
		labeledResource("apps/v1", "Deployment", ns, "gw-deploy", true),
		labeledResource("apps/v1", "Deployment", ns, "tenant-deploy", false),
		labeledResource("apps/v1", "StatefulSet", ns, "gw-sts", true),
		labeledResource("v1", "Service", ns, "gw-svc", true),
		labeledResource("v1", "Secret", ns, "gw-secret", true),
	)

	// The cert-manager and Gateway API GVRs are always swept (and skipped per-GVR
	// when the CRD is absent), so they are registered above but left unpopulated.
	if err := DeleteLabeledNamespaceResources(context.Background(), dc, ns, ReconcileOpts{}); err != nil {
		t.Fatalf("DeleteLabeledNamespaceResources: %v", err)
	}

	// Every labeled resource this gateway created is gone.
	labeled := []struct {
		gvr  schema.GroupVersionResource
		name string
	}{
		{depGVR, "gw-deploy"},
		{stsGVR, "gw-sts"},
		{svcGVR, "gw-svc"},
		{secretGVR, "gw-secret"},
	}
	for _, tc := range labeled {
		_, err := dc.Resource(tc.gvr).Namespace(ns).Get(context.Background(), tc.name, metav1.GetOptions{})
		if !k8serrors.IsNotFound(err) {
			t.Errorf("%s %s still present after cleanup, err = %v", tc.gvr.Resource, tc.name, err)
		}
	}

	// The co-tenant (unlabeled) deployment survives untouched.
	remaining, err := dc.Resource(depGVR).Namespace(ns).List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list deployments: %v", err)
	}
	if len(remaining.Items) != 1 || remaining.Items[0].GetName() != "tenant-deploy" {
		var names []string
		for i := range remaining.Items {
			names = append(names, remaining.Items[i].GetName())
		}
		t.Errorf("deployments after cleanup = %v, want [tenant-deploy]", names)
	}
}

// --- Dedicated per-gateway certificate (route.certificate) ---

// GVRs of the resources only a dedicated-certificate gateway creates.
var (
	dedicatedCertGVR      = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	dedicatedGatewayGVR   = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}
	dedicatedHTTPRouteGVR = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
	tenantGRPCRouteGVR    = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "grpcroutes"}
	tenantBTLSPolicyGVR   = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "backendtlspolicies"}
)

// dedicatedCertificateListKinds registers a list kind for every GVR the
// dedicated-certificate reconcile path touches through the dynamic client
// (including the CertificateRequest list the issuance-window anchor reads).
func dedicatedCertificateListKinds() map[schema.GroupVersionResource]string {
	return map[schema.GroupVersionResource]string{
		tenantGRPCRouteGVR:    "GRPCRouteList",
		tenantBTLSPolicyGVR:   "BackendTLSPolicyList",
		dedicatedGatewayGVR:   "GatewayList",
		dedicatedHTTPRouteGVR: "HTTPRouteList",
		dedicatedCertGVR:      "CertificateList",
		{Group: "cert-manager.io", Version: "v1", Resource: "certificaterequests"}: "CertificateRequestList",
		{Group: "apps", Version: "v1", Resource: "deployments"}:                    "DeploymentList",
	}
}

// mustGetDynamic fetches a namespaced resource through the dynamic client,
// failing the test when it is missing (so a "resource was created" assertion
// cannot pass vacuously on a NotFound).
func mustGetDynamic(t *testing.T, dc *dynamicfake.FakeDynamicClient, gvr schema.GroupVersionResource, namespace, name string) *unstructured.Unstructured {
	t.Helper()
	obj, err := dc.Resource(gvr).Namespace(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get %s %s/%s: %v", gvr.Resource, namespace, name, err)
	}
	return obj
}

// mustNotExistDynamic asserts a namespaced resource is absent.
func mustNotExistDynamic(t *testing.T, dc *dynamicfake.FakeDynamicClient, gvr schema.GroupVersionResource, namespace, name string) {
	t.Helper()
	_, err := dc.Resource(gvr).Namespace(namespace).Get(context.Background(), name, metav1.GetOptions{})
	if !k8serrors.IsNotFound(err) {
		t.Errorf("%s %s/%s must not exist, get err = %v", gvr.Resource, namespace, name, err)
	}
}

// TestInjectIngressHostnames guards the pre-Helm SAN injection: the derived
// hostname must land in server_sans for every routed gateway, and a
// dedicated-certificate gateway must additionally get the wildcard so the
// gateway can derive its sandbox-service base domain (Gap C in
// docs/investigations/per-gateway-certificates.md).
func TestInjectIngressHostnames(t *testing.T) {
	const ns = "openshell-a1b2c3"
	const baseDomain = "hyp0-spoke0.infra.hypershell.app"
	const hostname = "gw-" + ns + "." + baseDomain

	t.Run("dedicated certificate injects exact and wildcard SANs", func(t *testing.T) {
		t.Setenv("GATEWAY_API_BASE_DOMAIN", baseDomain)
		nsConfig := &NamespaceConfig{
			Name: ns,
			Gateway: GatewayConfig{
				ServerDnsNames: []string{"openshell-gateway." + ns + ".svc.cluster.local"},
				Route:          RouteConfig{Certificate: &RouteCertificateConfig{}},
			},
		}
		injectIngressHostnames(context.Background(), nsConfig)
		want := []string{
			"openshell-gateway." + ns + ".svc.cluster.local",
			hostname,
			"*." + hostname,
		}
		if !reflect.DeepEqual(nsConfig.Gateway.ServerDnsNames, want) {
			t.Errorf("ServerDnsNames = %v, want %v", nsConfig.Gateway.ServerDnsNames, want)
		}
		if nsConfig.Gateway.Route.Host != hostname {
			t.Errorf("Route.Host = %q, want the derived %q", nsConfig.Gateway.Route.Host, hostname)
		}
	})

	t.Run("shared path injects the exact hostname only", func(t *testing.T) {
		t.Setenv("GATEWAY_API_BASE_DOMAIN", baseDomain)
		nsConfig := &NamespaceConfig{
			Name:    ns,
			Gateway: GatewayConfig{Route: RouteConfig{}},
		}
		injectIngressHostnames(context.Background(), nsConfig)
		want := []string{hostname}
		if !reflect.DeepEqual(nsConfig.Gateway.ServerDnsNames, want) {
			t.Errorf("ServerDnsNames = %v, want %v (no wildcard on the shared path)", nsConfig.Gateway.ServerDnsNames, want)
		}
	})

	t.Run("derivation failure leaves the config unchanged", func(t *testing.T) {
		t.Setenv("GATEWAY_API_BASE_DOMAIN", "")
		nsConfig := &NamespaceConfig{
			Name:    ns,
			Gateway: GatewayConfig{ServerDnsNames: []string{"existing.example.com"}, Route: RouteConfig{}},
		}
		injectIngressHostnames(context.Background(), nsConfig)
		want := []string{"existing.example.com"}
		if !reflect.DeepEqual(nsConfig.Gateway.ServerDnsNames, want) {
			t.Errorf("ServerDnsNames = %v, want unchanged %v", nsConfig.Gateway.ServerDnsNames, want)
		}
		if nsConfig.Gateway.Route.Host != "" {
			t.Errorf("Route.Host = %q, want empty", nsConfig.Gateway.Route.Host)
		}
	})
}

// TestReconcileGatewayAPIResourcesDedicatedCertificate verifies the full
// dedicated-certificate resource set an opted-in gateway gets: the cert-manager
// Certificate with both DNS names, the per-tenant Gateway with two listeners and
// the external-dns annotation, the GRPCRoute re-parented onto the per-tenant
// Gateway, and the wildcard sandbox HTTPRoute.
func TestReconcileGatewayAPIResourcesDedicatedCertificate(t *testing.T) {
	const ns = "openshell-a1b2c3"
	const baseDomain = "hyp0-spoke0.infra.hypershell.app"
	const hostname = "gw-" + ns + "." + baseDomain
	const wildcard = "*." + hostname

	reconcileOptedIn := func(t *testing.T) (*dynamicfake.FakeDynamicClient, *k8sfake.Clientset) {
		t.Helper()
		t.Setenv("GATEWAY_API_BASE_DOMAIN", baseDomain)
		t.Setenv("GATEWAY_EXTERNAL_ISSUER", "letsencrypt-dns01")
		// The shared Gateway must NOT be required on the dedicated-certificate path.
		t.Setenv("GATEWAY_API_GATEWAY_NAME", "")

		dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), dedicatedCertificateListKinds())
		cs := k8sfake.NewSimpleClientset(
			&corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "openshell-server-tls"},
				Data:       map[string][]byte{"ca.crt": []byte("CA-PEM")},
			},
			&corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "openshell-gateway-external-tls"},
				Data:       map[string][]byte{"tls.crt": []byte("EXTERNAL-CERT")},
			},
		)
		nsConfig := NamespaceConfig{
			Name: ns,
			Gateway: GatewayConfig{Route: RouteConfig{
				Host:        hostname, // as injectIngressHostnames fills in before Helm
				Certificate: &RouteCertificateConfig{},
			}},
		}
		if err := reconcileGatewayAPIRouteResources(context.Background(), dc, cs, nsConfig, ReconcileOpts{}); err != nil {
			t.Fatalf("reconcileGatewayAPIRouteResources: %v", err)
		}
		return dc, cs
	}

	t.Run("certificate carries both DNS names and the cluster issuer", func(t *testing.T) {
		dc, _ := reconcileOptedIn(t)
		cert := mustGetDynamic(t, dc, dedicatedCertGVR, ns, externalCertificateName)
		if name := cert.GetName(); name != externalCertificateName {
			t.Errorf("Certificate name = %q, want %q", name, externalCertificateName)
		}
		if v, _, _ := unstructured.NestedString(cert.Object, "spec", "secretName"); v != externalCertificateSecretName {
			t.Errorf("spec.secretName = %q, want %q", v, externalCertificateSecretName)
		}
		dnsNames, _, _ := unstructured.NestedStringSlice(cert.Object, "spec", "dnsNames")
		if !reflect.DeepEqual(dnsNames, []string{hostname, wildcard}) {
			t.Errorf("spec.dnsNames = %v, want [%s %s]", dnsNames, hostname, wildcard)
		}
		if v, _, _ := unstructured.NestedString(cert.Object, "spec", "privateKey", "rotationPolicy"); v != "Always" {
			t.Errorf("spec.privateKey.rotationPolicy = %q, want Always", v)
		}
		// cert-manager defines the field at spec.privateKey.rotationPolicy; a
		// top-level spec.rotationPolicy is pruned as an unknown field, silently
		// dropping the policy (observed on a live cluster). The write must go to
		// the path cert-manager reads.
		if v, found, _ := unstructured.NestedString(cert.Object, "spec", "rotationPolicy"); found {
			t.Errorf("spec.rotationPolicy = %q written at the wrong path; cert-manager reads spec.privateKey.rotationPolicy and the API server prunes the top-level key", v)
		}
		if v, _, _ := unstructured.NestedString(cert.Object, "spec", "issuerRef", "name"); v != "letsencrypt-dns01" {
			t.Errorf("spec.issuerRef.name = %q, want letsencrypt-dns01", v)
		}
		if v, _, _ := unstructured.NestedString(cert.Object, "spec", "issuerRef", "kind"); v != "ClusterIssuer" {
			t.Errorf("spec.issuerRef.kind = %q, want ClusterIssuer (default)", v)
		}
		if v, _, _ := unstructured.NestedString(cert.Object, "spec", "issuerRef", "group"); v != "cert-manager.io" {
			t.Errorf("spec.issuerRef.group = %q, want cert-manager.io", v)
		}
	})

	t.Run("per-tenant gateway has two TLS listeners and publishes both DNS records", func(t *testing.T) {
		dc, _ := reconcileOptedIn(t)
		gw := mustGetDynamic(t, dc, dedicatedGatewayGVR, ns, perTenantGatewayName(ns))
		if v, _, _ := unstructured.NestedString(gw.Object, "spec", "gatewayClassName"); v != "openshift-default" {
			t.Errorf("spec.gatewayClassName = %q, want openshift-default (default)", v)
		}
		if v, _, _ := unstructured.NestedString(gw.Object, "spec", "infrastructure", "annotations", "external-dns.kubernetes.io/hostname"); v != hostname+","+wildcard {
			t.Errorf("external-dns annotation = %q, want %q", v, hostname+","+wildcard)
		}
		listeners, _, _ := unstructured.NestedSlice(gw.Object, "spec", "listeners")
		if len(listeners) != 2 {
			t.Fatalf("len(listeners) = %d, want 2", len(listeners))
		}
		assertPerTenantGatewayListener(t, listeners, "grpc", hostname, "GRPCRoute")
		assertPerTenantGatewayListener(t, listeners, "sandbox", wildcard, "HTTPRoute")
	})

	t.Run("grpcroute re-parents onto the per-tenant gateway", func(t *testing.T) {
		dc, _ := reconcileOptedIn(t)
		grpcRoute := mustGetDynamic(t, dc, tenantGRPCRouteGVR, ns, "openshell-gateway")
		parents, _, _ := unstructured.NestedSlice(grpcRoute.Object, "spec", "parentRefs")
		if len(parents) != 1 {
			t.Fatalf("len(parentRefs) = %d, want 1", len(parents))
		}
		parent, ok := parents[0].(map[string]interface{})
		if !ok {
			t.Fatalf("parentRefs[0] is not a map: %T", parents[0])
		}
		if parent["name"] != perTenantGatewayName(ns) {
			t.Errorf("parentRef.name = %v, want %q", parent["name"], perTenantGatewayName(ns))
		}
		if parent["namespace"] != ns {
			t.Errorf("parentRef.namespace = %v, want %q (same namespace, no ReferenceGrant)", parent["namespace"], ns)
		}
		if parent["sectionName"] != "grpc" {
			t.Errorf("parentRef.sectionName = %v, want grpc", parent["sectionName"])
		}
		hostnames, _, _ := unstructured.NestedStringSlice(grpcRoute.Object, "spec", "hostnames")
		if !reflect.DeepEqual(hostnames, []string{hostname}) {
			t.Errorf("spec.hostnames = %v, want [%s]", hostnames, hostname)
		}
		// The gRPC path keeps the appProtocol: grpc (HTTP/2) port; only the
		// sandbox HTTPRoute moves to the HTTP/1.1 port. See OSG-ROUT-13.02.
		grpcRules, _, _ := unstructured.NestedSlice(grpcRoute.Object, "spec", "rules")
		grpcRule, ok := grpcRules[0].(map[string]interface{})
		if !ok {
			t.Fatalf("grpc rules[0] is not a map: %T", grpcRules[0])
		}
		grpcBackendRefs, _, _ := unstructured.NestedSlice(grpcRule, "backendRefs")
		if len(grpcBackendRefs) != 1 {
			t.Fatalf("len(grpc backendRefs) = %d, want 1", len(grpcBackendRefs))
		}
		grpcBackend, ok := grpcBackendRefs[0].(map[string]interface{})
		if !ok {
			t.Fatalf("grpc backendRefs[0] is not a map: %T", grpcBackendRefs[0])
		}
		grpcPort, _, _ := unstructured.NestedInt64(grpcBackend, "port")
		if grpcBackend["name"] != "openshell-gateway" || grpcPort != gatewayServiceGRPCPort {
			t.Errorf("grpc backendRef = %v, want openshell-gateway:%d", grpcBackend, gatewayServiceGRPCPort)
		}
	})

	t.Run("sandbox httproute wildcard-hosts onto the sandbox listener", func(t *testing.T) {
		dc, _ := reconcileOptedIn(t)
		httpRoute := mustGetDynamic(t, dc, dedicatedHTTPRouteGVR, ns, sandboxHTTPRouteName)
		hostnames, _, _ := unstructured.NestedStringSlice(httpRoute.Object, "spec", "hostnames")
		if !reflect.DeepEqual(hostnames, []string{wildcard}) {
			t.Errorf("spec.hostnames = %v, want [%s]", hostnames, wildcard)
		}
		parents, _, _ := unstructured.NestedSlice(httpRoute.Object, "spec", "parentRefs")
		if len(parents) != 1 {
			t.Fatalf("len(parentRefs) = %d, want 1", len(parents))
		}
		parent, ok := parents[0].(map[string]interface{})
		if !ok {
			t.Fatalf("parentRefs[0] is not a map: %T", parents[0])
		}
		if parent["name"] != perTenantGatewayName(ns) {
			t.Errorf("parentRef.name = %v, want %q", parent["name"], perTenantGatewayName(ns))
		}
		if parent["sectionName"] != "sandbox" {
			t.Errorf("parentRef.sectionName = %v, want sandbox", parent["sectionName"])
		}
		backends, _, _ := unstructured.NestedSlice(httpRoute.Object, "spec", "rules")
		rule, ok := backends[0].(map[string]interface{})
		if !ok {
			t.Fatalf("rules[0] is not a map: %T", backends[0])
		}
		backendRefs, _, _ := unstructured.NestedSlice(rule, "backendRefs")
		if len(backendRefs) != 1 {
			t.Fatalf("len(backendRefs) = %d, want 1", len(backendRefs))
		}
		backend, ok := backendRefs[0].(map[string]interface{})
		if !ok {
			t.Fatalf("backendRefs[0] is not a map: %T", backendRefs[0])
		}
		port, _, _ := unstructured.NestedInt64(backend, "port")
		// Sandbox HTTPRoute forwards to the Service's HTTP/1.1 port
		// (appProtocol: http) so a WebSocket upgrade can traverse the backend
		// hop; the gRPC (HTTP/2) port cannot. See OSG-ROUT-13.
		if backend["name"] != "openshell-gateway" || port != gatewayServiceHTTPPort {
			t.Errorf("backendRef = %v, want openshell-gateway:%d", backend, gatewayServiceHTTPPort)
		}
	})

	t.Run("issuer kind and gateway class honor env overrides", func(t *testing.T) {
		t.Setenv("GATEWAY_EXTERNAL_ISSUER_KIND", "Issuer")
		t.Setenv("GATEWAY_API_GATEWAY_CLASS", "istio")
		dc, _ := reconcileOptedIn(t)
		cert := mustGetDynamic(t, dc, dedicatedCertGVR, ns, externalCertificateName)
		if v, _, _ := unstructured.NestedString(cert.Object, "spec", "issuerRef", "kind"); v != "Issuer" {
			t.Errorf("spec.issuerRef.kind = %q, want Issuer (env override)", v)
		}
		gw := mustGetDynamic(t, dc, dedicatedGatewayGVR, ns, perTenantGatewayName(ns))
		if v, _, _ := unstructured.NestedString(gw.Object, "spec", "gatewayClassName"); v != "istio" {
			t.Errorf("spec.gatewayClassName = %q, want istio (env override)", v)
		}
	})
}

// assertPerTenantGatewayListener checks one listener of the per-tenant Gateway:
// port 443, HTTPS, TLS termination on the external secret, the expected
// hostname, the expected allowed route kind, and Same-namespace routing.
func assertPerTenantGatewayListener(t *testing.T, listeners []interface{}, name, hostname, routeKind string) {
	t.Helper()
	for _, l := range listeners {
		listener, ok := l.(map[string]interface{})
		if !ok {
			continue
		}
		if n, _ := listener["name"].(string); n != name {
			continue
		}
		if h, _ := listener["hostname"].(string); h != hostname {
			t.Errorf("listener %q hostname = %q, want %q", name, h, hostname)
		}
		if p, _, _ := unstructured.NestedInt64(listener, "port"); p != 443 {
			t.Errorf("listener %q port = %d, want 443", name, p)
		}
		if proto, _ := listener["protocol"].(string); proto != "HTTPS" {
			t.Errorf("listener %q protocol = %q, want HTTPS", name, proto)
		}
		if mode, _, _ := unstructured.NestedString(listener, "tls", "mode"); mode != "Terminate" {
			t.Errorf("listener %q tls.mode = %q, want Terminate", name, mode)
		}
		certRefs, _, _ := unstructured.NestedSlice(listener, "tls", "certificateRefs")
		if len(certRefs) != 1 {
			t.Fatalf("listener %q has %d certificateRefs, want 1", name, len(certRefs))
		}
		certRef, ok := certRefs[0].(map[string]interface{})
		if !ok {
			t.Fatalf("listener %q certificateRefs[0] is not a map: %T", name, certRefs[0])
		}
		if certRef["group"] != "" || certRef["kind"] != "Secret" || certRef["name"] != externalCertificateSecretName {
			t.Errorf("listener %q certificateRef = %v, want Secret %s", name, certRef, externalCertificateSecretName)
		}
		kindsSlice, _, _ := unstructured.NestedSlice(listener, "allowedRoutes", "kinds")
		if len(kindsSlice) != 1 {
			t.Fatalf("listener %q has %d allowedRoutes kinds, want 1", name, len(kindsSlice))
		}
		kindRef, ok := kindsSlice[0].(map[string]interface{})
		if !ok {
			t.Fatalf("listener %q allowedRoutes kinds[0] is not a map: %T", name, kindsSlice[0])
		}
		if kindRef["kind"] != routeKind || kindRef["group"] != "gateway.networking.k8s.io" {
			t.Errorf("listener %q allowedRoutes kind = %v, want group gateway.networking.k8s.io kind %s", name, kindRef, routeKind)
		}
		if from, _, _ := unstructured.NestedString(listener, "allowedRoutes", "namespaces", "from"); from != "Same" {
			t.Errorf("listener %q allowedRoutes.namespaces.from = %q, want Same", name, from)
		}
		return
	}
	t.Fatalf("listener %q not found", name)
}

// TestReconcileGatewayAPIResourcesDedicatedCertificateRequiresIssuer verifies
// the controller env-var gate: an opted-in gateway fails provisioning with an
// error naming GATEWAY_EXTERNAL_ISSUER when the controller has none configured,
// and nothing is created.
func TestReconcileGatewayAPIResourcesDedicatedCertificateRequiresIssuer(t *testing.T) {
	const ns = "openshell-a1b2c3"
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "hyp0-spoke0.infra.hypershell.app")
	t.Setenv("GATEWAY_EXTERNAL_ISSUER", "")

	dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), dedicatedCertificateListKinds())
	cs := k8sfake.NewSimpleClientset()
	nsConfig := NamespaceConfig{
		Name:    ns,
		Gateway: GatewayConfig{Route: RouteConfig{Certificate: &RouteCertificateConfig{}}},
	}

	err := reconcileGatewayAPIRouteResources(context.Background(), dc, cs, nsConfig, ReconcileOpts{})
	if err == nil {
		t.Fatal("expected an error when GATEWAY_EXTERNAL_ISSUER is unset")
	}
	if !strings.Contains(err.Error(), "GATEWAY_EXTERNAL_ISSUER") {
		t.Errorf("error does not name the missing env var: %v", err)
	}

	mustNotExistDynamic(t, dc, dedicatedCertGVR, ns, externalCertificateName)
	mustNotExistDynamic(t, dc, dedicatedGatewayGVR, ns, perTenantGatewayName(ns))
	mustNotExistDynamic(t, dc, tenantGRPCRouteGVR, ns, "openshell-gateway")
	mustNotExistDynamic(t, dc, dedicatedHTTPRouteGVR, ns, sandboxHTTPRouteName)
}

// TestReconcileGatewayAPIResourcesSharedGatewayUnchanged verifies a
// non-opted-in gateway keeps byte-for-byte today's behavior: the GRPCRoute
// parents onto the shared Gateway and no dedicated-certificate resource is
// created.
func TestReconcileGatewayAPIResourcesSharedGatewayUnchanged(t *testing.T) {
	const ns = "openshell-a1b2c3"
	t.Setenv("GATEWAY_API_BASE_DOMAIN", "hyp0-spoke0.infra.hypershell.app")
	t.Setenv("GATEWAY_API_GATEWAY_NAME", "openshell-grpc-gateway")
	t.Setenv("GATEWAY_API_GATEWAY_NAMESPACE", "openshift-ingress")
	t.Setenv("GATEWAY_API_HTTP_LISTENER_NAME", "grpc-hyp0")

	dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), dedicatedCertificateListKinds())
	cs := k8sfake.NewSimpleClientset(
		&corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "openshell-server-tls"},
			Data:       map[string][]byte{"ca.crt": []byte("CA-PEM")},
		},
	)
	nsConfig := NamespaceConfig{
		Name: ns,
		Gateway: GatewayConfig{Route: RouteConfig{
			Host: "gw-" + ns + ".hyp0-spoke0.infra.hypershell.app",
		}},
	}

	if err := reconcileGatewayAPIRouteResources(context.Background(), dc, cs, nsConfig, ReconcileOpts{}); err != nil {
		t.Fatalf("reconcileGatewayAPIRouteResources: %v", err)
	}

	// The GRPCRoute still parents onto the shared Gateway.
	grpcRoute := mustGetDynamic(t, dc, tenantGRPCRouteGVR, ns, "openshell-gateway")
	parents, _, _ := unstructured.NestedSlice(grpcRoute.Object, "spec", "parentRefs")
	if len(parents) != 1 {
		t.Fatalf("len(parentRefs) = %d, want 1", len(parents))
	}
	parent, ok := parents[0].(map[string]interface{})
	if !ok {
		t.Fatalf("parentRefs[0] is not a map: %T", parents[0])
	}
	if parent["name"] != "openshell-grpc-gateway" || parent["namespace"] != "openshift-ingress" || parent["sectionName"] != "grpc-hyp0" {
		t.Errorf("parentRef = %v, want shared Gateway openshell-ingress/openshell-grpc-gateway section grpc-hyp0", parent)
	}

	// No dedicated-certificate resource is created.
	mustNotExistDynamic(t, dc, dedicatedCertGVR, ns, externalCertificateName)
	mustNotExistDynamic(t, dc, dedicatedGatewayGVR, ns, perTenantGatewayName(ns))
	mustNotExistDynamic(t, dc, dedicatedHTTPRouteGVR, ns, sandboxHTTPRouteName)
}

// TestGatewayDeployedConditionMessage guards the API UX contract that a
// dedicated-certificate provisioning failure carries its actionable cause in
// the user-visible ConditionGatewayDeployed message (openshell-gateway-routing
// spec, "Opt-in without GATEWAY_EXTERNAL_ISSUER fails provisioning"): a UI
// user must be able to tell "the operator must configure an issuer" and
// "certificate issuance did not complete" apart from the generic
// network-routing failure (API UX review finding 2).
func TestGatewayDeployedConditionMessage(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "issuer unset names the env var and the operator",
			err:  fmt.Errorf("reconcile Gateway API resources in ns: route.certificate requires GATEWAY_EXTERNAL_ISSUER to be set on the controller: %w", errExternalIssuerUnset),
			want: "Gateway deployment failed - dedicated certificate provisioning is unavailable: GATEWAY_EXTERNAL_ISSUER is not set on the controller (contact the platform operator)",
		},
		{
			name: "certificate not issued points at the Certificate status",
			err:  fmt.Errorf("wait for external TLS secret in ns: timed out: %w", ErrExternalCertificateNotIssued),
			want: "Gateway deployment failed - the dedicated gateway certificate was not issued in time; check the openshell-gateway-external Certificate's status conditions and the issuer named by GATEWAY_EXTERNAL_ISSUER",
		},
		{
			name: "generic failures keep the network-routing message",
			err:  fmt.Errorf("reconcile GRPCRoute: connection refused"),
			want: "Gateway deployment failed - unable to configure network routing",
		},
		{
			name: "issuance in flight reads as InProgress progress, not failure",
			err:  fmt.Errorf("wait for external TLS secret in ns: timed out: %w", ErrExternalCertificateIssuing),
			want: "The dedicated gateway certificate is being issued by cert-manager - this typically takes a few minutes (DNS-01)",
		},
		{
			name: "issuer failure carries the cert-manager status detail",
			err:  &issuerFailureError{detail: "cert-manager Issuing condition: Failed: The certificate request has failed to complete and will be retried"},
			want: "Gateway deployment failed - the dedicated gateway certificate issuer reported a failed issuance: cert-manager Issuing condition: Failed: The certificate request has failed to complete and will be retried (see the openshell-gateway-external Certificate's status conditions and the issuer named by GATEWAY_EXTERNAL_ISSUER)",
		},
		{
			name: "nil error keeps the generic message",
			err:  nil,
			want: "Gateway deployment failed - unable to configure network routing",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := gatewayDeployedConditionMessage(NamespaceConfig{}, c.err); got != c.want {
				t.Errorf("gatewayDeployedConditionMessage() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestGatewayDeployedConditionStatus guards the OSG-ROUT-12.08 contract that
// a dedicated certificate still being issued keeps the user-visible
// GatewayDeployed condition InProgress: a multi-minute DNS-01 issuance is
// normal and must not read as a provisioning failure. Every other Gateway
// API resource reconciliation failure stays Failed.
func TestGatewayDeployedConditionStatus(t *testing.T) {
	if got := gatewayDeployedConditionStatus(fmt.Errorf("wait: %w", ErrExternalCertificateIssuing)); got != StatusInProgress {
		t.Errorf("gatewayDeployedConditionStatus(issuing) = %q, want %q", got, StatusInProgress)
	}
	for name, err := range map[string]error{
		"window exhausted": fmt.Errorf("wait: %w", ErrExternalCertificateNotIssued),
		"issuer failed":    &issuerFailureError{detail: "boom"},
		"issuer unset":     fmt.Errorf("wrap: %w", errExternalIssuerUnset),
		"generic failure":  fmt.Errorf("reconcile GRPCRoute: refused"),
		"nil":              nil,
	} {
		t.Run(name, func(t *testing.T) {
			if got := gatewayDeployedConditionStatus(err); got != StatusFailed {
				t.Errorf("gatewayDeployedConditionStatus(%s) = %q, want %q", name, got, StatusFailed)
			}
		})
	}
}

// TestExternalCertificateWaitError guards the requeue-driven issuance outcome
// classification (OSG-ROUT-12.08/.09), using real cert-manager status shapes:
//
//   - an expired wait on a Certificate within its ~10-minute issuance window
//     maps to the ErrExternalCertificateIssuing retryable sentinel
//     (InProgress, requeue); the window is measured from the CURRENT attempt
//     (Issuing=True lastTransitionTime, else the newest CertificateRequest,
//     else creationTimestamp), so an old Certificate with a fresh issuance
//     attempt is still in flight;
//   - a Certificate recording a failed issuance (the cert-manager Issuing
//     condition Status=False with a failed reason and message, the documented
//     failed-issuance shape alongside status.lastFailureTime) maps to
//     errExternalCertificateIssuerFailed carrying the message;
//   - in-flight states are NOT failures: on a first issuance Ready=False
//     with reason DoesNotExist (the Secret does not exist yet), a re-issuance
//     still serving the existing Secret (Ready=True), and a non-failed
//     Issuing condition are all issuing;
//   - an issuance whose window start is missing, unparsable, or older than
//     the window maps to ErrExternalCertificateNotIssued;
//   - a wait error that is NOT a timeout is returned unchanged (a transient
//     API error carries no provisioned-state verdict), as is a Certificate
//     read failure.
func TestExternalCertificateWaitError(t *testing.T) {
	const ns = "openshell-a1b2c3"
	waitExpired := fmt.Errorf("timed out waiting for secret %s/%s: %w: %w", ns, externalCertificateSecretName, context.DeadlineExceeded, errSecretWaitTimeout)

	fresh := time.Now()
	old := fresh.Add(-externalCertificateIssuanceWindow - 5*time.Minute)
	rfc3339 := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }

	condition := func(t, status, reason, message string) map[string]interface{} {
		return map[string]interface{}{"type": t, "status": status, "reason": reason, "message": message}
	}
	externalCertificate := func(status map[string]interface{}, creation string) *unstructured.Unstructured {
		obj := map[string]interface{}{
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Certificate",
			"metadata":   map[string]interface{}{"name": externalCertificateName, "namespace": ns, "creationTimestamp": creation},
		}
		if status != nil {
			obj["status"] = status
		}
		return &unstructured.Unstructured{Object: obj}
	}
	certificateRequest := func(name, ts string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]interface{}{
			"apiVersion": "cert-manager.io/v1",
			"kind":       "CertificateRequest",
			"metadata":   map[string]interface{}{"name": name, "namespace": ns, "creationTimestamp": ts},
		}}
	}
	listKinds := map[schema.GroupVersionResource]string{
		dedicatedCertGVR: "CertificateList",
		{Group: "cert-manager.io", Version: "v1", Resource: "certificaterequests"}: "CertificateRequestList",
	}
	under := func(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
		return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds, objs...)
	}
	isIssuing := func(err error) func(*testing.T) {
		return func(t *testing.T) {
			if !errors.Is(err, ErrExternalCertificateIssuing) {
				t.Errorf("err = %v, want ErrExternalCertificateIssuing", err)
			}
		}
	}

	t.Run("fresh Certificate, no conditions", isIssuing(externalCertificateWaitError(context.Background(), under(externalCertificate(nil, rfc3339(fresh))), ns, waitExpired)))

	t.Run("Ready False DoesNotExist before the first Secret", isIssuing(externalCertificateWaitError(context.Background(),
		under(externalCertificate(map[string]interface{}{"conditions": []interface{}{condition("Ready", "False", "DoesNotExist", "Secret does not exist")}}, rfc3339(fresh))), ns, waitExpired)))

	t.Run("Ready True during re-issuance (existing Secret keeps serving), Issuing True", isIssuing(externalCertificateWaitError(context.Background(),
		under(externalCertificate(map[string]interface{}{"conditions": []interface{}{
			condition("Ready", "True", "Ready", "Certificate is up to date"),
			condition("Issuing", "True", "", "re-issuance"),
		}}, rfc3339(fresh))), ns, waitExpired)))

	t.Run("Issuing False with a non-failed reason is not terminal", isIssuing(externalCertificateWaitError(context.Background(),
		under(externalCertificate(map[string]interface{}{"conditions": []interface{}{
			condition("Issuing", "False", "", ""),
		}}, rfc3339(fresh))), ns, waitExpired)))

	t.Run("old Certificate with a fresh issuance attempt (Issuing True anchor)", isIssuing(externalCertificateWaitError(context.Background(),
		under(externalCertificate(map[string]interface{}{"conditions": []interface{}{
			map[string]interface{}{"type": "Issuing", "status": "True", "reason": "re-issuance", "message": "re-issuing", "lastTransitionTime": rfc3339(fresh)},
		}}, rfc3339(old))), ns, waitExpired)))

	t.Run("old Certificate anchored by a fresh CertificateRequest", isIssuing(externalCertificateWaitError(context.Background(),
		under(externalCertificate(nil, rfc3339(old)),
			certificateRequest("openshell-gateway-external-1", rfc3339(old)),
			certificateRequest("openshell-gateway-external-2", rfc3339(fresh))), ns, waitExpired)))

	t.Run("failed issuance (Issuing False reason Failed) carries the message", func(t *testing.T) {
		failure := externalCertificate(map[string]interface{}{
			"conditions":      []interface{}{condition("Issuing", "False", "Failed", "The certificate request has failed to complete and will be retried")},
			"lastFailureTime": rfc3339(fresh),
		}, rfc3339(fresh))
		err := externalCertificateWaitError(context.Background(), under(failure), ns, waitExpired)
		if !errors.Is(err, errExternalCertificateIssuerFailed) {
			t.Fatalf("err = %v, want errExternalCertificateIssuerFailed", err)
		}
		var ife *issuerFailureError
		if !errors.As(err, &ife) {
			t.Fatalf("err = %T, want *issuerFailureError", err)
		}
		want := "cert-manager Issuing condition: Failed: The certificate request has failed to complete and will be retried"
		if ife.detail != want {
			t.Errorf("issuerFailureError.detail = %q, want %q", ife.detail, want)
		}
	})

	t.Run("anchors older than the window classify as not issued in time", func(t *testing.T) {
		t.Run("old Certificate, no requests", func(t *testing.T) {
			if err := externalCertificateWaitError(context.Background(), under(externalCertificate(nil, rfc3339(old))), ns, waitExpired); !errors.Is(err, ErrExternalCertificateNotIssued) {
				t.Errorf("err = %v, want ErrExternalCertificateNotIssued", err)
			}
		})
		t.Run("old Certificate with equally old requests", func(t *testing.T) {
			if err := externalCertificateWaitError(context.Background(),
				under(externalCertificate(nil, rfc3339(old)), certificateRequest("openshell-gateway-external-1", rfc3339(old))), ns, waitExpired); !errors.Is(err, ErrExternalCertificateNotIssued) {
				t.Errorf("err = %v, want ErrExternalCertificateNotIssued", err)
			}
		})
		t.Run("unparsable creationTimestamp", func(t *testing.T) {
			if err := externalCertificateWaitError(context.Background(), under(externalCertificate(nil, "yesterday, probably")), ns, waitExpired); !errors.Is(err, ErrExternalCertificateNotIssued) {
				t.Errorf("err = %v, want ErrExternalCertificateNotIssued", err)
			}
		})
		t.Run("missing creationTimestamp", func(t *testing.T) {
			if err := externalCertificateWaitError(context.Background(), under(&unstructured.Unstructured{Object: map[string]interface{}{
				"apiVersion": "cert-manager.io/v1",
				"kind":       "Certificate",
				"metadata":   map[string]interface{}{"name": externalCertificateName, "namespace": ns},
			}}), ns, waitExpired); !errors.Is(err, ErrExternalCertificateNotIssued) {
				t.Errorf("err = %v, want ErrExternalCertificateNotIssued", err)
			}
		})
	})

	t.Run("a Forbidden CertificateRequest list falls back to the Certificate creation time", func(t *testing.T) {
		// Matches the pre-RBAC-fix production state (the controller's
		// ClusterRole granted only issuers and certificates): the window falls
		// back to the creation anchor, bounded by it, while the controller RBAC
		// grants the list so the fresh-request anchor works.
		listForbidden := func(t *testing.T, cert *unstructured.Unstructured) *dynamicfake.FakeDynamicClient {
			t.Helper()
			dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds, cert)
			dc.PrependReactor("list", "certificaterequests", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, k8serrors.NewForbidden(schema.GroupResource{Group: "cert-manager.io", Resource: "certificaterequests"}, "", errors.New("no RBAC match"))
			})
			return dc
		}
		t.Run("young Certificate still in flight", func(t *testing.T) {
			dc := listForbidden(t, externalCertificate(nil, rfc3339(fresh)))
			if err := externalCertificateWaitError(context.Background(), dc, ns, waitExpired); !errors.Is(err, ErrExternalCertificateIssuing) {
				t.Errorf("err = %v, want ErrExternalCertificateIssuing (creation anchor still fresh)", err)
			}
		})
		t.Run("old Certificate is bounded by the creation anchor", func(t *testing.T) {
			dc := listForbidden(t, externalCertificate(nil, rfc3339(old)))
			if err := externalCertificateWaitError(context.Background(), dc, ns, waitExpired); !errors.Is(err, ErrExternalCertificateNotIssued) {
				t.Errorf("err = %v, want ErrExternalCertificateNotIssued (falls back to the stale creation anchor)", err)
			}
		})
	})

	t.Run("a non-timeout wait error is returned unchanged", func(t *testing.T) {
		apiErr := fmt.Errorf("list secret %s/%s: connection refused", ns, externalCertificateSecretName)
		if err := externalCertificateWaitError(context.Background(), under(externalCertificate(nil, rfc3339(fresh))), ns, apiErr); err != apiErr {
			t.Errorf("err = %v, want the original error %v returned unchanged (no provisioned-state verdict on a transient API error)", err, apiErr)
		}
	})

	t.Run("Certificate read failure is a plain retryable error", func(t *testing.T) {
		dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds)
		err := externalCertificateWaitError(context.Background(), dc, ns, waitExpired)
		if errors.Is(err, ErrExternalCertificateIssuing) || errors.Is(err, ErrExternalCertificateNotIssued) || errors.Is(err, errExternalCertificateIssuerFailed) {
			t.Errorf("err = %v, want a plain retryable error (no sentinel)", err)
		}
		if !strings.Contains(err.Error(), "read Certificate") {
			t.Errorf("err = %v, want it to name the failed Certificate read", err)
		}
	})
}

// TestDedicatedCertificateIssuanceDrivesThePassCondition drives the real
// dedicated-path reconcile (reconcileGatewayAPIRouteResources) through an
// expired Secret wait and asserts the user-visible outcome OSG-ROUT-12.08
// requires: the pass requeues with the ErrExternalCertificateIssuing sentinel,
// the reported GatewayDeployed condition (exactly what Step-4 reporting in
// ReconcileGateway writes for the returned error) is InProgress with the
// issuance message, and no route resources are created (the per-tenant
// Gateway, the re-parented GRPCRoute, and the sandbox HTTPRoute all reference
// the not-yet-issued Secret). The wait is exercised through the
// waitForExternalCertificateSecret seam so the test does not block.
func TestDedicatedCertificateIssuanceDrivesThePassCondition(t *testing.T) {
	const ns = "openshell-a1b2c3"
	const baseDomain = "hyp0-spoke0.infra.hypershell.app"
	t.Setenv("GATEWAY_API_BASE_DOMAIN", baseDomain)
	t.Setenv("GATEWAY_EXTERNAL_ISSUER", "letsencrypt-dns01")
	t.Setenv("GATEWAY_API_GATEWAY_NAME", "")

	nsConfig := NamespaceConfig{
		Name: ns,
		Gateway: GatewayConfig{Route: RouteConfig{
			Host:        "gw-" + ns + "." + baseDomain,
			Certificate: &RouteCertificateConfig{},
		}},
	}

	waitExpired := fmt.Errorf("timed out waiting for secret %s/%s: %w: %w", ns, externalCertificateSecretName, context.DeadlineExceeded, errSecretWaitTimeout)
	origWait := waitForExternalCertificateSecret
	waitForExternalCertificateSecret = func(context.Context, kubernetes.Interface, string, string, time.Duration) error {
		return waitExpired
	}
	t.Cleanup(func() { waitForExternalCertificateSecret = origWait })

	dc := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), dedicatedCertificateListKinds(),
		&unstructured.Unstructured{Object: map[string]interface{}{
			// cert-manager creates one CertificateRequest per issuance attempt; the
			// fresh request anchors the issuance window (the fake dynamic client
			// does not stamp creationTimestamp on the pass-created Certificate).
			"apiVersion": "cert-manager.io/v1",
			"kind":       "CertificateRequest",
			"metadata": map[string]interface{}{
				"name":              "openshell-gateway-external-1",
				"namespace":         ns,
				"creationTimestamp": time.Now().UTC().Format(time.RFC3339),
			},
		}})
	cs := k8sfake.NewSimpleClientset() // no openshell-gateway-external-tls: issuance pending

	err := reconcileGatewayAPIRouteResources(context.Background(), dc, cs, nsConfig, ReconcileOpts{})
	if !errors.Is(err, ErrExternalCertificateIssuing) {
		t.Fatalf("reconcileGatewayAPIRouteResources err = %v, want ErrExternalCertificateIssuing", err)
	}

	// The Step-4 reporting ReconcileGateway performs for this error: the
	// user-visible condition stays InProgress with the issuance message.
	if status := gatewayDeployedConditionStatus(err); status != StatusInProgress {
		t.Errorf("GatewayDeployed status = %q, want %q", status, StatusInProgress)
	}
	wantMsg := "The dedicated gateway certificate is being issued by cert-manager - this typically takes a few minutes (DNS-01)"
	if msg := gatewayDeployedConditionMessage(nsConfig, err); msg != wantMsg {
		t.Errorf("GatewayDeployed message = %q, want %q", msg, wantMsg)
	}

	// No route resource may exist yet: they all reference the pending Secret.
	mustNotExistDynamic(t, dc, dedicatedGatewayGVR, ns, perTenantGatewayName(ns))
	mustNotExistDynamic(t, dc, tenantGRPCRouteGVR, ns, "openshell-gateway")
	mustNotExistDynamic(t, dc, dedicatedHTTPRouteGVR, ns, sandboxHTTPRouteName)
	// The Certificate exists (created by the pass) and carries the issued-in-pass spec.
	mustGetDynamic(t, dc, dedicatedCertGVR, ns, externalCertificateName)
}
