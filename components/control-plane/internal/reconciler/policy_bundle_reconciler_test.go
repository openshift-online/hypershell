package reconciler

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/policybundle"
)

type fakePolicyClient struct {
	pb.PlatformGatewayPolicyServiceClient
	items   []*pb.PlatformGatewayPolicy
	updates []*pb.UpdatePlatformGatewayPolicyStatusRequest
	// fail, when set, fails every status write (the request is still recorded).
	fail error
}

func (f *fakePolicyClient) ListPlatformGatewayPolicies(context.Context, *pb.ListPlatformGatewayPoliciesRequest, ...grpc.CallOption) (*pb.ListPlatformGatewayPoliciesResponse, error) {
	return &pb.ListPlatformGatewayPoliciesResponse{Items: f.items}, nil
}

// UpdatePlatformGatewayPolicyStatus records the request. Like the api-server
// (PLAT-PGP-22), the listed policies never carry the written rollout entries.
func (f *fakePolicyClient) UpdatePlatformGatewayPolicyStatus(_ context.Context, req *pb.UpdatePlatformGatewayPolicyStatusRequest, _ ...grpc.CallOption) (*pb.UpdatePlatformGatewayPolicyStatusResponse, error) {
	f.updates = append(f.updates, req)
	if f.fail != nil {
		return nil, f.fail
	}
	return &pb.UpdatePlatformGatewayPolicyStatusResponse{}, nil
}

type fakeSettingsClient struct {
	pb.PlatformPolicySettingsServiceClient
	mode     string
	defaults *pb.PlatformPolicyFleetDefaults
	refusal  string
	calls    int
}

func (f *fakeSettingsClient) GetPlatformPolicySettings(context.Context, *pb.GetPlatformPolicySettingsRequest, ...grpc.CallOption) (*pb.GetPlatformPolicySettingsResponse, error) {
	f.calls++
	return &pb.GetPlatformPolicySettingsResponse{Settings: &pb.PlatformPolicySettings{Mode: f.mode, Defaults: f.defaults, DefaultsRefusal: f.refusal}}, nil
}

// settingsDefaults is the fleet defaults block the api-server streams in
// PlatformPolicySettings.
func settingsDefaults(cpuRequest string) *pb.PlatformPolicyFleetDefaults {
	return &pb.PlatformPolicyFleetDefaults{CpuRequest: cpuRequest, CpuLimit: "2", MemoryRequest: "1Gi", MemoryLimit: "4Gi"}
}

type fakePolicyGatewayClient struct {
	pb.GatewayServiceClient
	items []*pb.Gateway
}

func (f *fakePolicyGatewayClient) ListGateways(context.Context, *pb.ListGatewaysRequest, ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
	return &pb.ListGatewaysResponse{Items: f.items}, nil
}

func newTestPolicyReconciler(t *testing.T, objects ...corev1.Pod) (*PolicyBundleReconciler, *fakePolicyClient, *fake.Clientset) {
	t.Helper()
	kube := fake.NewSimpleClientset()
	for i := range objects {
		if _, err := kube.CoreV1().Pods(objects[i].Namespace).Create(context.Background(), &objects[i], metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	policies := &fakePolicyClient{items: []*pb.PlatformGatewayPolicy{{
		Metadata:        &pb.ObjectReference{Id: "p1"},
		Name:            "cpu-max",
		EnforcementMode: policybundle.ModeEnforce,
		Cedar:           `forbid (principal, action, resource) when { context.cpuRequestMillis > 1000 };`,
		Target:          &pb.PlatformGatewayPolicyTarget{All: true},
	}}}
	settings := &fakeSettingsClient{mode: policybundle.ModeAudit, defaults: settingsDefaults("500m")}
	r := NewPolicyBundleReconciler(kube, nil, "cluster-1", &FleetDefaultsSource{settings: settings}, true, time.Minute, NewAppliedRevisions())
	r.policies = policies
	r.settings = settings
	r.gateways = &fakePolicyGatewayClient{items: []*pb.Gateway{{Metadata: &pb.ObjectReference{Id: "gw-1"}, Name: "g1", Namespace: "openshell-aaaaaaaaaaaaaaaa"}}}
	return r, policies, kube
}

// Verifies: CTRL-CORE-22.01, CTRL-CORE-22.03, PLAT-PGP-12.01
func TestPolicyReconcileWritesBundleAndAppliedStatus(t *testing.T) {
	r, policies, kube := newTestPolicyReconciler(t)
	ctx := context.Background()
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	cm, err := kube.CoreV1().ConfigMaps("openshell-aaaaaaaaaaaaaaaa").Get(ctx, policybundle.ConfigMapName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("bundle ConfigMap must be created: %v", err)
	}
	if cm.Labels[policybundle.LabelGatewayID] != "gw-1" || cm.Labels[policybundle.LabelSchemaVersion] != policybundle.SchemaVersion {
		t.Fatalf("bundle labels: %v", cm.Labels)
	}
	bundle, err := policybundle.Decode([]byte(cm.Data[policybundle.DataKey]))
	if err != nil || len(bundle.Enforced) != 1 {
		t.Fatalf("bundle content: %v %+v", err, bundle)
	}
	if got := policies.updates[0].GetGatewayStatuses()[0].GetCondition(); got != PolicyConditionPending {
		t.Fatalf("before the sidecar acknowledges, the condition must be Pending, got %s", got)
	}

	// The sidecar reports the revision: the next pass marks it Applied.
	r.applied.Set("gw-1", bundle.Revision)
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	last := policies.updates[len(policies.updates)-1].GetGatewayStatuses()[0]
	if last.GetCondition() != PolicyConditionApplied || last.GetAppliedRevision() != bundle.Revision {
		t.Fatalf("expected Applied with the revision, got %+v", last)
	}

	// An unchanged pass converges: no ConfigMap update and no status write.
	writes := len(policies.updates)
	before := cm.ResourceVersion
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	cm2, _ := kube.CoreV1().ConfigMaps("openshell-aaaaaaaaaaaaaaaa").Get(ctx, policybundle.ConfigMapName, metav1.GetOptions{})
	if len(policies.updates) != writes || cm2.ResourceVersion != before {
		t.Fatalf("an unchanged reconcile must not rewrite the bundle or status")
	}
}

// Verifies: PLAT-PGP-16.01
func TestPolicyReconcileReportsNonCompliantRunningSandboxes(t *testing.T) {
	pod := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "big-sandbox", Namespace: "openshell-aaaaaaaaaaaaaaaa-default", Labels: map[string]string{sandboxPodLabel: "x"}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "agent", Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")},
		}}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	r, policies, _ := newTestPolicyReconciler(t, pod)
	if err := r.ReconcileOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := policies.updates[0].GetGatewayStatuses()[0].GetNonCompliantSandboxes()
	if len(got) != 1 || got[0] != "big-sandbox" {
		t.Fatalf("non-compliant sandboxes = %v", got)
	}
}

// Verifies: PLAT-PGP-16.02, CTRL-CORE-22.03
func TestPolicyReconcileReportsTrueNonCompliantCountWithNameSample(t *testing.T) {
	var pods []corev1.Pod
	// Created in reverse order so the sample must come from sorting, not
	// from the list order.
	for i := 24; i >= 0; i-- {
		pods = append(pods, corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("big-sandbox-%02d", i), Namespace: "openshell-aaaaaaaaaaaaaaaa-default", Labels: map[string]string{sandboxPodLabel: "x"}},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "agent", Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("2")},
			}}}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		})
	}
	r, policies, kube := newTestPolicyReconciler(t, pods...)
	ctx := context.Background()
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	st := policies.updates[0].GetGatewayStatuses()[0]
	if st.GetNonCompliantSandboxCount() != 25 {
		t.Fatalf("non-compliant count = %d, want 25", st.GetNonCompliantSandboxCount())
	}
	names := st.GetNonCompliantSandboxes()
	if len(names) != 20 {
		t.Fatalf("non-compliant names = %d, want a sample of 20", len(names))
	}
	for i, n := range names {
		if want := fmt.Sprintf("big-sandbox-%02d", i); n != want {
			t.Fatalf("names[%d] = %q, want %q (first 20 in sorted order)", i, n, want)
		}
	}

	// A count change alone is a change of the entry: one more non-compliant
	// sandbox that sorts after the sample is written.
	writes := len(policies.updates)
	extra := pods[0].DeepCopy()
	extra.Name = "big-sandbox-99"
	extra.ResourceVersion = ""
	if _, err := kube.CoreV1().Pods(extra.Namespace).Create(ctx, extra, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != writes+1 {
		t.Fatalf("updates = %d, want %d: a count-only change must be written", len(policies.updates), writes+1)
	}
	st = policies.updates[writes].GetGatewayStatuses()[0]
	if st.GetNonCompliantSandboxCount() != 26 || len(st.GetNonCompliantSandboxes()) != 20 {
		t.Fatalf("after one more sandbox: count = %d names = %d, want 26 and 20", st.GetNonCompliantSandboxCount(), len(st.GetNonCompliantSandboxes()))
	}
}

// Verifies: PLAT-PGP-08.03, CTRL-CORE-22.04
func TestPolicyBundleUsesSettingsProvidedDefaults(t *testing.T) {
	r, policies, kube := newTestPolicyReconciler(t)
	ctx := context.Background()
	// A policy that forbids a CPU request below 600m is valid only against
	// defaults the api-server accepted at or above 600m.
	policies.items = append(policies.items, &pb.PlatformGatewayPolicy{
		Metadata:        &pb.ObjectReference{Id: "p2"},
		Name:            "min-cpu",
		EnforcementMode: policybundle.ModeEnforce,
		Cedar:           `forbid (principal, action, resource) when { context.cpuRequestMillis < 600 };`,
		Target:          &pb.PlatformGatewayPolicyTarget{All: true},
	})
	settings := r.settings.(*fakeSettingsClient)
	settings.defaults = settingsDefaults("700m")
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	bundleOf := func() policybundle.Bundle {
		cm, err := kube.CoreV1().ConfigMaps("openshell-aaaaaaaaaaaaaaaa").Get(ctx, policybundle.ConfigMapName, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		b, err := policybundle.Decode([]byte(cm.Data[policybundle.DataKey]))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if present, _ := bundleOf().Contains("min-cpu"); !present {
		t.Fatalf("with settings defaults of 700m the min-cpu policy must be published")
	}
	got, err := r.defaults.Get(ctx)
	if err != nil || got.CPURequest != "700m" || got.Normalized.CPURequestMillis != 700 {
		t.Fatalf("the source must hold the settings defaults, got %+v, %v", got, err)
	}

	// The api-server now distributes 500m: the bundle is validated against it
	// and the policy that forbids that default request is not published.
	settings.defaults = settingsDefaults("500m")
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if present, _ := bundleOf().Contains("min-cpu"); present {
		t.Fatalf("with settings defaults of 500m the min-cpu policy must not be published")
	}
}

// Verifies: CTRL-CORE-22.04, PLAT-PGP-12.02
func TestPolicyBundleWithoutSettingsDefaultsWritesNoBundle(t *testing.T) {
	r, policies, kube := newTestPolicyReconciler(t)
	ctx := context.Background()
	r.settings.(*fakeSettingsClient).defaults = nil
	err := r.ReconcileOnce(ctx)
	if !errors.Is(err, ErrNoFleetDefaults) {
		t.Fatalf("reconcile without settings defaults must fail with ErrNoFleetDefaults, got %v", err)
	}
	if _, getErr := kube.CoreV1().ConfigMaps("openshell-aaaaaaaaaaaaaaaa").Get(ctx, policybundle.ConfigMapName, metav1.GetOptions{}); getErr == nil {
		t.Fatalf("no bundle may be written without settings defaults, so the sidecar fails closed")
	}
	if len(policies.updates) != 0 {
		t.Fatalf("no status may be written without settings defaults, got %d writes", len(policies.updates))
	}
}

// sentEntries counts the rollout entries and removals sent in the updates from
// index from on.
func sentEntries(updates []*pb.UpdatePlatformGatewayPolicyStatusRequest, from int) (entries, removed int) {
	for _, u := range updates[from:] {
		entries += len(u.GetGatewayStatuses())
		removed += len(u.GetRemovedGatewayIds())
	}
	return entries, removed
}

func testGateways(n int) []*pb.Gateway {
	out := make([]*pb.Gateway, 0, n)
	for i := range n {
		out = append(out, &pb.Gateway{
			Metadata:  &pb.ObjectReference{Id: fmt.Sprintf("gw-%03d", i)},
			Name:      fmt.Sprintf("g%03d", i),
			Namespace: fmt.Sprintf("openshell-%016x", i),
		})
	}
	return out
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusUnchangedEntryIsNotResentAndChangedEntryIs(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != 1 || len(policies.updates[0].GetGatewayStatuses()) != 1 {
		t.Fatalf("the first pass must write the entry once, got %v", policies.updates)
	}
	// The listed policy carries no rollout entries (PLAT-PGP-22), so only the
	// record of the written entry keeps the next passes from resending it.
	for range 3 {
		if err := r.ReconcileOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(policies.updates) != 1 {
		t.Fatalf("an unchanged entry must not be sent again, got %d writes", len(policies.updates))
	}

	// The sidecar applies the revision: only the changed entry is sent.
	r.applied.Set("gw-1", policies.updates[0].GetGatewayStatuses()[0].GetRevision())
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != 2 || policies.updates[1].GetGatewayStatuses()[0].GetCondition() != PolicyConditionApplied {
		t.Fatalf("a changed entry must be sent, got %v", policies.updates)
	}
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusIgnoresObservedTimeWhenComparing(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	tick := time.Unix(1000, 0)
	r.now = func() time.Time { tick = tick.Add(time.Minute); return tick }
	for range 2 {
		if err := r.ReconcileOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(policies.updates) != 1 {
		t.Fatalf("a new observed time alone must not resend the entry, got %d writes", len(policies.updates))
	}
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusSplitsWritesIntoBatchesOfAtMost100(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	r.gateways = &fakePolicyGatewayClient{items: testGateways(250)}
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != 3 {
		t.Fatalf("250 entries must go out in 3 requests, got %d", len(policies.updates))
	}
	seen := map[string]bool{}
	for _, u := range policies.updates {
		if n := len(u.GetGatewayStatuses()) + len(u.GetRemovedGatewayIds()); n > statusBatchSize {
			t.Fatalf("a request carries %d entries, more than %d", n, statusBatchSize)
		}
		for _, g := range u.GetGatewayStatuses() {
			if seen[g.GetGatewayId()] {
				t.Fatalf("entry for %s sent twice", g.GetGatewayId())
			}
			seen[g.GetGatewayId()] = true
		}
	}
	if len(seen) != 250 {
		t.Fatalf("every managed gateway's entry must be sent once, got %d", len(seen))
	}
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != 3 {
		t.Fatalf("an unchanged pass must send nothing, got %d writes", len(policies.updates))
	}
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusRestartSendsEveryEntryOnce(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	r.gateways = &fakePolicyGatewayClient{items: testGateways(3)}
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// A restarted control plane has no record of the written entries.
	restarted := NewPolicyBundleReconciler(r.kube, nil, "cluster-1", r.defaults, true, time.Minute, NewAppliedRevisions())
	restarted.policies, restarted.settings, restarted.gateways = r.policies, r.settings, r.gateways
	from := len(policies.updates)
	for range 2 {
		if err := restarted.ReconcileOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if entries, _ := sentEntries(policies.updates, from); entries != 3 {
		t.Fatalf("after a restart every entry must be sent exactly once, got %d", entries)
	}
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusFailedWriteIsRetried(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	policies.fail = errors.New("unavailable")
	if err := r.ReconcileOnce(ctx); err == nil {
		t.Fatal("a failed status write must be reported")
	}
	policies.fail = nil
	from := len(policies.updates)
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, _ := sentEntries(policies.updates, from); entries != 1 {
		t.Fatalf("an entry whose write failed must be sent on the next pass, got %d", entries)
	}
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusUntargetedAndUnmanagedGateways(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	gws := testGateways(2)
	r.gateways = &fakePolicyGatewayClient{items: gws}
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}

	// The policy stops targeting gw-001, which this cluster still manages: its
	// entry is removed once and never again.
	policies.items[0].Target = &pb.PlatformGatewayPolicyTarget{All: true, Exclude: []string{"gw-001"}}
	from := len(policies.updates)
	for range 2 {
		if err := r.ReconcileOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	entries, removed := sentEntries(policies.updates, from)
	if removed != 1 || policies.updates[from].GetRemovedGatewayIds()[0] != "gw-001" {
		t.Fatalf("the untargeted gateway's entry must be removed once, got %v", policies.updates[from:])
	}
	if entries != 0 {
		t.Fatalf("the unchanged entry of gw-000 must not be resent, got %d", entries)
	}

	// gw-000 is deleted (or moves to another cluster): nothing is sent, the
	// api-server removes its entries, and its record is forgotten.
	r.gateways = &fakePolicyGatewayClient{}
	from = len(policies.updates)
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != from {
		t.Fatalf("an unmanaged gateway must get no write, got %v", policies.updates[from:])
	}
	if len(r.written.entries) != 0 {
		t.Fatalf("the record of unmanaged gateways must be forgotten, got %v", r.written.entries)
	}

	// The gateway returns: its entry is written again.
	r.gateways = &fakePolicyGatewayClient{items: gws[:1]}
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, _ := sentEntries(policies.updates, from); entries != 1 {
		t.Fatalf("a forgotten entry must be written again, got %d", entries)
	}
}

// Verifies: CTRL-CORE-22.03
func TestPolicyStatusForgetsDeletedPolicies(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	saved := policies.items
	policies.items = nil
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(r.written.entries) != 0 {
		t.Fatalf("a deleted policy's record must be forgotten, got %v", r.written.entries)
	}
	policies.items = saved
	from := len(policies.updates)
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, _ := sentEntries(policies.updates, from); entries != 1 {
		t.Fatalf("a recreated policy's entry must be written, got %d", entries)
	}
}

// Verifies: CTRL-CORE-22.03, PLAT-PGP-22.04
func TestPolicyStatusResendsEntriesAfterPolicyChange(t *testing.T) {
	r, policies, _ := newTestPolicyReconciler(t)
	ctx := context.Background()
	policies.items[0].Metadata.UpdatedAt = timestamppb.New(time.Unix(1000, 0))
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// Between two passes the policy excludes gw-1 and then selects it again:
	// the api-server deleted the entry on the first target change, so the
	// unchanged entry must be written again once the policy record changed.
	policies.items[0].Metadata.UpdatedAt = timestamppb.New(time.Unix(2000, 0))
	from := len(policies.updates)
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, _ := sentEntries(policies.updates, from); entries != 1 {
		t.Fatalf("a changed policy's entries must be resent, got %d", entries)
	}
	from = len(policies.updates)
	if err := r.ReconcileOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(policies.updates) != from {
		t.Fatalf("an unchanged policy's entries must not be resent, got %d writes", len(policies.updates)-from)
	}
}
