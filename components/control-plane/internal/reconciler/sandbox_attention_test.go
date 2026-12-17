package reconciler

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Verifies: OBS-SBXA-05
func TestSandboxAttentionReconcileOnce(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	instance := "hypershell-system"

	managedNS := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "openshell-orphan",
			Labels: map[string]string{
				gateway.ManagedLabel:   gateway.ManagedLabelValue,
				gateway.ManagedByLabel: gateway.ManagedByValue,
				gateway.InstanceLabel:  instance,
			},
		},
	}
	liveNS := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "openshell-live",
			Labels: map[string]string{
				gateway.ManagedLabel:   gateway.ManagedLabelValue,
				gateway.ManagedByLabel: gateway.ManagedByValue,
				gateway.InstanceLabel:  instance,
			},
		},
	}

	orphanPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "orphan-sb",
			Namespace:         "openshell-orphan",
			CreationTimestamp: metav1.NewTime(now.Add(-2 * time.Hour)),
			Labels:            map[string]string{gateway.SandboxPodSelector: "h1"},
			OwnerReferences: []metav1.OwnerReference{{
				Kind: "Sandbox",
				Name: "orphan-sb",
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	idlePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "idle-sb",
			Namespace:         "openshell-live",
			CreationTimestamp: metav1.NewTime(now.Add(-30 * time.Hour)),
			Labels:            map[string]string{gateway.SandboxPodSelector: "h2"},
			OwnerReferences: []metav1.OwnerReference{{
				Kind: "Sandbox",
				Name: "idle-sb",
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	succeededPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "done-sb",
			Namespace: "openshell-orphan",
			Labels:    map[string]string{gateway.SandboxPodSelector: "h3"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodSucceeded},
	}

	orphanSandbox := &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{
			"name":              "orphan-sb",
			"namespace":         "openshell-orphan",
			"creationTimestamp": now.Add(-2 * time.Hour).Format(time.RFC3339),
		},
		"spec": map[string]interface{}{
			"lifecycle": map[string]interface{}{
				"shutdownTime": now.Add(6 * time.Hour).Format(time.RFC3339),
			},
		},
	}}
	idleSandbox := &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{
			"name":              "idle-sb",
			"namespace":         "openshell-live",
			"creationTimestamp": now.Add(-30 * time.Hour).Format(time.RFC3339),
		},
	}}

	var gotCounts gateway.AttentionCounts
	r := &SandboxAttentionReconciler{
		interval:  time.Minute,
		clusterID: "cluster-a",
		instance:  instance,
		now:       func() time.Time { return now },
		liveNamespaces: func(ctx context.Context) (map[string]struct{}, error) {
			return map[string]struct{}{"openshell-live": {}}, nil
		},
		listNamespaces: func(ctx context.Context) ([]*corev1.Namespace, error) {
			return []*corev1.Namespace{managedNS, liveNS}, nil
		},
		listPods: func(ctx context.Context) ([]*corev1.Pod, error) {
			return []*corev1.Pod{orphanPod, idlePod, succeededPod}, nil
		},
		listSandboxes: func(ctx context.Context) ([]*unstructured.Unstructured, error) {
			return []*unstructured.Unstructured{orphanSandbox, idleSandbox}, nil
		},
		publish: func(ctx context.Context, counts gateway.AttentionCounts) {
			gotCounts = counts
		},
	}

	r.reconcileOnce(context.Background())

	want := gateway.AttentionCounts{Orphaned: 1, Expiring: 1, Idle: 1}
	if gotCounts != want {
		t.Fatalf("counts = %+v, want %+v", gotCounts, want)
	}
}

// Verifies: OBS-SBXA-05
func TestSandboxAttentionReconcileOnceDegradesWhenSandboxCRsFail(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	instance := "hypershell-system"

	managedNS := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "openshell-orphan",
			Labels: map[string]string{
				gateway.ManagedLabel:   gateway.ManagedLabelValue,
				gateway.ManagedByLabel: gateway.ManagedByValue,
				gateway.InstanceLabel:  instance,
			},
		},
	}
	liveNS := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "openshell-live",
			Labels: map[string]string{
				gateway.ManagedLabel:   gateway.ManagedLabelValue,
				gateway.ManagedByLabel: gateway.ManagedByValue,
				gateway.InstanceLabel:  instance,
			},
		},
	}
	orphanPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "orphan-sb",
			Namespace:         "openshell-orphan",
			CreationTimestamp: metav1.NewTime(now.Add(-2 * time.Hour)),
			Labels:            map[string]string{gateway.SandboxPodSelector: "h1"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	// Live-namespace pod older than IdleNeverUsedAge: without OBS-SBXA-05 zeroing,
	// ClassifyAttentionCounts would count this as idle from pod CreationTime.
	wouldBeIdlePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "would-be-idle-sb",
			Namespace:         "openshell-live",
			CreationTimestamp: metav1.NewTime(now.Add(-30 * time.Hour)),
			Labels:            map[string]string{gateway.SandboxPodSelector: "h2"},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}

	var gotCounts gateway.AttentionCounts
	published := false
	readinessUnavailable := false
	r := &SandboxAttentionReconciler{
		interval:  time.Minute,
		clusterID: "cluster-a",
		instance:  instance,
		now:       func() time.Time { return now },
		liveNamespaces: func(ctx context.Context) (map[string]struct{}, error) {
			return map[string]struct{}{"openshell-live": {}}, nil
		},
		listNamespaces: func(ctx context.Context) ([]*corev1.Namespace, error) {
			return []*corev1.Namespace{managedNS, liveNS}, nil
		},
		listPods: func(ctx context.Context) ([]*corev1.Pod, error) {
			return []*corev1.Pod{orphanPod, wouldBeIdlePod}, nil
		},
		listSandboxes: func(ctx context.Context) ([]*unstructured.Unstructured, error) {
			return nil, context.DeadlineExceeded
		},
		publish: func(ctx context.Context, counts gateway.AttentionCounts) {
			published = true
			gotCounts = counts
		},
		publishReadinessUnavailable: func(context.Context) {
			readinessUnavailable = true
		},
	}

	r.reconcileOnce(context.Background())

	if !published {
		t.Fatal("expected publish despite Sandbox CR list failure")
	}
	if !readinessUnavailable {
		t.Fatal("expected readiness source to be marked unavailable after Sandbox CR list failure")
	}
	want := gateway.AttentionCounts{Orphaned: 1, Expiring: 0, Idle: 0}
	if gotCounts != want {
		t.Fatalf("counts = %+v, want %+v (expiring/idle must stay zero without CRs)", gotCounts, want)
	}
}

func TestSandboxAttentionCertificateFailureClearsSourceAvailability(t *testing.T) {
	instance := "hypershell-system"
	managedNS := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name: "openshell-one",
		Labels: map[string]string{
			gateway.ManagedLabel:   gateway.ManagedLabelValue,
			gateway.ManagedByLabel: gateway.ManagedByValue,
			gateway.InstanceLabel:  instance,
		},
	}}
	fail := false
	availablePublications := 0
	unavailablePublications := 0
	r := &SandboxAttentionReconciler{
		clusterID: "cluster-a",
		instance:  instance,
		now:       time.Now,
		listNamespaces: func(context.Context) ([]*corev1.Namespace, error) {
			return []*corev1.Namespace{managedNS}, nil
		},
		listPods:      func(context.Context) ([]*corev1.Pod, error) { return nil, nil },
		listSandboxes: func(context.Context) ([]*unstructured.Unstructured, error) { return nil, nil },
		listCertificates: func(context.Context, map[string]struct{}) ([][]byte, error) {
			if fail {
				return nil, context.DeadlineExceeded
			}
			return [][]byte{[]byte("not a certificate")}, nil
		},
		publishCertificates: func(context.Context, certificateHealth) {
			availablePublications++
		},
		publishCertificatesUnavailable: func(context.Context) {
			unavailablePublications++
		},
		liveNamespaces: func(context.Context) (map[string]struct{}, error) {
			return map[string]struct{}{}, nil
		},
		publish: func(context.Context, gateway.AttentionCounts) {},
	}

	r.reconcileOnce(context.Background())
	fail = true
	r.reconcileOnce(context.Background())

	if availablePublications != 1 || unavailablePublications != 1 {
		t.Fatalf("certificate publications = available %d, unavailable %d; want 1 then 1", availablePublications, unavailablePublications)
	}
}

// Verifies: OBS-SBXA-06.04
func TestSandboxAttentionReconcileOnceZerosOnHardFailure(t *testing.T) {
	var gotCounts gateway.AttentionCounts
	published := false
	readinessUnavailable := false
	certificatesUnavailable := false
	r := &SandboxAttentionReconciler{
		interval:  time.Minute,
		clusterID: "cluster-a",
		instance:  "hypershell-system",
		now:       time.Now,
		listNamespaces: func(ctx context.Context) ([]*corev1.Namespace, error) {
			return nil, context.DeadlineExceeded
		},
		liveNamespaces: func(ctx context.Context) (map[string]struct{}, error) {
			return nil, context.DeadlineExceeded
		},
		publish: func(ctx context.Context, counts gateway.AttentionCounts) {
			published = true
			gotCounts = counts
		},
		publishReadinessUnavailable: func(context.Context) {
			readinessUnavailable = true
		},
		publishCertificatesUnavailable: func(context.Context) {
			certificatesUnavailable = true
		},
	}

	r.reconcileOnce(context.Background())

	if !published {
		t.Fatal("expected zero publish on hard failure so gauges are not sticky")
	}
	if gotCounts != (gateway.AttentionCounts{}) {
		t.Fatalf("counts = %+v, want zeros", gotCounts)
	}
	if !readinessUnavailable || !certificatesUnavailable {
		t.Fatalf("source availability = readiness %t, certificates %t; want both unavailable", readinessUnavailable, certificatesUnavailable)
	}
}

func TestSandboxAttentionReconcilerRecordsUsageMetrics(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	instance := "hypershell-system"
	managedNS := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "openshell-live",
			Labels: map[string]string{
				gateway.ManagedLabel:   gateway.ManagedLabelValue,
				gateway.ManagedByLabel: gateway.ManagedByValue,
				gateway.InstanceLabel:  instance,
			},
		},
	}
	emptyNS := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: "openshell-empty",
			Labels: map[string]string{
				gateway.ManagedLabel:   gateway.ManagedLabelValue,
				gateway.ManagedByLabel: gateway.ManagedByValue,
				gateway.InstanceLabel:  instance,
			},
		},
	}
	created := now.Add(-3 * time.Hour)
	activePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "sb-1-pod",
			Namespace:         "openshell-live",
			CreationTimestamp: metav1.NewTime(now.Add(-time.Hour)),
			Labels:            map[string]string{gateway.SandboxPodSelector: "h1"},
			OwnerReferences: []metav1.OwnerReference{{
				Kind: "Sandbox",
				Name: "sb-1",
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	completedPod := activePod.DeepCopy()
	completedPod.Status.Phase = corev1.PodSucceeded
	sandbox := &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{
			"name":              "sb-1",
			"namespace":         "openshell-live",
			"creationTimestamp": created.Format(time.RFC3339),
		},
	}}

	var gotTotals []map[string]int
	var gotLifetimes []time.Duration
	r := &SandboxAttentionReconciler{
		interval:  time.Minute,
		clusterID: "cluster-a",
		instance:  instance,
		now:       func() time.Time { return now },
		liveNamespaces: func(ctx context.Context) (map[string]struct{}, error) {
			return map[string]struct{}{"openshell-live": {}}, nil
		},
		listNamespaces: func(ctx context.Context) ([]*corev1.Namespace, error) {
			return []*corev1.Namespace{managedNS, emptyNS}, nil
		},
		listPods: func(ctx context.Context) ([]*corev1.Pod, error) {
			return []*corev1.Pod{activePod}, nil
		},
		listSandboxes: func(ctx context.Context) ([]*unstructured.Unstructured, error) {
			return []*unstructured.Unstructured{sandbox}, nil
		},
		publish: func(ctx context.Context, counts gateway.AttentionCounts) {},
		publishUsage: func(ctx context.Context, counts map[string]int) {
			copied := make(map[string]int, len(counts))
			for namespace, count := range counts {
				copied[namespace] = count
			}
			gotTotals = append(gotTotals, copied)
		},
		recordLifetime: func(ctx context.Context, namespace string, lifetime time.Duration) {
			if namespace != "openshell-live" {
				t.Errorf("lifetime namespace = %q, want openshell-live", namespace)
			}
			gotLifetimes = append(gotLifetimes, lifetime)
		},
	}

	r.reconcileOnce(context.Background())
	if len(gotLifetimes) != 0 {
		t.Fatalf("initial lifetimes = %v, want none", gotLifetimes)
	}
	r.listPods = func(ctx context.Context) ([]*corev1.Pod, error) {
		return []*corev1.Pod{completedPod}, nil
	}
	r.reconcileOnce(context.Background())

	wantTotals := map[string]int{"openshell-live": 1, "openshell-empty": 0}
	if len(gotTotals) != 2 {
		t.Fatalf("total exports = %d, want 2", len(gotTotals))
	}
	for i, totals := range gotTotals {
		if !reflect.DeepEqual(totals, wantTotals) {
			t.Fatalf("total export %d = %#v, want %#v", i, totals, wantTotals)
		}
	}
	if len(gotLifetimes) != 1 || gotLifetimes[0] != 3*time.Hour {
		t.Fatalf("lifetimes = %v, want one 3h lifetime", gotLifetimes)
	}
}

func TestRecordUsageClearsDepartedNamespaceSeries(t *testing.T) {
	var publications []map[string]int
	r := &SandboxAttentionReconciler{
		now: time.Now,
		publishUsage: func(_ context.Context, counts map[string]int) {
			copy := make(map[string]int, len(counts))
			for namespace, count := range counts {
				copy[namespace] = count
			}
			publications = append(publications, copy)
		},
	}
	liveNS := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "openshell-live", Labels: gateway.ManagedNamespaceLabels("hypershell-system")}}
	r.recordUsage(context.Background(), gateway.NewSandboxOwnership([]*corev1.Namespace{liveNS}, "hypershell-system"), nil, nil, false)
	r.recordUsage(context.Background(), gateway.NewSandboxOwnership(nil, "hypershell-system"), nil, nil, false)

	if len(publications) != 2 {
		t.Fatalf("publications = %d, want 2", len(publications))
	}
	if got := publications[1]["openshell-live"]; got != 0 {
		t.Fatalf("departed namespace total = %d, want 0", got)
	}
}

// readySandbox builds a Sandbox custom resource whose Ready condition is true
// for its current generation.
func readySandbox(name, namespace string, created time.Time) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]interface{}{
		"metadata": map[string]interface{}{
			"name":              name,
			"namespace":         namespace,
			"generation":        int64(1),
			"creationTimestamp": created.Format(time.RFC3339),
		},
		"status": map[string]interface{}{
			"lastActivityTime": created.Format(time.RFC3339),
			"conditions": []interface{}{map[string]interface{}{
				"type": "Ready", "status": "True", "observedGeneration": int64(1),
			}},
		},
	}}
}

// runningSandboxPod builds the Running pod of a Sandbox custom resource.
func runningSandboxPod(name, namespace string, created time.Time) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:              name,
			Namespace:         namespace,
			CreationTimestamp: metav1.NewTime(created),
			Labels:            map[string]string{gateway.SandboxPodSelector: name},
			OwnerReferences:   []metav1.OwnerReference{{Kind: "Sandbox", Name: name}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

// sandboxPopulationResult holds every sandbox metric a reconciler exported.
type sandboxPopulationResult struct {
	totals    map[string]int
	ready     int
	attention gateway.AttentionCounts
	lifetimes map[string]time.Duration
}

// newSandboxPopulationReconciler wires a reconciler to fixed cluster state and
// records every sandbox metric it exports in result.
func newSandboxPopulationReconciler(
	now time.Time,
	instance string,
	namespaces []*corev1.Namespace,
	live map[string]struct{},
	pods []*corev1.Pod,
	sandboxes []*unstructured.Unstructured,
	result *sandboxPopulationResult,
) *SandboxAttentionReconciler {
	return &SandboxAttentionReconciler{
		interval:  time.Minute,
		clusterID: "cluster-a",
		instance:  instance,
		now:       func() time.Time { return now },
		liveNamespaces: func(context.Context) (map[string]struct{}, error) {
			return live, nil
		},
		listNamespaces: func(context.Context) ([]*corev1.Namespace, error) {
			return namespaces, nil
		},
		listPods: func(context.Context) ([]*corev1.Pod, error) {
			return pods, nil
		},
		listSandboxes: func(context.Context) ([]*unstructured.Unstructured, error) {
			return sandboxes, nil
		},
		publish: func(_ context.Context, counts gateway.AttentionCounts) {
			result.attention = counts
		},
		publishUsage: func(_ context.Context, counts map[string]int) {
			result.totals = make(map[string]int, len(counts))
			for namespace, count := range counts {
				result.totals[namespace] = count
			}
		},
		publishReadiness: func(_ context.Context, ready int) {
			result.ready = ready
		},
		recordLifetime: func(_ context.Context, gatewayNamespace string, lifetime time.Duration) {
			if result.lifetimes == nil {
				result.lifetimes = make(map[string]time.Duration)
			}
			result.lifetimes[gatewayNamespace] += lifetime
		},
	}
}

// Verifies: OBS-CPL-13.01, OBS-CPL-13.03, OSG-SBX-08.04, OBS-SBXA-01.03, OBS-SBXA-01.04, OBS-SBXA-05
func TestSandboxAttentionReconcilerAttributesWorkspaceNamespaces(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	instance := "hypershell-system"
	created := now.Add(-30 * time.Minute)
	managed := gateway.ManagedNamespaceLabels(instance)
	namespaces := []*corev1.Namespace{
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-ef4a6f126afad10a", Labels: managed}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-e51b8e35dd7241ce", Labels: managed}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-e51b8e35dd7241ce-default"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-e51b8e35dd7241ce-team"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-48016ed2d57dc5ac", Labels: gateway.ManagedNamespaceLabels("other-instance")}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-48016ed2d57dc5ac-default"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-0123456789abcdef-default"}},
	}
	live := map[string]struct{}{
		"openshell-ef4a6f126afad10a": {},
		"openshell-e51b8e35dd7241ce": {},
	}
	placements := []struct{ name, namespace string }{
		{"s1", "openshell-ef4a6f126afad10a"},
		{"s2", "openshell-ef4a6f126afad10a"},
		{"s3", "openshell-ef4a6f126afad10a"},
		{"d1", "openshell-e51b8e35dd7241ce-default"},
		{"d2", "openshell-e51b8e35dd7241ce-default"},
		{"t1", "openshell-e51b8e35dd7241ce-team"},
		{"f1", "openshell-48016ed2d57dc5ac-default"}, // another instance's workspace
		{"o1", "openshell-0123456789abcdef-default"}, // orphaned workspace namespace
		{"o2", "openshell-0123456789abcdef-default"},
	}
	var pods []*corev1.Pod
	var sandboxes []*unstructured.Unstructured
	for _, p := range placements {
		pods = append(pods, runningSandboxPod(p.name, p.namespace, created))
		sandboxes = append(sandboxes, readySandbox(p.name, p.namespace, created))
	}

	var result sandboxPopulationResult
	r := newSandboxPopulationReconciler(now, instance, namespaces, live, pods, sandboxes, &result)
	r.reconcileOnce(context.Background())

	wantTotals := map[string]int{
		"openshell-ef4a6f126afad10a": 3,
		"openshell-e51b8e35dd7241ce": 3,
	}
	if !reflect.DeepEqual(result.totals, wantTotals) {
		t.Fatalf("gateway.sandbox.total = %#v, want %#v (one series per managed gateway namespace, none per workspace namespace)", result.totals, wantTotals)
	}
	if result.ready != 6 {
		t.Fatalf("gateway.sandbox.ready = %d, want 6", result.ready)
	}
	if want := (gateway.AttentionCounts{Orphaned: 2}); result.attention != want {
		t.Fatalf("attention counts = %+v, want %+v (workspace sandboxes of a live gateway are not orphaned)", result.attention, want)
	}

	// Every sandbox leaves the active set: lifetimes are attributed to the
	// owning gateway namespace, and orphaned or foreign workspace sandboxes
	// record none.
	r.listPods = func(context.Context) ([]*corev1.Pod, error) { return nil, nil }
	r.reconcileOnce(context.Background())
	wantLifetimes := map[string]time.Duration{
		"openshell-ef4a6f126afad10a": 3 * 30 * time.Minute,
		"openshell-e51b8e35dd7241ce": 3 * 30 * time.Minute,
	}
	if !reflect.DeepEqual(result.lifetimes, wantLifetimes) {
		t.Fatalf("gateway.sandbox.lifetime observations = %v, want %v", result.lifetimes, wantLifetimes)
	}
}

// Verifies: OBS-CPL-13.02
func TestSandboxAttentionReconcilerManagedGatewayWithOneReadySandbox(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	instance := "hypershell-system"
	created := now.Add(-10 * time.Minute)
	namespaces := []*corev1.Namespace{
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-e51b8e35dd7241ce", Labels: gateway.ManagedNamespaceLabels(instance)}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-e51b8e35dd7241ce-default"}},
	}
	live := map[string]struct{}{"openshell-e51b8e35dd7241ce": {}}
	pods := []*corev1.Pod{runningSandboxPod("sb-1", "openshell-e51b8e35dd7241ce-default", created)}
	sandboxes := []*unstructured.Unstructured{readySandbox("sb-1", "openshell-e51b8e35dd7241ce-default", created)}

	var result sandboxPopulationResult
	newSandboxPopulationReconciler(now, instance, namespaces, live, pods, sandboxes, &result).reconcileOnce(context.Background())

	if want := map[string]int{"openshell-e51b8e35dd7241ce": 1}; !reflect.DeepEqual(result.totals, want) {
		t.Fatalf("gateway.sandbox.total = %#v, want %#v", result.totals, want)
	}
	if result.ready != 1 {
		t.Fatalf("gateway.sandbox.ready = %d, want 1", result.ready)
	}
	if result.attention != (gateway.AttentionCounts{}) {
		t.Fatalf("attention counts = %+v, want none", result.attention)
	}
}

// Verifies: OBS-CPL-13.03, OBS-SBXA-01.04
func TestSandboxAttentionReconcilerOrphanedWorkspaceNamespace(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	instance := "hypershell-system"
	created := now.Add(-10 * time.Minute)
	namespaces := []*corev1.Namespace{
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-ef4a6f126afad10a", Labels: gateway.ManagedNamespaceLabels(instance)}},
		{ObjectMeta: metav1.ObjectMeta{Name: "openshell-0123456789abcdef-default"}},
	}
	live := map[string]struct{}{"openshell-ef4a6f126afad10a": {}}
	pods := []*corev1.Pod{
		runningSandboxPod("o1", "openshell-0123456789abcdef-default", created),
		runningSandboxPod("o2", "openshell-0123456789abcdef-default", created),
	}
	sandboxes := []*unstructured.Unstructured{
		readySandbox("o1", "openshell-0123456789abcdef-default", created),
		readySandbox("o2", "openshell-0123456789abcdef-default", created),
	}

	var result sandboxPopulationResult
	newSandboxPopulationReconciler(now, instance, namespaces, live, pods, sandboxes, &result).reconcileOnce(context.Background())

	if want := map[string]int{"openshell-ef4a6f126afad10a": 0}; !reflect.DeepEqual(result.totals, want) {
		t.Fatalf("gateway.sandbox.total = %#v, want %#v", result.totals, want)
	}
	if result.ready != 0 {
		t.Fatalf("gateway.sandbox.ready = %d, want 0", result.ready)
	}
	if result.attention.Orphaned != 2 {
		t.Fatalf("gateway.sandbox.orphaned = %d, want 2", result.attention.Orphaned)
	}
}
