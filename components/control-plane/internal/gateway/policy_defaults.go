package gateway

import (
	"context"
	"fmt"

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
	return podTemplateAnnotationNeedsUpdate(ctx, client, namespace, helm.PolicyDefaultsHashAnnotation, want)
}

// podTemplateAnnotationNeedsUpdate reports whether the gateway workload's pod
// template carries the given annotation with a value other than want. The
// workload is a Deployment or a StatefulSet depending on the chart shape. A
// missing annotation (a gateway rendered before the hash existed) is drift. A
// gateway with no workload yet is not: its provisioning renders the current
// value.
func podTemplateAnnotationNeedsUpdate(ctx context.Context, client kubernetes.Interface, namespace, annotation, want string) (bool, error) {
	if namespace == "" {
		return false, fmt.Errorf("gateway namespace is required for the %s check", annotation)
	}
	deployment, err := client.AppsV1().Deployments(namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	if err == nil {
		return deployment.Spec.Template.Annotations[annotation] != want, nil
	}
	if !k8serrors.IsNotFound(err) {
		return false, fmt.Errorf("read gateway deployment: %w", err)
	}
	statefulSet, err := client.AppsV1().StatefulSets(namespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	if err == nil {
		return statefulSet.Spec.Template.Annotations[annotation] != want, nil
	}
	if k8serrors.IsNotFound(err) {
		return false, nil
	}
	return false, fmt.Errorf("read gateway statefulset: %w", err)
}
