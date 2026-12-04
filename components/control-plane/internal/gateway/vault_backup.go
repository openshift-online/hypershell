package gateway

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// VaultTenantMountExists reports whether the gateway's per-tenant KV mount
// (openshell-gw/<namespace>) exists, through the control plane's scoped
// provisioner identity. A restore checks it for a leftover before it changes
// anything (gateway-backup-restore.spec.md GTW-BKP-10 step 6).
func VaultTenantMountExists(ctx context.Context, clientset kubernetes.Interface, controlPlaneNamespace, namespace string) (bool, error) {
	c, token, err := vaultProvisionerClient(ctx, clientset, ReconcileOpts{ControlPlaneNamespace: controlPlaneNamespace})
	if err != nil {
		return false, err
	}
	defer revokeVaultToken(ctx, c, token)
	mount := VaultMountForNamespace(namespace)
	url := fmt.Sprintf("%s/v1/sys/mounts/%s", c.address, strings.Trim(mount, "/"))
	code, body, err := c.do(ctx, http.MethodGet, url, token, nil)
	if err != nil {
		return false, fmt.Errorf("read vault mount %s: %w", mount, err)
	}
	switch {
	case code >= 200 && code < 300:
		return true, nil
	case code == http.StatusNotFound:
		return false, nil
	case code == http.StatusBadRequest && strings.Contains(strings.ToLower(string(body)), "no secret engine mount"):
		// Vault answers GET sys/mounts/<path> for an absent mount with 400
		// "No secret engine mount at <path>".
		return false, nil
	default:
		return false, fmt.Errorf("read vault mount %s: HTTP %d", mount, code)
	}
}

// EnsureVaultTenantMountFor creates the gateway's per-tenant KV mount through
// the provisioner identity, for callers that have no full ReconcileOpts (the
// restore engine, GTW-BKP-11 step 2).
func EnsureVaultTenantMountFor(ctx context.Context, clientset kubernetes.Interface, controlPlaneNamespace, namespace string) error {
	return EnsureVaultTenantMount(ctx, clientset, ReconcileOpts{ControlPlaneNamespace: controlPlaneNamespace}, namespace)
}

// EnsureVaultCAConfigMap mirrors the per-cluster Vault serving CA into the
// gateway namespace as the ConfigMap provisioning also writes, so the backup
// agent can verify Vault's TLS before the gateway is provisioned (GTW-BKP-06,
// GTW-BKP-11 step 2). Provisioning later adopts the same ConfigMap.
func EnsureVaultCAConfigMap(ctx context.Context, clientset kubernetes.Interface, namespace string) error {
	caPEM, srcNamespace, srcName, err := readVaultCASource(ctx, clientset)
	if err != nil {
		return err
	}
	desired := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      VaultCATargetConfigMapName,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/name":       "openshell",
				"app.kubernetes.io/component":  "gateway",
				"app.kubernetes.io/managed-by": "hypershell-control-plane",
				"hypershell.redhat.io/managed": "true",
			},
		},
		Data: map[string]string{VaultCAKey: string(caPEM)},
	}
	for attempt := 0; attempt < 3; attempt++ {
		existing, err := clientset.CoreV1().ConfigMaps(namespace).Get(ctx, VaultCATargetConfigMapName, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			if _, err := clientset.CoreV1().ConfigMaps(namespace).Create(ctx, desired, metav1.CreateOptions{}); err != nil {
				if k8serrors.IsAlreadyExists(err) {
					continue
				}
				return fmt.Errorf("create vault CA ConfigMap %s/%s from %s/%s: %w", namespace, VaultCATargetConfigMapName, srcNamespace, srcName, err)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("get vault CA ConfigMap %s/%s: %w", namespace, VaultCATargetConfigMapName, err)
		}
		if existing.Data[VaultCAKey] == string(caPEM) {
			return nil
		}
		updated := existing.DeepCopy()
		if updated.Data == nil {
			updated.Data = map[string]string{}
		}
		updated.Data[VaultCAKey] = string(caPEM)
		if _, err := clientset.CoreV1().ConfigMaps(namespace).Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
			if k8serrors.IsConflict(err) {
				continue
			}
			return fmt.Errorf("update vault CA ConfigMap %s/%s: %w", namespace, VaultCATargetConfigMapName, err)
		}
		return nil
	}
	return fmt.Errorf("vault CA ConfigMap %s/%s kept changing; retry", namespace, VaultCATargetConfigMapName)
}

// ConsoleClientIDFor returns the console Keycloak client ID provisioning uses
// for a gateway client ID.
func ConsoleClientIDFor(gatewayClientID string) string {
	return gatewayClientID + "-console"
}

// ConsoleRedirectFor returns the console URL and OAuth redirect URI
// provisioning configures for the gateway namespace and route, or ok=false
// when no console host can be derived.
func ConsoleRedirectFor(namespace string, route RouteConfig) (consoleURL, redirectURI string, ok bool) {
	url, ok := ConsoleURLFor(NamespaceConfig{Name: namespace, Gateway: GatewayConfig{Route: route}})
	if !ok {
		return "", "", false
	}
	return url, url + "/oauth2/callback", true
}
