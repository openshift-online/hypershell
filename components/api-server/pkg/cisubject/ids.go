package cisubject

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// IDs holds the immutable forge IDs that the API server resolved for a
// matcher (PLAT-DATA-25). A github matcher records RepositoryID and
// RepositoryOwnerID; a gitlab matcher records ProjectID and NamespaceID. A
// forgejo matcher records none. Values are decimal strings. The struct is
// stored as a jsonb column and is never taken from a caller.
type IDs struct {
	RepositoryID      string `json:"repository_id,omitempty"`
	RepositoryOwnerID string `json:"repository_owner_id,omitempty"`
	ProjectID         string `json:"project_id,omitempty"`
	NamespaceID       string `json:"namespace_id,omitempty"`
}

// IsZero reports whether no ID is recorded.
func (i IDs) IsZero() bool { return i == IDs{} }

// Map returns the recorded IDs keyed by their API (and claim) names. It is
// empty when no ID is recorded.
func (i IDs) Map() map[string]string {
	m := map[string]string{}
	for _, p := range i.pairs() {
		if p.value != "" {
			m[p.claim] = p.value
		}
	}
	return m
}

func (i IDs) pairs() []struct{ claim, value string } {
	return []struct{ claim, value string }{
		{"repository_id", i.RepositoryID}, {"repository_owner_id", i.RepositoryOwnerID},
		{"project_id", i.ProjectID}, {"namespace_id", i.NamespaceID},
	}
}

// Value stores IDs as a jsonb object.
func (i IDs) Value() (driver.Value, error) {
	b, err := json.Marshal(i)
	if err != nil {
		return nil, fmt.Errorf("encoding subject_ids: %w", err)
	}
	return string(b), nil
}

// Scan reads IDs from a jsonb object. NULL reads as no IDs.
func (i *IDs) Scan(src any) error {
	*i = IDs{}
	switch v := src.(type) {
	case nil:
		return nil
	case []byte:
		if len(v) == 0 {
			return nil
		}
		return json.Unmarshal(v, i)
	case string:
		if v == "" {
			return nil
		}
		return json.Unmarshal([]byte(v), i)
	default:
		return fmt.Errorf("subject_ids: unsupported type %T", src)
	}
}

// GormDataType makes GORM create the column as jsonb.
func (IDs) GormDataType() string { return "jsonb" }

// RequiredIDClaims returns the ID claims that a matcher of forge must record
// and that a CI token must carry (PLAT-DATA-25). It is nil for a forge
// without immutable IDs (forgejo).
func RequiredIDClaims(forge string) []string {
	switch strings.ToLower(forge) {
	case ForgeGitHub:
		return []string{"repository_id", "repository_owner_id"}
	case ForgeGitLab:
		return []string{"project_id", "namespace_id"}
	}
	return nil
}

// Result is the outcome of matching a CI token against one matcher.
type Result int

const (
	// NoMatch: a name key of the matcher does not match the claims.
	NoMatch Result = iota
	// IDsMissing: the name keys match, and the matcher has no recorded IDs.
	IDsMissing
	// IDMismatch: the name keys match, and a recorded ID does not equal the
	// token claim, or the token lacks the claim.
	IDMismatch
	// Match: the name keys and the recorded IDs match.
	Match
)

// Evaluate applies the one claim matching rule of PLAT-DATA-25: every key s
// sets must match (Matches), and for a github or gitlab matcher each
// required ID must be recorded and equal the token claim of the same name,
// compared as a decimal integer in its string or number form.
func Evaluate(forge string, s Subject, ids IDs, claims map[string]any) Result {
	if !Matches(s, claims) {
		return NoMatch
	}
	required := RequiredIDClaims(forge)
	if len(required) == 0 {
		return Match
	}
	recorded := ids.Map()
	for _, claim := range required {
		if recorded[claim] == "" {
			return IDsMissing
		}
	}
	for _, claim := range required {
		got, ok := claimDecimal(claims[claim])
		if !ok || got != recorded[claim] {
			return IDMismatch
		}
	}
	return Match
}

// claimDecimal returns the canonical decimal string of an ID claim in its
// string or number form.
func claimDecimal(v any) (string, bool) {
	switch n := v.(type) {
	case string:
		u, err := strconv.ParseUint(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return "", false
		}
		return strconv.FormatUint(u, 10), true
	case float64:
		if n < 0 || n != math.Trunc(n) || n > (1<<53) {
			return "", false
		}
		return strconv.FormatUint(uint64(n), 10), true
	case json.Number:
		u, err := strconv.ParseUint(n.String(), 10, 64)
		if err != nil {
			return "", false
		}
		return strconv.FormatUint(u, 10), true
	case int64:
		if n < 0 {
			return "", false
		}
		return strconv.FormatInt(n, 10), true
	case int:
		if n < 0 {
			return "", false
		}
		return strconv.Itoa(n), true
	}
	return "", false
}
