package reconciler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"sigs.k8s.io/kustomize/kyaml/filesys"
)

// Forge reads of the Repository verification pass (control-plane.spec.md
// CTRL-CORE-06, "Verification reads", "Pull request search", and "Forge rate
// limits"; data-model.spec.md PLAT-DATA-37 and PLAT-DATA-40). Every read at a
// verified commit, and every read of a Repository with a recorded forge
// identity, addresses the repository by its forge repository ID.

const (
	defaultGitHubAPIBase = "https://api.github.com"

	// registrationFilePath is the registration file of PLAT-DATA-39.
	registrationFilePath = ".hypershell/registration.yaml"
	// maxRegistrationFileBytes is the 64 KiB cap of a reported registration
	// file (PLAT-DATA-40, "Request").
	maxRegistrationFileBytes = 64 * 1024
	// maxForgeBody bounds every other forge response body.
	maxForgeBody = 64 << 20

	// rateLimitClassCore and rateLimitClassSearch are the GitHub rate-limit
	// classes the reads use, as the X-RateLimit-Resource header names them.
	rateLimitClassCore   = "core"
	rateLimitClassSearch = "search"

	// rateLimitInitialBackoff and rateLimitMaxBackoff bound the backoff of a
	// rate-limited response that gives no end time: 60 seconds, doubled for each
	// further rate-limited response of the class, at most 1 hour.
	rateLimitInitialBackoff = 60 * time.Second
	rateLimitMaxBackoff     = time.Hour

	// maxPullRequestResults is the number of search results whose pull request
	// is read (CTRL-CORE-06, "Pull request search", step 2).
	maxPullRequestResults = 5
	// maxETagEntries bounds the conditional-request cache.
	maxETagEntries = 1024
)

var (
	commitSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	forgeIDPattern   = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// errRegistrationFileTooLarge is returned for a registration file larger than
// 64 KiB, which cannot be reported (PLAT-DATA-40, "Request").
var errRegistrationFileTooLarge = errors.New("registration file is larger than 64 KiB")

// forgeError is a failed forge read. Status is the HTTP status, 0 when no
// response arrived (a transport error or a timeout). RateLimited marks a read
// refused by a rate limit, by the forge or by an active backoff of Class.
type forgeError struct {
	Status      int
	Class       string
	RateLimited bool
	Until       time.Time
	msg         string
	err         error
}

func (e *forgeError) Error() string {
	if e.RateLimited {
		return fmt.Sprintf("forge rate limit of class %q until %s: %s", e.Class, e.Until.UTC().Format(time.RFC3339), e.msg)
	}
	return e.msg
}

func (e *forgeError) Unwrap() error { return e.err }

// invalidForgeResponse is the error of a forge response that arrived with a
// success status but without the fields that the read needs: a failed read
// with the read_failure INVALID_RESPONSE (CTRL-CORE-06, "Failed reads").
func invalidForgeResponse(msg string, err error) error {
	if err != nil {
		msg = msg + ": " + err.Error()
	}
	return &forgeError{Status: http.StatusOK, msg: msg, err: err}
}

// forgeErrorStatus returns the HTTP status of a forge read error, or 0.
func forgeErrorStatus(err error) int {
	var fe *forgeError
	if errors.As(err, &fe) {
		return fe.Status
	}
	return 0
}

// forgeRateLimitClass returns the class of a rate-limited forge read error.
func forgeRateLimitClass(err error) (string, bool) {
	var fe *forgeError
	if errors.As(err, &fe) && fe.RateLimited {
		return fe.Class, true
	}
	return "", false
}

// isCoreRateLimited reports whether err is a read refused by the core class.
func isCoreRateLimited(err error) bool {
	class, ok := forgeRateLimitClass(err)
	return ok && class == rateLimitClassCore
}

// forgeResponse is one forge response the reads look at.
type forgeResponse struct {
	endpoint string
	status   int
	body     []byte
	etag     string
	// truncated reports that the body is longer than the read limit.
	truncated bool
}

func newForgeStatusError(resp *forgeResponse) error {
	snippet := strings.TrimSpace(string(resp.body))
	if len(snippet) > 256 {
		snippet = snippet[:256]
	}
	return &forgeError{Status: resp.status, msg: fmt.Sprintf("github API returned %d: %s", resp.status, snippet)}
}

// requestClass is the rate-limit class of a request before its response names
// one: the search API is `search`, every other read is `core`.
func requestClass(endpoint string) string {
	if u, err := url.Parse(endpoint); err == nil && strings.Contains(u.Path, "/search/") {
		return rateLimitClassSearch
	}
	return rateLimitClassCore
}

// request sends one GET with the rules of CTRL-CORE-06 "Rejected credential":
// when the forge rejects token (a 401, or a 403 that is not a rate limit) and
// the read scope of ctx allows it, the same read is sent once more with no
// Authorization header and its response is the result. It publishes one fact
// for each failed read: a rejected credential, a rate-limited response, a 5xx,
// or no response. The anonymous retry adds no second fact.
func (f *GitHubSubtreeFetcher) request(ctx context.Context, endpoint, accept, token, etag string, limit int64) (*forgeResponse, error) {
	scope := forgeReadScopeFrom(ctx)
	resp, err := f.send(ctx, endpoint, accept, token, etag, limit)
	if token != "" && resp != nil && rejectsCredential(resp.status) {
		f.limits.credentialRejected(ctx, token, scope)
		f.limits.readFailed(ctx, scope.kind, forgeReadFailureCredentialRejected)
		if !scope.allowAnonymous {
			return resp, nil
		}
		// The ETag was cached for a response to the credential; an anonymous
		// conditional read of the same endpoint returns the same content.
		return f.send(ctx, endpoint, accept, "", etag, limit)
	}
	if token != "" && (resp != nil || responded(err)) {
		f.limits.credentialAccepted(token)
	}
	if err != nil && countedByRequest(err, false) && !notSent(err) {
		f.limits.readFailed(ctx, scope.kind, classifyForgeError(err))
	}
	return resp, err
}

// responded reports whether err is a failed read that got a response.
func responded(err error) bool {
	var fe *forgeError
	return errors.As(err, &fe) && fe.Status != 0
}

// notSent reports whether err is a read that a backoff stopped before it was
// sent.
func notSent(err error) bool {
	var fe *forgeError
	return errors.As(err, &fe) && fe.RateLimited && fe.Status == 0
}

// send sends one GET. It sends no request of a class in backoff, sends
// If-None-Match when etag is set, and starts a backoff when the response is
// rate limited. A transport failure and a rate limit are a *forgeError; any
// other response, 304 and 404 included, is returned for the caller to judge.
// The body is read up to limit bytes; a longer body sets truncated.
func (f *GitHubSubtreeFetcher) send(ctx context.Context, endpoint, accept, token, etag string, limit int64) (*forgeResponse, error) {
	class := requestClass(endpoint)
	if until, blocked := f.limits.blocked(class); blocked {
		return nil, &forgeError{Class: class, RateLimited: true, Until: until, msg: "no request sent during the backoff"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		// The error names the endpoint and never the credential.
		return nil, &forgeError{msg: fmt.Sprintf("request %s: %v", endpoint, err), err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if limited, rlClass, until := f.limits.observe(ctx, class, resp); limited {
		return nil, &forgeError{Status: resp.StatusCode, Class: rlClass, RateLimited: true, Until: until,
			msg: fmt.Sprintf("github API returned %d for %s", resp.StatusCode, endpoint)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, &forgeError{Status: resp.StatusCode, msg: fmt.Sprintf("read response of %s: %v", endpoint, err), err: err}
	}
	out := &forgeResponse{endpoint: endpoint, status: resp.StatusCode, etag: resp.Header.Get("ETag")}
	if int64(len(body)) > limit {
		out.truncated = true
		body = body[:limit]
	}
	out.body = body
	if resp.StatusCode >= 500 {
		return nil, newForgeStatusError(out)
	}
	return out, nil
}

// ForgeRateLimits keeps one backoff for each rate-limit class of the forge
// (control-plane.spec.md CTRL-CORE-06, "Forge rate limits"). It is shared by
// every forge reader of the control plane. A nil *ForgeRateLimits applies no
// backoff.
type ForgeRateLimits struct {
	mu      sync.Mutex
	now     func() time.Time
	classes map[string]*rateLimitBackoff

	// health is the rejected-credential state and the observer of failed
	// reads (CTRL-CORE-06, "Rejected credential" and "Forge read health").
	health forgeReadHealth
}

type rateLimitBackoff struct {
	until time.Time
	// strikes counts the consecutive rate-limited responses of the class; the
	// first response that is not rate limited resets it.
	strikes int
}

// NewForgeRateLimits builds the backoff state. now is the clock; nil uses
// time.Now.
func NewForgeRateLimits(now func() time.Time) *ForgeRateLimits {
	if now == nil {
		now = time.Now
	}
	return &ForgeRateLimits{now: now, classes: map[string]*rateLimitBackoff{}}
}

// blocked reports whether class is in a backoff, and its end time.
func (l *ForgeRateLimits) blocked(class string) (time.Time, bool) {
	if l == nil {
		return time.Time{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.classes[class]
	if b == nil || !l.now().Before(b.until) {
		return time.Time{}, false
	}
	return b.until, true
}

// observe records resp for the backoff of its class: the class that the
// X-RateLimit-Resource header names, else requestClass. A 403 or 429 with a
// Retry-After header or with X-RateLimit-Remaining 0 starts a backoff until the
// Retry-After time, else X-RateLimit-Reset, else 60 seconds doubled for each
// further rate-limited response, at most 1 hour. Any other response received
// after the backoff ended resets the doubling of its class; one received while
// the backoff is active was already in flight and changes nothing. It logs one line when a backoff starts, which names
// the class and the end time and contains no token.
func (l *ForgeRateLimits) observe(ctx context.Context, requestClass string, resp *http.Response) (bool, string, time.Time) {
	if l == nil {
		return false, "", time.Time{}
	}
	class := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-RateLimit-Resource")))
	if class == "" {
		class = requestClass
	}
	retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
	limited := (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) &&
		(retryAfter != "" || strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0")

	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.classes[class]
	if !limited {
		// A response that arrives while the backoff is active was sent before
		// it started; it neither ends the backoff nor resets the doubling.
		if b != nil && !now.Before(b.until) {
			delete(l.classes, class)
		}
		return false, class, time.Time{}
	}
	if b == nil {
		b = &rateLimitBackoff{}
		l.classes[class] = b
	}
	b.strikes++
	until, ok := retryAfterTime(retryAfter, now)
	if !ok {
		until, ok = resetTime(resp.Header.Get("X-RateLimit-Reset"), now)
	}
	if !ok {
		delay := rateLimitInitialBackoff
		for i := 1; i < b.strikes && delay < rateLimitMaxBackoff; i++ {
			delay *= 2
		}
		if delay > rateLimitMaxBackoff {
			delay = rateLimitMaxBackoff
		}
		until = now.Add(delay)
	}
	b.until = until
	slog.WarnContext(ctx, "Forge rate limit: backoff started",
		"class", class,
		"until", until.UTC().Format(time.RFC3339))
	return true, class, until
}

// retryAfterTime parses a Retry-After header: delay seconds or an HTTP date. A
// time that is not after now gives no end time.
func retryAfterTime(v string, now time.Time) (time.Time, bool) {
	if v == "" {
		return time.Time{}, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs <= 0 {
			return time.Time{}, false
		}
		return now.Add(time.Duration(secs) * time.Second), true
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t, true
	}
	return time.Time{}, false
}

// resetTime parses X-RateLimit-Reset, the end of the window in UTC epoch
// seconds. A time that is not after now gives no end time.
func resetTime(v string, now time.Time) (time.Time, bool) {
	secs, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	t := time.Unix(secs, 0)
	if !t.After(now) {
		return time.Time{}, false
	}
	return t, true
}

// forgeRepository is the read of a repository by ID or by path.
type forgeRepository struct {
	// Public reports that the forge serves the repository to anonymous
	// readers: `private` false and `visibility` "public" (PLAT-DATA-37).
	Public        bool
	ID            string
	OwnerID       string
	FullName      string
	DefaultBranch string
}

// forgePullRequest is the read of one pull request (CTRL-CORE-06, "Pull
// request search", step 2).
type forgePullRequest struct {
	Number     int64
	State      string
	Title      string
	Author     string
	HeadSHA    string
	BaseRepoID string
}

// forgePullRequestFile is one changed file of a pull request.
type forgePullRequestFile struct {
	Filename string
	Status   string
}

// RepositoryForge reads what the verification pass reports and the content it
// imports at a verified commit. *GitHubForge is the production reader.
type RepositoryForge interface {
	// RepositoryByID reads the repository by its forge repository ID.
	RepositoryByID(ctx context.Context, forgeID, token string) (forgeRepository, error)
	// RepositoryByPath reads the repository by the owner and name of its url,
	// only for a registration with no recorded forge identity.
	RepositoryByPath(ctx context.Context, owner, name, token string) (forgeRepository, error)
	// BranchCommit resolves branch of the repository forgeID to one commit SHA.
	BranchCommit(ctx context.Context, forgeID, branch, token string) (string, error)
	// RegistrationFile reads `.hypershell/registration.yaml` at sha: nil with
	// no error when the file does not exist there, and
	// errRegistrationFileTooLarge above 64 KiB. conditional sends the read as
	// a conditional request and reuses the cached body on 304.
	RegistrationFile(ctx context.Context, forgeID, sha, token string, conditional bool) ([]byte, error)
	// SubtreeAt reads the `.hypershell` root at sha into an in-memory
	// filesystem and returns it with the kustomize root path.
	SubtreeAt(ctx context.Context, forgeID, sha, token string) (filesys.FileSystem, string, error)
	// SearchPullRequests returns the numbers of the open pull requests that
	// mention challengeID in the repository fullName, the first page only.
	SearchPullRequests(ctx context.Context, challengeID, fullName, token string) ([]int64, error)
	// PullRequest reads pull request number of the repository forgeID; found
	// is false when the forge does not return 200.
	PullRequest(ctx context.Context, forgeID string, number int64, token string) (pr forgePullRequest, found bool, err error)
	// PullRequestFiles reads the first page of the changed files of a pull
	// request of the repository forgeID.
	PullRequestFiles(ctx context.Context, forgeID string, number int64, token string) ([]forgePullRequestFile, error)
}

// GitHubForge is the GitHub RepositoryForge. It shares the HTTP client, the API
// base, and the rate-limit backoff of a GitHubSubtreeFetcher.
type GitHubForge struct {
	gh *GitHubSubtreeFetcher

	mu    sync.Mutex
	etags map[string]etagEntry
}

type etagEntry struct {
	etag   string
	status int
	body   []byte
}

// NewGitHubForge builds the forge reader against apiBase (default
// https://api.github.com) with the shared backoff limits. A nil client uses a
// bounded-timeout http.Client.
func NewGitHubForge(client httpDoer, apiBase string, limits *ForgeRateLimits) *GitHubForge {
	return &GitHubForge{
		gh:    NewGitHubSubtreeFetcher(client, apiBase).WithRateLimits(limits),
		etags: map[string]etagEntry{},
	}
}

// githubRepositoryResponse is the subset of the GitHub repository API response
// that the verification pass reads.
type githubRepositoryResponse struct {
	ID    json.Number `json:"id"`
	Owner struct {
		ID json.Number `json:"id"`
	} `json:"owner"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Private       *bool  `json:"private"`
	Visibility    string `json:"visibility"`
}

// RepositoryByID reads `GET /repositories/{id}`.
func (g *GitHubForge) RepositoryByID(ctx context.Context, forgeID, token string) (forgeRepository, error) {
	if !forgeIDPattern.MatchString(forgeID) {
		return forgeRepository{}, fmt.Errorf("invalid forge repository id %q", forgeID)
	}
	return g.readRepository(ctx, fmt.Sprintf("%s/repositories/%s", g.gh.apiBase, forgeID), token)
}

// RepositoryByPath reads `GET /repos/{owner}/{name}`.
func (g *GitHubForge) RepositoryByPath(ctx context.Context, owner, name, token string) (forgeRepository, error) {
	return g.readRepository(ctx, fmt.Sprintf("%s/repos/%s/%s", g.gh.apiBase, url.PathEscape(owner), url.PathEscape(name)), token)
}

// readRepository reads a repository. A response other than 200 is a
// *forgeError carrying the status, so the caller maps 404 and 451. A 200 that
// lacks a field of a public repository is an error: the forge could not be
// read (PLAT-DATA-37, "Any other response").
func (g *GitHubForge) readRepository(ctx context.Context, endpoint, token string) (forgeRepository, error) {
	body, err := g.gh.doGet(ctx, endpoint, "application/vnd.github+json", token)
	if err != nil {
		return forgeRepository{}, err
	}
	var raw githubRepositoryResponse
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return forgeRepository{}, fmt.Errorf("decode repository: %w", err)
	}
	out := forgeRepository{
		Public:        raw.Private != nil && !*raw.Private && raw.Visibility == "public",
		ID:            raw.ID.String(),
		OwnerID:       raw.Owner.ID.String(),
		FullName:      raw.FullName,
		DefaultBranch: raw.DefaultBranch,
	}
	if !out.Public {
		return out, nil
	}
	if !forgeIDPattern.MatchString(out.ID) || !forgeIDPattern.MatchString(out.OwnerID) ||
		!strings.Contains(out.FullName, "/") || strings.TrimSpace(out.DefaultBranch) == "" {
		return forgeRepository{}, fmt.Errorf("the forge repository response lacks the id, owner.id, full_name, or default_branch")
	}
	return out, nil
}

// BranchCommit reads `GET /repositories/{id}/commits/{branch}` with the `.sha`
// media type, which returns only the commit SHA.
func (g *GitHubForge) BranchCommit(ctx context.Context, forgeID, branch, token string) (string, error) {
	endpoint := fmt.Sprintf("%s/repositories/%s/commits/%s", g.gh.apiBase, forgeID, url.PathEscape(branch))
	body, err := g.gh.doGet(ctx, endpoint, "application/vnd.github.sha", token)
	if err != nil {
		return "", fmt.Errorf("resolve the default branch %q of repository %s: %w", branch, forgeID, err)
	}
	sha := strings.TrimSpace(string(body))
	if !commitSHAPattern.MatchString(sha) {
		return "", fmt.Errorf("the forge returned no commit SHA for the default branch %q of repository %s", branch, forgeID)
	}
	return sha, nil
}

// RegistrationFile reads `GET /repositories/{id}/contents/.hypershell/registration.yaml?ref={sha}`
// with the raw media type, at most 64 KiB.
func (g *GitHubForge) RegistrationFile(ctx context.Context, forgeID, sha, token string, conditional bool) ([]byte, error) {
	endpoint := fmt.Sprintf("%s/repositories/%s/contents/%s?ref=%s", g.gh.apiBase, forgeID, registrationFilePath, url.QueryEscape(sha))
	resp, err := g.get(ctx, endpoint, "application/vnd.github.raw+json", token, maxRegistrationFileBytes, conditional)
	if err != nil {
		return nil, fmt.Errorf("read %s at %s: %w", registrationFilePath, sha, err)
	}
	switch resp.status {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, nil
	default:
		return nil, fmt.Errorf("read %s at %s: %w", registrationFilePath, sha, newForgeStatusError(resp))
	}
	if resp.truncated {
		return nil, errRegistrationFileTooLarge
	}
	// A present but empty file is reported as present.
	return append([]byte{}, resp.body...), nil
}

// SubtreeAt reads the `.hypershell` root at sha by repository ID through
// `/repositories/{id}/git/trees/{sha}` and `/repositories/{id}/git/blobs/{sha}`.
func (g *GitHubForge) SubtreeAt(ctx context.Context, forgeID, sha, token string) (filesys.FileSystem, string, error) {
	if !forgeIDPattern.MatchString(forgeID) {
		return nil, "", fmt.Errorf("invalid forge repository id %q", forgeID)
	}
	return g.gh.readSubtree(ctx, "/repositories/"+forgeID, "repository "+forgeID, sha, defaultImportPath, token)
}

// SearchPullRequests reads `GET /search/issues?q="<challenge_id>" is:pr is:open repo:<full_name>`,
// the first page, at most 10 results.
func (g *GitHubForge) SearchPullRequests(ctx context.Context, challengeID, fullName, token string) ([]int64, error) {
	q := fmt.Sprintf("%q is:pr is:open repo:%s", challengeID, fullName)
	endpoint := fmt.Sprintf("%s/search/issues?q=%s&per_page=10", g.gh.apiBase, url.QueryEscape(q))
	body, err := g.gh.doGet(ctx, endpoint, "application/vnd.github+json", token)
	if err != nil {
		return nil, fmt.Errorf("search pull requests: %w", err)
	}
	var out struct {
		Items []struct {
			Number      int64           `json:"number"`
			PullRequest json.RawMessage `json:"pull_request"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode pull request search: %w", err)
	}
	var numbers []int64
	for _, item := range out.Items {
		if item.Number > 0 && len(item.PullRequest) > 0 && string(item.PullRequest) != "null" {
			numbers = append(numbers, item.Number)
		}
	}
	return numbers, nil
}

// PullRequest reads `GET /repositories/{id}/pulls/{number}` as a conditional
// request.
func (g *GitHubForge) PullRequest(ctx context.Context, forgeID string, number int64, token string) (forgePullRequest, bool, error) {
	endpoint := fmt.Sprintf("%s/repositories/%s/pulls/%d", g.gh.apiBase, forgeID, number)
	resp, err := g.get(ctx, endpoint, "application/vnd.github+json", token, maxForgeBody, true)
	if err != nil {
		return forgePullRequest{}, false, fmt.Errorf("read pull request %d: %w", number, err)
	}
	if resp.status != http.StatusOK {
		return forgePullRequest{}, false, nil
	}
	var raw struct {
		Number int64  `json:"number"`
		State  string `json:"state"`
		Title  string `json:"title"`
		User   struct {
			Login string `json:"login"`
		} `json:"user"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Repo struct {
				ID json.Number `json:"id"`
			} `json:"repo"`
		} `json:"base"`
	}
	dec := json.NewDecoder(strings.NewReader(string(resp.body)))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return forgePullRequest{}, false, fmt.Errorf("decode pull request %d: %w", number, err)
	}
	return forgePullRequest{
		Number: raw.Number, State: raw.State, Title: raw.Title, Author: raw.User.Login,
		HeadSHA: raw.Head.SHA, BaseRepoID: raw.Base.Repo.ID.String(),
	}, true, nil
}

// PullRequestFiles reads the first page of
// `GET /repositories/{id}/pulls/{number}/files` as a conditional request.
func (g *GitHubForge) PullRequestFiles(ctx context.Context, forgeID string, number int64, token string) ([]forgePullRequestFile, error) {
	endpoint := fmt.Sprintf("%s/repositories/%s/pulls/%d/files?per_page=100", g.gh.apiBase, forgeID, number)
	resp, err := g.get(ctx, endpoint, "application/vnd.github+json", token, maxForgeBody, true)
	if err != nil {
		return nil, fmt.Errorf("read the files of pull request %d: %w", number, err)
	}
	if resp.status != http.StatusOK {
		return nil, fmt.Errorf("read the files of pull request %d: %w", number, newForgeStatusError(resp))
	}
	var raw []struct {
		Filename string `json:"filename"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(resp.body, &raw); err != nil {
		return nil, fmt.Errorf("decode the files of pull request %d: %w", number, err)
	}
	out := make([]forgePullRequestFile, 0, len(raw))
	for _, f := range raw {
		out = append(out, forgePullRequestFile{Filename: f.Filename, Status: f.Status})
	}
	return out, nil
}

// get sends one read. When conditional is set it sends If-None-Match with the
// ETag of the last response of endpoint and returns the cached response on
// 304 Not Modified (CTRL-CORE-06, "Pull request search").
func (g *GitHubForge) get(ctx context.Context, endpoint, accept, token string, limit int64, conditional bool) (*forgeResponse, error) {
	var cached etagEntry
	var hasCached bool
	if conditional {
		g.mu.Lock()
		cached, hasCached = g.etags[endpoint]
		g.mu.Unlock()
	}
	etag := ""
	if hasCached {
		etag = cached.etag
	}
	resp, err := g.gh.request(ctx, endpoint, accept, token, etag, limit)
	if err != nil {
		return nil, err
	}
	if resp.status == http.StatusNotModified && hasCached {
		return &forgeResponse{endpoint: endpoint, status: cached.status, body: cached.body, etag: cached.etag,
			truncated: int64(len(cached.body)) > limit}, nil
	}
	if conditional && resp.etag != "" && !resp.truncated && (resp.status == http.StatusOK || resp.status == http.StatusNotFound) {
		g.mu.Lock()
		if len(g.etags) >= maxETagEntries {
			g.etags = map[string]etagEntry{}
		}
		g.etags[endpoint] = etagEntry{etag: resp.etag, status: resp.status, body: resp.body}
		g.mu.Unlock()
	}
	return resp, nil
}
