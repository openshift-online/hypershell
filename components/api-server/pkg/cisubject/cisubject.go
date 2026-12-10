// Package cisubject holds the forge-discriminated CI subject matcher shared by
// CITrust and PlatformServiceAccount federated credentials (PLAT-DATA-25,
// PLAT-PSA-24). Validate checks a subject against its forge, and Matches is
// the one claim matching function for both paths.
package cisubject

import (
	"fmt"
	"strings"
)

// Forges.
const (
	ForgeGitHub  = "github"
	ForgeGitLab  = "gitlab"
	ForgeForgejo = "forgejo"
)

// Subject is a claim matcher. A nil field is not set and does not restrict
// the match.
type Subject struct {
	Repository   *string
	ProjectPath  *string
	Ref          *string
	Environment  *string
	WorkflowRef  *string
	RefProtected *bool
}

// Equal reports whether s and o set the same keys to the same values. An
// unset key and a set key are never equal.
func (s Subject) Equal(o Subject) bool {
	return strPtrEqual(s.Repository, o.Repository) &&
		strPtrEqual(s.ProjectPath, o.ProjectPath) &&
		strPtrEqual(s.Ref, o.Ref) &&
		strPtrEqual(s.Environment, o.Environment) &&
		strPtrEqual(s.WorkflowRef, o.WorkflowRef) &&
		((s.RefProtected == nil) == (o.RefProtected == nil)) &&
		(s.RefProtected == nil || *s.RefProtected == *o.RefProtected)
}

func strPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Subject keys as they appear in the API.
const (
	KeyRepository   = "repository"
	KeyProjectPath  = "project_path"
	KeyRef          = "ref"
	KeyEnvironment  = "environment"
	KeyWorkflowRef  = "workflow_ref"
	KeyRefProtected = "ref_protected"
)

type forgeKeys struct {
	required string
	allowed  map[string]bool
}

var forges = map[string]forgeKeys{
	ForgeGitHub:  {required: KeyRepository, allowed: set(KeyRepository, KeyRef, KeyEnvironment, KeyWorkflowRef, KeyRefProtected)},
	ForgeGitLab:  {required: KeyProjectPath, allowed: set(KeyProjectPath, KeyRef, KeyRefProtected, KeyEnvironment)},
	ForgeForgejo: {required: KeyRepository, allowed: set(KeyRepository, KeyRef)},
}

func set(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

// ValidationError names the subject key that failed.
type ValidationError struct {
	Key    string
	Reason string
}

func (e *ValidationError) Error() string {
	if e.Key == "" {
		return "subject: " + e.Reason
	}
	return fmt.Sprintf("subject.%s: %s", e.Key, e.Reason)
}

func (s Subject) strings() []struct {
	key   string
	value *string
} {
	return []struct {
		key   string
		value *string
	}{
		{KeyRepository, s.Repository}, {KeyProjectPath, s.ProjectPath}, {KeyRef, s.Ref},
		{KeyEnvironment, s.Environment}, {KeyWorkflowRef, s.WorkflowRef},
	}
}

// Validate checks s against the keys of forge (PLAT-DATA-25): the forge's
// required key is set, no string key is empty, and no key outside the
// forge's list is set.
func Validate(forge string, s Subject) error {
	keys, ok := forges[strings.ToLower(forge)]
	if !ok {
		return &ValidationError{Reason: fmt.Sprintf("unsupported forge %q", forge)}
	}
	for _, kv := range s.strings() {
		if kv.value == nil {
			continue
		}
		if !keys.allowed[kv.key] {
			return &ValidationError{Key: kv.key, Reason: fmt.Sprintf("is not defined for forge %s", forge)}
		}
		if strings.TrimSpace(*kv.value) == "" {
			return &ValidationError{Key: kv.key, Reason: "must not be empty"}
		}
	}
	if s.RefProtected != nil && !keys.allowed[KeyRefProtected] {
		return &ValidationError{Key: KeyRefProtected, Reason: fmt.Sprintf("is not defined for forge %s", forge)}
	}
	var required *string
	switch keys.required {
	case KeyRepository:
		required = s.Repository
	case KeyProjectPath:
		required = s.ProjectPath
	}
	if required == nil {
		return &ValidationError{Key: keys.required, Reason: fmt.Sprintf("is required for forge %s", forge)}
	}
	return nil
}

// Matches reports whether a CI token's claims match the name keys of s
// (PLAT-DATA-25). Evaluate applies the full rule, which also requires the
// recorded immutable forge IDs. Every
// key s sets must equal the claim of the same meaning; workflow_ref matches
// the GitHub job_workflow_ref claim, and ref_protected compares as a boolean
// that also accepts the claim's string form "true" or "false". Other keys
// compare exactly and case-sensitively. A key s sets that the claims lack
// does not match. A key s does not set does not restrict the match.
func Matches(s Subject, claims map[string]any) bool {
	pairs := []struct {
		want  *string
		claim string
	}{
		{s.Repository, "repository"}, {s.ProjectPath, "project_path"}, {s.Ref, "ref"},
		{s.Environment, "environment"}, {s.WorkflowRef, "job_workflow_ref"},
	}
	for _, p := range pairs {
		if p.want == nil {
			continue
		}
		got, ok := claims[p.claim].(string)
		if !ok || got != *p.want {
			return false
		}
	}
	if s.RefProtected != nil {
		got, ok := claimBool(claims["ref_protected"])
		if !ok || got != *s.RefProtected {
			return false
		}
	}
	return true
}

func claimBool(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		switch b {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}
