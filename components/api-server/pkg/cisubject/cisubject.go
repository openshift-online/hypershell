// Package cisubject holds the forge-discriminated CI subject matcher shared by
// CITrust and PlatformServiceAccount federated credentials (PLAT-DATA-25,
// PLAT-PSA-24). Validate checks a subject against its forge, and Match is
// the one claim matching function for both paths.
package cisubject

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Forges.
const (
	ForgeGitHub  = "github"
	ForgeGitLab  = "gitlab"
	ForgeForgejo = "forgejo"
)

// Subject is a claim matcher. A nil field is not set and does not restrict
// the match, except for Events: a github subject that does not set Events
// accepts only DefaultEvents (PLAT-DATA-25, "Event rule").
type Subject struct {
	Repository   *string
	ProjectPath  *string
	Ref          *string
	Environment  *string
	WorkflowRef  *string
	RefProtected *bool
	// Events is the GitHub event allowlist. nil means not set; a non-nil
	// pointer to an empty slice is a set, empty list (which Validate refuses).
	Events *[]string
}

// Equal reports whether s and o set the same keys to the same values. An
// unset key and a set key are never equal. Events compare as sets: the same
// names in another order are equal.
func (s Subject) Equal(o Subject) bool {
	return strPtrEqual(s.Repository, o.Repository) &&
		strPtrEqual(s.ProjectPath, o.ProjectPath) &&
		strPtrEqual(s.Ref, o.Ref) &&
		strPtrEqual(s.Environment, o.Environment) &&
		strPtrEqual(s.WorkflowRef, o.WorkflowRef) &&
		((s.RefProtected == nil) == (o.RefProtected == nil)) &&
		(s.RefProtected == nil || *s.RefProtected == *o.RefProtected) &&
		EventsEqual(s.Events, o.Events)
}

// EventsEqual reports whether two event lists are the same value: both unset,
// or both set with the same names in any order.
func EventsEqual(a, b *[]string) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := NormalizeEvents(*a), NormalizeEvents(*b)
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// NormalizeEvents returns a copy of events sorted in ascending byte order,
// the stored form of PLAT-DATA-25. A nil slice stays nil.
func NormalizeEvents(events []string) []string {
	if events == nil {
		return nil
	}
	out := append([]string(nil), events...)
	sort.Strings(out)
	return out
}

// NormalizeEventsPtr is NormalizeEvents for an optional list.
func NormalizeEventsPtr(events *[]string) *[]string {
	if events == nil {
		return nil
	}
	out := NormalizeEvents(*events)
	if out == nil {
		out = []string{}
	}
	return &out
}

// Normalized returns s with its event list in the stored order.
func (s Subject) Normalized() Subject {
	s.Events = NormalizeEventsPtr(s.Events)
	return s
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
	KeyEvents       = "events"
)

// Event list rules (PLAT-DATA-25).
const (
	// EventPullRequestTarget can never be listed (PLAT-CITR-17 step 2).
	EventPullRequestTarget = "pull_request_target"
	// MaxEvents is the most names an events list may hold.
	MaxEvents = 20
)

// DefaultEvents is the event list of a github subject that does not set
// events (PLAT-DATA-25, "Event rule").
func DefaultEvents() []string {
	return []string{"push", "schedule", "workflow_dispatch"}
}

var eventNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type forgeKeys struct {
	required string
	allowed  map[string]bool
}

var forges = map[string]forgeKeys{
	ForgeGitHub:  {required: KeyRepository, allowed: set(KeyRepository, KeyRef, KeyEnvironment, KeyWorkflowRef, KeyRefProtected, KeyEvents)},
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

// Reason codes of a ValidationError (PLAT-DATA-25, PLAT-PSA-28).
const (
	// CodeFieldNotSupported: the subject sets a key the forge does not define.
	CodeFieldNotSupported = "field_not_supported_by_provider"
	// CodeEventNotAllowed: the events list contains pull_request_target.
	CodeEventNotAllowed = "event_not_allowed"
	// CodeInvalid: every other subject failure. It has no reason prefix of
	// its own; the import reports it as invalid_content.
	CodeInvalid = ""
)

// ValidationError names the subject key that failed and, for the failures
// that PLAT-DATA-25 names, a reason code (Code).
type ValidationError struct {
	Code   string
	Key    string
	Reason string
}

// Error renders the failure. When Code is set the message starts with it,
// followed by ": ", so a REST reason or a gRPC message built from it starts
// with the code.
func (e *ValidationError) Error() string {
	var msg string
	if e.Key == "" {
		msg = "subject: " + e.Reason
	} else {
		msg = fmt.Sprintf("subject.%s: %s", e.Key, e.Reason)
	}
	if e.Code != "" {
		return e.Code + ": " + msg
	}
	return msg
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

// Validate checks s against the keys of forge (PLAT-DATA-25) in this order
// and reports the first failure:
//  1. a key outside the forge's list is set (Code CodeFieldNotSupported);
//  2. events contains pull_request_target (Code CodeEventNotAllowed);
//  3. the forge's required key is missing, a string key is empty, or events
//     is not a list of 1 to 20 distinct well-formed event names.
func Validate(forge string, s Subject) error {
	keys, ok := forges[strings.ToLower(forge)]
	if !ok {
		return &ValidationError{Reason: fmt.Sprintf("unsupported forge %q", forge)}
	}
	// 1. Keys the forge does not define.
	for _, kv := range s.strings() {
		if kv.value != nil && !keys.allowed[kv.key] {
			return notSupported(kv.key, forge)
		}
	}
	if s.RefProtected != nil && !keys.allowed[KeyRefProtected] {
		return notSupported(KeyRefProtected, forge)
	}
	if s.Events != nil && !keys.allowed[KeyEvents] {
		return notSupported(KeyEvents, forge)
	}
	// 2. pull_request_target.
	if s.Events != nil {
		for _, e := range *s.Events {
			if e == EventPullRequestTarget {
				return &ValidationError{Code: CodeEventNotAllowed, Key: KeyEvents,
					Reason: fmt.Sprintf("%s can never be listed", EventPullRequestTarget)}
			}
		}
	}
	// 3. Required key, empty values, and the form of events.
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
	for _, kv := range s.strings() {
		if kv.value != nil && strings.TrimSpace(*kv.value) == "" {
			return &ValidationError{Key: kv.key, Reason: "must not be empty"}
		}
	}
	if s.Events != nil {
		if err := validateEvents(*s.Events); err != nil {
			return err
		}
	}
	return nil
}

func notSupported(key, forge string) error {
	return &ValidationError{Code: CodeFieldNotSupported, Key: key,
		Reason: fmt.Sprintf("is not defined for forge %s", forge)}
}

func validateEvents(events []string) error {
	if len(events) < 1 || len(events) > MaxEvents {
		return &ValidationError{Key: KeyEvents, Reason: fmt.Sprintf("must list 1 to %d event names", MaxEvents)}
	}
	seen := make(map[string]bool, len(events))
	for _, e := range events {
		if !eventNameRE.MatchString(e) {
			return &ValidationError{Key: KeyEvents, Reason: fmt.Sprintf(
				"%q is not an event name (1 to 64 lowercase letters, digits, or _, starting with a letter)", e)}
		}
		if seen[e] {
			return &ValidationError{Key: KeyEvents, Reason: fmt.Sprintf("lists %q more than once", e)}
		}
		seen[e] = true
	}
	return nil
}

// Code returns the reason code of a subject validation error: the Code of a
// *ValidationError, or CodeInvalid for any other error.
func Code(err error) string {
	if ve, ok := err.(*ValidationError); ok {
		return ve.Code
	}
	return CodeInvalid
}

// MatchResult is the outcome of Match.
type MatchResult int

const (
	// NoMatch: a key of the subject other than the event rule does not match.
	NoMatch MatchResult = iota
	// EventNotListed: every key matches, and the token's event_name is absent
	// or not in the subject's event list (PLAT-DATA-25, "Event rule").
	EventNotListed
	// Matched: the token matches the subject.
	Matched
)

// Match applies the claim matching rule of PLAT-DATA-25 to a CI token's
// claims. Every key s sets must equal the claim of the same meaning;
// workflow_ref matches the GitHub job_workflow_ref claim, and ref_protected
// compares as a boolean that also accepts the claim's string form "true" or
// "false". Other keys compare exactly and case-sensitively. A key s sets that
// the claims lack does not match. A key s does not set does not restrict the
// match, except that for a github forge the token's event_name claim must be
// a string in s.Events, or in DefaultEvents when s does not set Events.
func Match(forge string, s Subject, claims map[string]any) MatchResult {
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
			return NoMatch
		}
	}
	if s.RefProtected != nil {
		got, ok := claimBool(claims["ref_protected"])
		if !ok || got != *s.RefProtected {
			return NoMatch
		}
	}
	if strings.ToLower(forge) == ForgeGitHub && !eventListed(s.Events, claims) {
		return EventNotListed
	}
	return Matched
}

// Matches reports whether Match returns Matched.
func Matches(forge string, s Subject, claims map[string]any) bool {
	return Match(forge, s, claims) == Matched
}

func eventListed(events *[]string, claims map[string]any) bool {
	name, ok := claims["event_name"].(string)
	if !ok {
		return false
	}
	list := DefaultEvents()
	if events != nil {
		list = *events
	}
	for _, e := range list {
		if e == name {
			return true
		}
	}
	return false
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
