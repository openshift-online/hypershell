package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// The Repository verification pass (control-plane.spec.md CTRL-CORE-06,
// "Verification reads", "Pull request search", "Forge rate limits", and
// "Verification requests"; data-model.spec.md PLAT-DATA-38 to PLAT-DATA-44).
// The control plane reads; the API server decides: the pass reports what it
// read of the repository and its registration file, and the API server applies
// the state transition and returns the Repository with its import_source.

// Verification states and import sources the control plane reads from the
// Repository (data-model.spec.md PLAT-DATA-38, PLAT-DATA-44). They MUST stay
// identical to the API server constants in pkg/repoverify.
const (
	verificationStatePending    = "Pending"
	verificationStateVerified   = "Verified"
	verificationStateUnverified = "Unverified"
	verificationStateSuperseded = "Superseded"
	verificationStateExpired    = "Expired"

	verificationReasonHostNotSupported = "RepositoryHostNotSupported"
	verificationReasonNotFound         = "RepositoryNotFound"
	verificationReasonNotPublic        = "RepositoryNotPublic"

	importSourceVerifiedCommit = "verified_commit"
	importSourceLegacy         = "legacy"
)

const (
	// pullRequestSearchCacheTTL is how long the candidates of the last search
	// of a Repository are reused (CTRL-CORE-06, "Pull request search").
	pullRequestSearchCacheTTL = 10 * time.Minute
	// postponedPassPollInterval is how often the reconciler checks whether a
	// core backoff has ended, so a postponed pass and a verification request
	// that arrived during the backoff start within seconds of its end
	// (CTRL-CORE-06.27).
	postponedPassPollInterval = 5 * time.Second
)

// passOptions selects what one pass of a Repository does.
type passOptions struct {
	// force skips the conditional upstream fetch.
	force bool
	// verify makes a verification read and report before or after the import.
	verify bool
	// freshSearch skips the cached pull request search (a verification
	// request, PLAT-DATA-43).
	freshSearch bool
	// skip makes no pass: an update event that changed only the check fields
	// (CTRL-CORE-06.33).
	skip bool
}

func (o passOptions) merge(other passOptions) passOptions {
	return passOptions{
		force:       o.force || other.force,
		verify:      o.verify || other.verify,
		freshSearch: o.freshSearch || other.freshSearch,
	}
}

// postponedPass is the one pass of a Repository that a core rate-limit backoff
// postponed. A later pass of the same Repository coalesces into it.
type postponedPass struct {
	repo *pb.Repository
	opts passOptions
}

// pullRequestSearchEntry is the cached result of the last pull request search
// of a Repository.
type pullRequestSearchEntry struct {
	at         time.Time
	forgeID    string
	candidates []*pb.RepositoryPullRequestCandidate
}

// errPassPostponed marks a pass that a core rate-limit backoff postponed. It is
// not a failure: the pass runs when the backoff ends.
var errPassPostponed = errors.New("pass postponed by a forge rate-limit backoff")

// WithVerification enables the Repository verification pass: forge is the
// reader of the repository and its registration file by forge repository ID,
// and limits is the rate-limit backoff shared with the import reads. Without it
// the reconciler makes no verification read and imports nothing at a verified
// commit. It returns r.
func (r *RepositoryReconciler) WithVerification(forge RepositoryForge, limits *ForgeRateLimits) *RepositoryReconciler {
	r.forge = forge
	r.limits = limits
	return r
}

// withClock sets the clock of the pull request search cache (tests).
func (r *RepositoryReconciler) withClock(now func() time.Time) *RepositoryReconciler {
	r.now = now
	return r
}

// closedRegistration reports whether repo is Superseded or Expired: the control
// plane makes no forge read for it, and it imports nothing (PLAT-DATA-38).
func closedRegistration(repo *pb.Repository) bool {
	switch repo.GetVerificationState() {
	case verificationStateSuperseded, verificationStateExpired:
		return true
	}
	return false
}

// verificationApplies reports whether a verification pass reads the forge for
// repo: the reconciler has a forge reader, verification is enabled on the API
// server (instance_url is set, PLAT-DATA-44), the host is supported, and the
// registration is open (CTRL-CORE-06, "Verification reads").
func (r *RepositoryReconciler) verificationApplies(repo *pb.Repository) bool {
	if r.forge == nil || repo.GetInstanceUrl() == "" {
		return false
	}
	if repo.GetVerificationReason() == verificationReasonHostNotSupported {
		return false
	}
	switch repo.GetVerificationState() {
	case verificationStatePending, verificationStateVerified, verificationStateUnverified:
		return true
	}
	return false
}

// coreBlocked reports whether the forge core class is in a rate-limit backoff.
func (r *RepositoryReconciler) coreBlocked() bool {
	_, blocked := r.limits.blocked(rateLimitClassCore)
	return blocked
}

// postpone keeps the pass of repo to run when the core backoff ends. At most
// one pass is kept for each Repository: a later pass coalesces into it with the
// latest Repository record (CTRL-CORE-06, "Forge rate limits").
func (r *RepositoryReconciler) postpone(repo *pb.Repository, opts passOptions) {
	repoID := repo.GetMetadata().GetId()
	r.mu.Lock()
	defer r.mu.Unlock()
	if prev, ok := r.postponed[repoID]; ok {
		opts = opts.merge(prev.opts)
	}
	r.postponed[repoID] = postponedPass{repo: repo, opts: opts}
}

// runPostponed runs the passes that a core backoff postponed, once the backoff
// has ended. A pass that meets a new backoff is postponed again.
func (r *RepositoryReconciler) runPostponed(ctx context.Context) {
	if r.coreBlocked() {
		return
	}
	r.mu.Lock()
	if len(r.postponed) == 0 {
		r.mu.Unlock()
		return
	}
	passes := make([]postponedPass, 0, len(r.postponed))
	for _, p := range r.postponed {
		passes = append(passes, p)
	}
	r.postponed = map[string]postponedPass{}
	r.mu.Unlock()
	// A stable order keeps the passes reproducible.
	sort.Slice(passes, func(i, j int) bool {
		return passes[i].repo.GetMetadata().GetId() < passes[j].repo.GetMetadata().GetId()
	})
	for _, p := range passes {
		if err := r.runPostponedPass(ctx, p); err != nil && !errors.Is(err, errPassPostponed) {
			slog.WarnContext(ctx, "Repository import: postponed pass failed",
				"name", p.repo.GetName(),
				"repository_id", p.repo.GetMetadata().GetId(),
				"error", err)
		}
	}
}

// runPostponedPass runs one postponed pass unless the Repository was deleted
// after the pass was taken from the postponed list: a deleted Repository gets
// no forge read and no report, and its state is not added back.
func (r *RepositoryReconciler) runPostponedPass(ctx context.Context, p postponedPass) error {
	repoID := p.repo.GetMetadata().GetId()
	if repoID == "" {
		return fmt.Errorf("repository %q has no id", p.repo.GetName())
	}
	unlock := r.lockRepository(repoID)
	defer unlock()
	if !r.known(repoID) {
		return nil
	}
	return r.reconcileLocked(ctx, repoID, p.repo, p.opts)
}

// verificationResult is the outcome of the verification read and report of
// one pass.
type verificationResult struct {
	// reported is true when the API server accepted the report; repo is then
	// the Repository of its response.
	reported bool
	repo     *pb.Repository
	// commit is the default-branch commit that the report named (FOUND only).
	commit string
	// forgeID and forgeBranch are the forge repository ID and default branch
	// that the read returned (FOUND only).
	forgeID     string
	forgeBranch string
	// readFailed is true when a read failed and the report, if any, was
	// READ_FAILED: the pass imports nothing at a new verified commit.
	readFailed bool
	// postponed is true when a core rate limit stopped the read; the pass is
	// postponed and runs again when the backoff ends.
	postponed bool
}

// failedRead is a verification read that failed: which read, and the error.
type failedRead struct {
	read pb.RepositoryFailedRead
	err  error
}

func (e *failedRead) Error() string { return e.err.Error() }
func (e *failedRead) Unwrap() error { return e.err }

// verify makes the verification read of repo and reports it. A forge read that
// fails sends a READ_FAILED report and changes no verification state
// (CTRL-CORE-06, "Failed reads"; CTRL-CORE-06.18). A refusal of the report by
// the API server with Unavailable or FailedPrecondition, or with
// InvalidArgument for a READ_FAILED report (an API server that predates
// READ_FAILED), is logged and leaves reported false.
func (r *RepositoryReconciler) verify(ctx context.Context, repo *pb.Repository, token string, opts passOptions) (verificationResult, error) {
	repoID := repo.GetMetadata().GetId()
	ctx = withForgeReadScope(ctx, forgeReadKindVerification, true, credentialSource(repo.GetSecretSourceId()))
	req, read, err := r.readObservation(ctx, repo, token)
	if err != nil {
		var fr *failedRead
		if !errors.As(err, &fr) {
			// The url names no forge repository: no forge read was made.
			slog.WarnContext(ctx, "Repository verification: the repository url cannot be read, no report sent",
				"name", repo.GetName(),
				"repository_id", repoID,
				"error", err)
			return verificationResult{}, nil
		}
		reason := r.limits.classifyReadFailure(fr.err, token)
		if reason == forgeReadFailureInvalidResponse && !countedByRequest(fr.err, false) {
			r.limits.readFailed(ctx, forgeReadKindVerification, reason)
		}
		slog.WarnContext(ctx, "Repository verification: the forge could not be read, sending a failed check",
			"name", repo.GetName(),
			"repository_id", repoID,
			"failed_read", fr.read.String(),
			"read_failure", reason,
			"error", fr.err)
		res, rerr := r.reportReadFailed(ctx, repo, reason, fr.read, opts)
		res.postponed = isCoreRateLimited(fr.err)
		return res, rerr
	}
	req.PullRequestSearch, req.PullRequestCandidates = r.searchPullRequests(ctx, repo, req, read, token, opts.freshSearch)
	if opts.freshSearch {
		req.VerificationRequestedAt = repo.GetVerificationRequestedAt()
	}

	resp, ok, err := r.report(ctx, repo, req)
	if !ok || err != nil {
		return verificationResult{}, err
	}
	out := verificationResult{reported: true, repo: resp, commit: req.GetCommitSha(),
		forgeID: req.GetForgeRepositoryId(), forgeBranch: req.GetForgeDefaultBranch()}
	slog.InfoContext(ctx, "Repository verification: report sent",
		"name", repo.GetName(),
		"repository_id", repoID,
		"result", req.GetResult().String(),
		"commit_sha", req.GetCommitSha(),
		"pull_request_search", req.GetPullRequestSearch().String(),
		"pull_request_candidates", len(req.GetPullRequestCandidates()),
		"verification_state", out.repo.GetVerificationState(),
		"verification_reason", out.repo.GetVerificationReason(),
		"import_source", out.repo.GetImportSource())
	return out, nil
}

// reportReadFailed sends the READ_FAILED report of a pass whose read failed, or
// that started in a core backoff (failed_read NONE). It carries the
// verification_requested_at of a pass that a verification request started, so
// the report answers the request (PLAT-DATA-40, "Answer to a verification
// request").
func (r *RepositoryReconciler) reportReadFailed(ctx context.Context, repo *pb.Repository, reason string, read pb.RepositoryFailedRead, opts passOptions) (verificationResult, error) {
	req := &pb.ReportRepositoryObservationRequest{
		Id:                repo.GetMetadata().GetId(),
		Result:            pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_READ_FAILED,
		ReadFailure:       readFailureProto(reason),
		FailedRead:        read,
		PullRequestSearch: pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED,
	}
	if opts.freshSearch {
		req.VerificationRequestedAt = repo.GetVerificationRequestedAt()
	}
	resp, ok, err := r.report(ctx, repo, req)
	if !ok || err != nil {
		return verificationResult{readFailed: true}, err
	}
	slog.InfoContext(ctx, "Repository verification: failed check sent",
		"name", repo.GetName(),
		"repository_id", repo.GetMetadata().GetId(),
		"read_failure", req.GetReadFailure().String(),
		"failed_read", req.GetFailedRead().String(),
		"last_check_reason", resp.GetLastCheckReason())
	return verificationResult{reported: true, readFailed: true, repo: resp}, nil
}

// reportInBackoff answers a verification pass that starts in a core rate-limit
// backoff with a READ_FAILED report with failed_read NONE and no forge read
// (CTRL-CORE-06, "Forge rate limits"). The read_failure is CREDENTIAL_REJECTED
// while the credential of the pass counts as rejected.
func (r *RepositoryReconciler) reportInBackoff(ctx context.Context, repo *pb.Repository, opts passOptions) {
	token, err := r.creds.Resolve(ctx, repo)
	if err != nil {
		// The failed check still answers the pass; the credential state of a
		// credential that cannot be resolved is unknown.
		slog.WarnContext(ctx, "Repository verification: the credential of a postponed pass could not be resolved, reporting the rate limit",
			"name", repo.GetName(),
			"repository_id", repo.GetMetadata().GetId(),
			"error", err)
		token = ""
	}
	reason := forgeReadFailureRateLimited
	if r.limits.credentialIsRejected(token) {
		reason = forgeReadFailureCredentialRejected
	}
	res, err := r.reportReadFailed(ctx, repo, reason, pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_NONE, opts)
	if err != nil {
		slog.WarnContext(ctx, "Repository verification: the failed check of a postponed pass was not sent",
			"name", repo.GetName(),
			"repository_id", repo.GetMetadata().GetId(),
			"error", err)
		return
	}
	if res.reported {
		r.markReported(repo.GetMetadata().GetId(), res.repo, repo)
	}
}

// report sends one observation report. ok is false when the API server refused
// it with a code that is not a failure of the pass (Unavailable,
// FailedPrecondition, or InvalidArgument for a READ_FAILED report), which is
// logged.
func (r *RepositoryReconciler) report(ctx context.Context, repo *pb.Repository, req *pb.ReportRepositoryObservationRequest) (*pb.Repository, bool, error) {
	repoID := repo.GetMetadata().GetId()
	resp, err := r.repos.ReportRepositoryObservation(withOwnership(ctx, repoID), req)
	if err != nil {
		code := status.Code(err)
		// An API server that predates READ_FAILED refuses that result with
		// InvalidArgument. Any other refused result is a failure of the pass.
		readFailedRefused := code == codes.InvalidArgument &&
			req.GetResult() == pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_READ_FAILED
		if code == codes.Unavailable || code == codes.FailedPrecondition || readFailedRefused {
			slog.InfoContext(ctx, "Repository verification: the API server refused the report",
				"name", repo.GetName(),
				"repository_id", repoID,
				"result", req.GetResult().String(),
				"code", status.Code(err).String(),
				"error", err)
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("report repository observation: %w", err)
	}
	if resp.GetRepository() == nil {
		return nil, false, fmt.Errorf("report repository observation: the response carries no Repository")
	}
	return resp.GetRepository(), true, nil
}

// readFailureProto maps a read_failure value to its proto enum.
func readFailureProto(reason string) pb.RepositoryReadFailure {
	switch reason {
	case forgeReadFailureCredentialRejected:
		return pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_CREDENTIAL_REJECTED
	case forgeReadFailureRateLimited:
		return pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_RATE_LIMITED
	case forgeReadFailureServerError:
		return pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_SERVER_ERROR
	case forgeReadFailureTimeout:
		return pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_TIMEOUT
	}
	return pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_INVALID_RESPONSE
}

// readObservation reads the repository by its forge repository ID (by the path
// of its url while it has no recorded forge identity), resolves the forge
// default branch to one commit, and reads the registration file at that commit
// (PLAT-DATA-40, "What the control plane reads"). It returns the report without
// the pull request fields, and the repository read. A *failedRead error names
// the read that failed; the pass then sends a READ_FAILED report.
func (r *RepositoryReconciler) readObservation(ctx context.Context, repo *pb.Repository, token string) (*pb.ReportRepositoryObservationRequest, forgeRepository, error) {
	req := &pb.ReportRepositoryObservationRequest{Id: repo.GetMetadata().GetId()}
	var (
		read forgeRepository
		err  error
	)
	if id := repo.GetForgeRepositoryId(); id != "" {
		read, err = r.forge.RepositoryByID(ctx, id, token)
	} else {
		owner, name, perr := parseGitHubOwnerRepo(repo.GetUrl())
		if perr != nil {
			return nil, forgeRepository{}, perr
		}
		read, err = r.forge.RepositoryByPath(ctx, owner, name, token)
	}
	if err != nil {
		if s := forgeErrorStatus(err); s == http.StatusNotFound || s == http.StatusUnavailableForLegalReasons {
			// A 404 for the ID is a deleted repository; a new repository that
			// took its name is never read (CTRL-CORE-06.26).
			req.Result = pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_NOT_FOUND
			return req, forgeRepository{}, nil
		}
		return nil, forgeRepository{}, &failedRead{read: pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY, err: err}
	}
	if !read.Public {
		req.Result = pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_NOT_PUBLIC
		return req, read, nil
	}
	req.Result = pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND
	req.ForgeRepositoryId = read.ID
	req.ForgeOwnerId = read.OwnerID
	req.ForgeFullName = read.FullName
	req.ForgeDefaultBranch = read.DefaultBranch

	sha, err := r.forge.BranchCommit(ctx, read.ID, read.DefaultBranch, token)
	if err != nil {
		return nil, forgeRepository{}, &failedRead{read: pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_DEFAULT_BRANCH_COMMIT, err: err}
	}
	req.CommitSha = sha
	file, err := r.forge.RegistrationFile(ctx, read.ID, sha, token, true)
	switch {
	case errors.Is(err, errRegistrationFileTooLarge):
		// A file above 64 KiB is not a valid file (PLAT-DATA-39). It is sent
		// as present and empty, never truncated, so the API server reports
		// InvalidRegistrationFile.
		req.RegistrationFile = []byte{}
	case err != nil:
		return nil, forgeRepository{}, &failedRead{read: pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REGISTRATION_FILE, err: err}
	case file != nil:
		req.RegistrationFile = file
	}
	return req, read, nil
}

// searchPullRequests finds the open pull requests that add or change the
// registration file, for display only (CTRL-CORE-06, "Pull request search").
// It returns SKIPPED for a Verified Repository, for one with no recorded forge
// identity, and for a read that is not FOUND; and when a search read is rate
// limited or fails. During a search backoff it sends the cached candidates of
// the last 10 minutes, even for a verification request. A core rate limit of steps 2 to 4 also starts the core
// backoff, which the later reads of the pass honor.
func (r *RepositoryReconciler) searchPullRequests(ctx context.Context, repo *pb.Repository, req *pb.ReportRepositoryObservationRequest, read forgeRepository, token string, fresh bool) (pb.RepositoryPullRequestSearch, []*pb.RepositoryPullRequestCandidate) {
	skipped := pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED
	done := pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE
	if repo.GetVerificationState() == verificationStateVerified || repo.GetForgeRepositoryId() == "" ||
		req.GetResult() != pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND || repo.GetChallengeId() == "" {
		return skipped, nil
	}
	repoID := repo.GetMetadata().GetId()
	ctx = withForgeReadScope(ctx, forgeReadKindPullRequestSearch, true, credentialSource(repo.GetSecretSourceId()))
	now := r.clock()
	cached := func() ([]*pb.RepositoryPullRequestCandidate, bool) {
		r.mu.Lock()
		entry, ok := r.prSearch[repoID]
		r.mu.Unlock()
		if ok && entry.forgeID == read.ID && now.Sub(entry.at) < pullRequestSearchCacheTTL {
			return entry.candidates, true
		}
		return nil, false
	}
	// A verification request bypasses the cache, except during a search
	// backoff: then no search is made and the cached candidates are sent.
	if _, searchBlocked := r.limits.blocked(rateLimitClassSearch); !fresh || searchBlocked {
		if candidates, ok := cached(); ok {
			return done, candidates
		}
	}
	candidates, err := r.findCandidates(ctx, repo.GetChallengeId(), read, token)
	if err != nil {
		if !countedByRequest(err, false) && r.limits.classifyReadFailure(err, token) == forgeReadFailureInvalidResponse {
			r.limits.readFailed(ctx, forgeReadKindPullRequestSearch, forgeReadFailureInvalidResponse)
		}
		if _, searchBlocked := r.limits.blocked(rateLimitClassSearch); searchBlocked {
			if candidates, ok := cached(); ok {
				return done, candidates
			}
		}
		slog.InfoContext(ctx, "Repository verification: pull request search skipped",
			"name", repo.GetName(),
			"repository_id", repoID,
			"error", err)
		return skipped, nil
	}
	r.mu.Lock()
	r.prSearch[repoID] = pullRequestSearchEntry{at: now, forgeID: read.ID, candidates: candidates}
	r.mu.Unlock()
	return done, candidates
}

// findCandidates runs steps 1 to 4 of the pull request search. Every read
// after the search addresses the repository by its forge repository ID, and a
// result in another repository, a closed pull request, and one that does not
// add or change the registration file are dropped.
func (r *RepositoryReconciler) findCandidates(ctx context.Context, challengeID string, read forgeRepository, token string) ([]*pb.RepositoryPullRequestCandidate, error) {
	numbers, err := r.forge.SearchPullRequests(ctx, challengeID, read.FullName, token)
	if err != nil {
		return nil, err
	}
	if len(numbers) > maxPullRequestResults {
		numbers = numbers[:maxPullRequestResults]
	}
	candidates := []*pb.RepositoryPullRequestCandidate{}
	for _, number := range numbers {
		pr, found, err := r.forge.PullRequest(ctx, read.ID, number, token)
		if err != nil {
			return nil, err
		}
		if !found || pr.State != "open" || pr.BaseRepoID != read.ID || pr.Number != number || !commitSHAPattern.MatchString(pr.HeadSHA) {
			continue
		}
		files, err := r.forge.PullRequestFiles(ctx, read.ID, number, token)
		if err != nil {
			return nil, err
		}
		if !changesRegistrationFile(files) {
			continue
		}
		file, err := r.forge.RegistrationFile(ctx, read.ID, pr.HeadSHA, token, true)
		if errors.Is(err, errRegistrationFileTooLarge) || (err == nil && file == nil) {
			continue
		}
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, &pb.RepositoryPullRequestCandidate{
			Number:           pr.Number,
			Title:            pr.Title,
			Author:           pr.Author,
			HeadCommitSha:    pr.HeadSHA,
			RegistrationFile: file,
		})
	}
	return candidates, nil
}

// changesRegistrationFile reports whether the changed files of a pull request
// add, change, or rename to `.hypershell/registration.yaml`.
func changesRegistrationFile(files []forgePullRequestFile) bool {
	for _, f := range files {
		if f.Filename != registrationFilePath {
			continue
		}
		switch f.Status {
		case "added", "modified", "changed", "renamed":
			return true
		}
	}
	return false
}

func (r *RepositoryReconciler) clock() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// readVerifiedCommit reads the `.hypershell` root of the forge default
// branch at a verified commit by forge repository ID (CTRL-CORE-06, step 2).
func (r *RepositoryReconciler) readVerifiedCommit(ctx context.Context, forgeID, commit, token string) (filesys.FileSystem, string, error) {
	if r.forge == nil {
		return nil, "", errors.New("the reconciler has no forge reader for an import at a verified commit")
	}
	if forgeID == "" || !commitSHAPattern.MatchString(commit) {
		return nil, "", fmt.Errorf("no verified commit to import (forge repository id %q, commit %q)", forgeID, commit)
	}
	return r.forge.SubtreeAt(ctx, forgeID, commit, token)
}
