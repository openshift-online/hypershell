package sources

import (
	"slices"
	"testing"
	"time"
)

func at(hm string) time.Time {
	t, _ := time.Parse(time.RFC3339, "2026-11-01T"+hm+":00Z")
	return t
}

func runsOf(ends []string, mins []int) []phaseRun {
	out := make([]phaseRun, len(mins))
	for i, m := range mins {
		out[i] = phaseRun{end: at(ends[i]), dur: time.Duration(m) * time.Minute}
	}
	return out
}

func TestEstimatesFromLastFiveRuns(t *testing.T) {
	// Verifies: FLT-DLV-09.01, FLT-DLV-09.02
	ends := []string{"01:00", "02:00", "03:00", "04:00", "05:00", "06:00", "07:00"}
	samples := map[string][]phaseRun{
		stageRelease: runsOf(ends, []int{30, 31, 32, 40, 41, 42, 90}),
		stagePolicy:  runsOf(ends[:2], []int{3, 4}),
	}
	got := estimates(samples, at("08:00"))
	e, ok := got[stageRelease]
	if !ok || e.MedianSeconds != 41*60 || e.SlowestSeconds != 90*60 || e.Samples != 5 {
		t.Errorf("release estimate = %+v, want median 41 min, slowest 90 min from the last 5 runs", e)
	}
	if _, ok := got[stagePolicy]; ok {
		t.Error("two runs produced an estimate")
	}
	// Runs that end after now are not history yet.
	if e := estimates(samples, at("05:30"))[stageRelease]; e.MedianSeconds != 32*60 || e.SlowestSeconds != 41*60 {
		t.Errorf("estimate at 05:30 = %+v, want median 32, slowest 41 from the 5 runs ended by then", e)
	}
}

func TestStageEstimateSlowestComponent(t *testing.T) {
	// Verifies: FLT-DLV-09.04
	est := map[string]PhaseEstimate{
		buildPhase("a"): {MedianSeconds: 8 * 60, SlowestSeconds: 20 * 60, Samples: 5},
		buildPhase("b"): {MedianSeconds: 14 * 60, SlowestSeconds: 16 * 60, Samples: 3},
	}
	e, ok := stageEstimate(est, stageBuild, []string{"a", "b"})
	if !ok || e.MedianSeconds != 14*60 || e.SlowestSeconds != 20*60 {
		t.Errorf("build estimate = %+v, want 14 min estimate and 20 min slowest", e)
	}
	if _, ok := stageEstimate(est, stageBuild, []string{"a", "c"}); ok {
		t.Error("a component without an estimate still produced one")
	}
	if _, ok := stageEstimate(est, stagePolicy, []string{"a"}); ok {
		t.Error("policy check estimate without policy runs")
	}
}

func TestGateTimesFromEnvironmentRuns(t *testing.T) {
	// Verifies: FLT-DLV-08.06
	keys := []string{"analysis", "health"}
	runs := []CheckRun{
		{Name: "health", Status: "completed", Conclusion: "success", StartedAt: "2026-12-07T06:26:02Z", CompletedAt: "2026-12-07T06:26:02Z"},
		{Name: "analysis", Status: "completed", Conclusion: "success", StartedAt: "2026-12-07T06:26:03Z", CompletedAt: "2026-12-07T06:26:03Z"},
		{Name: "health/env/int-a", Status: "completed", Conclusion: "success", StartedAt: "2026-12-06T01:46:52Z", CompletedAt: "2026-12-06T01:54:41Z"},
		{Name: "analysis/env/int-a", Status: "completed", Conclusion: "success", StartedAt: "2026-12-06T01:46:50Z", CompletedAt: "2026-12-06T02:01:10Z"},
		// Another environment's run on the same commit is not this one's.
		{Name: "health/env/stage-a", Status: "completed", Conclusion: "failure", StartedAt: "2026-12-06T01:40:00Z", CompletedAt: "2026-12-06T01:41:00Z"},
	}
	scoped := envGateRuns(runs, keys, "env/int-a")
	if o, _ := gateOutcome(scoped, keys); o != OutcomePassed {
		t.Errorf("outcome = %s, want passed", o)
	}
	if when, rerun := gateTimes(scoped, keys); when != "2026-12-06T02:01:10Z" || rerun {
		t.Errorf("gate times = %s, %v; want the environment runs' pass 02:01:10", when, rerun)
	}

	// A gate the promoter did not run for the environment keeps its own runs.
	partial := envGateRuns(runs[:3], keys, "env/int-a")
	if when, _ := gateTimes(partial, keys); when != "2026-12-07T06:26:03Z" {
		t.Errorf("gate times = %s, want the analysis run named after the gate", when)
	}
	// Without environment runs, the runs are unchanged.
	if got := envGateRuns(runs[:2], keys, "env/int-a"); len(got) != 2 {
		t.Errorf("runs = %v, want the 2 runs unchanged", got)
	}
}

func TestCapGatesByDependents(t *testing.T) {
	// Verifies: FLT-DLV-08.07
	promo := &PromotionPayload{Environments: map[string]Environment{
		"int-a":   {},
		"stage-a": {DependsOn: []string{"int-a"}},
		"prod-a":  {DependsOn: []string{"stage-a"}},
	}}
	promo2 := func(merged, digest, gates string) histPromotion {
		return histPromotion{EnvPromotion: EnvPromotion{MergedAt: merged}, digest: digest, gatesAt: gates}
	}
	history := map[string][]histPromotion{
		"int-a": {
			promo2("2026-12-06T01:46:00Z", "B", "2026-12-07T05:04:10Z"),
			// No dependent promoted C: its time stands.
			promo2("2026-12-07T06:38:00Z", "C", "2026-12-07T06:53:00Z"),
		},
		"stage-a": {
			// An earlier promotion of B, before int-a's, bounds nothing.
			promo2("2026-12-05T10:00:00Z", "B", "2026-12-05T10:20:00Z"),
			promo2("2026-12-06T02:02:07Z", "B", "2026-12-06T02:20:00Z"),
		},
		// prod-a depends on stage-a only: its promotions do not bound int-a's gates.
		"prod-a": {promo2("2026-12-06T01:50:00Z", "B", "")},
	}
	capGatesByDependents(history, promo)
	if got := history["int-a"][0].gatesAt; got != "2026-12-06T02:02:07Z" {
		t.Errorf("int-a B gates = %s, want stage-a's promotion of B at 02:02:07", got)
	}
	if got := history["int-a"][1].gatesAt; got != "2026-12-07T06:53:00Z" {
		t.Errorf("int-a C gates = %s, want unchanged", got)
	}
	if got := history["stage-a"][1].gatesAt; got != "2026-12-06T02:20:00Z" {
		t.Errorf("stage-a gates = %s, want unchanged: prod-a promoted B before it", got)
	}
}

func TestGateTimesSkipRerun(t *testing.T) {
	// Verifies: FLT-DLV-09.05, FLT-DLV-08
	keys := []string{"analysis", "health"}
	once := []CheckRun{
		{Name: "analysis", Status: "completed", Conclusion: "success", StartedAt: "2026-11-01T10:00:00Z", CompletedAt: "2026-11-01T10:20:00Z"},
		{Name: "health", Status: "completed", Conclusion: "success", StartedAt: "2026-11-01T10:00:00Z", CompletedAt: "2026-11-01T10:05:00Z"},
	}
	if when, rerun := gateTimes(once, keys); when != "2026-11-01T10:20:00Z" || rerun {
		t.Errorf("gate times = %s, %v; want 10:20 without re-run", when, rerun)
	}
	// A gate re-posted after it passed keeps its first pass (FLT-DLV-02.03).
	reposted := append(append([]CheckRun(nil), once...), CheckRun{Name: "health", Status: "completed", Conclusion: "success", StartedAt: "2026-11-01T13:00:00Z", CompletedAt: "2026-11-01T13:01:00Z"})
	if when, rerun := gateTimes(reposted, keys); when != "2026-11-01T10:20:00Z" || rerun {
		t.Errorf("gate times = %s, %v; want the first pass 10:20 without re-run", when, rerun)
	}
	// A gate that failed and ran again before it passed is a re-run.
	twice := []CheckRun{
		{Name: "analysis", Status: "completed", Conclusion: "failure", StartedAt: "2026-11-01T10:00:00Z", CompletedAt: "2026-11-01T10:20:00Z"},
		{Name: "analysis", Status: "completed", Conclusion: "success", StartedAt: "2026-11-01T11:00:00Z", CompletedAt: "2026-11-01T11:10:00Z"},
		once[1],
	}
	when, rerun := gateTimes(twice, keys)
	if !rerun || when != "2026-11-01T11:10:00Z" {
		t.Errorf("gate times = %s, %v; want the first pass and a re-run flag", when, rerun)
	}
	if o, _ := gateOutcome(twice, keys); o != OutcomePassed {
		t.Errorf("outcome = %s, want passed from the latest runs", o)
	}

	// A re-run promotion is not sampled for its environment.
	in := deliveryInput{history: map[string][]histPromotion{
		"e1": {{EnvPromotion: EnvPromotion{MergedAt: "2026-11-01T10:00:00Z"}, digest: "d", gatesAt: when, rerun: true}},
	}}
	if got := phaseSamples(in, placeBundles(in), nil)[envPhase("e1")]; len(got) != 0 {
		t.Errorf("environment samples = %v, want none for a re-run gate", got)
	}
}

func TestEnvironmentEstimates(t *testing.T) {
	// Verifies: FLT-DLV-09.06, FLT-DLV-10
	at := func(m int) string { return time.Date(2026, 11, 1, 10, m, 0, 0, time.UTC).Format(time.RFC3339) }
	var promos []histPromotion
	// Three promotions replaced before their gates finished, then five passed
	// promotions of 20 minutes each.
	for i := 0; i < 3; i++ {
		promos = append(promos, histPromotion{EnvPromotion: EnvPromotion{MergedAt: at(i)}, outcome: OutcomeReplaced})
	}
	for i := 0; i < 5; i++ {
		promos = append(promos, histPromotion{EnvPromotion: EnvPromotion{MergedAt: at(10 + i)}, outcome: OutcomePassed, gatesAt: at(30 + i)})
	}
	spoke := make([]histPromotion, 0, 5)
	for i := 0; i < 5; i++ {
		spoke = append(spoke, histPromotion{EnvPromotion: EnvPromotion{MergedAt: at(10 + i)}, outcome: OutcomePassed, gatesAt: at(15 + i)})
	}
	in := deliveryInput{
		history: map[string][]histPromotion{"hub": promos, "spoke": spoke, "next": spoke},
		promo: &PromotionPayload{Order: []string{"hub", "spoke", "next"}, Environments: map[string]Environment{
			"hub": {}, "spoke": {}, "next": {DependsOn: []string{"hub"}},
		}},
	}
	groups := []envGroup{{name: "int", envs: []string{"hub", "spoke"}}, {name: "stage", envs: []string{"next"}}}
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	est := estimates(phaseSamples(in, placeBundles(in), groups), now)
	if e := est[envPhase("hub")]; e.Samples != 5 || e.MedianSeconds != 1200 {
		t.Errorf("hub estimate = %+v, want 5 passed promotions of 20 min", e)
	}
	groupEstimates(est, in, groups)
	// Int ends with its slowest environment (20 min); next waits for the hub
	// only and adds its own 5 min.
	if e := est[groupPhase("int")]; e.MedianSeconds != 1200 {
		t.Errorf("int estimate = %+v, want 20 min", e)
	}
	if e := est[groupPhase("stage")]; e.MedianSeconds != 300 {
		t.Errorf("stage estimate = %+v, want 5 min after int", e)
	}
}

func TestPhaseSamplesOncePerBundle(t *testing.T) {
	// Verifies: FLT-DLV-09.03
	in := deliveryInput{
		bundles: []*Release{
			{Tag: bundleTag(1, "b1"), Digest: "sha256:b1", Date: "2026-11-01T10:01:00Z"},
			{Tag: bundleTag(2, "b2"), Digest: "sha256:b2", Date: "2026-11-01T10:02:00Z"},
		},
		lockCommits: []LockCommit{
			{Digest: "sha256:b2", Date: "2026-11-01T11:00:00Z"},
			{Digest: "sha256:b1", Date: "2026-11-01T10:30:00Z"},
		},
		// Ten changes ride these two bundles.
		commits: linearRepo{n: 10}.newestFirst(at("09:00")),
	}
	got := phaseSamples(in, placeBundles(in), nil)[stageGitOps]
	if len(got) != 2 {
		t.Fatalf("GitOps update runs = %d, want one per bundle (2), not one per change", len(got))
	}
}

// policyPass is a passed policy check run of component that completed at hm.
func policyPass(component, hm string) CheckRun {
	return CheckRun{Name: "Konflux / demo-main-enterprise-contract / " + component, App: "konflux",
		Status: "completed", Conclusion: "neutral", CompletedAt: "2026-11-01T" + hm + ":00Z"}
}

func releaseMinutes(runs []phaseRun) []int {
	out := make([]int, len(runs))
	for i, r := range runs {
		out[i] = int(r.dur.Minutes())
	}
	return out
}

func TestReleaseSamplesSkipRecut(t *testing.T) {
	// Verifies: FLT-DLV-09.07
	comps := map[string]string{"demo-api-main": "c1", "demo-web-main": "c1"}
	in := deliveryInput{
		bundles: []*Release{
			{Tag: "b1", Digest: "sha256:b1", Date: "2026-11-01T10:01:00Z", ManifestsRev: "c1", Components: comps},
			{Tag: "b2", Digest: "sha256:b2", Date: "2026-11-01T19:01:00Z", ManifestsRev: "c1", Components: comps},
		},
		published: map[string]time.Time{"b1": at("10:03"), "b2": at("19:03")},
		checks:    map[string][]CheckRun{"c1": {policyPass("demo-api-main", "09:58"), policyPass("demo-web-main", "10:00")}},
	}
	got := releaseMinutes(phaseSamples(in, placement{}, nil)[stageRelease])
	if !slices.Equal(got, []int{3}) {
		t.Errorf("Release runs = %v min, want only B1's 3 min run: B2 is a re-cut", got)
	}
}

func TestReleaseSamplesStartBeforePublication(t *testing.T) {
	// Verifies: FLT-DLV-09.08
	in := deliveryInput{
		bundles: []*Release{
			{Tag: "b1", Digest: "sha256:b1", Date: "2026-11-01T10:01:00Z", ManifestsRev: "c1",
				Components: map[string]string{"demo-api-main": "c1", "demo-web-main": "c0"}},
			{Tag: "b2", Digest: "sha256:b2", Date: "2026-11-01T10:05:00Z", ManifestsRev: "c1",
				Components: map[string]string{"demo-api-main": "c1", "demo-web-main": "c1"}},
			// B3 adds no policy pass of its own: the 10:05 pass already made B2.
			{Tag: "b3", Digest: "sha256:b3", Date: "2026-11-01T12:00:00Z", ManifestsRev: "c1",
				Components: map[string]string{"demo-api-main": "c1", "demo-web-main": "c1", "demo-cli-main": "c0"}},
		},
		published: map[string]time.Time{"b1": at("10:02"), "b2": at("10:06"), "b3": at("12:02")},
		checks:    map[string][]CheckRun{"c1": {policyPass("demo-api-main", "10:00"), policyPass("demo-web-main", "10:05")}},
	}
	got := releaseMinutes(phaseSamples(in, placement{}, nil)[stageRelease])
	if !slices.Equal(got, []int{2, 1}) {
		t.Errorf("Release runs = %v min, want [2 1]: each from the latest pass before its own publication, and none for B3", got)
	}
}

func TestStageOverdue(t *testing.T) {
	// Verifies: FLT-DLV-04.01, FLT-DLV-04.02
	slowest := int64(14 * 60)
	s := DeliveryStage{Key: stageBuild, State: StageRunning, StartedAt: "2026-11-01T10:00:00Z", SlowestSeconds: &slowest}
	if !stageOverdue(s, at("10:20")) {
		t.Error("20 min against a 14 min slowest run is Overdue")
	}
	if stageOverdue(s, at("10:18")) {
		t.Error("18 min is within the slowest run plus 5 minutes")
	}
	s.SlowestSeconds = nil
	if stageOverdue(s, at("12:00")) {
		t.Error("a stage without an estimate is never Overdue")
	}
}

// withComponents gives the fixture's bundles component revisions: B1 web c02
// and api c01, B2 web c03 and api c05, B3 (pending) web c07 and api c08.
func withComponents(f *fixture) {
	f.lock.releases["lock1"].Components = map[string]string{"demo-web-main": f.repo.sha(2), "demo-api-main": f.repo.sha(1)}
	f.lock.releases["lock2"].Components = map[string]string{"demo-web-main": f.repo.sha(3), "demo-api-main": f.repo.sha(5)}
	f.reg.comps = map[string]map[string]string{"sha256:b3": {"demo-web-main": f.repo.sha(7), "demo-api-main": f.repo.sha(8)}}
}

func TestDeliveryContainmentByComponentRevision(t *testing.T) {
	// Verifies: FLT-DLV-06.05, FLT-DLV-06.02
	f := newFixture(t)
	withComponents(f)
	// c04 rebuilt web and the build failed; B2 (manifests c05) still carries
	// web from c03.
	f.gh.checks[f.repo.sha(4)] = []CheckRun{konflux("demo-web-main-on-push", "completed", "failure")}
	// c05 rebuilt api; B2 carries api from c05.
	f.gh.checks[f.repo.sha(5)] = []CheckRun{konflux("demo-api-main-on-push", "completed", "success")}
	p := f.refresh(t)
	if b := change(t, p, f.repo.sha(4)).Bundle; b == nil || b.Digest != "sha256:b3" {
		t.Errorf("c04 first bundle = %+v, want B3: B2's web revision is older than c04", b)
	}
	if b := change(t, p, f.repo.sha(5)).Bundle; b == nil || b.Digest != "sha256:b2" {
		t.Errorf("c05 first bundle = %+v, want B2", b)
	}
	// A change that rebuilt nothing keeps the manifest-revision rule.
	if b := change(t, p, f.repo.sha(3)).Bundle; b == nil || b.Digest != "sha256:b2" {
		t.Errorf("c03 first bundle = %+v, want B2 by manifest revision", b)
	}
}

func TestDeliveryOutsideBundleComponent(t *testing.T) {
	// Verifies: FLT-DLV-06.06, FLT-DLV-05.01
	f := newFixture(t)
	withComponents(f)
	f.gh.checks[f.repo.sha(10)] = []CheckRun{
		konflux("demo-board-main-on-push", "completed", "success"),
		konflux("demo-main-enterprise-contract / demo-board-main", "completed", "neutral"),
	}
	p := f.refresh(t)
	c := change(t, p, f.repo.sha(10))
	if s := stage(t, c, stageRelease); s.State != StageNotNeeded || s.Reason != reasonOutsideBundle {
		t.Errorf("release = %+v, want Not needed, outside-bundle", s)
	}
	if len(c.Builds) != 1 || !c.Builds[0].OutsideBundle {
		t.Errorf("builds = %+v, want the build marked outside the bundle", c.Builds)
	}
}

func TestDeliveryOutsideBundleStagesEndAtRelease(t *testing.T) {
	// Verifies: FLT-DLV-06.08
	f := newFixture(t)
	withComponents(f)
	f.gh.checks[f.repo.sha(10)] = []CheckRun{
		konflux("demo-board-main-on-push", "completed", "success"),
		konflux("demo-main-enterprise-contract / demo-board-main", "completed", "success"),
	}
	f.gh.checks[f.repo.sha(6)] = f.gh.checks[f.repo.sha(10)]
	p := f.refresh(t)
	c := change(t, p, f.repo.sha(10))
	var keys []string
	for _, s := range c.Stages {
		keys = append(keys, s.Key)
	}
	if want := []string{stageMerged, stageBuild, stagePolicy, stageRelease}; !slices.Equal(keys, want) {
		t.Errorf("stages = %v, want %v", keys, want)
	}
	if len(c.Envs) != 0 {
		t.Errorf("environments = %+v, want none", c.Envs)
	}
	if c.Bundle != nil {
		t.Errorf("bundle = %+v, want none", c.Bundle)
	}
	// A later bundle cut from a newer commit (b3, at sha(8)) does not carry
	// an outside-only change either.
	older := change(t, p, f.repo.sha(6))
	if older.Bundle != nil || len(older.Stages) != 4 || len(older.Envs) != 0 {
		t.Errorf("older outside-only change: bundle %+v, %d stages, %d envs; want no bundle, 4 stages, no envs", older.Bundle, len(older.Stages), len(older.Envs))
	}
	if r := older.Stages[3]; r.State != StageNotNeeded || r.Reason != reasonOutsideBundle {
		t.Errorf("older release = %s/%s, want not-needed/outside-bundle", r.State, r.Reason)
	}
	// A change that built a bundled component keeps every stage.
	if n := len(change(t, p, f.repo.sha(9)).Stages); n <= 4 {
		t.Errorf("bundled change has %d stages, want the full pipeline", n)
	}
}

func TestDeliveryReleaseDiagnostics(t *testing.T) {
	// Verifies: FLT-DLV-20.01, FLT-DLV-12
	f := newFixture(t)
	f.d.releasePaths = []string{"pipelines/release-bundle/", "scripts/release_bundle.py"}
	f.d.releaseLogURL = "https://konflux.example/releases"
	f.gh.touching = map[string][]UpstreamCommit{
		"scripts/release_bundle.py": {{SHA: "abcdef1234", Message: "fix(release): read the snapshot (#77)", MergedAt: "2026-11-01T11:00:00Z"}},
	}
	f.gh.latestTag = bundleTag(2, "b2")

	// No Overdue release: no diagnostics and no extra calls.
	p := f.refresh(t)
	if p.Release != nil || f.gh.calls.touching != 0 || f.gh.calls.latest != 0 {
		t.Fatalf("diagnostics read without an Overdue release: %+v", p.Release)
	}

	diag := f.d.releaseDiagnostics(t.Context(), deliveryInput{
		bundles:      []*Release{{Tag: bundleTag(3, "b3"), Digest: "sha256:b3", Date: "2026-11-01T10:03:00Z"}},
		htmlBase:     "https://github.example",
		upstreamRepo: "app/repo",
		published:    map[string]time.Time{},
		lockedSet:    map[string]bool{},
	}, f.reg.tags)
	if diag.LastGood == nil || diag.LastGood.Digest != "sha256:b3" || diag.LogURL == "" {
		t.Errorf("last good / log = %+v", diag)
	}
	if len(diag.Commits) != 1 || diag.Commits[0].PR != 77 || diag.Commits[0].ShortSHA != "abcdef1" {
		t.Errorf("publisher commits = %+v, want the one release_bundle.py commit", diag.Commits)
	}
	if diag.RegistryTag != bundleTag(3, "b3") || diag.GitHubReleaseTag != bundleTag(2, "b2") {
		t.Errorf("tags = %s vs %s", diag.RegistryTag, diag.GitHubReleaseTag)
	}
	if f.gh.calls.touching != 2 || f.gh.calls.latest != 1 {
		t.Errorf("calls = %d path reads, %d release reads; want 2 and 1", f.gh.calls.touching, f.gh.calls.latest)
	}
}

func TestDeliveryReleaseDiagnosticsWhenOverdue(t *testing.T) {
	// Verifies: FLT-DLV-20.01, FLT-DLV-04.01
	slowest := int64(40 * 60)
	p := DeliveryPayload{Changes: []DeliveryChange{{Stages: []DeliveryStage{
		{Key: stageRelease, State: StageRunning, StartedAt: "2026-11-01T11:58:00Z", SlowestSeconds: &slowest},
	}}}}
	if releaseOverdue(p, at("12:40")) {
		t.Error("42 min against a 40 min slowest release is not Overdue yet")
	}
	if !releaseOverdue(p, at("12:44")) {
		t.Error("46 min against a 40 min slowest release is Overdue")
	}
}
