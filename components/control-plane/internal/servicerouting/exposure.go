package servicerouting

import (
	"context"
	"fmt"
	"reflect"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// Exposure states and reason codes of the configuration-only exposure change
// (OSG-SVCX-03, OSG-SVCX-04).
const (
	ExposureEnabled     = "enabled"
	ExposureUnsupported = "unsupported"

	ReasonChartUnreadable          = "chart_unreadable"
	ReasonGatewayPodsUnreadable    = "gateway_pods_unreadable"
	ReasonRenderedDiffNotApproved  = "rendered_diff_not_approved"
	ReasonExposureNotApplied       = "exposure_configuration_not_applied"
	ReasonApplicationRoutesPending = "application_routes_pending"
	ReasonGatewayIncompatible      = "gateway_incompatible"
	ReasonCapabilitiesUnverified   = "gateway_capabilities_unverified"
)

// Compatibility is what the deployed gateway reports about the capabilities
// service exposure needs (OSG-SVCX-01). Known is false when the
// capabilities and the deployed build identity could not be read; a version
// string alone never sets it.
type Compatibility struct {
	Known bool
	// WatchServiceRoutes is true when the gateway advertises the
	// WatchServiceRoutes capability.
	WatchServiceRoutes bool
	// SupervisorAppListener is true when the deployed supervisor
	// configuration supports the supervisor application listener.
	SupervisorAppListener bool
}

// ReleaseReader reads what the configuration-only proof inspects, bound to
// one gateway namespace.
type ReleaseReader interface {
	Release(ctx context.Context) (*helm.DeployedRelease, error)
	// Chart returns the name and version of the controller's chart, which
	// the upgrade uses.
	Chart(ctx context.Context) (name, version string, err error)
	// GatewayPodImageIDs returns the container imageIDs of each running
	// gateway pod.
	GatewayPodImageIDs(ctx context.Context) ([][]string, error)
}

// ExposureDeps are the effects of the configuration-only exposure change.
type ExposureDeps interface {
	ReleaseReader
	// Compatibility reads the deployed gateway's capabilities and build
	// identity (OSG-SVCX-01).
	Compatibility(ctx context.Context, release *helm.DeployedRelease) (Compatibility, error)
	// ApplyExposure upgrades the release with values through the deployed
	// chart: the deployed values with only the approved exposure keys
	// changed. It never starts a full provisioning pass.
	ApplyExposure(ctx context.Context, values map[string]interface{}) error
}

// ExposureOutcome is the result of one exposure evaluation.
type ExposureOutcome struct {
	// State is enabled, unsupported or unavailable.
	State string
	// Reason is the stable code of an unsupported or unavailable outcome.
	Reason string
	// Applied is true when the configuration-only change was applied.
	Applied bool
	// Retry is true when the evaluation must be retried with backoff.
	Retry bool
}

// ExposureChange is the configuration-only exposure change for s: the
// approved exposure keys, and an explicit false routing value that the
// change may state only where the effective value is already off.
func ExposureChange(s helm.ServiceExposure) Change {
	lists, entry := helm.ServiceExposureListPaths()
	return Change{
		Apply: func(v map[string]interface{}) {
			helm.SetServiceExposureValues(v, s)
			helm.SetValue(v, false, helm.GatewayServiceRoutingPath...)
		},
		Approved:   append(helm.ServiceExposureKeyPaths(), routingPath),
		Preserved:  helm.ServiceExposurePreservedPaths(),
		Lists:      lists,
		ListEntry:  entry,
		DiffReason: ReasonRenderedDiffNotApproved,
	}
}

// ExposureConfigured reports whether deployed values already carry every
// approved exposure key for s with the expected value. A routing value that
// is only implicit is not a difference.
func ExposureConfigured(values map[string]interface{}, s helm.ServiceExposure) (bool, error) {
	want, err := render(values, ExposureChange(s))
	if err != nil {
		return false, err
	}
	for _, p := range diffPaths(values, want, "") {
		if p != routingPath {
			return false, nil
		}
	}
	return true, nil
}

// unsupportedReasons are proof failures that confirm the change cannot be
// proven configuration-only; every other failure is a dependency that may
// recover.
var unsupportedReasons = map[string]bool{
	ReasonChartVersionMismatch:       true,
	ReasonImageEquivalenceUnverified: true,
	ReasonImageDigestChanged:         true,
	ReasonRenderedDiffNotApproved:    true,
	ReasonGatewayIncompatible:        true,
}

func failed(reason string, cause error) (ExposureOutcome, error) {
	if unsupportedReasons[reason] {
		return ExposureOutcome{State: ExposureUnsupported, Reason: reason}, cause
	}
	return ExposureOutcome{State: ExposureUnavailable, Reason: reason, Retry: true}, cause
}

// ActivateExposure applies the exposure configuration for s to an existing
// gateway only through a proven configuration-only change (OSG-SVCX-03,
// OSG-SVCX-04). It reads the deployed release, returns enabled without a
// change when the approved keys are already deployed, proves the change,
// repeats the proof immediately before the mutation and applies the deployed
// chart with the deployed values plus only the approved keys. It never
// changes the effective routing value, never starts a full provisioning pass
// and never touches observed_generation.
func ActivateExposure(ctx context.Context, deps ExposureDeps, s helm.ServiceExposure) (ExposureOutcome, error) {
	rel, err := deps.Release(ctx)
	if err != nil || rel == nil {
		if err != nil {
			err = fmt.Errorf("read deployed release: %w", err)
		}
		return failed(ReasonReleaseUnreadable, err)
	}
	ch := ExposureChange(s)
	done, err := ExposureConfigured(rel.Values, s)
	if err != nil {
		return failed(ReasonReleaseUnreadable, fmt.Errorf("render exposure values: %w", err))
	}
	// Configured keys count only where routing is effectively off; anything
	// else goes through the proof, which reports it.
	if done && helm.EffectiveGatewayServiceRouting(rel) == helm.RoutingOff {
		return ExposureOutcome{State: ExposureEnabled}, nil
	}
	// Only a gateway confirmed compatible is changed: an unread capability
	// report is a dependency to retry, a missing capability is unsupported
	// (OSG-SVCX-01, OSG-SVCX-04.03).
	compat, err := deps.Compatibility(ctx, rel)
	if err != nil {
		return failed(ReasonCapabilitiesUnverified, fmt.Errorf("read gateway capabilities: %w", err))
	}
	if !compat.Known {
		return failed(ReasonCapabilitiesUnverified, nil)
	}
	if !compat.WatchServiceRoutes || !compat.SupervisorAppListener {
		return failed(ReasonGatewayIncompatible, nil)
	}
	values, reason, err := proveChange(ctx, deps, rel, ch)
	if reason != "" {
		return failed(reason, err)
	}
	// Repeat the proof immediately before the mutation; the release must be
	// the one the first proof inspected.
	again, err := deps.Release(ctx)
	if err != nil || again == nil {
		if err != nil {
			err = fmt.Errorf("reread deployed release: %w", err)
		}
		return failed(ReasonReleaseUnreadable, err)
	}
	recheck, reason, err := proveChange(ctx, deps, again, ch)
	if reason != "" {
		return failed(reason, err)
	}
	if again.Revision != rel.Revision || !reflect.DeepEqual(again.Computed, rel.Computed) || !reflect.DeepEqual(recheck, values) {
		return failed(ReasonReleaseChanged, nil)
	}
	if err := deps.ApplyExposure(ctx, recheck); err != nil {
		return failed(ReasonExposureNotApplied, fmt.Errorf("apply exposure configuration: %w", err))
	}
	after, err := deps.Release(ctx)
	if err != nil || after == nil {
		out, cause := failed(ReasonExposureNotApplied, err)
		out.Applied = true
		return out, cause
	}
	if ok, err := ExposureConfigured(after.Values, s); err != nil || !ok {
		out, cause := failed(ReasonExposureNotApplied, err)
		out.Applied = true
		return out, cause
	}
	return ExposureOutcome{State: ExposureEnabled, Applied: true}, nil
}

// proveChange reads the controller chart, the running gateway images and the
// release again, and runs the proof of ch. A failed read returns its reason
// code with a non-nil error, so callers retry instead of reporting a proof
// failure.
func proveChange(ctx context.Context, deps ReleaseReader, rel *helm.DeployedRelease, ch Change) (map[string]interface{}, string, error) {
	name, version, err := deps.Chart(ctx)
	if err != nil {
		return nil, ReasonChartUnreadable, fmt.Errorf("read controller chart: %w", err)
	}
	ids, err := deps.GatewayPodImageIDs(ctx)
	if err != nil {
		return nil, ReasonGatewayPodsUnreadable, fmt.Errorf("read gateway pod images: %w", err)
	}
	reread, err := deps.Release(ctx)
	if err != nil {
		return nil, ReasonReleaseUnreadable, fmt.Errorf("reread deployed release: %w", err)
	}
	if reread == nil {
		return nil, ReasonReleaseUnreadable, fmt.Errorf("reread deployed release: not found")
	}
	values, reason := ProveChange(ProofInput{Release: rel, Reread: reread, ChartName: name, ChartVersion: version, GatewayPodImageIDs: ids}, ch)
	return values, reason, nil
}

// ListenerQualified checks both amd64 manifests exercised with the managed
// application listener. An OCI index can select an untested build. The chart
// also permits driver overrides that take precedence over the image fields.
func ListenerQualified(release *helm.DeployedRelease) bool {
	const (
		supervisor = "sha256:9eab502ad5f4c117f16d64682de1c69e647e7453d0080d1fe430234ce4457aa0"
		runtime    = "sha256:26ae56f3af00a79734d5f4212fc83f37bd37b4b9c30eaf847a6383e982ec215b"
	)
	for _, key := range []string{"supervisor_image", "sandbox_runtime_image"} {
		if _, ok := helm.LookupValue(release.Computed, "gatewayConfig", "openshell.drivers.kubernetes", key); ok {
			return false
		}
	}
	return imageDigest(release.Computed, "supervisor", "image") == supervisor &&
		imageDigest(release.Computed, "sandboxRuntime", "image") == runtime
}
