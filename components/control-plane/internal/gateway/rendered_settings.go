package gateway

import (
	"context"

	"k8s.io/client-go/kubernetes"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// RenderedSettingsHash reads the deployment-settings hash recorded on the
// gateway workload's pod template, reporting whether the workload records one at
// all. The workload is a Deployment or a StatefulSet depending on the chart
// shape; a gateway with no workload yet records nothing because its provisioning
// renders the current settings.
//
// The caller decides what a missing record means, because only it knows the
// settings the gateway would be rendered from: a gateway that renders nothing
// deployment-owned is consistent with its old render, while one whose
// administrator settings have since changed is not.
func RenderedSettingsHash(ctx context.Context, client kubernetes.Interface, namespace string) (string, bool, error) {
	template, err := gatewayPodTemplate(ctx, client, namespace)
	if err != nil || template == nil {
		return "", false, err
	}
	recorded, found := template.Annotations[helm.RenderedSettingsHashAnnotation]
	return recorded, found, nil
}
