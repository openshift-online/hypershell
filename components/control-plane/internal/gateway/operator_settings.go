package gateway

import (
	"context"

	"k8s.io/client-go/kubernetes"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// OperatorSettingsHashNeedsUpdate lets an administrator settings change bypass
// the gateway spec generation gate, like DestinationCATrustNeedsUpdate and
// PolicyDefaultsHashNeedsUpdate: operator settings are control-plane
// deployment configuration, so changing one never advances a gateway's
// generation. It reports whether the gateway workload's pod template was
// rendered from operator settings other than the current ones.
//
// A missing annotation is drift: the gateway was rendered before the hash
// existed, so its rendered configuration may be stale (OSG-OPWS-03.02 requires
// the next reconcile after a configuration change to converge it). A gateway
// with no workload yet is not drift; its provisioning renders the current
// settings.
func OperatorSettingsHashNeedsUpdate(ctx context.Context, client kubernetes.Interface, namespace, want string) (bool, error) {
	return podTemplateAnnotationNeedsUpdate(ctx, client, namespace, helm.OperatorSettingsHashAnnotation, want)
}
