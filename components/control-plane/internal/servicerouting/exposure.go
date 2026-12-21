package servicerouting

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// Exposure states and reason codes of the configuration-only exposure change
// (OSG-SVCX-03, OSG-SVCX-04).
const (
	ExposureEnabled     = "enabled"
	ExposureDisabled    = "disabled"
	ExposureUnsupported = "unsupported"

	ReasonChartUnreadable          = "chart_unreadable"
	ReasonGatewayPodsUnreadable    = "gateway_pods_unreadable"
	ReasonRenderedDiffNotApproved  = "rendered_diff_not_approved"
	ReasonExposureNotApplied       = "exposure_configuration_not_applied"
	ReasonApplicationRoutesPending = "application_routes_pending"
	ReasonGatewayIncompatible      = "gateway_incompatible"
	ReasonCapabilitiesUnverified   = "gateway_capabilities_unverified"
	// ReasonChartVersionUnreadable means the deployed chart version is
	// missing or not SemVer, so the discovery reader form cannot be chosen
	// (OSG-SVXT-07).
	ReasonChartVersionUnreadable = "chart_version_unreadable"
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
	// DeployedBundle returns the chart and manifest recorded in exactly
	// revision of the release.
	DeployedBundle(ctx context.Context, revision int) (*helm.ReleaseBundle, error)
	// RenderedBundle renders, without applying it, an upgrade of the release
	// through the controller's chart with exactly values.
	RenderedBundle(ctx context.Context, values map[string]interface{}) (*helm.ReleaseBundle, error)
}

// ExposureApplier applies a proven configuration-only exposure change.
type ExposureApplier interface {
	ReleaseReader
	// ApplyExposure upgrades the release with values through the deployed
	// chart: the deployed values with only the approved exposure keys
	// changed. It never starts a full provisioning pass.
	ApplyExposure(ctx context.Context, values map[string]interface{}) error
}

// ExposureDeps are the effects of the configuration-only exposure change.
type ExposureDeps interface {
	ExposureApplier
	// Compatibility reads the deployed gateway's capabilities and build
	// identity (OSG-SVCX-01).
	Compatibility(ctx context.Context, release *helm.DeployedRelease) (Compatibility, error)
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

// DeployedExposure returns s with the discovery reader form of the deployed
// release's chart version (OSG-SVXT-07). It fails when the chart version is
// missing or cannot be compared as SemVer.
func DeployedExposure(rel *helm.DeployedRelease, s helm.ServiceExposure) (helm.ServiceExposure, error) {
	if rel == nil {
		return s, fmt.Errorf("no deployed release")
	}
	grant, err := helm.DiscoveryGrantFileForChart(rel.ChartVersion)
	if err != nil {
		return s, err
	}
	s.DiscoveryGrantFile = grant
	return s, nil
}

// ExposureChange is the configuration-only exposure change for s: the
// approved exposure keys of the reader form s selects, and an explicit false
// routing value that the change may state only where the effective value is
// already off.
func ExposureChange(s helm.ServiceExposure) Change {
	lists, entry := helm.ServiceExposureListPaths(s)
	return Change{
		Apply: func(v map[string]interface{}) {
			helm.SetServiceExposureValues(v, s)
			helm.SetValue(v, false, helm.GatewayServiceRoutingPath...)
		},
		Approved:   append(helm.ServiceExposureKeyPaths(s), routingPath),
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

// ExposureActivated reports whether the deployed release runs the exposure
// configuration for s, in the reader form of its chart version
// (OSG-SVXT-07), with gateway service routing effectively off: the durable
// record that the configuration-only activation was applied (OSG-SVCX-04).
// A restarted controller derives the activation from it instead of from
// memory, so it neither repeats the mutation nor serves routes before the
// application Gateway runtime verifies them again. A release whose chart
// version is unreadable is not activated; ActivateExposure reports it.
func ExposureActivated(rel *helm.DeployedRelease, s helm.ServiceExposure) (bool, error) {
	if rel == nil {
		return false, nil
	}
	s, err := DeployedExposure(rel, s)
	if err != nil {
		return false, nil
	}
	ok, err := ExposureConfigured(rel.Values, s)
	if err != nil || !ok {
		return false, err
	}
	return helm.EffectiveGatewayServiceRouting(rel) == helm.RoutingOff, nil
}

// ExposureRemoval is the configuration-only change that turns exposure off
// on a gateway whose release values are deployed (OSG-SVCX-05 step 5): it
// removes the exposure-only approved keys of either reader form
// (OSG-SVXT-07) and the named discovery volume and mount, keeps gateway identity and client TLS settings, and states the
// routing value false explicitly, so it can never turn gateway-mediated
// forwarding on. A section that the removal leaves empty is approved only
// when every deployed key below it is a removed approved key.
func ExposureRemoval(deployed map[string]interface{}) Change {
	lists, entry := helm.ServiceExposureRemovalListPaths()
	removable := helm.ServiceExposureRemovableKeyPaths()
	approved := append(append([]string{}, removable...), routingPath)
	apply := func(v map[string]interface{}) {
		helm.RemoveServiceExposureValues(v)
		helm.SetValue(v, false, helm.GatewayServiceRoutingPath...)
	}
	if after, err := render(deployed, Change{Apply: apply}); err == nil {
		for _, p := range removable {
			parts := strings.Split(p, "/")
			for i := len(parts) - 1; i >= 2; i-- {
				section := parts[:i]
				if _, before := helm.LookupValue(deployed, section...); !before {
					continue
				}
				if _, still := helm.LookupValue(after, section...); still {
					continue
				}
				if onlyRemovedLeaves(deployed, section, removable) {
					approved = append(approved, strings.Join(section, "/"))
				}
			}
		}
	}
	return Change{
		Apply:      apply,
		Approved:   approved,
		Lists:      lists,
		ListEntry:  entry,
		DiffReason: ReasonRenderedDiffNotApproved,
	}
}

// onlyRemovedLeaves reports whether every leaf below section in values is
// one of the removable leaf paths.
func onlyRemovedLeaves(values map[string]interface{}, section []string, removable []string) bool {
	sub, ok := helm.LookupValue(values, section...)
	if !ok {
		return false
	}
	prefix := strings.Join(section, "/")
	leaves := diffPaths(map[string]interface{}{}, sub, prefix)
	if len(leaves) == 0 {
		return false
	}
	for _, leaf := range leaves {
		if !slices.Contains(removable, leaf) {
			return false
		}
	}
	return true
}

// ExposureRemoved reports whether deployed values carry none of the
// exposure-only keys. A routing value that is only implicit is not a
// difference.
func ExposureRemoved(values map[string]interface{}) (bool, error) {
	want, err := render(values, ExposureRemoval(values))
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
	ReasonChartVersionUnreadable:     true,
}

func failed(reason string, cause error) (ExposureOutcome, error) {
	if unsupportedReasons[reason] {
		return ExposureOutcome{State: ExposureUnsupported, Reason: reason}, cause
	}
	return ExposureOutcome{State: ExposureUnavailable, Reason: reason, Retry: true}, cause
}

// ActivateExposure applies the exposure configuration for s to an existing
// gateway only through a proven configuration-only change (OSG-SVCX-03,
// OSG-SVCX-04). It reads the deployed release, chooses the discovery reader
// form from its chart version (OSG-SVXT-07), returns enabled without a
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
	// An unreadable chart version leaves the form unknown: apply nothing.
	s, err = DeployedExposure(rel, s)
	if err != nil {
		return failed(ReasonChartVersionUnreadable, err)
	}
	ch := ExposureChange(s)
	done, err := ExposureConfigured(rel.Values, s)
	if err != nil {
		return failed(ReasonReleaseUnreadable, fmt.Errorf("render exposure values: %w", err))
	}
	// Configured keys count only where routing is effectively off; anything
	// else goes through the proof, which reports it.
	if done && helm.EffectiveGatewayServiceRouting(rel) == helm.RoutingOff {
		// The same durable record ExposureActivated reads after a restart.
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
	if !compat.WatchServiceRoutes {
		return failed(ReasonGatewayIncompatible, nil)
	}
	if !compat.SupervisorAppListener {
		// A supervisor or sandbox runtime referenced by tag cannot identify
		// the qualified build: its equivalence is unverifiable rather than
		// confirmed incompatible (OSG-SVCX-03). Both are unsupported.
		if !listenerPinned(rel) {
			return failed(ReasonImageEquivalenceUnverified, nil)
		}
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

// DeactivateExposure removes the exposure-only keys from an existing gateway
// whose exposure is turned off, only through a proven configuration-only
// change (OSG-SVCX-03, OSG-SVCX-05 step 5). It needs no compatibility or
// capability check: withdrawal is independent of them. It returns disabled
// without a change when no exposure-only key is deployed. When the proof
// fails it applies nothing and leaves the listener configuration in place
// and unrouted; it never starts a full provisioning pass, never changes the
// effective routing value, the chart or an image, and never touches
// observed_generation. The application Gateway runtime owns the reported
// exposure state of a gateway that is turned off; State here is the outcome
// of the removal alone.
func DeactivateExposure(ctx context.Context, deps ExposureApplier) (ExposureOutcome, error) {
	rel, err := deps.Release(ctx)
	if err != nil || rel == nil {
		if err != nil {
			err = fmt.Errorf("read deployed release: %w", err)
		}
		return failed(ReasonReleaseUnreadable, err)
	}
	removed, err := ExposureRemoved(rel.Values)
	if err != nil {
		return failed(ReasonReleaseUnreadable, fmt.Errorf("render exposure removal: %w", err))
	}
	if removed {
		return ExposureOutcome{State: ExposureDisabled}, nil
	}
	values, reason, err := proveChange(ctx, deps, rel, ExposureRemoval(rel.Values))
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
	recheck, reason, err := proveChange(ctx, deps, again, ExposureRemoval(again.Values))
	if reason != "" {
		return failed(reason, err)
	}
	if again.Revision != rel.Revision || !reflect.DeepEqual(again.Computed, rel.Computed) || !reflect.DeepEqual(recheck, values) {
		return failed(ReasonReleaseChanged, nil)
	}
	if err := deps.ApplyExposure(ctx, recheck); err != nil {
		return failed(ReasonExposureNotApplied, fmt.Errorf("remove exposure configuration: %w", err))
	}
	after, err := deps.Release(ctx)
	if err != nil || after == nil {
		if err != nil {
			err = fmt.Errorf("read release after exposure removal: %w", err)
		}
		out, cause := failed(ReasonExposureNotApplied, err)
		out.Applied = true
		return out, cause
	}
	if ok, err := ExposureRemoved(after.Values); err != nil || !ok {
		out, cause := failed(ReasonExposureNotApplied, err)
		out.Applied = true
		return out, cause
	}
	return ExposureOutcome{State: ExposureDisabled, Applied: true}, nil
}

// proveChange reads the controller chart, the chart and manifest of the
// revision being proven, the controller chart's render of that revision's
// values, the running gateway images and the release again, and runs the
// proof of ch. A failed read returns its reason code with a non-nil error,
// so callers retry instead of reporting a proof failure.
func proveChange(ctx context.Context, deps ReleaseReader, rel *helm.DeployedRelease, ch Change) (map[string]interface{}, string, error) {
	name, version, err := deps.Chart(ctx)
	if err != nil {
		return nil, ReasonChartUnreadable, fmt.Errorf("read controller chart: %w", err)
	}
	// The proof inspects rel, or the last deployed revision when rel is a
	// failed attempt of exactly ch (ProveChange); the bundle is read for
	// that revision. A revision recorded in between fails the proof with
	// ReasonReleaseChanged. An unsettled revision or a different chart name
	// or version fails the proof before the bundle matters, so the bundle is
	// not read and ProveChange reports that reason.
	target := rel
	if base := retryBase(rel, ch); base != nil {
		target = base
	}
	var deployed, rendered *helm.ReleaseBundle
	if helm.ReleaseSettled(target) && name != "" && name == target.Chart && version == target.ChartVersion {
		if deployed, err = deps.DeployedBundle(ctx, target.Revision); err != nil {
			return nil, ReasonChartUnreadable, fmt.Errorf("read deployed chart and manifest of revision %d: %w", target.Revision, err)
		}
		if rendered, err = deps.RenderedBundle(ctx, target.Values); err != nil {
			return nil, ReasonChartUnreadable, fmt.Errorf("render controller chart with the deployed values of revision %d: %w", target.Revision, err)
		}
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
	values, reason := ProveChange(ProofInput{Release: rel, Reread: reread, ChartName: name, ChartVersion: version, GatewayPodImageIDs: ids, Deployed: deployed, Rendered: rendered}, ch)
	return values, reason, nil
}

// listenerPinned reports whether the deployed supervisor and sandbox runtime
// images are both referenced by an immutable digest.
func listenerPinned(release *helm.DeployedRelease) bool {
	return imageDigest(release.Computed, "supervisor", "image") != "" &&
		imageDigest(release.Computed, "sandboxRuntime", "image") != ""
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
