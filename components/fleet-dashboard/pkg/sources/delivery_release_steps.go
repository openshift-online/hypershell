package sources

import (
	"sort"
	"time"
)

// Release details (fleet-dashboard-delivery-pipeline.spec FLT-DLV-27): the
// steps from a change's builds to its published bundle, for an on-demand popup.

// Kinds of release step.
const (
	releaseStepBuild          = "build"
	releaseStepImagePolicy    = "image-policy"
	releaseStepGroupPolicy    = "group-policy"
	releaseStepManagedRelease = "managed-release"
)

// groupPolicyPhase is the estimate key of the group policy check (FLT-DLV-27).
const groupPolicyPhase = stagePolicy + ":group"

// DeliveryReleaseStep is one row of the Release details popup (FLT-DLV-27).
type DeliveryReleaseStep struct {
	Kind string `json:"kind"`
	// Component is the short component name of a build or image-policy row.
	Component  string `json:"component,omitempty"`
	State      string `json:"state"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
	URL        string `json:"url,omitempty"`
	// Blocking says the Konflux release waits for this step.
	Blocking bool `json:"blocking"`
	// Inferred marks a step the dashboard cannot read and infers.
	Inferred bool `json:"inferred,omitempty"`
	// Bundle names the managed release's first bundle.
	Bundle          *DeliveryBundle `json:"bundle,omitempty"`
	EstimateSeconds *int64          `json:"estimateSeconds,omitempty"`
	SlowestSeconds  *int64          `json:"slowestSeconds,omitempty"`
}

// attachReleaseSteps fills each change's release steps from its own commit's
// check runs, its Release stage, and its first bundle. It makes no call.
func attachReleaseSteps(in deliveryInput, changes []DeliveryChange, est map[string]PhaseEstimate) {
	for i := range changes {
		changes[i].ReleaseSteps = releaseSteps(in, &changes[i], est)
	}
}

func releaseSteps(in deliveryInput, ch *DeliveryChange, est map[string]PhaseEstimate) []DeliveryReleaseStep {
	out := []DeliveryReleaseStep{}
	withEstimate := func(s DeliveryReleaseStep, phase string) DeliveryReleaseStep {
		if e, ok := est[phase]; ok {
			m, sl := e.MedianSeconds, e.SlowestSeconds
			s.EstimateSeconds, s.SlowestSeconds = &m, &sl
		}
		return s
	}
	fromRun := func(kind string, c componentCheck, blocking bool) DeliveryReleaseStep {
		s := DeliveryReleaseStep{
			Kind: kind, State: checkState(c.run), Blocking: blocking,
			StartedAt: c.run.StartedAt, FinishedAt: c.run.CompletedAt, URL: c.run.URL,
		}
		if kind != releaseStepGroupPolicy {
			s.Component = shortComponent(c.component, in.appName)
		}
		return s
	}

	builds, policies := classifyChecks(in.checks[ch.SHA])
	built := map[string]bool{}
	for _, b := range newestPerComponent(builds) {
		built[b.component] = true
		out = append(out, withEstimate(fromRun(releaseStepBuild, b, true), buildPhase(b.component)))
	}
	var group, image []componentCheck
	for _, p := range policies {
		switch {
		case p.component == groupPolicyComponent:
			group = append(group, p)
		case built[p.component]:
			image = append(image, p)
		}
	}
	for _, p := range newestPerComponent(image) {
		out = append(out, withEstimate(fromRun(releaseStepImagePolicy, p, len(group) == 0), policyPhase(p.component)))
	}
	if g := newestPerComponent(group); len(g) > 0 {
		out = append(out, withEstimate(fromRun(releaseStepGroupPolicy, g[0], true), groupPolicyPhase))
	}

	for _, s := range ch.Stages {
		if s.Key != stageRelease || s.State == StageNotNeeded {
			continue
		}
		r := DeliveryReleaseStep{
			Kind: releaseStepManagedRelease, State: s.State, Blocking: true, Inferred: true,
			StartedAt: s.StartedAt, FinishedAt: s.FinishedAt, Bundle: ch.Bundle,
		}
		if ch.Bundle != nil {
			r.State, r.FinishedAt = StagePassed, ch.Bundle.PublishedAt
		}
		out = append(out, withEstimate(r, stageRelease))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// newestPerComponent keeps the newest run of each component, ordered by
// component name. A replaced run (cancelled, skipped, stale) loses to any
// other run of the same component.
func newestPerComponent(checks []componentCheck) []componentCheck {
	best := map[string]componentCheck{}
	for _, c := range checks {
		cur, ok := best[c.component]
		replaced := checkState(c.run) == StageNotNeeded
		curReplaced := ok && checkState(cur.run) == StageNotNeeded
		if !ok || (curReplaced && !replaced) || (curReplaced == replaced && c.run.StartedAt > cur.run.StartedAt) {
			best[c.component] = c
		}
	}
	out := make([]componentCheck, 0, len(best))
	for _, c := range best {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].component < out[j].component })
	return out
}

// groupPolicySample is one run of the Group policy check phase on a commit:
// from the latest passed component build completion to the newest passed
// group policy check's completion (FLT-DLV-27).
func groupPolicySample(buildEnd map[string]time.Time, policies []componentCheck) (start, end time.Time, ok bool) {
	for _, t := range buildEnd {
		if t.After(start) {
			start = t
		}
	}
	if start.IsZero() {
		return start, end, false
	}
	for _, p := range policies {
		if p.component != groupPolicyComponent || checkState(p.run) != StagePassed {
			continue
		}
		if t, okT := parseTime(p.run.CompletedAt); okT && t.After(end) {
			end = t
		}
	}
	return start, end, !end.IsZero()
}
