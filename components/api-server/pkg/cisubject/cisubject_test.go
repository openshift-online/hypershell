package cisubject

import (
	"errors"
	"strings"
	"testing"
)

func str(v string) *string { return &v }
func boolp(v bool) *bool   { return &v }

// Verifies: PLAT-DATA-25.05
func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		forge   string
		subject Subject
		wantKey string // "" means valid
		wantErr bool
	}{
		{"github repository only", ForgeGitHub, Subject{Repository: str("o/r")}, "", false},
		{"github all optional keys", ForgeGitHub, Subject{
			Repository: str("o/r"), Ref: str("refs/heads/main"), Environment: str("prod"),
			WorkflowRef: str("o/r/.github/workflows/ci.yml@refs/heads/main"), RefProtected: boolp(true),
		}, "", false},
		{"github ref_protected false is set", ForgeGitHub, Subject{Repository: str("o/r"), RefProtected: boolp(false)}, "", false},
		{"github forge is case-insensitive", "GitHub", Subject{Repository: str("o/r")}, "", false},
		{"github missing repository", ForgeGitHub, Subject{Ref: str("refs/heads/main")}, KeyRepository, true},
		{"github empty subject", ForgeGitHub, Subject{}, KeyRepository, true},
		{"github project_path not allowed", ForgeGitHub, Subject{Repository: str("o/r"), ProjectPath: str("g/p")}, KeyProjectPath, true},
		{"github empty repository", ForgeGitHub, Subject{Repository: str("")}, KeyRepository, true},
		{"github blank workflow_ref", ForgeGitHub, Subject{Repository: str("o/r"), WorkflowRef: str("  ")}, KeyWorkflowRef, true},

		{"gitlab project_path only", ForgeGitLab, Subject{ProjectPath: str("g/p")}, "", false},
		{"gitlab all optional keys", ForgeGitLab, Subject{
			ProjectPath: str("g/p"), Ref: str("main"), RefProtected: boolp(true), Environment: str("prod"),
		}, "", false},
		{"gitlab workflow_ref not allowed", ForgeGitLab, Subject{ProjectPath: str("g/p"), WorkflowRef: str("x@y")}, KeyWorkflowRef, true},
		{"gitlab repository not allowed", ForgeGitLab, Subject{ProjectPath: str("g/p"), Repository: str("o/r")}, KeyRepository, true},
		{"gitlab missing project_path", ForgeGitLab, Subject{Ref: str("main")}, KeyProjectPath, true},
		{"gitlab empty environment", ForgeGitLab, Subject{ProjectPath: str("g/p"), Environment: str("")}, KeyEnvironment, true},

		{"forgejo repository and ref", ForgeForgejo, Subject{Repository: str("o/r"), Ref: str("refs/heads/main")}, "", false},
		{"forgejo ref_protected not allowed", ForgeForgejo, Subject{Repository: str("o/r"), RefProtected: boolp(true)}, KeyRefProtected, true},
		{"forgejo environment not allowed", ForgeForgejo, Subject{Repository: str("o/r"), Environment: str("prod")}, KeyEnvironment, true},
		{"forgejo workflow_ref not allowed", ForgeForgejo, Subject{Repository: str("o/r"), WorkflowRef: str("x@y")}, KeyWorkflowRef, true},
		{"forgejo missing repository", ForgeForgejo, Subject{}, KeyRepository, true},
		{"forgejo empty ref", ForgeForgejo, Subject{Repository: str("o/r"), Ref: str("")}, KeyRef, true},

		{"unknown forge", "bitbucket", Subject{Repository: str("o/r")}, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.forge, tc.subject)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Validate() = nil, want error")
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() error type = %T, want *ValidationError", err)
			}
			if verr.Key != tc.wantKey {
				t.Errorf("ValidationError.Key = %q, want %q (error %q)", verr.Key, tc.wantKey, err)
			}
		})
	}
}

// Verifies: PLAT-DATA-25.04
func TestMatches(t *testing.T) {
	const (
		repo = "openshift-online/hypershell"
		wf   = "openshift-online/hypershell/.github/workflows/fullsend.yml@refs/heads/main"
	)
	tight := Subject{Repository: str(repo), WorkflowRef: str(wf), RefProtected: boolp(true)}
	tests := []struct {
		name    string
		subject Subject
		claims  map[string]any
		want    bool
	}{
		{"tight matches string true", tight, map[string]any{"repository": repo, "job_workflow_ref": wf, "ref_protected": "true"}, true},
		{"tight matches bool true", tight, map[string]any{"repository": repo, "job_workflow_ref": wf, "ref_protected": true}, true},
		{"other job_workflow_ref", tight, map[string]any{"repository": repo, "job_workflow_ref": repo + "/.github/workflows/other.yml@refs/heads/main", "ref_protected": "true"}, false},
		{"ref_protected string false", tight, map[string]any{"repository": repo, "job_workflow_ref": wf, "ref_protected": "false"}, false},
		{"ref_protected bool false", tight, map[string]any{"repository": repo, "job_workflow_ref": wf, "ref_protected": false}, false},
		{"ref_protected unparseable", tight, map[string]any{"repository": repo, "job_workflow_ref": wf, "ref_protected": "yes"}, false},
		{"workflow_ref does not match workflow_ref claim name", tight, map[string]any{"repository": repo, "workflow_ref": wf, "ref_protected": "true"}, false},
		{"missing job_workflow_ref claim", tight, map[string]any{"repository": repo, "ref_protected": "true"}, false},
		{"missing ref_protected claim", tight, map[string]any{"repository": repo, "job_workflow_ref": wf}, false},
		{"ref_protected false requires false", Subject{Repository: str(repo), RefProtected: boolp(false)}, map[string]any{"repository": repo, "ref_protected": "false"}, true},
		{"ref_protected false rejects true", Subject{Repository: str(repo), RefProtected: boolp(false)}, map[string]any{"repository": repo, "ref_protected": true}, false},
		{"unset keys do not restrict", Subject{Repository: str(repo)}, map[string]any{"repository": repo, "ref": "refs/heads/x", "environment": "e", "job_workflow_ref": "a@b", "ref_protected": "false"}, true},
		{"case-sensitive repository", Subject{Repository: str(repo)}, map[string]any{"repository": "OpenShift-Online/HyperShell"}, false},
		{"case-sensitive ref", Subject{Repository: str(repo), Ref: str("refs/heads/main")}, map[string]any{"repository": repo, "ref": "refs/heads/Main"}, false},
		{"non-string repository claim", Subject{Repository: str(repo)}, map[string]any{"repository": 42}, false},
		{"gitlab project_path ref environment", Subject{ProjectPath: str("g/p"), Ref: str("main"), Environment: str("prod")}, map[string]any{"project_path": "g/p", "ref": "main", "environment": "prod"}, true},
		{"gitlab environment mismatch", Subject{ProjectPath: str("g/p"), Environment: str("prod")}, map[string]any{"project_path": "g/p", "environment": "staging"}, false},
		{"nil claims", Subject{Repository: str(repo)}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// These cases exercise the key comparisons; the event rule has
			// its own test, so a github token carries a default event.
			forge := ForgeGitHub
			if tc.subject.ProjectPath != nil {
				forge = ForgeGitLab
			}
			claims := tc.claims
			if claims != nil && forge == ForgeGitHub {
				claims = make(map[string]any, len(tc.claims)+1)
				for k, v := range tc.claims {
					claims[k] = v
				}
				claims["event_name"] = "push"
			}
			if got := Matches(forge, tc.subject, claims); got != tc.want {
				t.Errorf("Matches() = %v, want %v", got, tc.want)
			}
		})
	}
}

// Equal compares set keys by value, and a set key never equals an unset one.
func TestSubjectEqual(t *testing.T) {
	base := Subject{Repository: str("o/r"), Ref: str("refs/heads/main"), RefProtected: boolp(false)}
	same := Subject{Repository: str("o/r"), Ref: str("refs/heads/main"), RefProtected: boolp(false)}
	if !base.Equal(same) {
		t.Fatal("equal subjects compare unequal")
	}
	for name, other := range map[string]Subject{
		"value":        {Repository: str("o/x"), Ref: str("refs/heads/main"), RefProtected: boolp(false)},
		"unset string": {Repository: str("o/r"), RefProtected: boolp(false)},
		"empty string": {Repository: str("o/r"), Ref: str(""), RefProtected: boolp(false)},
		"bool value":   {Repository: str("o/r"), Ref: str("refs/heads/main"), RefProtected: boolp(true)},
		"unset bool":   {Repository: str("o/r"), Ref: str("refs/heads/main")},
		"added key":    {Repository: str("o/r"), Ref: str("refs/heads/main"), RefProtected: boolp(false), WorkflowRef: str("w")},
	} {
		if base.Equal(other) || other.Equal(base) {
			t.Errorf("%s: different subjects compare equal", name)
		}
	}
}

func evs(names ...string) *[]string { return &names }

// Verifies: PLAT-DATA-25.07, PLAT-DATA-25.08, PLAT-DATA-25.09, PLAT-DATA-25.10
func TestValidateEvents(t *testing.T) {
	many := make([]string, 21)
	for i := range many {
		many[i] = "e" + string(rune('a'+i))
	}
	tests := []struct {
		name     string
		forge    string
		subject  Subject
		wantErr  bool
		wantCode string
		wantKey  string
	}{
		{"github events accepted", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("workflow_run", "issues", "push")}, false, "", ""},
		{"merge_group accepted without a HyperShell list", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("merge_group")}, false, "", ""},
		{"20 names accepted", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs(many[:20]...)}, false, "", ""},
		{"64 character name accepted", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("a" + strings.Repeat("b", 63))}, false, "", ""},
		{"pull_request_target refused", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("push", "pull_request_target")}, true, CodeEventNotAllowed, KeyEvents},
		{"gitlab events not supported", ForgeGitLab, Subject{ProjectPath: str("g/p"), Events: evs("push")}, true, CodeFieldNotSupported, KeyEvents},
		{"forgejo events not supported", ForgeForgejo, Subject{Repository: str("o/r"), Events: evs("push")}, true, CodeFieldNotSupported, KeyEvents},
		{"gitlab empty events still not supported", ForgeGitLab, Subject{ProjectPath: str("g/p"), Events: evs()}, true, CodeFieldNotSupported, KeyEvents},
		{"empty list", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs()}, true, CodeInvalid, KeyEvents},
		{"21 names", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs(many...)}, true, CodeInvalid, KeyEvents},
		{"duplicate", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("push", "push")}, true, CodeInvalid, KeyEvents},
		{"upper case", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("Push")}, true, CodeInvalid, KeyEvents},
		{"hyphen", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("pull-request")}, true, CodeInvalid, KeyEvents},
		{"leading digit", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("1push")}, true, CodeInvalid, KeyEvents},
		{"65 characters", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("a" + strings.Repeat("b", 64))}, true, CodeInvalid, KeyEvents},
		{"empty name", ForgeGitHub, Subject{Repository: str("o/r"), Events: evs("")}, true, CodeInvalid, KeyEvents},
		// Order: unsupported key before pull_request_target before invalid.
		{"unsupported key wins over pull_request_target", ForgeGitHub, Subject{Repository: str("o/r"), ProjectPath: str("g/p"), Events: evs("pull_request_target")}, true, CodeFieldNotSupported, KeyProjectPath},
		{"pull_request_target wins over missing required key", ForgeGitHub, Subject{Events: evs("pull_request_target", "Bad", "Bad")}, true, CodeEventNotAllowed, KeyEvents},
		{"unsupported key wins over empty value", ForgeGitLab, Subject{ProjectPath: str(""), WorkflowRef: str("w")}, true, CodeFieldNotSupported, KeyWorkflowRef},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.forge, tc.subject)
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() = %v (%T), want *ValidationError", err, err)
			}
			if verr.Code != tc.wantCode || Code(err) != tc.wantCode {
				t.Errorf("Code = %q, want %q (error %q)", verr.Code, tc.wantCode, err)
			}
			if verr.Key != tc.wantKey {
				t.Errorf("Key = %q, want %q", verr.Key, tc.wantKey)
			}
			if tc.wantCode != "" && !strings.HasPrefix(err.Error(), tc.wantCode+": ") {
				t.Errorf("Error() = %q, want prefix %q", err.Error(), tc.wantCode+": ")
			}
			if tc.wantCode == CodeFieldNotSupported && !strings.Contains(err.Error(), tc.wantKey) {
				t.Errorf("Error() = %q, want it to name %q", err.Error(), tc.wantKey)
			}
		})
	}
}

// Verifies: PLAT-DATA-25.11
func TestMatchEventRule(t *testing.T) {
	const repo = "acme/app"
	listed := Subject{Repository: str(repo), Events: evs("issues")}
	unset := Subject{Repository: str(repo)}
	tok := func(event any) map[string]any {
		c := map[string]any{"repository": repo}
		if event != nil {
			c["event_name"] = event
		}
		return c
	}
	tests := []struct {
		name    string
		forge   string
		subject Subject
		claims  map[string]any
		want    MatchResult
	}{
		{"listed issues accepts issues", ForgeGitHub, listed, tok("issues"), Matched},
		{"listed issues refuses push", ForgeGitHub, listed, tok("push"), EventNotListed},
		{"listed refuses missing event_name", ForgeGitHub, listed, tok(nil), EventNotListed},
		{"default accepts push", ForgeGitHub, unset, tok("push"), Matched},
		{"default accepts schedule", ForgeGitHub, unset, tok("schedule"), Matched},
		{"default accepts workflow_dispatch", ForgeGitHub, unset, tok("workflow_dispatch"), Matched},
		{"default refuses issues", ForgeGitHub, unset, tok("issues"), EventNotListed},
		{"default refuses issue_comment", ForgeGitHub, unset, tok("issue_comment"), EventNotListed},
		{"default refuses pull_request", ForgeGitHub, unset, tok("pull_request"), EventNotListed},
		{"default refuses workflow_run", ForgeGitHub, unset, tok("workflow_run"), EventNotListed},
		{"default refuses missing event_name", ForgeGitHub, unset, tok(nil), EventNotListed},
		{"non-string event_name", ForgeGitHub, unset, tok(1), EventNotListed},
		{"case-sensitive event", ForgeGitHub, unset, tok("Push"), EventNotListed},
		{"forge is case-insensitive", "GitHub", unset, tok("issues"), EventNotListed},
		{"other key mismatch is NoMatch", ForgeGitHub, listed, map[string]any{"repository": "acme/other", "event_name": "issues"}, NoMatch},
		{"environment required and missing is NoMatch", ForgeGitHub, Subject{Repository: str(repo), Environment: str("prod")}, tok("push"), NoMatch},
		{"environment prod accepts prod", ForgeGitHub, Subject{Repository: str(repo), Environment: str("prod")}, map[string]any{"repository": repo, "environment": "prod", "event_name": "push"}, Matched},
		{"gitlab has no event rule", ForgeGitLab, Subject{ProjectPath: str("g/p")}, map[string]any{"project_path": "g/p"}, Matched},
		{"forgejo has no event rule", ForgeForgejo, Subject{Repository: str(repo)}, tok(nil), Matched},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Match(tc.forge, tc.subject, tc.claims); got != tc.want {
				t.Errorf("Match() = %v, want %v", got, tc.want)
			}
			if got := Matches(tc.forge, tc.subject, tc.claims); got != (tc.want == Matched) {
				t.Errorf("Matches() = %v", got)
			}
		})
	}
}

func TestEventsNormalizeAndEqual(t *testing.T) {
	got := NormalizeEvents([]string{"workflow_run", "issues", "push"})
	if strings.Join(got, ",") != "issues,push,workflow_run" {
		t.Fatalf("NormalizeEvents = %v", got)
	}
	a := Subject{Repository: str("o/r"), Events: evs("push", "issues")}
	b := Subject{Repository: str("o/r"), Events: evs("issues", "push")}
	if !a.Equal(b) {
		t.Error("same events in another order compare unequal")
	}
	for name, o := range map[string]Subject{
		"unset":   {Repository: str("o/r")},
		"empty":   {Repository: str("o/r"), Events: evs()},
		"subset":  {Repository: str("o/r"), Events: evs("push")},
		"another": {Repository: str("o/r"), Events: evs("push", "schedule")},
	} {
		if a.Equal(o) || o.Equal(a) {
			t.Errorf("%s: different events compare equal", name)
		}
	}
	if n := (Subject{Events: evs()}).Normalized(); n.Events == nil || len(*n.Events) != 0 {
		t.Error("Normalized lost a set empty list")
	}
	if n := (Subject{}).Normalized(); n.Events != nil {
		t.Error("Normalized set an unset list")
	}
}
