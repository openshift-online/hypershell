package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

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
	// PullRequests is the candidate pull requests of the report, in report
	// order (PLAT-DATA-40, "Request").
	PullRequests []PullRequestCandidate
	// PullRequestsRead is true when the control plane completed the pull
	// request detection, so that PullRequests is the full candidate list.
	PullRequestsRead bool
}

// PullRequestCandidate is an open pull request that adds or changes the
// registration file (PLAT-DATA-40, "Request"; CTRL-CORE-06). RegistrationFile
// is the file at the head commit of the pull request. It is never logged,
// stored, or put in an event, a metric, or a trace.
type PullRequestCandidate struct {
	Number           int64
	Title            string
	Author           string
	RegistrationFile []byte
}

// Limits of the pull request candidates of a report (PLAT-DATA-40, "Request").
const (
	MaxPullRequestCandidates  = 5
	MaxPullRequestTitleBytes  = 1024
	MaxPullRequestAuthorBytes = 255
	// MaxStoredPullRequestTitleRunes is the number of Unicode characters of
	// a title that the API server stores (PLAT-DATA-40, "Pull request").
	MaxStoredPullRequestTitleRunes = 256
)

// Reasons of a refused report (PLAT-DATA-40, "Outcome").
const (
	reasonRegistrationClosed      = "repository_registration_closed"
	reasonVerificationUnavailable = "repository_verification_unavailable"
)

var (
	commitSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	forgeIDPattern   = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// Validate is step 1 of PLAT-DATA-40: a request that breaks the request table
// gets InvalidArgument. The error never echoes registration_file.
func (o *Observation) Validate() error {
	switch o.Result {
	case ResultFound:
		if !forgeIDPattern.MatchString(o.ForgeRepositoryID) || !forgeIDPattern.MatchString(o.ForgeOwnerID) {
			return status.Error(codes.InvalidArgument, "forge_repository_id and forge_owner_id must be decimal ids when result is FOUND")
		}
		if !strings.Contains(o.ForgeFullName, "/") || o.ForgeDefaultBranch == "" {
			return status.Error(codes.InvalidArgument, "forge_full_name and forge_default_branch are required when result is FOUND")
		}
		if !commitSHAPattern.MatchString(o.CommitSha) {
			return status.Error(codes.InvalidArgument, "commit_sha must be a 40-hex commit when result is FOUND")
		}
	case ResultNotFound, ResultNotPublic:
	default:
		return status.Error(codes.InvalidArgument, "result must be FOUND, NOT_FOUND, or NOT_PUBLIC")
	}
	if len(o.RegistrationFile) > MaxRegistrationFileBytes {
		return status.Error(codes.InvalidArgument, "registration_file is larger than 64 KiB")
	}
	if len(o.PullRequests) > MaxPullRequestCandidates {
		return status.Errorf(codes.InvalidArgument, "pull_requests has more than %d candidates", MaxPullRequestCandidates)
	}
	for i, pr := range o.PullRequests {
		switch {
		case pr.Number <= 0:
			return status.Errorf(codes.InvalidArgument, "pull_requests[%d].number must be a positive integer", i)
		case len(pr.Title) > MaxPullRequestTitleBytes:
			return status.Errorf(codes.InvalidArgument, "pull_requests[%d].title is longer than %d bytes", i, MaxPullRequestTitleBytes)
		case len(pr.Author) > MaxPullRequestAuthorBytes:
			return status.Errorf(codes.InvalidArgument, "pull_requests[%d].author is longer than %d bytes", i, MaxPullRequestAuthorBytes)
		case len(pr.RegistrationFile) > MaxRegistrationFileBytes:
			return status.Errorf(codes.InvalidArgument, "pull_requests[%d].registration_file is larger than 64 KiB", i)
		}
	}
	return nil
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
}

// decide runs the steps 4 to 16 of PLAT-DATA-40 for the stored registration
// r. It makes no write. A returned error is a refused report.
func decide(ctx context.Context, r *Repository, o *Observation, mode repoverify.Mode, instanceURL string, owners ownerChecker) (decision, error) {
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

// applyDecision returns the registration to store for the decision d, or nil
// when it changes no field (PLAT-DATA-38, "Events"). others is every other
// live registration, read in the write transaction.
func applyDecision(current *Repository, others []*Repository, o *Observation, d decision, instanceURL string, now time.Time) (*Repository, error) {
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
	setPullRequest(current, &next, o, d, instanceURL)
	if sameVerification(current, &next) {
		return nil, nil
	}
	return &next, nil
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
		stringEqual(a.PullRequestAuthor, b.PullRequestAuthor)
}

// setPullRequest sets the pull request of next after the transition, as
// PLAT-DATA-40 "Pull request" defines. It takes no URL from the report: the
// presenters build it from forge_full_name. The registration_file of a
// candidate is only parsed here; it is never logged or stored.
func setPullRequest(current, next *Repository, o *Observation, d decision, instanceURL string) {
	// pull_request_url is unused and stays NULL for every new write; the
	// column is kept for rollout compatibility (see Repository.PullRequestUrl).
	next.PullRequestUrl = nil
	clearPullRequest := func() {
		next.PullRequestNumber, next.PullRequestTitle, next.PullRequestAuthor = nil, nil, nil
	}
	if next.VerificationState == repoverify.StateVerified || o.Result != ResultFound {
		clearPullRequest()
		return
	}
	if !o.PullRequestsRead {
		// The detection did not complete, for example because of a forge
		// rate limit: keep the stored pull request and ignore the candidates.
		// A title or author without a number (left by an older API server
		// that cleared only the number) is not a pull request: clear it.
		if current.PullRequestNumber == nil {
			clearPullRequest()
			return
		}
		next.PullRequestNumber = current.PullRequestNumber
		next.PullRequestTitle = current.PullRequestTitle
		next.PullRequestAuthor = current.PullRequestAuthor
		return
	}
	// The forge repository id that applies to this report: the recorded one,
	// or the one that this report captures.
	forgeRepositoryID := current.ForgeRepositoryID
	if d.capture {
		forgeRepositoryID = o.ForgeRepositoryID
	}
	pr, ok := firstQualifyingCandidate(o.PullRequests, instanceURL, forgeRepositoryID, current.Challenge)
	if !ok {
		clearPullRequest()
		return
	}
	number := pr.Number
	title := truncateRunes(storableText(pr.Title), MaxStoredPullRequestTitleRunes)
	author := storableText(pr.Author)
	next.PullRequestNumber, next.PullRequestTitle, next.PullRequestAuthor = &number, &title, &author
}

// firstQualifyingCandidate returns the first candidate, in report order,
// whose registration file is a valid file with an entry that matches the
// instance, the forge repository id, and the challenge (PLAT-DATA-39, "Valid
// file" and "Matching entry"). It makes no owner validation: the owners are
// checked when the merged file is observed.
func firstQualifyingCandidate(candidates []PullRequestCandidate, instanceURL, forgeRepositoryID, challenge string) (PullRequestCandidate, bool) {
	if instanceURL == "" || forgeRepositoryID == "" || challenge == "" {
		return PullRequestCandidate{}, false
	}
	for _, c := range candidates {
		if len(c.RegistrationFile) == 0 {
			continue
		}
		file, err := repoverify.ParseRegistrationFile(c.RegistrationFile)
		if err != nil {
			continue
		}
		if _, ok := file.MatchEntry(instanceURL, forgeRepositoryID, challenge); ok {
			return c, true
		}
	}
	return PullRequestCandidate{}, false
}

// truncateRunes returns the first n Unicode characters of s, with the bytes
// of s otherwise unchanged. An invalid UTF-8 byte counts as one character.
// storableText is s as PostgreSQL text accepts it: each invalid UTF-8
// sequence becomes U+FFFD and each NUL character is removed. A forge title
// or author with such bytes would otherwise fail every report of the
// registration until the pull request closes. The clients replace control
// characters when they show the text (PLAT-DATA-40).
func storableText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "")
}

func truncateRunes(s string, n int) string {
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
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
