package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// Observation results (PLAT-DATA-40, "Request").
const (
	ResultFound     = "FOUND"
	ResultNotFound  = "NOT_FOUND"
	ResultNotPublic = "NOT_PUBLIC"
	// ResultReadFailed is a failed check: the control plane could not read
	// the repository (PLAT-DATA-40, "Failed check").
	ResultReadFailed = "READ_FAILED"
)

// Values of read_failure (PLAT-DATA-40, "Request").
const (
	ReadFailureRateLimited        = "RATE_LIMITED"
	ReadFailureServerError        = "SERVER_ERROR"
	ReadFailureTimeout            = "TIMEOUT"
	ReadFailureInvalidResponse    = "INVALID_RESPONSE"
	ReadFailureCredentialRejected = "CREDENTIAL_REJECTED"
)

// Values of failed_read (PLAT-DATA-40, "Request").
const (
	FailedReadRepository          = "REPOSITORY"
	FailedReadDefaultBranchCommit = "DEFAULT_BRANCH_COMMIT"
	FailedReadRegistrationFile    = "REGISTRATION_FILE"
	FailedReadNone                = "NONE"
)

// Values of last_check_reason (PLAT-DATA-38, "Fields").
const (
	CheckReasonObserved                = "Observed"
	CheckReasonForgeUnavailable        = "ForgeUnavailable"
	CheckReasonForgeCredentialRejected = "ForgeCredentialRejected"
)

// MaxRegistrationFileBytes is the largest registration_file a report carries.
const MaxRegistrationFileBytes = 64 * 1024

// Observation is a ReportRepositoryObservation request.
type Observation struct {
	Result             string
	ForgeRepositoryID  string
	ForgeOwnerID       string
	ForgeFullName      string
	ForgeDefaultBranch string
	CommitSha          string
	// RegistrationFile is nil when the file does not exist at CommitSha.
	RegistrationFile []byte
	// PullRequestSearch is PullRequestSearchDone or PullRequestSearchSkipped.
	PullRequestSearch string
	// PullRequestCandidates are the open pull requests that the search found;
	// only when PullRequestSearch is PullRequestSearchDone.
	PullRequestCandidates []PullRequestCandidate
	// ReadFailure and FailedRead are set only when Result is ResultReadFailed.
	ReadFailure string
	FailedRead  string
	// VerificationRequestedAt is the verification_requested_at of the
	// registration whose update event started the pass, or nil
	// (PLAT-DATA-40, "Answer to a verification request").
	VerificationRequestedAt *time.Time
}

// PullRequestCandidate is one open pull request of a report (PLAT-DATA-40,
// "Request"). It is for display only and never changes the state.
type PullRequestCandidate struct {
	Number        int64
	Title         string
	Author        string
	HeadCommitSha string
	// RegistrationFile is the raw registration file at HeadCommitSha. It never
	// enters an event, a log, a metric label, or a trace attribute.
	RegistrationFile []byte
}

// Values of pull_request_search (PLAT-DATA-40, "Request").
const (
	PullRequestSearchDone    = "DONE"
	PullRequestSearchSkipped = "SKIPPED"
)

// Limits of the pull request candidates of a report (PLAT-DATA-40, "Request"
// and "Pull request detection").
const (
	MaxPullRequestCandidates = 5
	maxPullRequestTitleChars = 256
)

// Reasons of a refused report (PLAT-DATA-40, "Outcome").
const (
	reasonRegistrationClosed      = "repository_registration_closed"
	reasonVerificationUnavailable = "repository_verification_unavailable"
)

var (
	commitSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	forgeIDPattern   = regexp.MustCompile(`^[0-9]{1,20}$`)
	// A forge login: 1 to 64 ASCII letters, digits, '-', '[', and ']' (the
	// brackets allow a bot login such as dependabot[bot]).
	pullRequestAuthorPattern = regexp.MustCompile(`^[A-Za-z0-9\-\[\]]{1,64}$`)
	candidateHeadPattern     = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)
	// A GitHub owner/name: the API server builds the pull request link from it.
	forgeFullNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
)

// validForgeFullName reports whether name is owner/name of ASCII letters,
// digits, '-', '_', and '.', with no "." or ".." part, so the pull request link
// built from it stays a path under the repository (PLAT-DATA-40, "Request").
func validForgeFullName(name string) bool {
	if !forgeFullNamePattern.MatchString(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

// bidiControl reports whether r is a Unicode bidirectional control, which can
// make a pull request title show its text in a different order.
func bidiControl(r rune) bool {
	switch {
	case r == '\u061C', r == '\u200E', r == '\u200F':
		return true
	case r >= '\u202A' && r <= '\u202E':
		return true
	case r >= '\u2066' && r <= '\u2069':
		return true
	}
	return false
}

// Validate is step 1 of PLAT-DATA-40: a request that breaks the request table
// gets InvalidArgument. The error never echoes registration_file.
func (o *Observation) Validate() error {
	switch o.Result {
	case ResultFound:
		if !forgeIDPattern.MatchString(o.ForgeRepositoryID) || !forgeIDPattern.MatchString(o.ForgeOwnerID) {
			return status.Error(codes.InvalidArgument, "forge_repository_id and forge_owner_id must be decimal ids when result is FOUND")
		}
		if o.ForgeFullName == "" || o.ForgeDefaultBranch == "" {
			return status.Error(codes.InvalidArgument, "forge_full_name and forge_default_branch are required when result is FOUND")
		}
		if !validForgeFullName(o.ForgeFullName) {
			return status.Error(codes.InvalidArgument, "forge_full_name must be owner/name of ASCII letters, digits, '-', '_', and '.'")
		}
		if !commitSHAPattern.MatchString(o.CommitSha) {
			return status.Error(codes.InvalidArgument, "commit_sha must be a 40-hex commit when result is FOUND")
		}
	case ResultNotFound, ResultNotPublic:
	case ResultReadFailed:
		if err := o.validateReadFailed(); err != nil {
			return err
		}
	default:
		return status.Error(codes.InvalidArgument, "result must be FOUND, NOT_FOUND, NOT_PUBLIC, or READ_FAILED")
	}
	if o.Result != ResultReadFailed && (o.ReadFailure != "" || o.FailedRead != "") {
		return status.Error(codes.InvalidArgument, "read_failure and failed_read are allowed only when result is READ_FAILED")
	}
	if len(o.RegistrationFile) > MaxRegistrationFileBytes {
		return status.Error(codes.InvalidArgument, "registration_file is larger than 64 KiB")
	}
	switch o.PullRequestSearch {
	case PullRequestSearchDone:
	case PullRequestSearchSkipped:
		if len(o.PullRequestCandidates) > 0 {
			return status.Error(codes.InvalidArgument, "pull_request_candidates are allowed only when pull_request_search is DONE")
		}
	default:
		return status.Error(codes.InvalidArgument, "pull_request_search must be DONE or SKIPPED")
	}
	if len(o.PullRequestCandidates) > MaxPullRequestCandidates {
		return status.Errorf(codes.InvalidArgument, "pull_request_candidates must have at most %d items", MaxPullRequestCandidates)
	}
	return nil
}

// validateReadFailed checks the fields of a failed check (PLAT-DATA-40,
// "Request"): it carries why and which read failed, and nothing that a read
// would have returned.
func (o *Observation) validateReadFailed() error {
	if _, ok := readFailureCauses[o.ReadFailure]; !ok {
		return status.Error(codes.InvalidArgument, "read_failure must be RATE_LIMITED, SERVER_ERROR, TIMEOUT, INVALID_RESPONSE, or CREDENTIAL_REJECTED when result is READ_FAILED")
	}
	if _, ok := failedReadNames[o.FailedRead]; !ok {
		return status.Error(codes.InvalidArgument, "failed_read must be REPOSITORY, DEFAULT_BRANCH_COMMIT, REGISTRATION_FILE, or NONE when result is READ_FAILED")
	}
	if o.CommitSha != "" || o.ForgeRepositoryID != "" || o.ForgeOwnerID != "" || o.ForgeFullName != "" || o.ForgeDefaultBranch != "" {
		return status.Error(codes.InvalidArgument, "commit_sha and the forge fields are not allowed when result is READ_FAILED")
	}
	if o.RegistrationFile != nil {
		return status.Error(codes.InvalidArgument, "registration_file is not allowed when result is READ_FAILED")
	}
	if o.PullRequestSearch != PullRequestSearchSkipped {
		return status.Error(codes.InvalidArgument, "pull_request_search must be SKIPPED when result is READ_FAILED")
	}
	return nil
}

// readFailureCauses and failedReadNames are the fixed texts of
// last_check_message (PLAT-DATA-40, "Failed check"). The message never holds a
// token, a URL, or text from a forge response.
var readFailureCauses = map[string]string{
	ReadFailureRateLimited:        "The forge rate limit stopped %s.",
	ReadFailureServerError:        "The forge returned a server error for %s.",
	ReadFailureTimeout:            "The forge did not answer %s in time.",
	ReadFailureInvalidResponse:    "The forge returned an unexpected response for %s.",
	ReadFailureCredentialRejected: "The forge rejected the HyperShell forge credential, and %s without it failed.",
}

var failedReadNames = map[string]string{
	FailedReadRepository:          "the read of the repository",
	FailedReadDefaultBranchCommit: "the read of the default-branch commit",
	FailedReadRegistrationFile:    "the read of the registration file",
	FailedReadNone:                "every read of this check",
}

// checkMessage is last_check_message for a failed check.
func checkMessage(readFailure, failedRead string) string {
	if failedRead == FailedReadNone {
		// The pass started in a rate-limit backoff and made no read.
		if readFailure == ReadFailureCredentialRejected {
			return "The forge rejected the HyperShell forge credential at an earlier check, and the forge rate limit stopped every read of this check."
		}
		return "The forge rate limit stopped every read of this check."
	}
	return fmt.Sprintf(readFailureCauses[readFailure], failedReadNames[failedRead])
}

// checkReason is last_check_reason for a failed check.
func checkReason(readFailure string) string {
	if readFailure == ReadFailureCredentialRejected {
		return CheckReasonForgeCredentialRejected
	}
	return CheckReasonForgeUnavailable
}

// valid reports whether the candidate meets the request table (PLAT-DATA-40,
// "Request"). A candidate that breaks it is ignored and the rest of the report
// applies ("Pull request detection"), so one bad pull request cannot block a
// verification.
func (c *PullRequestCandidate) valid() bool {
	if c.Number <= 0 || !candidateHeadPattern.MatchString(c.HeadCommitSha) {
		return false
	}
	if len(c.RegistrationFile) > MaxRegistrationFileBytes {
		return false
	}
	if !pullRequestAuthorPattern.MatchString(c.Author) {
		return false
	}
	if !utf8.ValidString(c.Title) || utf8.RuneCountInString(c.Title) > maxPullRequestTitleChars {
		return false
	}
	for _, r := range c.Title {
		if unicode.IsControl(r) || bidiControl(r) {
			return false
		}
	}
	return true
}

// qualifies reports whether the candidate shows on the registration
// (PLAT-DATA-40, "Pull request detection"): its registration file is a valid
// file with an entry for the recorded forge_repository_id and the challenge.
// The instance and the owners are not checked for display.
func (c *PullRequestCandidate) qualifies(forgeRepositoryID, challenge string) bool {
	if forgeRepositoryID == "" || c.RegistrationFile == nil {
		return false
	}
	file, err := repoverify.ParseRegistrationFile(c.RegistrationFile)
	if err != nil {
		return false
	}
	return file.HasEntryFor(forgeRepositoryID, challenge)
}

// shownPullRequest is the pull request that a report shows: the valid,
// qualifying candidate with the lowest number, or nil.
func shownPullRequest(o *Observation, forgeRepositoryID, challenge string) *PullRequestCandidate {
	var shown *PullRequestCandidate
	for i := range o.PullRequestCandidates {
		c := &o.PullRequestCandidates[i]
		if shown != nil && c.Number >= shown.Number {
			continue
		}
		if c.valid() && c.qualifies(forgeRepositoryID, challenge) {
			shown = c
		}
	}
	return shown
}

// pullRequestURL is the link of a shown pull request. The API server builds it
// from forge_full_name and the number; it takes no URL, host, or path from the
// pull request.
func pullRequestURL(forgeFullName string, number int64) string {
	return "https://github.com/" + forgeFullName + "/pull/" + strconv.FormatInt(number, 10)
}

// ownerChecker decides which owners of a matching entry are valid
// (PLAT-DATA-39, "Owner validation"). An error means that the directory is not
// available.
type ownerChecker interface {
	ValidOwners(ctx context.Context, usernames []string) ([]string, error)
}

// accountUsernameLookup reports whether a username is the account user of any
// PlatformServiceAccount, also a deleted one.
type accountUsernameLookup func(ctx context.Context, username string) (bool, error)

type directoryOwnerChecker struct {
	resolver  directory.Resolver
	isAccount accountUsernameLookup
}

func (c directoryOwnerChecker) ValidOwners(ctx context.Context, usernames []string) ([]string, error) {
	valid := []string{}
	for _, username := range usernames {
		if rbac.IsPlatformServiceAccountUsername(username) {
			continue
		}
		if c.isAccount != nil {
			isAccount, err := c.isAccount(ctx, username)
			if err != nil {
				return nil, fmt.Errorf("check an owner against platform service accounts: %w", err)
			}
			if isAccount {
				continue
			}
		}
		if c.resolver == nil {
			return nil, directory.ErrUnavailable
		}
		_, found, err := c.resolver.Resolve(ctx, username)
		if err != nil {
			return nil, err
		}
		if found {
			valid = append(valid, username)
		}
	}
	return valid, nil
}

// decision is the outcome of the steps 4 to 16 of PLAT-DATA-40.
type decision struct {
	matching bool
	reason   string
	// capture is true when the report records the forge identity (step 8).
	capture bool
	// owners is the valid owners of a matching entry.
	owners []string
	// failedCheck is true for a READ_FAILED report: the steps 4 to 16 do not
	// apply (PLAT-DATA-40, "Failed check").
	failedCheck bool
}

// decide runs the steps 4 to 16 of PLAT-DATA-40 for the stored registration
// r. It makes no write. A returned error is a refused report.
func decide(ctx context.Context, r *Repository, o *Observation, mode repoverify.Mode, instanceURL string, owners ownerChecker) (decision, error) {
	if o.Result == ResultReadFailed {
		return decision{failedCheck: true}, nil
	}
	if !repoverify.HostSupported(r.Provider, r.Url) {
		return decision{reason: repoverify.ReasonRepositoryHostNotSupported}, nil
	}
	switch o.Result {
	case ResultNotFound:
		return decision{reason: repoverify.ReasonRepositoryNotFound}, nil
	case ResultNotPublic:
		return decision{reason: repoverify.ReasonRepositoryNotPublic}, nil
	}
	d := decision{}
	forgeRepositoryID, forgeOwnerID := r.ForgeRepositoryID, r.ForgeOwnerID
	if forgeRepositoryID == "" {
		if mode == repoverify.ModeEnforce && !repoverify.EqualFoldASCII(o.ForgeFullName, repoverify.RepositoryPath(r.Url)) {
			return decision{reason: repoverify.ReasonRepositoryURLNotCanonical}, nil
		}
		d.capture = true
		forgeRepositoryID, forgeOwnerID = o.ForgeRepositoryID, o.ForgeOwnerID
	} else if o.ForgeRepositoryID != forgeRepositoryID {
		return decision{}, status.Error(codes.InvalidArgument, "forge_repository_id is not the recorded forge identity")
	}
	if o.ForgeOwnerID != forgeOwnerID {
		d.reason = repoverify.ReasonRepositoryOwnerChanged
		return d, nil
	}
	if o.RegistrationFile == nil {
		d.reason = repoverify.ReasonRegistrationFileMissing
		return d, nil
	}
	file, err := repoverify.ParseRegistrationFile(o.RegistrationFile)
	if err != nil {
		d.reason = repoverify.ReasonInvalidRegistrationFile
		return d, nil
	}
	entry, ok := file.MatchEntry(instanceURL, forgeRepositoryID, r.Challenge)
	if !ok {
		d.reason = repoverify.ReasonRegistrationEntryMismatch
		return d, nil
	}
	valid, err := owners.ValidOwners(ctx, entry.Owners)
	if err != nil {
		slog.WarnContext(ctx, "identity directory lookup for a registration owner failed", "repository_id", r.ID, "error", err)
		return decision{}, status.Error(codes.Unavailable, "the identity directory is not available")
	}
	if len(valid) == 0 {
		d.reason = repoverify.ReasonNoValidOwner
		return d, nil
	}
	d.matching = true
	d.reason = repoverify.ReasonVerified
	d.owners = valid
	return d, nil
}

// applyDecision returns the registration to store for the decision d. Every
// accepted report writes the check fields, so it always returns a registration
// (PLAT-DATA-40, "Check fields"). others is every other live registration,
// read in the write transaction.
func applyDecision(current *Repository, others []*Repository, o *Observation, d decision, now time.Time) (*Repository, error) {
	if d.failedCheck {
		// A failed check changes no verification field (PLAT-DATA-38,
		// "Transitions"); a closed registration still refuses it.
		if repoverify.Closed(current.VerificationState) {
			return nil, status.Error(codes.FailedPrecondition, reasonRegistrationClosed)
		}
		next := *current
		setCheck(&next, o, now, checkReason(o.ReadFailure), checkMessage(o.ReadFailure, o.FailedRead))
		return &next, nil
	}
	next, err := applyObservation(current, others, o, d, now)
	if err != nil {
		return nil, err
	}
	setCheck(next, o, now, CheckReasonObserved, "")
	return next, nil
}

// setCheck sets the check fields of an accepted report (PLAT-DATA-40, "Check
// fields" and "Answer to a verification request").
func setCheck(next *Repository, o *Observation, now time.Time, reason, message string) {
	t := now
	next.LastCheckedAt = &t
	next.LastCheckReason = reason
	next.LastCheckMessage = message
	if o.VerificationRequestedAt != nil && next.VerificationRequestedAt != nil &&
		o.VerificationRequestedAt.Truncate(time.Microsecond).Equal(next.VerificationRequestedAt.Truncate(time.Microsecond)) {
		answered := now
		next.VerificationRequestAnsweredAt = &answered
	}
}

// applyObservation applies the steps 4 to 16 of a report that read the
// repository.
func applyObservation(current *Repository, others []*Repository, o *Observation, d decision, now time.Time) (*Repository, error) {
	next := *current
	if d.capture {
		next.ForgeRepositoryID = o.ForgeRepositoryID
		next.ForgeOwnerID = o.ForgeOwnerID
	}
	// Every FOUND report stores the current name and default branch, so a
	// rename that keeps the ids shows the current name. A report refused at
	// step 7 records no identity and no name.
	if o.Result == ResultFound && next.ForgeRepositoryID != "" && next.ForgeRepositoryID == o.ForgeRepositoryID {
		next.ForgeFullName = o.ForgeFullName
		next.ForgeDefaultBranch = o.ForgeDefaultBranch
	}
	otherVerified := false
	if d.matching {
		otherVerified = verifiedConflict(&next, others)
	}
	to, reason, ok := repoverify.Transition(current.VerificationState, d.matching, otherVerified, d.reason)
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, reasonRegistrationClosed)
	}
	next.VerificationState = to
	next.VerificationReason = reason
	if d.matching {
		next.VerifiedCommitSha = o.CommitSha
		if to == repoverify.StateVerified {
			raw, err := json.Marshal(d.owners)
			if err != nil {
				return nil, status.Errorf(codes.Internal, "encode owners: %v", err)
			}
			next.Owners = string(raw)
		}
		if to == repoverify.StateVerified && current.VerificationState != repoverify.StateVerified {
			t := now
			next.VerifiedAt = &t
		}
	}
	setPullRequest(&next, o, to)
	return &next, nil
}

// setPullRequest sets the pull_request of next after the transition to the
// state to (PLAT-DATA-40, "Pull request detection"). A pull request never
// changes the state, the reason, the owners, or verified_commit_sha.
func setPullRequest(next *Repository, o *Observation, to string) {
	switch {
	case to == repoverify.StateVerified || o.Result == ResultNotFound || o.Result == ResultNotPublic:
		clearPullRequest(next)
	case o.Result != ResultFound:
		// A failed check keeps the stored pull_request ("Failed check").
	case o.PullRequestSearch == PullRequestSearchSkipped:
		// Keep the stored pull_request.
	default:
		// The recorded identity after this report: a report with another
		// forge_repository_id is refused before this point.
		shown := shownPullRequest(o, next.ForgeRepositoryID, next.Challenge)
		if shown == nil {
			clearPullRequest(next)
			return
		}
		number, title, author := shown.Number, shown.Title, shown.Author
		url := pullRequestURL(o.ForgeFullName, number)
		next.PullRequestNumber, next.PullRequestTitle, next.PullRequestAuthor, next.PullRequestUrl = &number, &title, &author, &url
	}
}

func clearPullRequest(r *Repository) {
	r.PullRequestNumber, r.PullRequestTitle, r.PullRequestAuthor, r.PullRequestUrl = nil, nil, nil, nil
}

// sameVerification reports whether a and b have the same verification fields.
func sameVerification(a, b *Repository) bool {
	return a.VerificationState == b.VerificationState &&
		a.VerificationReason == b.VerificationReason &&
		a.Owners == b.Owners &&
		a.ForgeRepositoryID == b.ForgeRepositoryID &&
		a.ForgeOwnerID == b.ForgeOwnerID &&
		a.ForgeFullName == b.ForgeFullName &&
		a.ForgeDefaultBranch == b.ForgeDefaultBranch &&
		timeEqual(a.VerifiedAt, b.VerifiedAt) &&
		a.VerifiedCommitSha == b.VerifiedCommitSha &&
		int64Equal(a.PullRequestNumber, b.PullRequestNumber) &&
		stringEqual(a.PullRequestTitle, b.PullRequestTitle) &&
		stringEqual(a.PullRequestAuthor, b.PullRequestAuthor) &&
		stringEqual(a.PullRequestUrl, b.PullRequestUrl)
}

func timeEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func int64Equal(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func stringEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
