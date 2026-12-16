// Package registrationguidance builds the registration guidance of a Repository
// (specs/platform/data-model.spec.md, PLAT-DATA-45): the guidance kind, the
// registration file content, its entry, the commit message, the new-file link,
// the edit link, and the view link. It reads only the REST representation of the Repository and
// the username of the signed-in user, and does no I/O, so hsctl get, hsctl apply,
// and the tests share one builder (specs/platform/hsctl-repository-verification.spec.md,
// CLI-RVER-01).
package registrationguidance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Kind is a guidance kind of PLAT-DATA-45 ("Guidance kind"). The values are the
// kind values of the shared golden cases.
type Kind string

const (
	KindVerified          Kind = "verified"
	KindClosed            Kind = "closed"
	KindDisabled          Kind = "disabled"
	KindRepositoryProblem Kind = "repository_problem"
	KindHidden            Kind = "hidden"
	KindNotReadYet        Kind = "not_read_yet"
	KindChangeFile        Kind = "change_file"
	KindAddFile           Kind = "add_file"
)

// The verification states and reasons that choose a guidance kind (PLAT-DATA-38).
const (
	StatePending    = "Pending"
	StateVerified   = "Verified"
	StateUnverified = "Unverified"
	StateSuperseded = "Superseded"
	StateExpired    = "Expired"

	ReasonAwaitingProof              = "AwaitingProof"
	ReasonRepositoryHostNotSupported = "RepositoryHostNotSupported"
	ReasonRepositoryNotPublic        = "RepositoryNotPublic"
	ReasonRepositoryNotFound         = "RepositoryNotFound"
	ReasonRepositoryOwnerChanged     = "RepositoryOwnerChanged"
	ReasonRepositoryAlreadyVerified  = "RepositoryAlreadyVerified"
	ReasonRepositoryURLNotCanonical  = "RepositoryUrlNotCanonical"
	ReasonInvalidRegistrationFile    = "InvalidRegistrationFile"
	ReasonRegistrationEntryMismatch  = "RegistrationEntryMismatch"
	ReasonNoValidOwner               = "NoValidOwner"
)

// The outcomes of the last check of a registration (PLAT-DATA-38,
// last_check_reason).
const (
	CheckObserved                = "Observed"
	CheckForgeUnavailable        = "ForgeUnavailable"
	CheckForgeCredentialRejected = "ForgeCredentialRejected"
)

// The verification modes of PLAT-DATA-44.
const (
	ModeObserve = "observe"
	ModeEnforce = "enforce"
)

// FilePath is the registration file in the repository (PLAT-DATA-39).
const FilePath = ".hypershell/registration.yaml"

// PullRequest is the open pull request that adds the registration file.
type PullRequest struct {
	Number int64  `json:"number"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Author string `json:"author"`
}

// Repository holds the fields of the REST representation of a Repository that
// the guidance reads (PLAT-DATA-10, PLAT-DATA-38).
type Repository struct {
	ID                 string       `json:"id"`
	Name               string       `json:"name"`
	URL                string       `json:"url"`
	InstanceURL        string       `json:"instance_url"`
	ForgeRepositoryID  flexString   `json:"forge_repository_id"`
	ForgeFullName      string       `json:"forge_full_name"`
	ForgeDefaultBranch string       `json:"forge_default_branch"`
	ChallengeID        string       `json:"challenge_id"`
	Challenge          *string      `json:"challenge"`
	Registrant         string       `json:"registrant"`
	Owners             []string     `json:"owners"`
	VerificationState  string       `json:"verification_state"`
	VerificationReason string       `json:"verification_reason"`
	VerificationMode   string       `json:"verification_mode"`
	EnforceWouldBlock  []string     `json:"enforce_would_block"`
	PullRequest        *PullRequest `json:"pull_request"`
	VerifiedCommitSHA  string       `json:"verified_commit_sha"`
	VerifiedAt         string       `json:"verified_at"`
	PendingExpiresAt   string       `json:"pending_expires_at"`
	ImportAllowed      *bool        `json:"import_allowed"`
	// The verification request and the last check (PLAT-DATA-38, PLAT-DATA-45
	// "Last check"). A null timestamp gives "".
	VerificationRequestedAt       string `json:"verification_requested_at"`
	VerificationRequestAnsweredAt string `json:"verification_request_answered_at"`
	LastCheckedAt                 string `json:"last_checked_at"`
	LastCheckReason               string `json:"last_check_reason"`
	LastCheckMessage              string `json:"last_check_message"`
}

// Parse reads the REST representation of a Repository.
func Parse(body []byte) (Repository, error) {
	var repo Repository
	if err := json.Unmarshal(body, &repo); err != nil {
		return Repository{}, fmt.Errorf("can't parse the repository: %w", err)
	}
	return repo, nil
}

// flexString accepts a JSON string or number, so a forge ID that a server sends
// as a number still gives its decimal digits.
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		*f = ""
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return fmt.Errorf("can't parse a string field: %w", err)
		}
		*f = flexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("can't parse a string or number field: %w", err)
	}
	*f = flexString(n.String())
	return nil
}

// HasChallenge reports whether the representation carries the challenge
// (PLAT-DATA-41, "Challenge visibility").
func (r Repository) HasChallenge() bool {
	return r.Challenge != nil && *r.Challenge != ""
}

// CanRequestVerification reports whether the guidance offers the verification
// request (PLAT-DATA-45, "Verification request").
func (r Repository) CanRequestVerification() bool {
	return (r.VerificationState == StatePending || r.VerificationState == StateUnverified) && r.InstanceURL != ""
}

// ShowsLastCheck reports whether the guidance shows the last check
// (PLAT-DATA-45, "Last check"): for a registration that is not Superseded or
// Expired and has an instance URL, with every guidance kind.
func (r Repository) ShowsLastCheck() bool {
	return r.VerificationState != StateSuperseded && r.VerificationState != StateExpired && r.InstanceURL != ""
}

// VerificationRequestUnanswered reports whether the last verification request
// is unanswered (PLAT-DATA-38, verification_request_answered_at): it is set,
// and verification_request_answered_at is null or earlier than it. An answer
// that is not an RFC 3339 time counts as no answer; a request that is not one
// counts as no request, so the guidance claims nothing about it.
func (r Repository) VerificationRequestUnanswered() bool {
	requested, ok := parseTime(r.VerificationRequestedAt)
	if !ok {
		return false
	}
	answered, ok := parseTime(r.VerificationRequestAnsweredAt)
	return !ok || answered.Before(requested)
}

func parseTime(v string) (time.Time, bool) {
	if v == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// Guidance is the registration guidance of a Repository. The text fields are
// set only for the kinds Change the file and Add the file.
type Guidance struct {
	Kind Kind
	// Owners are the owners of the entry ("Owners of the entry").
	Owners        []string
	FileContent   string
	Entry         string
	CommitMessage string
	NewFileLink   string
	EditLink      string
	// ViewLink is the view link of PLAT-DATA-45 ("View link"). For the kinds
	// Change the file and Add the file it shows the file on the default
	// branch, and the text shows it with each edit link. For the kind Verified
	// it shows the file at verified_commit_sha.
	ViewLink string
	// OwnersEditLink is the edit link of the kind Verified ("View link"): the
	// file on the default branch, where the owners change. The shared golden
	// cases keep EditLink empty for every kind other than Change the file and
	// Add the file, so it is a field of its own.
	OwnersEditLink string
	// NoUsername is set for the kind Hidden when the entry needs the username
	// of the signed-in user and there is none (CLI-RVER-01).
	NoUsername bool
	// NextStep is the next step of the kind Repository problem ("Next steps").
	NextStep string
}

// Build chooses the guidance kind by the first row of the table "Guidance kind"
// that holds, and builds the file guidance for the kinds Change the file and
// Add the file. username is the signed-in user, empty when unknown.
func Build(repo Repository, username string) Guidance {
	switch {
	case repo.VerificationState == StateVerified:
		return verified(repo)
	case repo.VerificationState == StateSuperseded || repo.VerificationState == StateExpired:
		return Guidance{Kind: KindClosed}
	case repo.InstanceURL == "":
		return Guidance{Kind: KindDisabled}
	case isRepositoryProblem(repo):
		return Guidance{Kind: KindRepositoryProblem, NextStep: nextStep(repo)}
	case !repo.HasChallenge():
		return Guidance{Kind: KindHidden}
	}
	owners := entryOwners(repo, username)
	// Not read yet has no entry, so it does not need the username of the
	// signed-in user; only the file guidance below does (CLI-RVER-01). A
	// forge_repository_id that is not decimal digits is never written into
	// the file (PLAT-DATA-45, step 6).
	if !isDecimalDigits(string(repo.ForgeRepositoryID)) || repo.ForgeFullName == "" || repo.ForgeDefaultBranch == "" {
		return Guidance{Kind: KindNotReadYet, Owners: owners}
	}
	if len(owners) == 0 {
		return Guidance{Kind: KindHidden, NoUsername: true}
	}
	kind := KindAddFile
	switch repo.VerificationReason {
	case ReasonInvalidRegistrationFile, ReasonRegistrationEntryMismatch, ReasonNoValidOwner:
		kind = KindChangeFile
	}
	entry := Entry(repo.InstanceURL, string(repo.ForgeRepositoryID), *repo.Challenge, owners)
	content := fileHeader + entry
	message := CommitMessage(repo.InstanceURL, repo.ChallengeID)
	return Guidance{
		Kind:          kind,
		Owners:        owners,
		FileContent:   content,
		Entry:         entry,
		CommitMessage: message,
		NewFileLink: "https://github.com/" + Path(repo.ForgeFullName) + "/new/" + Path(repo.ForgeDefaultBranch) +
			"?filename=" + Encode(FilePath) + "&value=" + Encode(content) + "&message=" + Encode(message),
		EditLink: editLink(repo),
		ViewLink: viewLink(repo.ForgeFullName, repo.ForgeDefaultBranch),
	}
}

// verified is the guidance of the kind Verified, with the view link at
// verified_commit_sha and the edit link of "View link" when it gives them.
func verified(repo Repository) Guidance {
	g := Guidance{Kind: KindVerified}
	if repo.ForgeFullName == "" || !isCommitSHA(repo.VerifiedCommitSHA) {
		return g
	}
	g.ViewLink = viewLink(repo.ForgeFullName, repo.VerifiedCommitSHA)
	if repo.ForgeDefaultBranch != "" {
		g.OwnersEditLink = editLink(repo)
	}
	return g
}

// editLink is the edit link of PLAT-DATA-45 ("Edit link").
func editLink(repo Repository) string {
	return "https://github.com/" + Path(repo.ForgeFullName) + "/edit/" + Path(repo.ForgeDefaultBranch) + "/" + FilePath
}

// viewLink is the view link of PLAT-DATA-45 ("View link") at ref, a branch or
// a commit.
func viewLink(forgeFullName, ref string) string {
	return "https://github.com/" + Path(forgeFullName) + "/blob/" + Path(ref) + "/" + FilePath
}

// isCommitSHA reports whether v is 40 hexadecimal characters.
func isCommitSHA(v string) bool {
	if len(v) != 40 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		isHex := c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
		if !isHex {
			return false
		}
	}
	return true
}

// isDecimalDigits reports whether v is one or more of the ASCII digits 0 to 9.
func isDecimalDigits(v string) bool {
	if v == "" {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return true
}

func isRepositoryProblem(repo Repository) bool {
	switch repo.VerificationReason {
	case ReasonRepositoryHostNotSupported, ReasonRepositoryNotPublic, ReasonRepositoryNotFound,
		ReasonRepositoryOwnerChanged, ReasonRepositoryAlreadyVerified:
		return true
	case ReasonRepositoryURLNotCanonical:
		return repo.ForgeRepositoryID == ""
	}
	return false
}

// nextStep is the table "Next steps" of PLAT-DATA-45.
func nextStep(repo Repository) string {
	switch repo.VerificationReason {
	case ReasonRepositoryHostNotSupported:
		return "Only repositories on github.com can verify."
	case ReasonRepositoryNotPublic:
		return "Only a public repository can verify. Make the repository public, then request a verification."
	case ReasonRepositoryNotFound:
		return "The forge does not find the repository by its recorded ID. Delete this registration, and register the repository again."
	case ReasonRepositoryURLNotCanonical:
		if repo.ForgeFullName != "" {
			return "The repository was renamed or moved. Register it with its current URL: https://github.com/" + repo.ForgeFullName
		}
		return "The repository was renamed or moved. Register it with its current URL."
	case ReasonRepositoryOwnerChanged:
		return "The repository moved to another owner. The new owner registers it again."
	case ReasonRepositoryAlreadyVerified:
		return "Another registration of the repository is Verified. This one cannot verify while that one exists."
	}
	return ""
}

// entryOwners is "Owners of the entry": the owners of the registration, else
// the registrant, else the signed-in user.
func entryOwners(repo Repository, username string) []string {
	if len(repo.Owners) > 0 {
		return append([]string(nil), repo.Owners...)
	}
	if repo.Registrant != "" {
		return []string{repo.Registrant}
	}
	if username != "" {
		return []string{username}
	}
	return nil
}

const fileHeader = "apiVersion: hypershell.redhat.io/v1\n" +
	"kind: RepositoryRegistration\n" +
	"spec:\n" +
	"  registrations:\n"

// Entry is the last four lines of the file content ("File content").
func Entry(instanceURL, forgeRepositoryID, challenge string, owners []string) string {
	quoted := make([]string, len(owners))
	for i, owner := range owners {
		quoted[i] = Quote(owner)
	}
	return "    - instance: " + Quote(instanceURL) + "\n" +
		"      repository_id: " + forgeRepositoryID + "\n" +
		"      challenge: " + Quote(challenge) + "\n" +
		"      owners: [" + strings.Join(quoted, ", ") + "]\n"
}

// CommitMessage is the commit message of PLAT-DATA-45. It is content of the
// repository, so it is not localized.
func CommitMessage(instanceURL, challengeID string) string {
	return "Register with HyperShell instance " + instanceURL + " (" + challengeID + ")"
}

// Quote writes v as a YAML double-quoted scalar ("File content").
func Quote(v string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '"':
			b.WriteString(`\"`)
		case r <= 0x1F, r >= 0x7F && r <= 0x9F, r == 0x2028, r == 0x2029:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Encode writes each byte of v other than an RFC 3986 unreserved character as
// '%' and two uppercase hexadecimal digits ("Encoding").
func Encode(v string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0F])
	}
	return b.String()
}

// Path encodes each '/'-separated segment of v with Encode.
func Path(v string) string {
	segments := strings.Split(v, "/")
	for i, segment := range segments {
		segments[i] = Encode(segment)
	}
	return strings.Join(segments, "/")
}
