package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"

	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// Supervisor application listener resource names and ports (OSG-APPL). The
// certificate, the ingress NetworkPolicy and the chart values MUST agree on
// them, or the supervisor listens on a port nobody may reach, or mounts a
// Secret nobody creates.
const (
	// AppListenerPort is the port the supervisor application listener serves
	// on. It is distinct from the gateway Service ports and from the operator
	// runtime port (5501), and the discovery endpoints report it verbatim.
	AppListenerPort = 9443
	// AppListenerTLSSecretName is the Secret the Kubernetes driver mounts into
	// the supervisor that owns a sandbox. The chart's
	// [openshell.drivers.kubernetes.sandbox_runtime.app_listener] value names it.
	AppListenerTLSSecretName = "openshell-app-tls"
	// appListenerCertificateName is the cert-manager Certificate that issues
	// AppListenerTLSSecretName from the gateway's own CA.
	appListenerCertificateName = "openshell-app-tls"
	// appListenerIssuerName is the chart's per-tenant CA Issuer
	// (<fullname>-ca-issuer, fullname pinned to "openshell-gateway"). The
	// listener certificate comes from the same CA the shared Gateway's
	// BackendTLSPolicy pins, so no public order is needed.
	appListenerIssuerName = "openshell-gateway-ca-issuer"
	// appListenerNetworkPolicyName is the additive ingress policy that opens the
	// listener port to the Gateway namespace. The Kubernetes driver's per-sandbox
	// deny-all policy otherwise blocks it, and every route then fails with a
	// connection timeout.
	appListenerNetworkPolicyName = "openshell-gateway-app-ingress"
	// appListenerSupervisorLabelKey/Value identify the supervisor Pods that own
	// sandboxes and serve their application traffic.
	appListenerSupervisorLabelKey   = "openshell.ai/boundary-role"
	appListenerSupervisorLabelValue = "supervisor"
	// appListenerCertificateWait bounds how long a provisioning pass waits for
	// cert-manager to issue the listener certificate.
	appListenerCertificateWait = 60 * time.Second
)

// errAppListenerBaseDomainUnset reports an app-listener-enabled deployment with
// no shared Gateway base domain. The listener advertises the hashed service
// hostnames under that domain and its certificate is the single-level wildcard
// for it, so there is nothing correct to render without it. Fail closed rather
// than provision a listener with the wrong base URL (OSG-APPL-01.03).
var errAppListenerBaseDomainUnset = errors.New("the supervisor application listener requires GATEWAY_API_BASE_DOMAIN (the shared Gateway's wildcard base domain)")

// errAppListenerCertificateNotIssued reports a certificate that cert-manager did
// not issue within the provisioning wait window.
var errAppListenerCertificateNotIssued = errors.New("the supervisor application listener certificate was not issued in time; check the openshell-app-tls Certificate's status conditions and cert-manager")

// AppListenerValues resolves the per-gateway application listener settings from
// deployment configuration. enabled comes from HYPERSHELL_APP_LISTENER_ENABLED
// and baseDomain from GATEWAY_API_BASE_DOMAIN (the shared Gateway's wildcard
// domain); nil means the listener stays off for this gateway and the chart
// default applies. An enabled listener with no base domain is an error, never a
// silently disabled one.
func AppListenerValues(enabled bool, baseDomain string) (*helm.AppListenerConfig, error) {
	if !enabled {
		return nil, nil
	}
	domain := strings.TrimSpace(baseDomain)
	if domain == "" {
		return nil, errAppListenerBaseDomainUnset
	}
	return &helm.AppListenerConfig{
		BaseDomain:    domain,
		Port:          AppListenerPort,
		TLSSecretName: AppListenerTLSSecretName,
	}, nil
}

// appListenerManagedLabels are the labels every control-plane-owned app listener
// resource carries, so the gateway deletion sweep reclaims it even when the
// namespace survives.
func appListenerManagedLabels() map[string]interface{} {
	return map[string]interface{}{
		"app.kubernetes.io/name":       "openshell",
		"app.kubernetes.io/component":  "gateway",
		"app.kubernetes.io/managed-by": "hypershell-control-plane",
		ManagedLabel:                   ManagedLabelValue,
	}
}

// AppListenerCertificate returns the cert-manager Certificate for one gateway's
// supervisor application listener (OSG-APPL-02). The supervisor builds one
// acceptor for the whole listener (with_single_cert, no client auth, no SNI
// certificate selection), so the certificate must cover every hostname the
// gateway can mint. In hashed hostname mode the hash is exactly one DNS label,
// so a single-level wildcard over the base domain covers all of them.
func AppListenerCertificate(namespace, baseDomain string) *unstructured.Unstructured {
	wildcard := "*." + baseDomain
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "cert-manager.io/v1",
		"kind":       "Certificate",
		"metadata": map[string]interface{}{
			"name":      appListenerCertificateName,
			"namespace": namespace,
			"labels":    appListenerManagedLabels(),
		},
		"spec": map[string]interface{}{
			"secretName": AppListenerTLSSecretName,
			"dnsNames":   []interface{}{wildcard},
			// The listener reads the PEM pair once, in bind(), so a renewed
			// Secret only takes effect after the supervisor Pod restarts (see
			// OSG-APPL-04 and the runbook). Renewal itself is cert-manager's,
			// as for every other gateway certificate.
			"privateKey": map[string]interface{}{
				"algorithm": "ECDSA",
				"size":      int64(256),
			},
			"usages": []interface{}{"server auth", "digital signature", "key encipherment"},
			"issuerRef": map[string]interface{}{
				"name":  appListenerIssuerName,
				"kind":  "Issuer",
				"group": "cert-manager.io",
			},
		},
	}}
}

// AppListenerNetworkPolicy returns the additive ingress policy that lets the
// Gateway namespace reach the supervisor application listener (OSG-APPL-03).
// NetworkPolicies are additive, so this opens the listener port without widening
// the driver's per-sandbox deny-all policy: it selects only supervisor Pods and
// only the app-listener port.
func AppListenerNetworkPolicy(namespace, gatewayNamespace string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"apiVersion": "networking.k8s.io/v1",
		"kind":       "NetworkPolicy",
		"metadata": map[string]interface{}{
			"name":      appListenerNetworkPolicyName,
			"namespace": namespace,
			"labels":    appListenerManagedLabels(),
		},
		"spec": map[string]interface{}{
			"podSelector": map[string]interface{}{
				"matchLabels": map[string]interface{}{
					appListenerSupervisorLabelKey: appListenerSupervisorLabelValue,
				},
			},
			"policyTypes": []interface{}{"Ingress"},
			"ingress": []interface{}{
				map[string]interface{}{
					"from": []interface{}{
						map[string]interface{}{
							"namespaceSelector": map[string]interface{}{
								"matchLabels": map[string]interface{}{
									"kubernetes.io/metadata.name": gatewayNamespace,
								},
							},
						},
					},
					"ports": []interface{}{
						map[string]interface{}{
							"protocol": "TCP",
							"port":     int64(AppListenerPort),
						},
					},
				},
			},
		},
	}}
}

// reconcileAppListenerResources converges one gateway's application listener
// resources: the listener certificate issued from the gateway's own CA and the
// additive ingress policy from the Gateway namespace (OSG-APPL-02, OSG-APPL-03).
// With the listener off for the gateway (opts.AppListener nil) it removes both,
// so turning the listener off does not leave a certificate or an open port
// behind. The chart itself renders neither object.
func reconcileAppListenerResources(
	ctx context.Context,
	dynamicClient dynamic.Interface,
	clientset kubernetes.Interface,
	nsConfig NamespaceConfig,
	opts ReconcileOpts,
) error {
	namespace := nsConfig.Name
	app := opts.AppListener
	if app == nil {
		return deleteAppListenerResources(ctx, dynamicClient, namespace)
	}
	if strings.TrimSpace(app.BaseDomain) == "" {
		return errAppListenerBaseDomainUnset
	}

	// The parent Gateway a route attaches to lives in the shared Gateway's
	// namespace, or, for a dedicated-certificate gateway, in the gateway's own
	// namespace. The policy admits the namespace that actually dials the
	// supervisor; a misdirected source would leave every route timing out.
	gatewayNamespace := gatewayIngressNamespace()
	if nsConfig.Gateway.Route.Certificate != nil {
		gatewayNamespace = namespace
	}
	if err := reconcileResource(ctx, dynamicClient, AppListenerCertificate(namespace, app.BaseDomain)); err != nil {
		return fmt.Errorf("reconcile app listener Certificate: %w", err)
	}
	if err := reconcileResource(ctx, dynamicClient, AppListenerNetworkPolicy(namespace, gatewayNamespace)); err != nil {
		return fmt.Errorf("reconcile app listener NetworkPolicy: %w", err)
	}

	// The wait below can run for up to a minute. A gateway deleted during it is
	// handled by the delete path, which removes the namespace; mirror the route
	// path's re-check so this in-flight pass does not wait on a teardown.
	if opts.RouteStillDesired != nil {
		desired, err := opts.RouteStillDesired(ctx)
		if err != nil {
			return fmt.Errorf("re-check gateway exists in %s: %w", namespace, err)
		}
		if !desired {
			slog.InfoContext(ctx, "Gateway deleted during app listener reconcile; skipping the certificate wait", "namespace", namespace)
			return nil
		}
	}

	// The Kubernetes driver mounts the Secret into the supervisor that owns each
	// sandbox, and a missing Secret keeps that Pod from starting at all, so wait
	// for cert-manager to mint it before reporting the gateway deployed.
	if err := waitForSecret(ctx, clientset, namespace, AppListenerTLSSecretName, appListenerCertificateWait); err != nil {
		return fmt.Errorf("wait for app listener TLS secret in %s: %w: %w", namespace, err, errAppListenerCertificateNotIssued)
	}

	// Managed and operator workspace modes place sandbox supervisor Pods in
	// per-workspace namespaces, which this gateway-scoped policy does not cover.
	// Say so rather than let every route there time out with no explanation.
	if mode := nsConfig.Gateway.WorkspaceMode; mode != "" && mode != "shared" {
		slog.WarnContext(ctx, "App listener ingress NetworkPolicy covers only the gateway namespace; per-workspace supervisor Pods need an equivalent policy",
			"namespace", namespace, "workspace_mode", mode, "port", AppListenerPort)
	}

	slog.InfoContext(ctx, "App listener resources reconciled",
		"namespace", namespace, "base_domain", app.BaseDomain, "port", app.Port,
		"gateway_namespace", gatewayNamespace, "secret", app.TLSSecretName)
	return nil
}

// appListenerConditionMessage returns the user-facing GatewayDeployed message for
// an app listener failure. Recognised causes keep their actionable text; anything
// else gets a generic message so the condition never carries raw API errors.
func appListenerConditionMessage(err error) string {
	switch {
	case errors.Is(err, errAppListenerBaseDomainUnset):
		return "Gateway deployment failed - " + errAppListenerBaseDomainUnset.Error()
	case errors.Is(err, errAppListenerCertificateNotIssued):
		return "Gateway deployment failed - " + errAppListenerCertificateNotIssued.Error()
	default:
		return "Gateway deployment failed - unable to reconcile the supervisor application listener"
	}
}

// deleteAppListenerResources removes the listener certificate and ingress policy
// from a gateway that does not (or no longer) has the listener enabled. Both are
// inside the gateway's namespace, so this is only needed when the namespace
// survives; the namespace delete path reclaims them anyway. Idempotent.
func deleteAppListenerResources(ctx context.Context, dynamicClient dynamic.Interface, namespace string) error {
	certGVR := schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	policyGVR := schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}

	var errs []error
	if err := dynamicClient.Resource(certGVR).Namespace(namespace).Delete(ctx, appListenerCertificateName, metav1.DeleteOptions{}); err != nil && !k8serrors.IsNotFound(err) {
		errs = append(errs, fmt.Errorf("delete app listener Certificate: %w", err))
	}
	if err := dynamicClient.Resource(policyGVR).Namespace(namespace).Delete(ctx, appListenerNetworkPolicyName, metav1.DeleteOptions{}); err != nil && !k8serrors.IsNotFound(err) {
		errs = append(errs, fmt.Errorf("delete app listener NetworkPolicy: %w", err))
	}
	return errors.Join(errs...)
}
