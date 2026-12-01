package gateway

import (
	"context"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

func annotatedPodTemplate(annotation, value string) corev1.PodTemplateSpec {
	annotations := map[string]string{}
	if value != "" {
		annotations[annotation] = value
	}
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Annotations: annotations}}
}

// Verifies: OSG-OPWS-03.02, OSG-CORE-21.01
func TestRenderedSettingsHashReadsTheWorkload(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		workload interface{}
		want     string
		found    bool
	}{
		{
			name: "deployment recorded the settings it rendered",
			workload: &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
				Spec: appsv1.DeploymentSpec{Template: annotatedPodTemplate(helm.RenderedSettingsHashAnnotation, "recorded")}},
			want:  "recorded",
			found: true,
		},
		{
			name: "statefulset rendered before the hash existed",
			workload: &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
				Spec: appsv1.StatefulSetSpec{Template: annotatedPodTemplate(helm.RenderedSettingsHashAnnotation, "")}},
			found: false,
		},
		{
			name:     "gateway not provisioned yet",
			workload: nil,
			found:    false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fake.NewSimpleClientset()
			if deployment, ok := tc.workload.(*appsv1.Deployment); ok {
				if _, err := client.AppsV1().Deployments("tenant").Create(ctx, deployment, metav1.CreateOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			if statefulSet, ok := tc.workload.(*appsv1.StatefulSet); ok {
				if _, err := client.AppsV1().StatefulSets("tenant").Create(ctx, statefulSet, metav1.CreateOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			got, found, err := RenderedSettingsHash(ctx, client, "tenant")
			if err != nil {
				t.Fatalf("RenderedSettingsHash: %v", err)
			}
			if got != tc.want || found != tc.found {
				t.Fatalf("RenderedSettingsHash = (%q, %t), want (%q, %t)", got, found, tc.want, tc.found)
			}
		})
	}

	if _, _, err := RenderedSettingsHash(ctx, fake.NewSimpleClientset(), ""); err == nil {
		t.Fatal("an empty namespace must be an error, not a silent no-op")
	}
}

// Verifies: PLAT-PGP-08.04
func TestPolicyDefaultsHashNeedsUpdateTreatsAMissingAnnotationAsDrift(t *testing.T) {
	ctx := context.Background()
	client := fake.NewSimpleClientset(&appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
		Spec:       appsv1.DeploymentSpec{Template: annotatedPodTemplate(helm.PolicyDefaultsHashAnnotation, "stale")},
	})
	if drift, err := PolicyDefaultsHashNeedsUpdate(ctx, client, "tenant", "current"); err != nil || !drift {
		t.Fatalf("a stale defaults hash is drift, got drift=%t err=%v", drift, err)
	}
	if drift, err := PolicyDefaultsHashNeedsUpdate(ctx, client, "tenant", "stale"); err != nil || drift {
		t.Fatalf("the current defaults hash is not drift, got drift=%t err=%v", drift, err)
	}
	if drift, err := PolicyDefaultsHashNeedsUpdate(ctx, fake.NewSimpleClientset(), "tenant", "current"); err != nil || drift {
		t.Fatalf("a gateway with no workload yet is not drift, got drift=%t err=%v", drift, err)
	}
}
