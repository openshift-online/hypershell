// Package servicerouting keeps the deployed gateway-mediated service routing
// of managed gateways that predate service exposure, and runs the explicit
// cutover that turns it off (sandbox-service-exposure.transitional.spec.md,
// OSG-SVXT-01 to OSG-SVXT-04).
package servicerouting

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
)

// Routing record values (OSG-SVXT-01).
const (
	RecordLegacy   = "legacy"
	RecordDisabled = "disabled"
)

// Cutover phases (OSG-SVXT-02).
const (
	PhaseRequested = "requested"
	PhaseBlocked   = "blocked"
	PhaseSwitching = "switching"
	PhaseCompleted = "completed"
)

// Exposure states and stable reason codes the controller reports.
const (
	ExposureUnavailable = "unavailable"
	ExposureEnabling    = "enabling"
	ExposureDisabling   = "disabling"

	ReasonStateUnknown           = "service_routing_state_unknown"
	ReasonCutoverRequested       = "cutover_requested"
	ReasonCutoverSwitching       = "cutover_switching"
	ReasonCutoverAvailable       = "cutover_available"
	ReasonLegacyForwardingActive = "legacy_forwarding_active"

	ReasonReleaseUnreadable = "release_unreadable"
	ReasonReleaseChanged    = "release_changed"
	// ReasonChartVersionMismatch means the controller's chart is not the
	// deployed chart: its name, version or content (templates, default
	// values, schema or files) differs (OSG-SVCX-03).
	ReasonChartVersionMismatch       = "chart_version_mismatch"
	ReasonRenderedDiffNotRoutingOnly = "rendered_diff_not_routing_only"
	ReasonImageEquivalenceUnverified = "image_equivalence_unverified"
	ReasonImageDigestChanged         = "image_digest_changed"
	ReasonIngressNotReady            = "application_ingress_not_ready"
	ReasonRoutingNotConfirmedOff     = "routing_not_confirmed_off"
	ReasonRoutingValueChanged        = "routing_value_would_change"
)

// Action is what a values-rendering pass does with a managed gateway's
// routing value.
type Action int

const (
	// ActionRender renders Render.
	ActionRender Action = iota
	// ActionEstablish reports Report first and renders per the stored record.
	ActionEstablish
	// ActionDefer applies nothing (unknown deployed value).
	ActionDefer
)

// Decision is one row of the OSG-SVXT-01 rendering table.
type Decision struct {
	Action Action
	Render bool
	// Report is the record to report ("legacy" or "disabled"); empty for none.
	Report string
}

// NeedsDeployedValue reports whether the decision for record depends on the
// effective deployed routing value. A disabled record never does.
func NeedsDeployedValue(record *string) bool {
	return record == nil || *record != RecordDisabled
}

// Decide applies the OSG-SVXT-01 rendering table. It never substitutes a
// default for an unknown deployed value.
func Decide(record *string, deployed helm.RoutingSetting) Decision {
	switch {
	case record != nil && *record == RecordDisabled:
		return Decision{Action: ActionRender, Render: false}
	case record != nil && *record == RecordLegacy:
		switch deployed {
		case helm.RoutingOn:
			// Rendered explicitly, so a newer chart default cannot change it
			// (OSG-SVXT-01.05).
			return Decision{Action: ActionRender, Render: true}
		case helm.RoutingOff:
			// A disabled setting is never turned on.
			return Decision{Action: ActionRender, Render: false, Report: RecordDisabled}
		default:
			return Decision{Action: ActionDefer}
		}
	case record == nil:
		switch deployed {
		case helm.RoutingOn:
			return Decision{Action: ActionEstablish, Report: RecordLegacy}
		case helm.RoutingOff:
			return Decision{Action: ActionEstablish, Report: RecordDisabled}
		default:
			return Decision{Action: ActionDefer}
		}
	default:
		// An unrecognized record value is not a state this controller knows.
		return Decision{Action: ActionDefer}
	}
}

// RenderForRecord is the rendered value once the API returned the stored
// record after an establish report. ok is false for an absent or unknown
// record, which defers.
func RenderForRecord(record *string, deployed helm.RoutingSetting) (render bool, ok bool) {
	switch {
	case record != nil && *record == RecordDisabled:
		return false, true
	case record != nil && *record == RecordLegacy && deployed == helm.RoutingOn:
		return true, true
	case record != nil && *record == RecordLegacy && deployed == helm.RoutingOff:
		return false, true
	default:
		return false, false
	}
}

// ProofInput is what the configuration-only proof (OSG-SVCX-03) inspects.
type ProofInput struct {
	// Release is the deployed release read before the change.
	Release *helm.DeployedRelease
	// Reread is the same release read again immediately before the mutation.
	Reread *helm.DeployedRelease
	// ChartName and ChartVersion identify the controller's chart, which is
	// the chart the upgrade uses; it must be the deployed chart.
	ChartName    string
	ChartVersion string
	// GatewayPodImageIDs are status.containerStatuses[].imageID of the
	// running gateway pods, one entry per pod.
	GatewayPodImageIDs [][]string
	// Deployed is the chart and manifest recorded in the revision the proof
	// inspects: Release, or for a retried failed attempt the last deployed
	// revision.
	Deployed *helm.ReleaseBundle
	// Rendered is the controller's chart and the manifest an upgrade through
	// it renders with that revision's values unchanged.
	Rendered *helm.ReleaseBundle
}

// imagePaths are the effective image references the proof pins: gateway,
// supervisor and sandbox runtime.
var imagePaths = [][]string{{"gateway", "image"}, {"supervisor", "image"}, {"sandboxRuntime", "image"}}

// ProveRoutingOff proves that turning routing off is a configuration-only
// change and returns the values to apply: the deployed release values
// verbatim with only enable_gateway_service_routing set to false. reason is
// a stable code when the proof fails; values are then nil.
func ProveRoutingOff(in ProofInput) (map[string]interface{}, string) {
	return ProveChange(in, routingOff)
}

// Change is a configuration-only change the proof admits (OSG-SVCX-03).
type Change struct {
	// Apply changes a copy of the deployed release values.
	Apply func(values map[string]interface{})
	// Approved are the leaf paths, joined with "/", that may differ.
	Approved []string
	// Preserved are approved paths that may only be added: a value already
	// deployed there must not change.
	Preserved map[string]bool
	// Lists are list paths whose only approved difference is the entry
	// named ListEntry.
	Lists     map[string]bool
	ListEntry string
	// RoutingMayChange is true only for the cutover and the opt-out
	// (OSG-SVXT-02, OSG-SVXT-04); every other change keeps the effective
	// routing value.
	RoutingMayChange bool
	// DiffReason is the reason a difference outside the approved keys reports.
	DiffReason string
}

var routingPath = strings.Join(helm.GatewayServiceRoutingPath, "/")

// routingOff is the cutover and opt-out change: only the routing value set
// to false.
var routingOff = Change{
	Apply:            func(v map[string]interface{}) { helm.SetValue(v, false, helm.GatewayServiceRoutingPath...) },
	Approved:         []string{routingPath},
	RoutingMayChange: true,
	DiffReason:       ReasonRenderedDiffNotRoutingOnly,
}

// ProveChange proves that ch is a configuration-only change of the deployed
// release (OSG-SVCX-03) and returns the values to apply: the deployed release
// values with only ch applied. reason is a stable code when the proof fails;
// values are then nil.
func ProveChange(in ProofInput, ch Change) (map[string]interface{}, string) {
	if in.Release == nil || in.Reread == nil {
		return nil, ReasonReleaseUnreadable
	}
	// A failed attempt of exactly this change is retried from the revision
	// Helm still considers released, so one failed upgrade does not stall
	// the change for good. Any other failed revision stays unproven.
	if base := retryBase(in.Release, ch); base != nil {
		again := retryBase(in.Reread, ch)
		if again == nil || in.Reread.Revision != in.Release.Revision {
			return nil, ReasonReleaseChanged
		}
		in.Release, in.Reread = base, again
	}
	// Only a settled release is a known deployed state: a pending or failed
	// release may not be what the pods run.
	if in.Release.Status != "" && in.Release.Status != "deployed" {
		return nil, ReasonReleaseChanged
	}
	if in.Release.Revision != in.Reread.Revision || in.Release.Chart != in.Reread.Chart ||
		in.Release.ChartVersion != in.Reread.ChartVersion || !reflect.DeepEqual(in.Release.Values, in.Reread.Values) {
		return nil, ReasonReleaseChanged
	}
	// The upgrade uses the controller's chart, so it must be the deployed
	// chart: the change never carries a different chart into the gateway.
	if in.ChartName == "" || in.ChartName != in.Release.Chart || in.ChartVersion != in.Release.ChartVersion {
		return nil, ReasonChartVersionMismatch
	}
	if reason := proveDeployedChart(in, ch); reason != "" {
		return nil, reason
	}
	values, err := render(in.Release.Values, ch)
	if err != nil {
		return nil, ReasonReleaseUnreadable
	}
	if !ch.RoutingMayChange {
		before := helm.EffectiveGatewayServiceRouting(in.Release)
		after := helm.EffectiveGatewayServiceRouting(&helm.DeployedRelease{ChartVersion: in.Release.ChartVersion, Values: values})
		if before == helm.RoutingUnknown || before != after {
			return nil, ReasonRoutingValueChanged
		}
	}
	for _, p := range diffPaths(in.Release.Values, values, "") {
		if !ch.approved(p, in.Release.Values, values) {
			return nil, ch.DiffReason
		}
	}
	// The values are reused verbatim, so the effective references are equal
	// before and after by construction; each must also be an immutable digest.
	var gatewayDigest string
	for i, path := range imagePaths {
		digest := imageDigest(in.Release.Computed, path...)
		if digest == "" {
			return nil, ReasonImageEquivalenceUnverified
		}
		if i == 0 {
			gatewayDigest = digest
		}
	}
	// Every running gateway pod must run the pinned digest: during a rollout
	// a pod on another digest fails the proof.
	if len(in.GatewayPodImageIDs) == 0 {
		return nil, ReasonImageEquivalenceUnverified
	}
	for _, pod := range in.GatewayPodImageIDs {
		if !runsDigest(pod, gatewayDigest) {
			return nil, ReasonImageDigestChanged
		}
	}
	return values, ""
}

// proveDeployedChart proves that the controller's chart is the deployed
// chart, so the upgrade renders the change from the deployed chart
// (OSG-SVCX-03 step 3). An equal name and version do not prove it: a
// HyperShell template patch on the same OpenShell tag keeps the version.
// The chart content recorded in the inspected revision must equal the
// controller's chart content, and the controller's chart rendered with that
// revision's values unchanged must reproduce the deployed manifest object for
// object, so nothing but the approved value change can reach the gateway.
// A different chart reports ReasonChartVersionMismatch; a different rendered
// manifest reports the change's rendered-difference reason.
func proveDeployedChart(in ProofInput, ch Change) string {
	if in.Deployed == nil || in.Rendered == nil {
		return ReasonChartUnreadable
	}
	// The bundle must belong to the revision whose values are proven, and
	// both renders must use exactly those values.
	if in.Deployed.Revision != in.Release.Revision || !sameValues(in.Deployed.Config, in.Release.Values) ||
		!sameValues(in.Rendered.Config, in.Release.Values) {
		return ReasonReleaseChanged
	}
	if len(helm.ChartDifferences(in.Deployed.Chart, in.Rendered.Chart)) > 0 {
		return ReasonChartVersionMismatch
	}
	diff, err := helm.ManifestDifferences(in.Deployed.Manifest, in.Rendered.Manifest)
	if err != nil || len(diff) > 0 {
		return ch.DiffReason
	}
	return ""
}

// sameValues reports whether two value maps have the same JSON form; an
// absent map equals an empty one.
func sameValues(a, b map[string]interface{}) bool {
	na, err := render(a, Change{Apply: func(map[string]interface{}) {}})
	if err != nil {
		return false
	}
	nb, err := render(b, Change{Apply: func(map[string]interface{}) {}})
	if err != nil {
		return false
	}
	return reflect.DeepEqual(na, nb)
}

// runsDigest reports whether one of a pod's container imageIDs is digest.
func runsDigest(imageIDs []string, digest string) bool {
	for _, id := range imageIDs {
		if strings.HasSuffix(id, "@"+digest) {
			return true
		}
	}
	return false
}

// retryBase returns the last deployed revision when rel is a failed revision
// whose chart is that revision's chart and whose values are exactly that
// revision's values with ch applied: a failed attempt of ch. It returns nil
// for every other release, and for a change that cannot move routing.
func retryBase(rel *helm.DeployedRelease, ch Change) *helm.DeployedRelease {
	if !ch.RoutingMayChange || rel == nil || rel.Status != "failed" || rel.LastDeployed == nil || rel.LastDeployed.Status != helm.ReleaseStatusDeployed {
		return nil
	}
	base := rel.LastDeployed
	if base.Chart != rel.Chart || base.ChartVersion != rel.ChartVersion || base.Revision >= rel.Revision {
		return nil
	}
	want, err := render(base.Values, ch)
	if err != nil || !reflect.DeepEqual(want, rel.Values) {
		return nil
	}
	return base
}

// render applies ch to a copy of deployed and normalizes the result to the
// JSON types Helm reads back, so equal values compare equal.
func render(deployed map[string]interface{}, ch Change) (map[string]interface{}, error) {
	values, err := deepCopy(deployed)
	if err != nil {
		return nil, err
	}
	ch.Apply(values)
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("encode rendered values: %w", err)
	}
	out := map[string]interface{}{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode rendered values: %w", err)
	}
	return out, nil
}

// approved reports whether the differing path p is an approved key of ch: an
// approved leaf or a key below one, a section that did not exist before and
// holds only approved keys, or an owned list whose other entries are equal.
func (ch Change) approved(p string, before, after map[string]interface{}) bool {
	path := strings.Split(p, "/")
	for _, a := range ch.Approved {
		if p == a || strings.HasPrefix(p, a+"/") {
			if ch.Preserved[a] {
				_, existed := helm.LookupValue(before, strings.Split(a, "/")...)
				return !existed
			}
			return true
		}
	}
	if ch.Lists[p] {
		b, _ := helm.LookupValue(before, path...)
		a, _ := helm.LookupValue(after, path...)
		if _, isList := a.([]interface{}); !isList {
			return false
		}
		if b == nil {
			b = []interface{}{}
		}
		return reflect.DeepEqual(helm.WithoutNamedEntry(b, ch.ListEntry), helm.WithoutNamedEntry(a, ch.ListEntry))
	}
	if _, existed := helm.LookupValue(before, path...); existed {
		return false
	}
	sub, ok := helm.LookupValue(after, path...)
	if !ok {
		return false
	}
	leaves := diffPaths(map[string]interface{}{}, sub, p)
	if len(leaves) == 0 {
		return false
	}
	for _, leaf := range leaves {
		if leaf == p || !ch.approved(leaf, before, after) {
			return false
		}
	}
	return true
}

// imageDigest returns the immutable digest of the effective image at path in
// computed values: the image.digest value, or a digest embedded in the tag
// or repository. Empty when the reference is mutable.
func imageDigest(computed map[string]interface{}, path ...string) string {
	raw, ok := helm.LookupValue(computed, path...)
	if !ok {
		return ""
	}
	image, ok := raw.(map[string]interface{})
	if !ok {
		return ""
	}
	if d, _ := image["digest"].(string); isDigest(d) {
		return d
	}
	for _, key := range []string{"tag", "repository"} {
		if v, _ := image[key].(string); strings.Contains(v, "@") {
			if d := v[strings.LastIndex(v, "@")+1:]; isDigest(d) {
				return d
			}
		}
	}
	return ""
}

func isDigest(d string) bool {
	hex, ok := strings.CutPrefix(d, "sha256:")
	if !ok || len(hex) != 64 {
		return false
	}
	for _, c := range hex {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// diffPaths lists the leaf paths whose values differ between a and b.
func diffPaths(a, b interface{}, prefix string) []string {
	am, aok := a.(map[string]interface{})
	bm, bok := b.(map[string]interface{})
	if !aok || !bok {
		if reflect.DeepEqual(a, b) {
			return nil
		}
		return []string{prefix}
	}
	var out []string
	seen := map[string]bool{}
	for k := range am {
		seen[k] = true
	}
	for k := range bm {
		seen[k] = true
	}
	for k := range seen {
		p := k
		if prefix != "" {
			p = prefix + "/" + k
		}
		av, aHas := am[k]
		bv, bHas := bm[k]
		if aHas != bHas {
			out = append(out, p)
			continue
		}
		out = append(out, diffPaths(av, bv, p)...)
	}
	return out
}

func deepCopy(m map[string]interface{}) (map[string]interface{}, error) {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		c, err := deepCopyValue(v)
		if err != nil {
			return nil, err
		}
		out[k] = c
	}
	return out, nil
}

func deepCopyValue(v interface{}) (interface{}, error) {
	switch t := v.(type) {
	case map[string]interface{}:
		return deepCopy(t)
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, e := range t {
			c, err := deepCopyValue(e)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	case string, bool, float64, int, int64, nil:
		return t, nil
	default:
		return nil, fmt.Errorf("unsupported value type %T", v)
	}
}

// Report is one ReportServiceRouting call.
type Report struct {
	GatewayServiceRouting string
	CutoverPhase          string
	CutoverReason         string
	ExposureState         string
	ExposureReason        string
}

// Stored is the record the API server stored after a report.
type Stored struct {
	GatewayServiceRouting *string
	CutoverPhase          string
	CutoverReason         string
}

// Gateway is the cutover-relevant state of one managed gateway.
type Gateway struct {
	Record         *string
	Phase          string
	ExposureReason string
}

// Deps are the effects the cutover needs, bound to one gateway namespace.
type Deps interface {
	Report(ctx context.Context, r Report) (Stored, error)
	ReleaseReader
	// IngressUnmet returns the reason code of the first unmet application
	// ingress gate or cluster-level control, or "" when the replacement path
	// is ready (OSG-SVXT-02 precondition 3).
	IngressUnmet(ctx context.Context) string
	// ApplyRoutingOff upgrades the release with values: the deployed chart
	// and values with only the routing value changed.
	ApplyRoutingOff(ctx context.Context, values map[string]interface{}) error
}

// Outcome is the result of one cutover step.
type Outcome struct {
	// Retry is true when the step must be retried with backoff.
	Retry bool
	// Reason is the stable code of a stalled or blocked step.
	Reason string
	// Applied is true when a configuration-only change was applied.
	Applied bool
	// Done is true when no more cutover or opt-out work remains.
	Done bool
}

// Active reports whether gw has cutover work: phase requested or switching.
func Active(gw Gateway) bool {
	return gw.Phase == PhaseRequested || gw.Phase == PhaseSwitching
}

// Step runs one idempotent, resumable cutover step for gw (OSG-SVXT-02). It
// never renders true and never upgrades when the proof fails. It does not
// touch observed_generation.
func Step(ctx context.Context, gw Gateway, deps Deps) (Outcome, error) {
	switch gw.Phase {
	case PhaseRequested:
		return stepRequested(ctx, gw, deps)
	case PhaseSwitching:
		return switchOff(ctx, deps, true, func(reason string) Report {
			return Report{CutoverPhase: PhaseSwitching, CutoverReason: reason, ExposureState: ExposureEnabling, ExposureReason: reason}
		}, Report{CutoverPhase: PhaseCompleted})
	default:
		return Outcome{Done: true}, nil
	}
}

func stepRequested(ctx context.Context, gw Gateway, deps Deps) (Outcome, error) {
	block := func(reason string) (Outcome, error) {
		if _, err := deps.Report(ctx, Report{CutoverPhase: PhaseBlocked, CutoverReason: reason}); err != nil {
			return Outcome{Retry: true}, fmt.Errorf("report cutover blocked (%s): %w", reason, err)
		}
		return Outcome{Reason: reason, Done: true}, nil
	}
	// The replacement path is read now, not from a stored observation that
	// stops refreshing once the cutover is requested (OSG-SVXT-02
	// precondition 3).
	if reason := deps.IngressUnmet(ctx); reason != "" {
		return block(reason)
	}
	// A failed read is retried; only a completed proof can block
	// the cutover with a reason.
	if _, reason, err := prove(ctx, deps); err != nil {
		return Outcome{Retry: true}, err
	} else if reason != "" {
		return block(reason)
	}
	stored, err := deps.Report(ctx, Report{CutoverPhase: PhaseSwitching, ExposureState: ExposureEnabling, ExposureReason: ReasonCutoverSwitching})
	if err != nil {
		return Outcome{Retry: true}, fmt.Errorf("report cutover switching: %w", err)
	}
	if stored.CutoverPhase != PhaseSwitching || stored.GatewayServiceRouting == nil || *stored.GatewayServiceRouting != RecordDisabled {
		// Not committed: act only on a committed phase.
		return Outcome{Retry: true, Reason: ReasonCutoverRequested}, nil
	}
	return Step(ctx, Gateway{Record: stored.GatewayServiceRouting, Phase: PhaseSwitching, ExposureReason: gw.ExposureReason}, deps)
}

// OptOut turns legacy routing off on a gateway whose record became disabled
// while its deployed value is still on (OSG-SVXT-04).
func OptOut(ctx context.Context, deps Deps) (Outcome, error) {
	return switchOff(ctx, deps, false, func(string) Report {
		return Report{ExposureState: ExposureDisabling, ExposureReason: ReasonLegacyForwardingActive}
	}, Report{})
}

// switchOff reruns the proof, and for a cutover the replacement path check,
// immediately before the mutation, applies the configuration-only change,
// and confirms the deployed value is off. An opt-out withdraws exposure, so
// it does not need the replacement path.
func switchOff(ctx context.Context, deps Deps, cutover bool, stalled func(reason string) Report, done Report) (Outcome, error) {
	rel, err := deps.Release(ctx)
	if err != nil || rel == nil {
		return stall(ctx, deps, stalled, ReasonReleaseUnreadable, err)
	}
	if helm.EffectiveGatewayServiceRouting(rel) != helm.RoutingOff {
		values, reason, err := proveWith(ctx, deps, rel)
		if err != nil || reason != "" {
			return stall(ctx, deps, stalled, reason, err)
		}
		if cutover {
			if reason := deps.IngressUnmet(ctx); reason != "" {
				return stall(ctx, deps, stalled, reason, nil)
			}
		}
		if err := deps.ApplyRoutingOff(ctx, values); err != nil {
			return stall(ctx, deps, stalled, ReasonRoutingNotConfirmedOff, err)
		}
		if rel, err = deps.Release(ctx); err != nil || helm.EffectiveGatewayServiceRouting(rel) != helm.RoutingOff {
			out, serr := stall(ctx, deps, stalled, ReasonRoutingNotConfirmedOff, err)
			out.Applied = true
			return out, serr
		}
	}
	if done != (Report{}) {
		if _, err := deps.Report(ctx, done); err != nil {
			return Outcome{Retry: true}, fmt.Errorf("report cutover %s: %w", done.CutoverPhase, err)
		}
	}
	return Outcome{Applied: true, Done: true}, nil
}

func stall(ctx context.Context, deps Deps, stalled func(string) Report, reason string, cause error) (Outcome, error) {
	if reason == "" {
		reason = ReasonReleaseUnreadable
	}
	if _, err := deps.Report(ctx, stalled(reason)); err != nil {
		cause = joinErr(cause, fmt.Errorf("report stalled routing change (%s): %w", reason, err))
	}
	return Outcome{Retry: true, Reason: reason}, cause
}

func joinErr(a, b error) error {
	if a == nil {
		return b
	}
	return fmt.Errorf("%w; %w", a, b)
}

// prove reads the release and runs the proof. A read failure is an error to
// retry, never a reason: a reason ends a requested cutover as blocked, and
// some reasons tell the owner to create a new gateway.
func prove(ctx context.Context, deps Deps) (map[string]interface{}, string, error) {
	rel, err := deps.Release(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("read deployed release: %w", err)
	}
	if rel == nil {
		return nil, "", fmt.Errorf("read deployed release: no release")
	}
	return proveWith(ctx, deps, rel)
}

func proveWith(ctx context.Context, deps Deps, rel *helm.DeployedRelease) (map[string]interface{}, string, error) {
	values, reason, err := proveChange(ctx, deps, rel, routingOff)
	if err != nil {
		// A read failure is retried; it is not a blocked reason (OSG-SVXT-02.02).
		return nil, "", err
	}
	return values, reason, nil
}
