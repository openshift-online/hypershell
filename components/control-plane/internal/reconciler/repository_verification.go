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
	// postponed is true when a core rate limit stopped the read; the pass is
	// postponed and sends no report.
	postponed bool
}

// verify makes the verification read of repo and reports it. A forge read that
// fails sends no report and changes no verification state (CTRL-CORE-06.18).
// A refusal of the report by the API server with Unavailable or
// FailedPrecondition is logged and leaves reported false.
func (r *RepositoryReconciler) verify(ctx context.Context, repo *pb.Repository, token string, opts passOptions) (verificationResult, error) {
	repoID := repo.GetMetadata().GetId()
	req, read, err := r.readObservation(ctx, repo, token)
	if err != nil {
		if isCoreRateLimited(err) {
			return verificationResult{postponed: true}, nil
		}
		slog.WarnContext(ctx, "Repository verification: the forge could not be read, no report sent",
			"name", repo.GetName(),
			"repository_id", repoID,
			"error", err)
		return verificationResult{}, nil
	}
	req.PullRequestSearch, req.PullRequestCandidates = r.searchPullRequests(ctx, repo, req, read, token, opts.freshSearch)

	resp, err := r.repos.ReportRepositoryObservation(withOwnership(ctx, repoID), req)
	if err != nil {
		switch status.Code(err) {
		case codes.Unavailable, codes.FailedPrecondition:
			slog.InfoContext(ctx, "Repository verification: the API server refused the report",
				"name", repo.GetName(),
				"repository_id", repoID,
				"code", status.Code(err).String(),
				"error", err)
			return verificationResult{}, nil
		}
		return verificationResult{}, fmt.Errorf("report repository observation: %w", err)
	}
	out := verificationResult{reported: true, repo: resp.GetRepository(), commit: req.GetCommitSha(),
		forgeID: req.GetForgeRepositoryId(), forgeBranch: req.GetForgeDefaultBranch()}
	if out.repo == nil {
		return verificationResult{}, fmt.Errorf("report repository observation: the response carries no Repository")
	}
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

// readObservation reads the repository by its forge repository ID (by the path
// of its url while it has no recorded forge identity), resolves the forge
// default branch to one commit, and reads the registration file at that commit
// (PLAT-DATA-40, "What the control plane reads"). It returns the report without
// the pull request fields, and the repository read. An error means that the
// forge could not be read and no report is sent.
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
		return nil, forgeRepository{}, err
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
		return nil, forgeRepository{}, err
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
		return nil, forgeRepository{}, err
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
