package cisubject

import (
	"errors"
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
			if got := Matches(tc.subject, tc.claims); got != tc.want {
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
