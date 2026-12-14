package reconciler

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Tests of the GitHub forge reads of the verification pass against a fake
// GitHub API (control-plane.spec.md CTRL-CORE-06, "Verification reads", "Pull
// request search", and "Forge rate limits").

// forgeServer is a fake GitHub API that records each request.
type forgeServer struct {
	mu       sync.Mutex
	requests []*http.Request
	handler  func(w http.ResponseWriter, r *http.Request)
}

func (s *forgeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, r.Clone(context.Background()))
	s.mu.Unlock()
	s.handler(w, r)
}

func (s *forgeServer) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		out = append(out, r.URL.RequestURI())
	}
	return out
}

func newForgeServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) (*forgeServer, string) {
	t.Helper()
	s := &forgeServer{handler: handler}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv.URL
}

// The reads of a verification pass address the repository by its ID: the
// repository, the default-branch commit, and the registration file at that
// commit. A missing file is nil, a present empty file is present, a file above
// 64 KiB is refused, and a private repository is not public.
// Verifies: CTRL-CORE-06.14, PLAT-DATA-40.09
func TestGitHubForge_ReadsByRepositoryID(t *testing.T) {
	big := strings.Repeat("x", maxRegistrationFileBytes+1)
	s, base := newForgeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repositories/123":
			_, _ = fmt.Fprint(w, `{"id":123,"owner":{"id":77},"full_name":"acme/app","default_branch":"main","private":false,"visibility":"public"}`)
		case "/repositories/124":
			_, _ = fmt.Fprint(w, `{"id":124,"owner":{"id":77},"full_name":"acme/secret","default_branch":"main","private":true,"visibility":"private"}`)
		case "/repositories/123/commits/main":
			if r.Header.Get("Accept") != "application/vnd.github.sha" {
				http.Error(w, "accept", http.StatusBadRequest)
				return
			}
			_, _ = fmt.Fprint(w, commitC1)
		case "/repositories/123/contents/" + registrationFilePath:
			switch r.URL.Query().Get("ref") {
			case commitC1:
				_, _ = fmt.Fprint(w, "entries: []\n")
			case commitC2:
				w.WriteHeader(http.StatusOK)
			case prHead42:
				_, _ = fmt.Fprint(w, big)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	})
	g := NewGitHubForge(nil, base, NewForgeRateLimits(nil))
	ctx := context.Background()

	repo, err := g.RepositoryByID(ctx, "123", "")
	if err != nil || !repo.Public || repo.ID != "123" || repo.OwnerID != "77" || repo.FullName != "acme/app" || repo.DefaultBranch != "main" {
		t.Fatalf("RepositoryByID = %+v, %v", repo, err)
	}
	if private, err := g.RepositoryByID(ctx, "124", ""); err != nil || private.Public {
		t.Fatalf("RepositoryByID(private) = %+v, %v, want not public", private, err)
	}
	if _, err := g.RepositoryByID(ctx, "999", ""); forgeErrorStatus(err) != http.StatusNotFound {
		t.Fatalf("RepositoryByID(deleted) err = %v, want a 404 forge error", err)
	}
	if _, err := g.RepositoryByID(ctx, "acme/app", ""); err == nil {
		t.Fatal("RepositoryByID accepted a path")
	}
	sha, err := g.BranchCommit(ctx, "123", "main", "")
	if err != nil || sha != commitC1 {
		t.Fatalf("BranchCommit = %q, %v", sha, err)
	}
	if file, err := g.RegistrationFile(ctx, "123", commitC1, "", true); err != nil || string(file) != "entries: []\n" {
		t.Fatalf("RegistrationFile = %q, %v", file, err)
	}
	if file, err := g.RegistrationFile(ctx, "123", commitC2, "", true); err != nil || file == nil || len(file) != 0 {
		t.Fatalf("RegistrationFile(empty) = %v, %v, want present and empty", file, err)
	}
	if file, err := g.RegistrationFile(ctx, "123", strings.Repeat("3", 40), "", true); err != nil || file != nil {
		t.Fatalf("RegistrationFile(missing) = %v, %v, want nil", file, err)
	}
	if _, err := g.RegistrationFile(ctx, "123", prHead42, "", true); err != errRegistrationFileTooLarge {
		t.Fatalf("RegistrationFile(big) err = %v, want errRegistrationFileTooLarge", err)
	}
	for _, p := range s.paths() {
		if strings.HasPrefix(p, "/repos/") {
			t.Errorf("request %q by path, want every read by repository ID", p)
		}
	}
}

// The pull request search sends the challenge, is:pr, is:open, and the full
// name, takes the first page of at most 10 results, and reads each pull request
// and its files by repository ID as conditional requests that reuse the cached
// body on 304.
// Verifies: CTRL-CORE-06.16, CTRL-CORE-06.25
func TestGitHubForge_PullRequestSearchAndConditionalReads(t *testing.T) {
	const etag = `"pr-42-v1"`
	s, base := newForgeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/issues":
			_, _ = fmt.Fprint(w, `{"items":[{"number":42,"pull_request":{}},{"number":43}]}`)
		case "/repositories/123/pulls/42":
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
			_, _ = fmt.Fprintf(w, `{"number":42,"state":"open","title":"Register","user":{"login":"forker"},"head":{"sha":%q},"base":{"repo":{"id":123}}}`, prHead42)
		case "/repositories/123/pulls/42/files":
			_, _ = fmt.Fprint(w, `[{"filename":".hypershell/registration.yaml","status":"added"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	g := NewGitHubForge(nil, base, NewForgeRateLimits(nil))
	ctx := context.Background()

	numbers, err := g.SearchPullRequests(ctx, "hsreg-r1", "acme/app", "")
	if err != nil || len(numbers) != 1 || numbers[0] != 42 {
		t.Fatalf("SearchPullRequests = %v, %v, want only the pull request result #42", numbers, err)
	}
	q := s.requests[0].URL.Query()
	if q.Get("q") != `"hsreg-r1" is:pr is:open repo:acme/app` || q.Get("per_page") != "10" {
		t.Fatalf("search query = %v", q)
	}
	for i := 0; i < 2; i++ {
		pr, found, err := g.PullRequest(ctx, "123", 42, "")
		if err != nil || !found || pr.Number != 42 || pr.State != "open" || pr.Author != "forker" || pr.HeadSHA != prHead42 || pr.BaseRepoID != "123" {
			t.Fatalf("PullRequest pass %d = %+v, %v, %v", i, pr, found, err)
		}
	}
	if got := s.requests[2].Header.Get("If-None-Match"); got != etag {
		t.Fatalf("second pull request read If-None-Match = %q, want %q", got, etag)
	}
	files, err := g.PullRequestFiles(ctx, "123", 42, "")
	if err != nil || len(files) != 1 || files[0].Filename != registrationFilePath || files[0].Status != "added" {
		t.Fatalf("PullRequestFiles = %v, %v", files, err)
	}
	if _, found, err := g.PullRequest(ctx, "123", 7, ""); err != nil || found {
		t.Fatalf("PullRequest(missing) found %v err %v, want not found", found, err)
	}
}

// A rate-limited response starts a backoff of its class until
// X-RateLimit-Reset (or Retry-After), during which no request of that class is
// sent while the other class still is. With no end time the backoff is 60
// seconds, doubled for each further rate-limited response, and reset by the
// first response that is not rate limited.
// Verifies: CTRL-CORE-06.24
func TestGitHubForge_RateLimitBackoff(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	reset := now.Add(20 * time.Minute)
	var mode string
	_, base := newForgeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/issues" {
			_, _ = fmt.Fprint(w, `{"items":[]}`)
			return
		}
		switch mode {
		case "reset":
			w.Header().Set("X-RateLimit-Resource", "core")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
			w.WriteHeader(http.StatusForbidden)
		case "retry-after":
			w.Header().Set("Retry-After", "30")
			w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
			w.WriteHeader(http.StatusTooManyRequests)
		case "no-time":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		default:
			_, _ = fmt.Fprint(w, commitC1)
		}
	})
	limits := NewForgeRateLimits(clock)
	g := NewGitHubForge(nil, base, limits)
	ctx := context.Background()

	mode = "reset"
	_, err := g.BranchCommit(ctx, "123", "main", "")
	if !isCoreRateLimited(err) {
		t.Fatalf("err = %v, want a core rate limit", err)
	}
	if until, blocked := limits.blocked(rateLimitClassCore); !blocked || !until.Equal(time.Unix(reset.Unix(), 0)) {
		t.Fatalf("core backoff until %v (%v), want %v", until, blocked, reset)
	}
	mode = ""
	if _, err := g.BranchCommit(ctx, "123", "main", ""); !isCoreRateLimited(err) {
		t.Fatalf("a core read during the backoff: err = %v, want it refused without a request", err)
	}
	if _, err := g.SearchPullRequests(ctx, "hsreg-r1", "acme/app", ""); err != nil {
		t.Fatalf("a search read during a core backoff: %v, want it sent", err)
	}
	now = reset.Add(time.Second)
	if sha, err := g.BranchCommit(ctx, "123", "main", ""); err != nil || sha != commitC1 {
		t.Fatalf("after the backoff: %q, %v", sha, err)
	}

	mode = "retry-after"
	_, _ = g.BranchCommit(ctx, "123", "main", "")
	if until, _ := limits.blocked(rateLimitClassCore); !until.Equal(now.Add(30 * time.Second)) {
		t.Fatalf("Retry-After backoff until %v, want %v", until, now.Add(30*time.Second))
	}
	now = now.Add(time.Minute)
	mode = ""
	if _, err := g.BranchCommit(ctx, "123", "main", ""); err != nil {
		t.Fatalf("a read that is not rate limited: %v", err)
	}

	mode = "no-time"
	for i, want := range []time.Duration{60 * time.Second, 120 * time.Second, 240 * time.Second} {
		_, _ = g.BranchCommit(ctx, "123", "main", "")
		until, blocked := limits.blocked(rateLimitClassCore)
		if !blocked || !until.Equal(now.Add(want)) {
			t.Fatalf("strike %d: until %v, want %v", i+1, until, now.Add(want))
		}
		now = until
	}
	mode = ""
	if _, err := g.BranchCommit(ctx, "123", "main", ""); err != nil {
		t.Fatalf("a read that is not rate limited: %v", err)
	}
	mode = "no-time"
	_, _ = g.BranchCommit(ctx, "123", "main", "")
	if until, _ := limits.blocked(rateLimitClassCore); !until.Equal(now.Add(60 * time.Second)) {
		t.Fatalf("after a reset: until %v, want 60s", until)
	}
	for i := 0; i < 10; i++ {
		now, _ = limits.blocked(rateLimitClassCore)
		_, _ = g.BranchCommit(ctx, "123", "main", "")
	}
	if until, _ := limits.blocked(rateLimitClassCore); until.Sub(now) != time.Hour {
		t.Fatalf("capped backoff = %v, want 1h", until.Sub(now))
	}
}

// A response that was in flight when a backoff started arrives during it: it
// neither ends the backoff nor resets the doubling.
// Verifies: CTRL-CORE-06.24
func TestForgeRateLimits_InFlightSuccessKeepsBackoff(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	limits := NewForgeRateLimits(func() time.Time { return now })
	ctx := context.Background()
	limited := func() *http.Response {
		h := http.Header{}
		h.Set("X-RateLimit-Remaining", "0")
		return &http.Response{StatusCode: http.StatusForbidden, Header: h}
	}
	ok := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}}

	limits.observe(ctx, rateLimitClassCore, limited())
	limits.observe(ctx, rateLimitClassCore, ok)
	until, blocked := limits.blocked(rateLimitClassCore)
	if !blocked || !until.Equal(now.Add(60*time.Second)) {
		t.Fatalf("after an in-flight success: until %v (%v), want a 60s backoff", until, blocked)
	}

	now = until
	limits.observe(ctx, rateLimitClassCore, limited())
	if until, _ := limits.blocked(rateLimitClassCore); !until.Equal(now.Add(120 * time.Second)) {
		t.Fatalf("second strike: until %v, want 120s", until)
	}

	now, _ = limits.blocked(rateLimitClassCore)
	limits.observe(ctx, rateLimitClassCore, ok)
	limits.observe(ctx, rateLimitClassCore, limited())
	if until, _ := limits.blocked(rateLimitClassCore); !until.Equal(now.Add(60 * time.Second)) {
		t.Fatalf("after a success past the backoff: until %v, want 60s", until)
	}
}

// SubtreeAt reads the `.hypershell` root at a commit through the tree and blob
// endpoints of the repository ID.
// Verifies: CTRL-CORE-06.14
func TestGitHubForge_SubtreeAtReadsByID(t *testing.T) {
	blob := base64.StdEncoding.EncodeToString([]byte("resources: []\n"))
	s, base := newForgeServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repositories/123/git/trees/" + commitC1:
			_, _ = fmt.Fprint(w, `{"tree":[{"path":".hypershell/kustomization.yaml","type":"blob","sha":"b1"},{"path":"other/x.yaml","type":"blob","sha":"b2"}],"truncated":false}`)
		case "/repositories/123/git/blobs/b1":
			_, _ = fmt.Fprintf(w, `{"content":%q,"encoding":"base64"}`, blob)
		default:
			http.NotFound(w, r)
		}
	})
	g := NewGitHubForge(nil, base, NewForgeRateLimits(nil))
	fSys, root, err := g.SubtreeAt(context.Background(), "123", commitC1, "")
	if err != nil {
		t.Fatalf("SubtreeAt: %v", err)
	}
	data, err := fSys.ReadFile(strings.TrimSuffix(root, "/") + "/kustomization.yaml")
	if err != nil || string(data) != "resources: []\n" {
		t.Fatalf("kustomization = %q, %v", data, err)
	}
	for _, p := range s.paths() {
		if !strings.HasPrefix(p, "/repositories/123/") || strings.Contains(p, "b2") {
			t.Errorf("request %q, want only the .hypershell root by repository ID", p)
		}
	}
}
