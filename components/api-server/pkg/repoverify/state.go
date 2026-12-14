package repoverify

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"sort"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
)

// Verification states (PLAT-DATA-38, "States").
const (
	StatePending    = "Pending"
	StateVerified   = "Verified"
	StateUnverified = "Unverified"
	StateSuperseded = "Superseded"
	StateExpired    = "Expired"
)

// Verification reasons (PLAT-DATA-38, "Verification fields").
const (
	ReasonAwaitingProof              = "AwaitingProof"
	ReasonVerified                   = "Verified"
	ReasonRegistrationFileMissing    = "RegistrationFileMissing"
	ReasonInvalidRegistrationFile    = "InvalidRegistrationFile"
	ReasonRegistrationEntryMismatch  = "RegistrationEntryMismatch"
	ReasonRepositoryNotFound         = "RepositoryNotFound"
	ReasonRepositoryNotPublic        = "RepositoryNotPublic"
	ReasonRepositoryURLNotCanonical  = "RepositoryUrlNotCanonical"
	ReasonRepositoryHostNotSupported = "RepositoryHostNotSupported"
	ReasonRepositoryOwnerChanged     = "RepositoryOwnerChanged"
	ReasonNoValidOwner               = "NoValidOwner"
	ReasonRepositoryAlreadyVerified  = "RepositoryAlreadyVerified"
	ReasonSuperseded                 = "Superseded"
	ReasonExpired                    = "Expired"
)

// Import sources (PLAT-DATA-44, "Import source").
const (
	ImportVerifiedCommit = "verified_commit"
	ImportLegacy         = "legacy"
	ImportNone           = "none"
)

// Values of enforce_would_block (PLAT-DATA-44) and of the CITrust
// repository_registration (PLAT-DATA-42).
const (
	BlockHostNotSupported = "repository_host_not_supported"
	BlockNotPublic        = "repository_not_public"
	BlockURLNotCanonical  = "repository_url_not_canonical"
	BlockPendingLimit     = "repository_pending_limit"
	BlockNotVerified      = "repository_not_verified"
	BlockNotRegistered    = "repository_not_registered"
	RegistrationVerified  = "verified"
)

// PendingLimit is the most Pending registrations of one registrant (PLAT-DATA-38).
const PendingLimit = 10

// PendingLifetime is the time a Pending registration has to verify in enforce
// (PLAT-DATA-38, "Expiry").
const PendingLifetime = 14 * 24 * time.Hour

// SupportedGitHubHost is the only accepted host for provider github (PLAT-DATA-37).
const SupportedGitHubHost = "github.com"

// NewChallenge returns "hsrc_" and 256 bits from crypto/rand, base64url with no
// padding (PLAT-DATA-38, "Create").
func NewChallenge() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate registration challenge: %w", err)
	}
	return "hsrc_" + base64.RawURLEncoding.EncodeToString(b), nil
}

// ChallengeID is the public "hsreg-<id>" of a registration.
func ChallengeID(id string) string { return "hsreg-" + id }

// HostSupported reports whether the host of the url is accepted for provider
// (PLAT-DATA-37, "Accepted host"). It normalizes rawURL first, so both
// accepted forms (https and git@<host>:<path>) are judged by the same host;
// a url that is not an accepted form has no supported host.
func HostSupported(provider, rawURL string) bool {
	normalized, err := repourl.Normalize(rawURL)
	if err != nil {
		return false
	}
	u, err := url.Parse(normalized)
	if err != nil {
		return false
	}
	if provider == "github" {
		return EqualFoldASCII(u.Host, SupportedGitHubHost)
	}
	return false
}

// RepositoryPath is the repository path of a url: the path of its normalized
// form without the leading "/" (PLAT-DATA-10, "Normalized URL").
func RepositoryPath(rawURL string) string {
	n, err := repourl.Normalize(rawURL)
	if err != nil {
		return ""
	}
	return repourl.Path(n)
}

// Closed reports whether a stored state no longer accepts a report or a
// verification request.
func Closed(state string) bool { return state == StateSuperseded || state == StateExpired }

// Transition applies the transition table of PLAT-DATA-38 to an observation.
// matching is the outcome of the report, otherVerified whether another
// registration of the same repository is Verified, and reason the reason of a
// non-matching observation. ok is false for a closed state: the report is
// refused and nothing changes.
func Transition(from string, matching, otherVerified bool, reason string) (to, toReason string, ok bool) {
	switch from {
	case StatePending:
		if matching {
			if otherVerified {
				return StatePending, ReasonRepositoryAlreadyVerified, true
			}
			return StateVerified, ReasonVerified, true
		}
		return StatePending, reason, true
	case StateVerified:
		if matching {
			return StateVerified, ReasonVerified, true
		}
		return StateUnverified, reason, true
	case StateUnverified:
		if matching {
			if otherVerified {
				return StateUnverified, ReasonRepositoryAlreadyVerified, true
			}
			return StateVerified, ReasonVerified, true
		}
		return StateUnverified, reason, true
	}
	return from, "", false
}

// Registration is the part of a Repository that the import source, the
// expiry, and enforce_would_block read.
type Registration struct {
	ID                string
	CreatedAt         time.Time
	URL               string
	Provider          string
	Registrant        string
	OwnerCount        int
	State             string
	Reason            string
	ForgeRepositoryID string
	ForgeFullName     string
	VerifiedAt        *time.Time
}

// Context is the instance state that a computation reads.
type Context struct {
	Mode Mode
	// EnforcementStart is the stored enforcement start; nil when none is stored.
	EnforcementStart *time.Time
	Now              time.Time
}

// PendingExpiresAt is the expiry of a Pending registration: in enforce, 14 days
// after the later of created_at and the enforcement start; nil in observe and
// for another state (PLAT-DATA-38, "Expiry").
func PendingExpiresAt(r Registration, c Context) *time.Time {
	if c.Mode != ModeEnforce || r.State != StatePending {
		return nil
	}
	base := r.CreatedAt
	if c.EnforcementStart != nil && c.EnforcementStart.After(base) {
		base = *c.EnforcementStart
	}
	t := base.Add(PendingLifetime)
	return &t
}

// EffectiveState is the state a read reports: Expired for a Pending
// registration after its expiry (PLAT-DATA-38, "Expiry").
func EffectiveState(r Registration, c Context) string {
	if exp := PendingExpiresAt(r, c); exp != nil && !c.Now.Before(*exp) {
		return StateExpired
	}
	return r.State
}

// SameRepository reports whether two registrations name the same repository:
// equal normalized urls, compared case-insensitively, or equal non-empty
// forge_repository_id values (PLAT-DATA-10).
func SameRepository(a, b Registration) bool {
	if repourl.Key(a.URL) == repourl.Key(b.URL) {
		return true
	}
	return a.ForgeRepositoryID != "" && a.ForgeRepositoryID == b.ForgeRepositoryID
}

// Status is the computed import and enforcement status of a registration.
type Status struct {
	State             string
	PendingExpiresAt  *time.Time
	ImportSource      string
	ImportHolder      bool
	EnforceWouldBlock []string
}

// ImportAllowed is true when import_source is not none.
func (s Status) ImportAllowed() bool { return s.ImportSource != ImportNone }

// Compute returns the Status of every registration in all, which must hold
// every non-deleted registration (so the import holder and the pending limit
// see each sibling). The result is keyed by registration ID.
func Compute(all []Registration, c Context) map[string]Status {
	n := len(all)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	byKey := map[string]int{}
	byForge := map[string]int{}
	for i, r := range all {
		k := repourl.Key(r.URL)
		if j, ok := byKey[k]; ok {
			parent[find(i)] = find(j)
		} else {
			byKey[k] = i
		}
		if r.ForgeRepositoryID != "" {
			if j, ok := byForge[r.ForgeRepositoryID]; ok {
				parent[find(i)] = find(j)
			} else {
				byForge[r.ForgeRepositoryID] = i
			}
		}
	}
	states := make([]string, n)
	for i, r := range all {
		states[i] = EffectiveState(r, c)
	}
	groups := map[int][]int{}
	for i := range all {
		root := find(i)
		groups[root] = append(groups[root], i)
	}
	holder := make([]bool, n)
	groupVerified := make([]bool, n)
	for _, members := range groups {
		h := -1
		anyVerified := false
		for _, i := range members {
			if states[i] == StateVerified {
				anyVerified = true
				if h < 0 {
					h = i
				}
			}
		}
		if h < 0 {
			for _, i := range members {
				if states[i] != StatePending && states[i] != StateUnverified {
					continue
				}
				if h < 0 || holderBefore(all[i], all[h]) {
					h = i
				}
			}
		}
		for _, i := range members {
			groupVerified[i] = anyVerified
		}
		if h >= 0 {
			holder[h] = true
		}
	}

	// The pending limit: the 10 earliest Pending registrations of each registrant.
	pendingByRegistrant := map[string][]int{}
	for i, r := range all {
		if states[i] == StatePending && r.Registrant != "" {
			pendingByRegistrant[r.Registrant] = append(pendingByRegistrant[r.Registrant], i)
		}
	}
	overLimit := make([]bool, n)
	for _, idx := range pendingByRegistrant {
		sort.SliceStable(idx, func(a, b int) bool { return earlier(all[idx[a]], all[idx[b]]) })
		for k, i := range idx {
			if k >= PendingLimit {
				overLimit[i] = true
			}
		}
	}

	out := make(map[string]Status, n)
	for i, r := range all {
		st := Status{State: states[i], PendingExpiresAt: PendingExpiresAt(r, c), ImportHolder: holder[i]}
		st.ImportSource = importSource(r, states[i], holder[i], groupVerified[i], c)
		st.EnforceWouldBlock = wouldBlock(r, states[i], overLimit[i])
		out[r.ID] = st
	}
	return out
}

// holderBefore orders Pending and Unverified registrations for the import
// holder: the latest verified_at first; when neither was ever Verified, the
// earliest created_at, then the lowest id (PLAT-DATA-44).
func holderBefore(a, b Registration) bool {
	switch {
	case a.VerifiedAt != nil && b.VerifiedAt != nil:
		if !a.VerifiedAt.Equal(*b.VerifiedAt) {
			return a.VerifiedAt.After(*b.VerifiedAt)
		}
		return earlier(a, b)
	case a.VerifiedAt != nil:
		return true
	case b.VerifiedAt != nil:
		return false
	}
	return earlier(a, b)
}

func earlier(a, b Registration) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

// graceBlockingReasons end the grace import (PLAT-DATA-44).
var graceBlockingReasons = map[string]bool{
	ReasonRepositoryNotPublic:        true,
	ReasonRepositoryNotFound:         true,
	ReasonRepositoryURLNotCanonical:  true,
	ReasonRepositoryHostNotSupported: true,
}

func importSource(r Registration, state string, holder, groupVerified bool, c Context) string {
	if c.Mode == ModeEnforce {
		if state == StateVerified {
			return ImportVerifiedCommit
		}
		exp := PendingExpiresAt(r, c)
		if holder && state == StatePending && c.EnforcementStart != nil && r.CreatedAt.Before(*c.EnforcementStart) &&
			exp != nil && c.Now.Before(*exp) && !graceBlockingReasons[r.Reason] {
			return ImportLegacy
		}
		return ImportNone
	}
	if holder {
		return ImportLegacy
	}
	// Transitional duplicates (PLAT-DATT-01): a registration from before
	// verification keeps its import in observe while no registration of the
	// repository is Verified.
	if r.Registrant == "" && r.OwnerCount == 0 && !groupVerified &&
		(state == StatePending || state == StateUnverified) {
		return ImportLegacy
	}
	return ImportNone
}

func wouldBlock(r Registration, state string, overLimit bool) []string {
	out := []string{}
	if !HostSupported(r.Provider, r.URL) {
		out = append(out, BlockHostNotSupported)
	}
	if r.Reason == ReasonRepositoryNotPublic || r.Reason == ReasonRepositoryNotFound {
		out = append(out, BlockNotPublic)
	}
	if state != StateVerified && (r.Reason == ReasonRepositoryURLNotCanonical ||
		(r.ForgeFullName != "" && !EqualFoldASCII(RepositoryPath(r.URL), r.ForgeFullName))) {
		out = append(out, BlockURLNotCanonical)
	}
	if state == StatePending && overLimit {
		out = append(out, BlockPendingLimit)
	}
	if state != StateVerified {
		out = append(out, BlockNotVerified)
	}
	return out
}

// EqualFoldASCII reports whether a and b are equal when only the ASCII letters
// A-Z are folded to lower case, as the repository path comparisons of
// PLAT-DATA-37 and PLAT-DATA-40 are ASCII case-insensitive.
func EqualFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// LowerASCII lowercases only the ASCII letters A-Z.
func LowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
