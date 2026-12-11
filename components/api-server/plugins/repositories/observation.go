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
	RegistrationFile  []byte
	PullRequestNumber int64
	PullRequestURL    string
}

// Reasons of a refused report (PLAT-DATA-40, "Outcome").
const (
	reasonRegistrationClosed      = "repository_registration_closed"
	reasonVerificationUnavailable = "repository_verification_unavailable"
)

var (
	commitSHAPattern   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	forgeIDPattern     = regexp.MustCompile(`^[0-9]{1,20}$`)
	pullRequestPattern = regexp.MustCompile(`^https://github\.com/[^/\s]+/[^/\s]+/pull/([0-9]+)$`)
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
	if o.PullRequestNumber != 0 || o.PullRequestURL != "" {
		m := pullRequestPattern.FindStringSubmatch(o.PullRequestURL)
		if o.PullRequestNumber <= 0 || m == nil || m[1] != strconv.FormatInt(o.PullRequestNumber, 10) {
			return status.Error(codes.InvalidArgument, "pull_request must have a positive number and the url https://github.com/<owner>/<name>/pull/<number>")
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
func applyDecision(current *Repository, others []*Repository, o *Observation, d decision, now time.Time) (*Repository, error) {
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
	if to != repoverify.StateVerified && o.PullRequestNumber > 0 {
		n, u := o.PullRequestNumber, o.PullRequestURL
		next.PullRequestNumber, next.PullRequestUrl = &n, &u
	} else {
		next.PullRequestNumber, next.PullRequestUrl = nil, nil
	}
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
