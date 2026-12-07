// Package allowedpodlabels holds the one grammar for sandbox Pod label
// allowlists, shared by the two components that enforce it:
//
//   - the API server, which validates a Gateway's own allowed_pod_labels field
//     when a platform:admin caller sets it (data-model.spec.md, PLAT-DATA-37);
//   - the control plane, which parses the deployment-wide
//     GATEWAY_ALLOWED_POD_LABELS setting and validates the operator trust
//     configuration (openshell-gateway.spec.md, OSG-CORE-21; OSG-OPWS-08).
//
// It lives in the api-server module because the control plane already imports
// that module's pkg/ tree and an internal/ package under either component cannot
// be imported by the other. One vocabulary for both means an administrator sees
// the same acceptance rule wherever they write a pattern.
//
// The two rules are the Kubernetes ones, restated here so the API server does
// not take a dependency on apimachinery for a label grammar: an entry is either
// a qualified label name (an optional DNS-1123 subdomain prefix, a slash, and a
// name of at most 63 characters) or a label-key prefix in the form
// `<DNS-1123 subdomain>/*`.
package allowedpodlabels

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// MaxEntries is the most entries a Gateway's own allowed_pod_labels list may
// carry (PLAT-DATA-37). It bounds a per-Gateway chart value so a single field
// change cannot turn into an unbounded rendered configuration. The
// deployment-wide setting is operator-authored deployment configuration and is
// deliberately not capped by the API server.
const MaxEntries = 32

const (
	// dns1123SubdomainMaxLength is the Kubernetes limit for a label-key prefix.
	dns1123SubdomainMaxLength = 253
	// qualifiedNameMaxLength is the Kubernetes limit for a label name.
	qualifiedNameMaxLength = 63
)

var (
	dns1123SubdomainRegexp = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
	qualifiedNameRegexp    = regexp.MustCompile(`^([A-Za-z0-9][-A-Za-z0-9_.]*)?[A-Za-z0-9]$`)
)

// Parse parses a comma-separated list in the deployment-wide setting's form:
// the Pod label keys, or `<prefix>/*` patterns, an administrator allows gateway
// clients to set on their sandbox Pods. Blank entries and duplicates are
// ignored, matching the deployment's other comma-separated settings. An empty
// result means the setting allows nothing, which is also the unset behavior, so
// the rendered gateway configuration carries no allowed Pod labels at all.
func Parse(raw string) ([]string, error) {
	return Normalize(strings.Split(raw, ","))
}

// Normalize trims every entry, drops blanks and duplicates (first wins, caller
// order preserved), and validates each remaining entry. It returns nil for a
// list that normalizes away to nothing, so callers can treat an empty list and
// an absent list alike.
func Normalize(patterns []string) ([]string, error) {
	var normalized []string
	for _, entry := range patterns {
		pattern := strings.TrimSpace(entry)
		if pattern == "" || slices.Contains(normalized, pattern) {
			continue
		}
		normalized = append(normalized, pattern)
	}
	if err := Validate(normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

// Validate rejects a pattern that is neither a Kubernetes qualified label name
// nor a `<DNS-1123 subdomain>/*` prefix. A bare `*` is rejected on both paths,
// so no caller can express "any Pod label".
func Validate(patterns []string) error {
	for _, pattern := range patterns {
		if prefix, isPrefix := strings.CutSuffix(pattern, "/*"); isPrefix {
			if !isDNS1123Subdomain(prefix) {
				return fmt.Errorf("invalid Pod label prefix %q", pattern)
			}
			continue
		}
		if !isQualifiedName(pattern) {
			return fmt.Errorf("invalid Pod label %q", pattern)
		}
	}
	return nil
}

// ValidateList validates a Gateway's own allowed_pod_labels list: at most
// MaxEntries entries, each meeting the grammar above. Callers normalize first,
// so duplicates and blanks have already collapsed.
func ValidateList(patterns []string) error {
	if len(patterns) > MaxEntries {
		return fmt.Errorf("at most %d entries are allowed, got %d", MaxEntries, len(patterns))
	}
	return Validate(patterns)
}

// isDNS1123Subdomain reports whether value is a valid DNS-1123 subdomain:
// lowercase alphanumerics, '-' and '.', starting and ending alphanumeric.
func isDNS1123Subdomain(value string) bool {
	return len(value) > 0 &&
		len(value) <= dns1123SubdomainMaxLength &&
		dns1123SubdomainRegexp.MatchString(value)
}

// isQualifiedName reports whether value is a valid Kubernetes qualified name:
// an optional DNS-1123 subdomain prefix and a slash, then a name of at most 63
// characters drawn from alphanumerics, '-', '_' and '.', starting and ending
// alphanumeric.
func isQualifiedName(value string) bool {
	if value == "" {
		return false
	}
	prefix, name, found := strings.Cut(value, "/")
	if !found {
		name = prefix
	} else if !isDNS1123Subdomain(prefix) {
		return false
	}
	return len(name) > 0 &&
		len(name) <= qualifiedNameMaxLength &&
		qualifiedNameRegexp.MatchString(name)
}
