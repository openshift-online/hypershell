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

// Verifies: OSG-OPWS-03.02
func TestOperatorSettingsHashNeedsUpdate(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name     string
		workload interface{}
		want     bool
	}{
		{
			name: "deployment rendered under other settings",
			workload: &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
				Spec: appsv1.DeploymentSpec{Template: annotatedPodTemplate(helm.OperatorSettingsHashAnnotation, "stale")}},
			want: true,
		},
		{
			name: "deployment rendered under the current settings",
			workload: &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
				Spec: appsv1.DeploymentSpec{Template: annotatedPodTemplate(helm.OperatorSettingsHashAnnotation, "current")}},
			want: false,
		},
		{
			name: "statefulset rendered before the hash existed",
			workload: &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
				Spec: appsv1.StatefulSetSpec{Template: annotatedPodTemplate(helm.OperatorSettingsHashAnnotation, "")}},
			want: true,
		},
		{
			name: "statefulset rendered under the current settings",
			workload: &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName, Namespace: "tenant"},
				Spec: appsv1.StatefulSetSpec{Template: annotatedPodTemplate(helm.OperatorSettingsHashAnnotation, "current")}},
			want: false,
		},
		{
			name:     "gateway not provisioned yet",
			workload: nil,
			want:     false,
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
			got, err := OperatorSettingsHashNeedsUpdate(ctx, client, "tenant", "current")
			if err != nil {
				t.Fatalf("OperatorSettingsHashNeedsUpdate: %v", err)
			}
			if got != tc.want {
				t.Fatalf("needs update = %t, want %t", got, tc.want)
			}
		})
	}

	if _, err := OperatorSettingsHashNeedsUpdate(ctx, fake.NewSimpleClientset(), "", "current"); err == nil {
		t.Fatal("an empty namespace must be an error, not a silent no-op")
	}
}
