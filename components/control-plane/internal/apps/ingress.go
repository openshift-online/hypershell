package apps

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
)

// Stable reason codes for the cluster gates of OSG-SVCX-21 that need the
// cluster, and for the cluster-level ingress controls of OSG-SVCX-25. Each
// names application ingress and the unmet gate or control.
const (
	ReasonGatewayUnverified        = "application_gateway_unverified"
	ReasonGatewayNotFound          = "application_gateway_not_found"
	ReasonGatewayClass             = "application_gateway_class_mismatch"
	ReasonGatewayNotProgrammed     = "application_gateway_not_programmed"
	ReasonGatewayRevision          = "application_gateway_revision_mismatch"
	ReasonListenerMismatch         = "application_listener_mismatch"
	ReasonListenerRouteAdmission   = "application_listener_route_admission"
	ReasonCertificateInvalid       = "application_certificate_invalid"
	ReasonClientTLSUnconfirmed     = "application_ingress_tls_enforcement_unconfirmed"
	ReasonAuthorizationUnavailable = "application_ingress_authorization_unavailable"
	ReasonControlsFailed           = "application_ingress_controls_failed"
	ReasonCutoverAvailable         = "cutover_available"
)

// clusterGate evaluates gates 2 to 4 of OSG-SVCX-21 against the cluster and
// returns the reason code of the first unmet gate, or "". It only reads: the
// controller never creates, changes or deletes a Gateway to meet a gate.
func clusterGate(ctx context.Context, d dynamic.Interface, cfg Config, now time.Time) string {
	if d == nil {
		return ReasonGatewayUnverified
	}
	gw, err := d.Resource(gvrGateway).Namespace(cfg.GatewayNamespace).Get(ctx, cfg.GatewayName, meta.GetOptions{})
	if apierrors.IsNotFound(err) {
		return ReasonGatewayNotFound
	}
	if err != nil {
		return ReasonGatewayUnverified
	}
	if class, _, _ := unstructured.NestedString(gw.Object, "spec", "gatewayClassName"); class != gatewayClass {
		return ReasonGatewayClass
	}
	if !conditionTrue(gw.Object, []string{"status", "conditions"}, "Accepted") || !conditionTrue(gw.Object, []string{"status", "conditions"}, "Programmed") {
		return ReasonGatewayNotProgrammed
	}
	listeners, _, _ := unstructured.NestedSlice(gw.Object, "spec", "listeners")
	var l map[string]any
	for _, item := range listeners {
		if m, ok := item.(map[string]any); ok && m["name"] == cfg.ListenerName {
			l = m
		}
	}
	if l == nil {
		return ReasonListenerMismatch
	}
	port, _, _ := unstructured.NestedInt64(l, "port")
	protocol, _, _ := unstructured.NestedString(l, "protocol")
	host, _, _ := unstructured.NestedString(l, "hostname")
	mode, found, _ := unstructured.NestedString(l, "tls", "mode")
	if !found {
		mode = "Terminate"
	}
	if port != 443 || protocol != "HTTPS" || mode != "Terminate" || host != "*."+cfg.Domain {
		return ReasonListenerMismatch
	}
	// Routes must come only from namespaces the controller manages: a
	// namespace selector, never All (and Same would admit only the ingress
	// namespace, which holds no service route).
	if from, _, _ := unstructured.NestedString(l, "allowedRoutes", "namespaces", "from"); from != "Selector" {
		return ReasonListenerRouteAdmission
	}
	refs, _, _ := unstructured.NestedSlice(l, "tls", "certificateRefs")
	if len(refs) == 0 {
		return ReasonCertificateInvalid
	}
	for _, item := range refs {
		ref, _ := item.(map[string]any)
		name, _ := ref["name"].(string)
		ns, _ := ref["namespace"].(string)
		if ns == "" {
			ns = cfg.GatewayNamespace
		}
		if kind, _ := ref["kind"].(string); kind != "" && kind != "Secret" || name == "" {
			return ReasonCertificateInvalid
		}
		secret, err := d.Resource(gvrSecret).Namespace(ns).Get(ctx, name, meta.GetOptions{})
		if err != nil {
			return ReasonCertificateInvalid
		}
		if !wildcardCertificateValid(secretBytes(secret, "tls.crt"), cfg.Domain, now) {
			return ReasonCertificateInvalid
		}
	}
	// EnvoyFilters are pinned to the OpenShift Gateway revision; the
	// Gateway's Envoy workload must run under it (OSG-SVCX-22).
	deployments, err := d.Resource(gvrDeployment).Namespace(cfg.GatewayNamespace).List(ctx, meta.ListOptions{LabelSelector: labelGatewayName + "=" + cfg.GatewayName})
	if err != nil {
		return ReasonGatewayUnverified
	}
	if len(deployments.Items) == 0 {
		return ReasonGatewayRevision
	}
	for _, dep := range deployments.Items {
		// OpenShift stamps the pod template annotation. Reject conflicts
		// even if a matching label also exists on the Deployment.
		found := false
		for _, path := range [][]string{
			{"metadata", "labels"}, {"metadata", "annotations"},
			{"spec", "template", "metadata", "labels"}, {"spec", "template", "metadata", "annotations"},
		} {
			rev, ok, err := unstructured.NestedString(dep.Object, append(path, labelIstioRev)...)
			if err != nil || (ok && rev != istioRevision) {
				return ReasonGatewayRevision
			}
			found = found || ok
		}
		if !found {
			return ReasonGatewayRevision
		}
	}
	return ""
}

// wildcardCertificateValid reports whether the leaf certificate is valid now
// for every single-label host under domain (OSG-SVCX-21 gate 4).
func wildcardCertificateValid(pemBytes []byte, domain string, now time.Time) bool {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return false
	}
	for _, name := range cert.DNSNames {
		if name == "*."+domain {
			return true
		}
	}
	return false
}

func secretBytes(o *unstructured.Unstructured, key string) []byte {
	v, _, _ := unstructured.NestedString(o.Object, "data", key)
	b, err := decodeBase64(v)
	if err != nil {
		return nil
	}
	return b
}

// conditionTrue reports whether the condition list at path has type t with
// status True.
func conditionTrue(obj map[string]any, path []string, t string) bool {
	conditions, _, _ := unstructured.NestedSlice(obj, path...)
	return hasCondition(conditions, t)
}

func hasCondition(conditions []any, t string) bool {
	for _, item := range conditions {
		c, _ := item.(map[string]any)
		if c["type"] == t && c["status"] == "True" {
			return true
		}
	}
	return false
}
