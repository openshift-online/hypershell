package repoverify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ForgeOutcome is the row of the "Result by mode" table of PLAT-DATA-37 that a
// forge response selects.
type ForgeOutcome int

const (
	// ForgeUnavailable is any other response: a rate limit, a 5xx, a timeout,
	// or a body without the required fields.
	ForgeUnavailable ForgeOutcome = iota
	// ForgeNotPublic is a 404 or 451, or a 200 that is not a public repository.
	ForgeNotPublic
	// ForgeNotCanonical is a public 200 whose full_name is not the requested path.
	ForgeNotCanonical
	// ForgePublic is a public 200 at the requested path with every field.
	ForgePublic
)

// ForgeIdentity is the recorded forge identity and metadata (PLAT-DATA-37).
type ForgeIdentity struct {
	RepositoryID  string
	OwnerID       string
	FullName      string
	DefaultBranch string
}

// ForgeResult is the outcome of the public check, with the identity when the
// response was public and had every field (also for ForgeNotCanonical).
// FullName is the full_name of a public response, also when Identity is nil.
type ForgeResult struct {
	Outcome  ForgeOutcome
	Identity *ForgeIdentity
	FullName string
}

// ForgeClient reads the public metadata of a repository.
type ForgeClient interface {
	// PublicCheck reads the repository at path ("owner/name") and classifies
	// the response.
	PublicCheck(ctx context.Context, path string) ForgeResult
}

// forgeTimeout is the longest wait for a forge response (PLAT-DATA-37).
const forgeTimeout = 10 * time.Second

// GitHubClient is the GitHub ForgeClient. It reads the API base and the token
// file from Current at each request, and the token file at each request, so a
// rotated token takes effect.
type GitHubClient struct {
	HTTP *http.Client
}

// NewGitHubClient returns a client that follows redirects and waits at most
// 10 seconds for a response.
func NewGitHubClient() *GitHubClient {
	return &GitHubClient{HTTP: &http.Client{Timeout: forgeTimeout}}
}

type githubRepository struct {
	ID            *int64  `json:"id"`
	FullName      *string `json:"full_name"`
	Private       *bool   `json:"private"`
	Visibility    *string `json:"visibility"`
	DefaultBranch *string `json:"default_branch"`
	Owner         *struct {
		ID *int64 `json:"id"`
	} `json:"owner"`
}

// PublicCheck implements ForgeClient for GitHub: GET <api base>/repos/<path>.
func (c *GitHubClient) PublicCheck(ctx context.Context, path string) ForgeResult {
	// A GitHub repository path is exactly <owner>/<name>. Any other path names
	// no repository, and the request is not sent, so it can reach no other API
	// endpoint: the forge has no such public repository.
	if !githubRepositoryPath(path) {
		return ForgeResult{Outcome: ForgeNotPublic}
	}
	settings := Current()
	ctx, cancel := context.WithTimeout(ctx, forgeTimeout)
	defer cancel()
	owner, name, _ := strings.Cut(path, "/")
	endpoint, err := url.JoinPath(settings.GitHubAPIBase, "repos", owner, name)
	if err != nil {
		return ForgeResult{Outcome: ForgeUnavailable}
	}
	token := readToken(settings.GitHubTokenFile)
	resp, err := c.get(ctx, endpoint, token)
	if err != nil {
		slog.WarnContext(ctx, "forge public check failed", "error", err)
		return ForgeResult{Outcome: ForgeUnavailable}
	}
	if token != "" && CredentialRejected(resp) {
		// A rejected token does not change the result: the same request is
		// sent once more with no Authorization header (PLAT-DATA-37.13).
		_ = resp.Body.Close()
		warnTokenRejected(ctx, time.Now())
		resp, err = c.get(ctx, endpoint, "")
		if err != nil {
			slog.WarnContext(ctx, "forge public check failed", "error", err)
			return ForgeResult{Outcome: ForgeUnavailable}
		}
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusUnavailableForLegalReasons:
		return ForgeResult{Outcome: ForgeNotPublic}
	case http.StatusOK:
	default:
		return ForgeResult{Outcome: ForgeUnavailable}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ForgeResult{Outcome: ForgeUnavailable}
	}
	var repo githubRepository
	if err := json.Unmarshal(body, &repo); err != nil {
		return ForgeResult{Outcome: ForgeUnavailable}
	}
	return classifyGitHubRepository(path, repo)
}

// get sends one GET of the public check, with the token when it is not empty.
func (c *GitHubClient) get(ctx context.Context, endpoint, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return c.HTTP.Do(req)
}

// CredentialRejected reports whether a forge response rejects the credential
// of its request: a 401, or a 403 that is not a rate limit (neither a
// Retry-After header nor X-RateLimit-Remaining 0).
func CredentialRejected(resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return true
	case http.StatusForbidden:
		return resp.Header.Get("Retry-After") == "" && strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) != "0"
	}
	return false
}

// tokenRejectedWarnInterval is the shortest time between two warnings that the
// forge rejected the token (PLAT-DATA-37.13).
const tokenRejectedWarnInterval = 10 * time.Minute

var (
	tokenWarnMu   sync.Mutex
	tokenWarnedAt time.Time
)

// warnTokenRejected records that the forge rejected the token of
// HYPERSHELL_GITHUB_TOKEN_FILE, at most once each 10 minutes. The warning
// holds no token.
func warnTokenRejected(ctx context.Context, now time.Time) {
	tokenWarnMu.Lock()
	if !tokenWarnedAt.IsZero() && now.Sub(tokenWarnedAt) < tokenRejectedWarnInterval {
		tokenWarnMu.Unlock()
		return
	}
	tokenWarnedAt = now
	tokenWarnMu.Unlock()
	slog.WarnContext(ctx, "the forge rejected the GitHub token; the forge request is sent again anonymously", "setting", EnvGitHubToken)
}

// resetTokenWarningForTest forgets the time of the last warning.
func resetTokenWarningForTest() {
	tokenWarnMu.Lock()
	tokenWarnedAt = time.Time{}
	tokenWarnMu.Unlock()
}

// classifyGitHubRepository applies the rows of "Result by mode" (PLAT-DATA-37)
// to a 200 response body.
func classifyGitHubRepository(path string, repo githubRepository) ForgeResult {
	// The first row that holds applies: a 200 whose private is not false or
	// whose visibility is not public is not public, also when a field is absent.
	if repo.Private == nil || *repo.Private || repo.Visibility == nil || *repo.Visibility != "public" {
		return ForgeResult{Outcome: ForgeNotPublic}
	}
	var identity *ForgeIdentity
	if repo.ID != nil && repo.Owner != nil && repo.Owner.ID != nil && repo.FullName != nil && *repo.FullName != "" &&
		repo.DefaultBranch != nil && *repo.DefaultBranch != "" {
		identity = &ForgeIdentity{
			RepositoryID:  strconv.FormatInt(*repo.ID, 10),
			OwnerID:       strconv.FormatInt(*repo.Owner.ID, 10),
			FullName:      *repo.FullName,
			DefaultBranch: *repo.DefaultBranch,
		}
	}
	// The not-canonical row comes before the missing-fields row: a public 200
	// for another full_name is not canonical, and it carries the identity only
	// when the response has every field.
	if repo.FullName != nil && *repo.FullName != "" && !EqualFoldASCII(*repo.FullName, path) {
		return ForgeResult{Outcome: ForgeNotCanonical, Identity: identity, FullName: *repo.FullName}
	}
	if identity == nil {
		return ForgeResult{Outcome: ForgeUnavailable}
	}
	return ForgeResult{Outcome: ForgePublic, Identity: identity, FullName: identity.FullName}
}

// readToken reads the token file for one request. An unreadable file sends the
// request anonymously and records a warning that names the setting and holds
// no token (PLAT-DATA-37.10).
func readToken(path string) string {
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		slog.Warn("the GitHub token file cannot be read; the forge request is sent anonymously", "setting", EnvGitHubToken)
		return ""
	}
	return strings.TrimSpace(string(raw))
}

var (
	forgeMu     sync.RWMutex
	forgeClient ForgeClient = NewGitHubClient()
)

// Forge returns the forge client of the API server.
func Forge() ForgeClient {
	forgeMu.RLock()
	defer forgeMu.RUnlock()
	return forgeClient
}

// SetForgeForTest replaces the forge client and returns a function that
// restores the previous one.
func SetForgeForTest(c ForgeClient) func() {
	forgeMu.Lock()
	prev := forgeClient
	forgeClient = c
	forgeMu.Unlock()
	return func() {
		forgeMu.Lock()
		forgeClient = prev
		forgeMu.Unlock()
	}
}

// githubRepositoryPath reports whether path is <owner>/<name> with two
// non-empty segments that are not "." or "..".
func githubRepositoryPath(path string) bool {
	parts := strings.Split(path, "/")
	if len(parts) != 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	return true
}
