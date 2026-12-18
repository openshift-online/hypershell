package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/apps"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/servicerouting"
)

var (
	exposureGatewayDigest = "sha256:" + strings.Repeat("a", 64)
	exposureSupDigest     = "sha256:" + strings.Repeat("b", 64)
	exposureRuntimeDigest = "sha256:" + strings.Repeat("c", 64)
)

// fakeExposureHelm is a deployed release that a configuration-only upgrade
// changes, as Helm would: the values are stored and the revision bumps.
type fakeExposureHelm struct {
	release   *helm.DeployedRelease
	readErr   error
	upgrades  []map[string]interface{}
	decisions []routingDecision
}

func (f *fakeExposureHelm) GetDeployedRelease(context.Context, string) (*helm.DeployedRelease, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	snapshot := *f.release
	return &snapshot, nil
}

func (f *fakeExposureHelm) ChartMetadata(context.Context) (string, string, error) {
	return "openshell-gateway", "0.1.12", nil
}

func (f *fakeExposureHelm) Upgrade(_ context.Context, _ string, values map[string]interface{}) error {
	f.upgrades = append(f.upgrades, values)
	f.release.Values = values
	f.release.Revision++
	return nil
}

func (f *fakeExposureHelm) SetServiceRoutingDecision(namespace string, render bool) {
	f.decisions = append(f.decisions, routingDecision{namespace, render})
}

func (f *fakeExposureHelm) ClearServiceRoutingDecision(string) {}

// olderManagedRelease is a managed gateway deployed before service exposure
// by an older controller: chart 0.1.12 (routing off by default), every image
// pinned by digest, no service listener.
func olderManagedRelease() *helm.DeployedRelease {
	values := map[string]interface{}{
		"gateway": map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/gateway", "tag": "v0.1.12"}},
		"server":  map[string]interface{}{"drivers": map[string]interface{}{"kubernetes": map[string]interface{}{"workspaceMode": "managed"}}},
	}
	return &helm.DeployedRelease{
		Name: helm.ReleaseName, Namespace: rolloutNamespace, Chart: "openshell-gateway", ChartVersion: "0.1.12", Revision: 4, Status: "deployed",
		Values: values,
		Computed: map[string]interface{}{
			"gateway":        map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/gateway", "digest": exposureGatewayDigest}},
			"supervisor":     map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/supervisor", "digest": exposureSupDigest}},
			"sandboxRuntime": map[string]interface{}{"image": map[string]interface{}{"repository": "quay.io/openshell/runtime", "digest": exposureRuntimeDigest}},
		},
	}
}

func writeAppsConfig(t *testing.T, doc string) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "apps.json")
	if err := os.WriteFile(config, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(appsConfigEnv, config)
}

const configuredIngress = `{"Domain":"apps.example.test","GatewayName":"openshift-default","TLSEnforcementApproval":"SUPPORTEX-1","ProxyImage":"proxy:1"}`

// exposureReconciler is a converged managed gateway reconciler whose gateway
// pod runs runningDigest.
func exposureReconciler(t *testing.T, h *fakeExposureHelm, runningDigest string) (*GatewayReconciler, *applyRecordingGatewayClient) {
	t.Helper()
	t.Cleanup(func() { apps.ForgetActivation(rolloutNamespace) })
	r, client := newRolloutReconciler(t, "gw-activate", hashOf(t, "700m"), "700m")
	r.serviceRoutingHelmOverride = h
	r.exposureCompatibilityOverride = func(context.Context, string) (servicerouting.Compatibility, error) {
		return servicerouting.Compatibility{Known: true, WatchServiceRoutes: true, SupervisorAppListener: true}, nil
	}
	ctx := context.Background()
	kube := r.policyKubeOverride
	dep, err := kube.AppsV1().Deployments(rolloutNamespace).Get(ctx, helm.ReleaseName, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dep.Spec.Selector = &metav1.LabelSelector{MatchLabels: map[string]string{"app": "openshell-gateway"}}
	if _, err := kube.AppsV1().Deployments(rolloutNamespace).Update(ctx, dep, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "openshell-gateway-0", Namespace: rolloutNamespace, Labels: map[string]string{"app": "openshell-gateway"}},
		Status:     corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "openshell-gateway", ImageID: "quay.io/openshell/gateway@" + runningDigest}}},
	}
	if _, err := kube.CoreV1().Pods(rolloutNamespace).Create(ctx, pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	return r, client
}

func exposureReports(client *applyRecordingGatewayClient) []string {
	var out []string
	for _, rep := range client.routingReports {
		if rep.GetExposureState() != "" {
			out = append(out, rep.GetExposureState()+"/"+rep.GetExposureReason())
		}
	}
	return out
}

// Verifies: OSG-SVCX-04.01, OSG-SVCX-03.01
func TestAbsentChoiceGatewayActivatesThroughTheProof(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	h := &fakeExposureHelm{release: olderManagedRelease()}
	r, client := exposureReconciler(t, h, exposureGatewayDigest)
	event := runningGatewayEvent("gw-activate")
	mode, disabled := managedWorkspaceMode, servicerouting.RecordDisabled
	event.Resource.WorkspaceMode = &mode
	event.Resource.GatewayServiceRouting = &disabled
	event.Resource.ServiceDiscoveryEnabled = nil
	if err := r.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("activation started full provisioning or wrote the gateway (%d writes)", client.updates)
	}
	if len(h.upgrades) != 1 {
		t.Fatalf("upgrades %d, want one configuration-only upgrade", len(h.upgrades))
	}
	applied := h.upgrades[0]
	if got, _ := helm.LookupValue(applied, "gatewayConfig", "openshell.supervisor.app_listener", "base_url"); got != "https://apps.example.test" {
		t.Fatalf("listener base_url %v", got)
	}
	if got, _ := helm.LookupValue(applied, "gateway", "image", "tag"); got != "v0.1.12" {
		t.Fatalf("deployed gateway image changed: %v", got)
	}
	if got := helm.EffectiveGatewayServiceRouting(h.release); got != helm.RoutingOff {
		t.Fatalf("routing %v after activation, want off", got)
	}
	if len(h.decisions) != 1 || h.decisions[0].render {
		t.Fatalf("routing decisions %v, want one false", h.decisions)
	}
	if got := exposureReports(client); len(got) != 1 || got[0] != "enabling/application_routes_pending" {
		t.Fatalf("exposure reports %v", got)
	}
	if a, ok := apps.ActivationOf(rolloutNamespace); !ok || a.State != servicerouting.ExposureEnabled {
		t.Fatalf("activation %+v %v, want enabled", a, ok)
	}
	// A resync at an equal generation finds the configuration deployed.
	if err := r.Handle(context.Background(), event); err != nil {
		t.Fatalf("resync: %v", err)
	}
	if len(h.upgrades) != 1 || len(exposureReports(client)) != 1 {
		t.Fatalf("resync applied %d upgrades, %d reports", len(h.upgrades), len(exposureReports(client)))
	}
}

// Verifies: OSG-SVCX-03.02, OSG-SVCX-03.04, OSG-SVCX-04.02, OSG-SVCX-21.01
func TestExposureActivationFailuresLeaveTheGatewayUntouched(t *testing.T) {
	cases := map[string]struct {
		config  string
		digest  string
		readErr error
		report  string
		retry   bool
	}{
		"equal tag, different digest": {config: configuredIngress, digest: "sha256:" + strings.Repeat("d", 64), report: "unsupported/" + servicerouting.ReasonImageDigestChanged},
		"unreadable release":          {config: configuredIngress, digest: exposureGatewayDigest, readErr: errors.New("helm storage unavailable"), report: "unavailable/" + servicerouting.ReasonReleaseUnreadable, retry: true},
		"missing ingress":             {config: `{"GatewayName":"openshift-default"}`, digest: exposureGatewayDigest, report: "unavailable/" + apps.ReasonIngressNotConfigured, retry: true},
		"unapproved TLS enforcement":  {config: `{"Domain":"apps.example.test","GatewayName":"openshift-default"}`, digest: exposureGatewayDigest, report: "unavailable/" + apps.ReasonTLSNotApproved, retry: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			writeAppsConfig(t, tc.config)
			h := &fakeExposureHelm{release: olderManagedRelease(), readErr: tc.readErr}
			r, client := exposureReconciler(t, h, tc.digest)
			event := runningGatewayEvent("gw-activate")
			mode, disabled := managedWorkspaceMode, servicerouting.RecordDisabled
			event.Resource.WorkspaceMode = &mode
			event.Resource.GatewayServiceRouting = &disabled
			err := r.Handle(context.Background(), event)
			if (err != nil) != tc.retry {
				t.Fatalf("Handle error %v, want retry %v", err, tc.retry)
			}
			if len(h.upgrades) != 0 || client.updates != 0 {
				t.Fatalf("applied %d upgrades and %d gateway writes, want none", len(h.upgrades), client.updates)
			}
			if got := exposureReports(client); len(got) != 1 || got[0] != tc.report {
				t.Fatalf("exposure reports %v, want %s", got, tc.report)
			}
		})
	}
}

// Verifies: OSG-SVCX-03.03
func TestExposureDriftAtEqualGenerationRepairsOnlyApprovedKeys(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	rel := olderManagedRelease()
	// A converged, enabled gateway whose discovery mount was removed.
	helm.SetServiceExposureValues(rel.Values, helm.ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: rolloutNamespace})
	helm.SetValue(rel.Values, float64(9443), "gatewayConfig", "openshell.supervisor.app_listener", "port")
	helm.SetValue(rel.Values, []interface{}{}, "server", "extraVolumeMounts")
	h := &fakeExposureHelm{release: rel}
	r, client := exposureReconciler(t, h, exposureGatewayDigest)
	event := runningGatewayEvent("gw-activate")
	mode, disabled := managedWorkspaceMode, servicerouting.RecordDisabled
	enabled := true
	event.Resource.WorkspaceMode = &mode
	event.Resource.GatewayServiceRouting = &disabled
	event.Resource.ServiceDiscoveryEnabled = &enabled
	if err := r.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("drift reopened full provisioning (%d writes)", client.updates)
	}
	if len(h.upgrades) != 1 {
		t.Fatalf("upgrades %d, want one repair", len(h.upgrades))
	}
	mounts, _ := helm.LookupValue(h.upgrades[0], "server", "extraVolumeMounts")
	if list, _ := mounts.([]interface{}); len(list) != 1 {
		t.Fatalf("mounts after repair %v, want the discovery mount", mounts)
	}
}

// Verifies: OSG-SVXT-01.01, OSG-SVCX-04
func TestLegacyRecordGetsNoExposureConfiguration(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	for name, record := range map[string]*string{"legacy": ptrString(servicerouting.RecordLegacy), "absent with routing on": nil} {
		t.Run(name, func(t *testing.T) {
			rel := olderManagedRelease()
			helm.SetValue(rel.Values, true, helm.GatewayServiceRoutingPath...)
			h := &fakeExposureHelm{release: rel}
			r, client := exposureReconciler(t, h, exposureGatewayDigest)
			apps.RecordActivation(rolloutNamespace, apps.Activation{State: servicerouting.ExposureEnabled})
			event := runningGatewayEvent("gw-activate")
			mode := managedWorkspaceMode
			event.Resource.WorkspaceMode = &mode
			event.Resource.GatewayServiceRouting = record
			_ = r.Handle(context.Background(), event)
			if len(h.upgrades) != 0 || client.updates != 0 {
				t.Fatalf("applied %d upgrades and %d writes to a %s gateway", len(h.upgrades), client.updates, name)
			}
			if got := exposureReports(client); len(got) != 0 {
				t.Fatalf("exposure reports %v, want none", got)
			}
			if _, ok := apps.ActivationOf(rolloutNamespace); ok {
				t.Fatal("a stale activation survived")
			}
		})
	}
}

func ptrString(s string) *string { return &s }

// Verifies: OSG-SVCX-04.01
func TestProvisioningKeepsActivatedExposureOfAbsentChoice(t *testing.T) {
	s := helm.ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: "gw"}
	activated := olderManagedRelease()
	// The activation applied the reader form of the deployed chart
	// (OSG-SVXT-07).
	deployed, err := servicerouting.DeployedExposure(activated, s)
	if err != nil {
		t.Fatal(err)
	}
	servicerouting.ExposureChange(deployed).Apply(activated.Values)
	// Helm returns stored values as JSON.
	raw, err := json.Marshal(activated.Values)
	if err != nil {
		t.Fatal(err)
	}
	activated.Values = map[string]interface{}{}
	if err := json.Unmarshal(raw, &activated.Values); err != nil {
		t.Fatal(err)
	}
	// A release whose chart version cannot be read matches either reader
	// form, so a full pass does not strip an activated exposure.
	unstamped := *activated
	unstamped.ChartVersion = ""
	unstampedNever := *olderManagedRelease()
	unstampedNever.ChartVersion = ""
	routing := servicerouting.RecordDisabled
	enabled := true
	cases := []struct {
		name    string
		release *helm.DeployedRelease
		readErr error
		choice  *bool
		want    bool
		wantErr bool
	}{
		{name: "activated absent choice keeps its configuration", release: activated, want: true},
		{name: "never activated absent choice renders nothing", release: olderManagedRelease()},
		{name: "recorded choice is rendered by its own value", release: activated, choice: &enabled},
		{name: "unreadable chart version keeps an activated configuration", release: &unstamped, want: true},
		{name: "unreadable chart version without activation renders nothing", release: &unstampedNever},
		{name: "unreadable release retries instead of stripping", release: activated, readErr: errors.New("helm unavailable"), wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &GatewayReconciler{serviceRoutingHelmOverride: &fakeExposureHelm{release: tc.release, readErr: tc.readErr}}
			gw := &pb.Gateway{Namespace: rolloutNamespace, GatewayServiceRouting: &routing, ServiceDiscoveryEnabled: tc.choice}
			got, err := r.keepsActivatedExposure(context.Background(), gw, s)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("keepsActivatedExposure = %v, %v; want %v, error %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

// Verifies: OSG-SVCX-01.02
func TestUnreportedCapabilitiesLeaveTheGatewayUntouched(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	h := &fakeExposureHelm{release: olderManagedRelease()}
	r, client := exposureReconciler(t, h, exposureGatewayDigest)
	r.exposureCompatibilityOverride = nil
	event := runningGatewayEvent("gw-activate")
	mode, disabled := managedWorkspaceMode, servicerouting.RecordDisabled
	event.Resource.WorkspaceMode = &mode
	event.Resource.GatewayServiceRouting = &disabled
	event.Resource.ServiceDiscoveryEnabled = nil
	if err := r.Handle(context.Background(), event); err == nil {
		t.Fatal("unverified capabilities must retry")
	}
	if len(h.upgrades) != 0 || client.updates != 0 {
		t.Fatalf("changed an unverified gateway: %d upgrades, %d writes", len(h.upgrades), client.updates)
	}
	want := servicerouting.ExposureUnavailable + "/" + servicerouting.ReasonCapabilitiesUnverified
	if got := exposureReports(client); len(got) != 1 || got[0] != want {
		t.Fatalf("reports %v, want %s", got, want)
	}
}

// Verifies: OSG-SVCX-03
func TestGatewayImageEvidenceFromStatefulSet(t *testing.T) {
	r, _ := exposureReconciler(t, &fakeExposureHelm{}, exposureGatewayDigest)
	k := r.routingKube()
	ctx := t.Context()
	if err := k.AppsV1().Deployments(rolloutNamespace).Delete(ctx, helm.ReleaseName, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: helm.ReleaseName}, Spec: appsv1.StatefulSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "openshell-gateway"}}}}
	if _, err := k.AppsV1().StatefulSets(rolloutNamespace).Create(ctx, sts, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	pods := k.CoreV1().Pods(rolloutNamespace)
	pod, err := pods.Get(ctx, "openshell-gateway-0", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, corev1.ContainerStatus{Name: "sidecar", ImageID: "example.com/unrelated@" + exposureSupDigest})
	if _, err = pods.UpdateStatus(ctx, pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	deps := routingDeps{r: r, namespace: rolloutNamespace}
	ids, err := deps.GatewayPodImageIDs(ctx)
	if err != nil || len(ids) != 1 || len(ids[0]) != 1 || ids[0][0] != "quay.io/openshell/gateway@"+exposureGatewayDigest {
		t.Fatalf("gateway image IDs %v, err %v", ids, err)
	}
}

// activatedManagedRelease is olderManagedRelease after the configuration-only
// activation for the configured ingress, as Helm stores it (JSON types).
func activatedManagedRelease(t *testing.T) *helm.DeployedRelease {
	t.Helper()
	rel := olderManagedRelease()
	// The activation applied the reader form of the deployed chart
	// (OSG-SVXT-07).
	s, err := servicerouting.DeployedExposure(rel, helm.ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: rolloutNamespace})
	if err != nil {
		t.Fatal(err)
	}
	servicerouting.ExposureChange(s).Apply(rel.Values)
	raw, err := json.Marshal(rel.Values)
	if err != nil {
		t.Fatal(err)
	}
	rel.Values = map[string]interface{}{}
	if err := json.Unmarshal(raw, &rel.Values); err != nil {
		t.Fatal(err)
	}
	return rel
}

func optedOutEvent(choice bool) *pb.Gateway {
	event := runningGatewayEvent("gw-activate")
	mode, disabled := managedWorkspaceMode, servicerouting.RecordDisabled
	event.Resource.WorkspaceMode = &mode
	event.Resource.GatewayServiceRouting = &disabled
	event.Resource.ServiceDiscoveryEnabled = &choice
	return event.Resource
}

// Verifies: OSG-SVCX-05, OSG-SVCX-03.03, OSG-SVCX-03.05
func TestOptOutRemovesExposureKeysThroughTheProof(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	h := &fakeExposureHelm{release: activatedManagedRelease(t)}
	r, client := exposureReconciler(t, h, exposureGatewayDigest)
	// Withdrawal needs no capability report (OSG-SVCX-05).
	r.exposureCompatibilityOverride = func(context.Context, string) (servicerouting.Compatibility, error) {
		return servicerouting.Compatibility{}, errors.New("gateway unreachable")
	}
	apps.RecordActivation(rolloutNamespace, apps.Activation{State: servicerouting.ExposureEnabled})
	event := runningGatewayEvent("gw-activate")
	event.Resource = optedOutEvent(false)
	if err := r.Handle(context.Background(), event); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if client.updates != 0 {
		t.Fatalf("opt-out started full provisioning or wrote the gateway (%d writes)", client.updates)
	}
	if len(h.upgrades) != 1 {
		t.Fatalf("upgrades %d, want one configuration-only removal", len(h.upgrades))
	}
	removed := h.upgrades[0]
	for _, p := range helm.ServiceExposureRemovableKeyPaths() {
		if _, ok := helm.LookupValue(removed, strings.Split(p, "/")...); ok {
			t.Errorf("%s still deployed after opt-out", p)
		}
	}
	if got, _ := helm.LookupValue(removed, "gateway", "image", "tag"); got != "v0.1.12" {
		t.Fatalf("deployed gateway image changed: %v", got)
	}
	if got := helm.EffectiveGatewayServiceRouting(h.release); got != helm.RoutingOff {
		t.Fatalf("routing %v after opt-out, want off", got)
	}
	if len(h.decisions) != 1 || h.decisions[0].render {
		t.Fatalf("routing decisions %v, want one false", h.decisions)
	}
	// The application Gateway runtime reports the disabled state.
	if got := exposureReports(client); len(got) != 0 {
		t.Fatalf("exposure reports %v, want none from the removal", got)
	}
	if _, ok := apps.ActivationOf(rolloutNamespace); ok {
		t.Fatal("an opted-out gateway kept its activation")
	}
	// A resync at an equal generation finds nothing to remove.
	if err := r.Handle(context.Background(), event); err != nil || len(h.upgrades) != 1 {
		t.Fatalf("resync: %v, %d upgrades", err, len(h.upgrades))
	}
	// Re-enabling needs a compatible gateway and a fresh proof, and adds the
	// keys back.
	r.exposureCompatibilityOverride = func(context.Context, string) (servicerouting.Compatibility, error) {
		return servicerouting.Compatibility{Known: true, WatchServiceRoutes: true, SupervisorAppListener: true}, nil
	}
	event.Resource = optedOutEvent(true)
	if err := r.Handle(context.Background(), event); err != nil {
		t.Fatalf("re-enable: %v", err)
	}
	if len(h.upgrades) != 2 {
		t.Fatalf("upgrades %d, want the keys added back", len(h.upgrades))
	}
	if ok, err := servicerouting.ExposureActivated(h.release, helm.ServiceExposure{AppDomain: "apps.example.test", DiscoveryName: rolloutNamespace}); err != nil || !ok {
		t.Fatalf("re-enabled release activated %v, %v", ok, err)
	}
}

// Verifies: OSG-SVCX-05, OSG-SVCX-05.01
func TestOptOutWithAnUnprovenRemovalLeavesTheListenerUnrouted(t *testing.T) {
	cases := map[string]struct {
		digest  string
		readErr error
		retry   bool
	}{
		"image equivalence lost": {digest: "sha256:" + strings.Repeat("d", 64)},
		"unreadable release":     {digest: exposureGatewayDigest, readErr: errors.New("helm storage unavailable"), retry: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			writeAppsConfig(t, configuredIngress)
			h := &fakeExposureHelm{release: activatedManagedRelease(t), readErr: tc.readErr}
			r, client := exposureReconciler(t, h, tc.digest)
			event := runningGatewayEvent("gw-activate")
			event.Resource = optedOutEvent(false)
			err := r.Handle(context.Background(), event)
			if (err != nil) != tc.retry {
				t.Fatalf("Handle error %v, want retry %v", err, tc.retry)
			}
			if len(h.upgrades) != 0 || client.updates != 0 {
				t.Fatalf("applied %d upgrades and %d writes, want none", len(h.upgrades), client.updates)
			}
			if got := exposureReports(client); len(got) != 0 {
				t.Fatalf("exposure reports %v, want none", got)
			}
		})
	}
}

// Verifies: OSG-SVCX-04, OSG-SVCX-03
func TestRestartedControllerReadsActivationFromTheDeployedRelease(t *testing.T) {
	writeAppsConfig(t, configuredIngress)
	// Activated for the configured ingress, which names no gateway, so the
	// discovery name is the namespace.
	activated := activatedManagedRelease(t)
	cases := map[string]struct {
		release *helm.DeployedRelease
		readErr error
		want    bool
		wantErr bool
	}{
		"deployed exposure keys":   {release: activated, want: true},
		"never activated":          {release: olderManagedRelease()},
		"unreadable release waits": {release: activated, readErr: errors.New("helm storage unavailable"), wantErr: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// A fresh controller: no cached activation, only the release.
			apps.ForgetActivation(rolloutNamespace)
			t.Cleanup(func() { apps.ForgetActivation(rolloutNamespace) })
			r := &GatewayReconciler{serviceRoutingHelmOverride: &fakeExposureHelm{release: tc.release, readErr: tc.readErr}}
			got, err := r.DeployedServiceExposureActivation(context.Background(), rolloutNamespace)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("DeployedServiceExposureActivation = %v, %v; want %v, error %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
	t.Run("missing application ingress is not activated", func(t *testing.T) {
		writeAppsConfig(t, `{"GatewayName":"openshift-default"}`)
		r := &GatewayReconciler{serviceRoutingHelmOverride: &fakeExposureHelm{release: activated}}
		if got, err := r.DeployedServiceExposureActivation(context.Background(), rolloutNamespace); err != nil || got {
			t.Fatalf("got %v, %v", got, err)
		}
	})
}

// Verifies: OSG-SVCX-18
func TestDeletedGatewayDropsServiceExposureCaches(t *testing.T) {
	r := &GatewayReconciler{}
	r.routingConfirmedOff.Store(rolloutNamespace, struct{}{})
	r.exposureReported.Store(rolloutNamespace, "unavailable/x")
	apps.RecordActivation(rolloutNamespace, apps.Activation{State: servicerouting.ExposureEnabled})
	r.forgetServiceExposure(rolloutNamespace)
	if _, ok := r.routingConfirmedOff.Load(rolloutNamespace); ok {
		t.Fatal("routingConfirmedOff kept a deleted gateway")
	}
	if _, ok := r.exposureReported.Load(rolloutNamespace); ok {
		t.Fatal("exposureReported kept a deleted gateway")
	}
	if _, ok := apps.ActivationOf(rolloutNamespace); ok {
		t.Fatal("activation kept a deleted gateway")
	}
}
