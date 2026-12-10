// Package forgeid resolves the immutable forge IDs of a CI subject matcher
// (PLAT-DATA-25 "Immutable forge identity"). A repository, group, or
// organization name is not a stable identity, so the API server records the
// IDs that the forge reports for the named repository or project, and claim
// matching requires them.
//
// The lookup reads repository metadata only, never repository content. It
// never follows a redirect: a renamed repository or project is not found
// under its old name. The GitHub token is never logged or returned
// (PLAT-PSA-03).
package forgeid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

const (
	// EnvGitHubAPIURL names the GitHub REST API base URL setting.
	EnvGitHubAPIURL = "HYPERSHELL_FORGE_GITHUB_API_URL"
	// EnvGitHubTokenFile names the read-only GitHub token file setting.
	EnvGitHubTokenFile = "HYPERSHELL_FORGE_GITHUB_TOKEN_FILE"
	// DefaultGitHubAPIURL is the GitHub REST API base URL when the setting is unset.
	DefaultGitHubAPIURL = "https://api.github.com"

	// maxResponseBytes bounds a forge response body.
	maxResponseBytes = 1 << 20
	defaultTimeout   = 10 * time.Second
)

// ErrNotFound is wrapped by every error of a lookup that the forge refused:
// the repository or project does not exist, the forge answered with a
// redirect, or the forge reported another name. A write that gets it is
// rejected with 400 Bad Request or InvalidArgument.
var ErrNotFound = errors.New("not found on the forge")

// ErrUnavailable is wrapped by every error of a lookup that could not
// complete: the forge could not be reached, rate-limited the request, or
// returned a server error. A write that gets it is rejected with 503 Service
// Unavailable or Unavailable.
var ErrUnavailable = errors.New("forge unavailable")

// ErrRateLimited is matched by an UnavailableError of a lookup that the
// forge rate-limited. The backfill stops its run on it.
var ErrRateLimited = errors.New("forge rate limit")

// GitHubTokenHint names the setting that lets private GitHub repositories
// resolve. It is added to a GitHub not-found error of an anonymous lookup.
const GitHubTokenHint = "a private GitHub repository resolves only when HYPERSHELL_FORGE_GITHUB_TOKEN_FILE is set"

// GitLabPrivateHint is added to a GitLab not-found error: GitLab lookups are
// anonymous.
const GitLabPrivateHint = "GitLab lookups are anonymous, so a private GitLab project does not resolve"

// NotFoundError reports a refused lookup. Key is the subject key that names
// the repository or project ("subject.repository" or "subject.project_path").
type NotFoundError struct {
	Key    string
	Value  string
	Detail string
}

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("%s %q: %s", e.Key, e.Value, e.Detail)
}

// Unwrap makes errors.Is(err, ErrNotFound) true.
func (e *NotFoundError) Unwrap() error { return ErrNotFound }

// UnavailableError reports a lookup that could not complete. Detail never
// carries the token.
type UnavailableError struct {
	Key    string
	Detail string
	// RateLimited is true when the forge rate-limited the lookup.
	RateLimited bool
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("the forge could not resolve %s: %s", e.Key, e.Detail)
}

// Unwrap makes errors.Is(err, ErrUnavailable) true.
func (e *UnavailableError) Unwrap() error { return ErrUnavailable }

// Is makes errors.Is(err, ErrRateLimited) true for a rate-limited lookup.
func (e *UnavailableError) Is(target error) bool { return target == ErrRateLimited && e.RateLimited }

// Resolver resolves the immutable forge IDs of a subject matcher. forge is
// the CIProvider forge and issuer the CIProvider issuer URL.
type Resolver interface {
	Resolve(ctx context.Context, forge, issuer string, s cisubject.Subject) (cisubject.IDs, error)
}

// Settings are the forge lookup settings of the API server.
type Settings struct {
	// GitHubAPIURL is the GitHub REST API base URL, without a trailing slash.
	GitHubAPIURL string
	// GitHubTokenFile is the path of the GitHub token, or empty for an
	// anonymous lookup.
	GitHubTokenFile string
}

// SettingsFromEnv reads and checks the settings with getenv. A non-https
// API URL, or a token file that is missing or empty, is an error that names
// the setting; the API server fails to start on it.
func SettingsFromEnv(getenv func(string) string) (Settings, error) {
	s := Settings{GitHubAPIURL: DefaultGitHubAPIURL}
	if v := strings.TrimSpace(getenv(EnvGitHubAPIURL)); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return Settings{}, fmt.Errorf("%s must be an https URL", EnvGitHubAPIURL)
		}
		s.GitHubAPIURL = strings.TrimRight(v, "/")
	}
	if path := strings.TrimSpace(getenv(EnvGitHubTokenFile)); path != "" {
		if _, err := readToken(path); err != nil {
			return Settings{}, fmt.Errorf("%s: %w", EnvGitHubTokenFile, err)
		}
		s.GitHubTokenFile = path
	}
	return s, nil
}

// readToken reads the token file. The error never carries the content.
func readToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("the token file does not exist")
		}
		return "", errors.New("the token file cannot be read")
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", errors.New("the token file is empty")
	}
	return token, nil
}

// HTTPResolver resolves IDs over the GitHub and GitLab REST APIs.
type HTTPResolver struct {
	settings Settings
	client   *http.Client
}

var _ Resolver = (*HTTPResolver)(nil)

// New returns a resolver with the settings. client may be nil for a default
// client; its redirect policy is replaced so that no redirect is followed.
func New(settings Settings, client *http.Client) *HTTPResolver {
	c := &http.Client{Timeout: defaultTimeout}
	if client != nil {
		copied := *client
		c = &copied
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if settings.GitHubAPIURL == "" {
		settings.GitHubAPIURL = DefaultGitHubAPIURL
	}
	return &HTTPResolver{settings: settings, client: c}
}

// NewFromEnv reads the settings from the process environment and returns a
// resolver. The error names the setting at fault.
func NewFromEnv() (*HTTPResolver, error) {
	settings, err := SettingsFromEnv(os.Getenv)
	if err != nil {
		return nil, err
	}
	return New(settings, nil), nil
}

// Resolve returns the IDs for the subject. A forgejo matcher records no IDs
// and makes no call.
func (r *HTTPResolver) Resolve(ctx context.Context, forge, issuer string, s cisubject.Subject) (cisubject.IDs, error) {
	switch strings.ToLower(forge) {
	case cisubject.ForgeGitHub:
		return r.resolveGitHub(ctx, s)
	case cisubject.ForgeGitLab:
		return r.resolveGitLab(ctx, issuer, s)
	default:
		return cisubject.IDs{}, nil
	}
}

const (
	keyRepository  = "subject.repository"
	keyProjectPath = "subject.project_path"
)

func (r *HTTPResolver) resolveGitHub(ctx context.Context, s cisubject.Subject) (cisubject.IDs, error) {
	if s.Repository == nil || strings.TrimSpace(*s.Repository) == "" {
		return cisubject.IDs{}, &NotFoundError{Key: keyRepository, Detail: "is required"}
	}
	repo := *s.Repository
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return cisubject.IDs{}, &NotFoundError{Key: keyRepository, Value: repo, Detail: "must be owner/name"}
	}
	token := ""
	if r.settings.GitHubTokenFile != "" {
		t, err := readToken(r.settings.GitHubTokenFile)
		if err != nil {
			return cisubject.IDs{}, &UnavailableError{Key: keyRepository, Detail: "the GitHub token is not available"}
		}
		token = t
	}
	endpoint := r.settings.GitHubAPIURL + "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
	var body struct {
		ID       json.Number `json:"id"`
		FullName string      `json:"full_name"`
		Owner    struct {
			ID json.Number `json:"id"`
		} `json:"owner"`
	}
	if err := r.get(ctx, endpoint, token, keyRepository, repo, &body); err != nil {
		return cisubject.IDs{}, err
	}
	if !strings.EqualFold(body.FullName, repo) {
		return cisubject.IDs{}, &NotFoundError{Key: keyRepository, Value: repo, Detail: "the forge reports another repository name"}
	}
	id, ok1 := decimal(body.ID)
	ownerID, ok2 := decimal(body.Owner.ID)
	if !ok1 || !ok2 {
		return cisubject.IDs{}, &UnavailableError{Key: keyRepository, Detail: "the forge response has no valid IDs"}
	}
	return cisubject.IDs{RepositoryID: id, RepositoryOwnerID: ownerID}, nil
}

func (r *HTTPResolver) resolveGitLab(ctx context.Context, issuer string, s cisubject.Subject) (cisubject.IDs, error) {
	if s.ProjectPath == nil || strings.TrimSpace(*s.ProjectPath) == "" {
		return cisubject.IDs{}, &NotFoundError{Key: keyProjectPath, Detail: "is required"}
	}
	path := *s.ProjectPath
	base := strings.TrimRight(strings.TrimSpace(issuer), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return cisubject.IDs{}, &UnavailableError{Key: keyProjectPath, Detail: "the CI provider issuer is not a URL"}
	}
	endpoint := base + "/api/v4/projects/" + url.PathEscape(path)
	var body struct {
		ID                json.Number `json:"id"`
		PathWithNamespace string      `json:"path_with_namespace"`
		Namespace         struct {
			ID json.Number `json:"id"`
		} `json:"namespace"`
	}
	if err := r.get(ctx, endpoint, "", keyProjectPath, path, &body); err != nil {
		return cisubject.IDs{}, err
	}
	if !strings.EqualFold(body.PathWithNamespace, path) {
		return cisubject.IDs{}, &NotFoundError{Key: keyProjectPath, Value: path, Detail: "the forge reports another project path"}
	}
	id, ok1 := decimal(body.ID)
	nsID, ok2 := decimal(body.Namespace.ID)
	if !ok1 || !ok2 {
		return cisubject.IDs{}, &UnavailableError{Key: keyProjectPath, Detail: "the forge response has no valid IDs"}
	}
	return cisubject.IDs{ProjectID: id, NamespaceID: nsID}, nil
}

// get reads endpoint into out and classifies the outcome.
func (r *HTTPResolver) get(ctx context.Context, endpoint, token, key, value string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return &UnavailableError{Key: key, Detail: "the forge request cannot be built"}
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return &UnavailableError{Key: key, Detail: "the forge cannot be reached"}
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return &NotFoundError{Key: key, Value: value, Detail: "the forge answered with a redirect; the repository may have been renamed"}
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		detail := "the forge does not report it"
		switch {
		case key == keyRepository && token == "":
			detail += "; " + GitHubTokenHint
		case key == keyProjectPath:
			detail += "; " + GitLabPrivateHint
		}
		return &NotFoundError{Key: key, Value: value, Detail: detail}
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		limited := resp.StatusCode == http.StatusTooManyRequests ||
			resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != ""
		return &UnavailableError{Key: key, RateLimited: limited,
			Detail: "the forge rate-limited or refused the request (HTTP " + strconv.Itoa(resp.StatusCode) + ")"}
	case resp.StatusCode == http.StatusUnauthorized:
		return &UnavailableError{Key: key, Detail: "the forge refused the lookup credentials (HTTP 401)"}
	case resp.StatusCode >= 500:
		return &UnavailableError{Key: key, Detail: "the forge returned a server error (HTTP " + strconv.Itoa(resp.StatusCode) + ")"}
	case resp.StatusCode != http.StatusOK:
		return &UnavailableError{Key: key, Detail: "the forge returned HTTP " + strconv.Itoa(resp.StatusCode)}
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes))
	dec.UseNumber()
	if err := dec.Decode(out); err != nil {
		return &UnavailableError{Key: key, Detail: "the forge response is not valid JSON"}
	}
	return nil
}

// decimal returns the canonical decimal string of a positive integer ID.
func decimal(n json.Number) (string, bool) {
	u, err := strconv.ParseUint(n.String(), 10, 64)
	if err != nil || u == 0 {
		return "", false
	}
	return strconv.FormatUint(u, 10), true
}
