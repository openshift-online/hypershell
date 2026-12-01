package gateway

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// PolicyDefaultsHashNeedsUpdate lets a fleet-defaults change bypass the gateway
// spec generation gate, like DestinationCATrustNeedsUpdate (PLAT-PGP-08.04): it
// reports whether the gateway workload's pod template carries a
// policy-defaults hash other than want.
func PolicyDefaultsHashNeedsUpdate(ctx context.Context, client kubernetes.Interface, namespace, want string) (bool, error) {
	template, err := gatewayPodTemplate(ctx, client, namespace)
	if err != nil {
		return false, err
	}
	if template == nil {
		// No workload yet: provisioning renders the current hash.
		return false, nil
	}
	// A missing annotation (a gateway rendered before the hash existed) is drift.
	return template.Annotations[helm.PolicyDefaultsHashAnnotation] != want, nil
}

// gatewayPodTemplate returns the gateway workload's pod template, or nil when
// the gateway has no workload yet.
func gatewayPodTemplate(ctx context.Context, client kubernetes.Interface, namespace string) (*corev1.PodTemplateSpec, error) {
	if namespace == "" {
		return nil, fmt.Errorf("gateway namespace is required for the gateway workload read")
	}
	deployment, err := client.AppsV1().Deployments(namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	if err == nil {
		return &deployment.Spec.Template, nil
	}
	if !k8serrors.IsNotFound(err) {
		return nil, fmt.Errorf("read gateway deployment: %w", err)
	}
	statefulSet, err := client.AppsV1().StatefulSets(namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	if err == nil {
		return &statefulSet.Spec.Template, nil
	}
	if k8serrors.IsNotFound(err) {
		return nil, nil
	}
	return nil, fmt.Errorf("read gateway statefulset: %w", err)
}
