package sources

import (
	"strings"
	"testing"
)

// releaseInput: c4 built agent and cli. Its agent policy check failed on an
// older image of another component, its cli policy check and its group policy
// check passed, and bundle b4 carries both components from c4.
func releaseInput() deliveryInput {
	in := compInput()
	in.checks["c4"] = []CheckRun{
		run("agent-on-push", "completed", "success", 20),
		run("cli-on-push", "completed", "success", 22),
		run("app-enterprise-contract / agent", "completed", "failure", 23),
		run("app-enterprise-contract / cli", "completed", "success", 24),
		run("app-enterprise-contract / pr group", "completed", "neutral", 26),
	}
	b4 := bundle(4, "c4", map[string]string{"api": "c4", "cli": "c4", "agent": "c4"})
	b4.Date = tm(30)
	in.bundles = append(in.bundles, b4)
	return in
}

func TestReleaseStepsRows(t *testing.T) {
	// Verifies: FLT-DLV-27.01
	p := payloadOf(releaseInput())
	c := change(t, p, "c4")
	var got []string
	for _, s := range c.ReleaseSteps {
		got = append(got, s.Kind+":"+s.Component)
	}
	want := "build:agent,build:cli,image-policy:agent,image-policy:cli,group-policy:,managed-release:"
	if strings.Join(got, ",") != want {
		t.Fatalf("release steps = %v, want %s", got, want)
	}
	for _, s := range c.ReleaseSteps {
		if s.Kind == releaseStepImagePolicy && s.Blocking {
			t.Errorf("image policy %s blocks the release; the group check decides", s.Component)
		}
	}
	r := c.ReleaseSteps[len(c.ReleaseSteps)-1]
	if c.Bundle == nil || r.State != StagePassed || !r.Inferred || r.Bundle == nil || r.Bundle.Tag != c.Bundle.Tag || r.FinishedAt != c.Bundle.PublishedAt {
		t.Errorf("managed release = %+v, want passed, inferred, finishing at bundle %+v", r, c.Bundle)
	}
	if g := c.ReleaseSteps[4]; g.State != StagePassed || g.StartedAt != tm(21) || g.FinishedAt != tm(26) {
		t.Errorf("group policy = %+v, want passed %s to %s", g, tm(21), tm(26))
	}
}

func TestReleaseStepsGroupPolicyEstimate(t *testing.T) {
	// Verifies: FLT-DLV-27.02
	in := releaseInput()
	for _, sha := range []string{"c1", "c2", "c3"} {
		in.checks[sha] = []CheckRun{
			run("cli-on-push", "completed", "success", 10),
			run("app-enterprise-contract / pr group", "completed", "neutral", 14),
		}
	}
	p := payloadOf(in)
	for _, s := range change(t, p, "c4").ReleaseSteps {
		if s.Kind != releaseStepGroupPolicy {
			continue
		}
		if s.EstimateSeconds == nil || *s.EstimateSeconds != 4*60 {
			t.Fatalf("group policy estimate = %v, want 4 min", s.EstimateSeconds)
		}
		return
	}
	t.Fatal("no group policy row")
}
