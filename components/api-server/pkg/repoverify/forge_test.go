package repoverify

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// useSettings installs s for the test and restores the previous settings.
func useSettings(t *testing.T, s Settings) {
	t.Helper()
	prev := Current()
	SetCurrent(s)
	t.Cleanup(func() { SetCurrent(prev) })
}

// captureLogs sends the default slog output to a buffer for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// fakeGitHub is a GitHub REST API fake that records each request.
type fakeGitHub struct {
	mu       sync.Mutex
	requests []*http.Request
	handler  http.HandlerFunc
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Clone(context.Background()))
	f.mu.Unlock()
	f.handler(w, r)
}

func (f *fakeGitHub) recorded() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.requests...)
}

// startFakeGitHub starts the fake and points the current settings at it.
func startFakeGitHub(t *testing.T, tokenFile string, h http.HandlerFunc) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{handler: h}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	useSettings(t, Settings{
		ConfiguredMode:  ModeEnforce,
		InstanceURL:     "https://api.hyp0.infra.hypershell.app",
		GitHubAPIBase:   srv.URL,
		GitHubTokenFile: tokenFile,
	})
	return f
}

func jsonBody(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func statusBody(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

const publicAcmeApp = `{"id":123,"full_name":"acme/app","private":false,"visibility":"public",` +
	`"default_branch":"main","owner":{"id":456,"login":"acme"}}`

// Verifies: PLAT-DATA-37.01
// Verifies: PLAT-DATA-37.02
// Verifies: PLAT-DATA-37.03
// Verifies: PLAT-DATA-37.04
func TestGitHubPublicCheckResultByMode(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		handler  http.HandlerFunc
		outcome  ForgeOutcome
		identity *ForgeIdentity
	}{
		{
			name:     "37.01 public repository with every field",
			path:     "acme/app",
			handler:  jsonBody(publicAcmeApp),
			outcome:  ForgePublic,
			identity: &ForgeIdentity{RepositoryID: "123", OwnerID: "456", FullName: "acme/app", DefaultBranch: "main"},
		},
		{
			name:     "public repository whose full_name differs only in ASCII case",
			path:     "ACME/App",
			handler:  jsonBody(publicAcmeApp),
			outcome:  ForgePublic,
			identity: &ForgeIdentity{RepositoryID: "123", OwnerID: "456", FullName: "acme/app", DefaultBranch: "main"},
		},
		{
			name:    "37.02 anonymous 404 for a private repository",
			path:    "acme/secret",
			handler: statusBody(http.StatusNotFound, `{"message":"Not Found"}`),
			outcome: ForgeNotPublic,
		},
		{
			name:    "451 unavailable for legal reasons",
			path:    "acme/app",
			handler: statusBody(http.StatusUnavailableForLegalReasons, `{}`),
			outcome: ForgeNotPublic,
		},
		{
			name: "37.02 200 with private true",
			path: "acme/secret",
			handler: jsonBody(`{"id":1,"full_name":"acme/secret","private":true,"visibility":"private",` +
				`"default_branch":"main","owner":{"id":2}}`),
			outcome: ForgeNotPublic,
		},
		{
			name: "37.03 200 with private false and visibility internal",
			path: "acme/inner",
			handler: jsonBody(`{"id":1,"full_name":"acme/inner","private":false,"visibility":"internal",` +
				`"default_branch":"main","owner":{"id":2}}`),
			outcome: ForgeNotPublic,
		},
		{
			name:    "200 without private is not public",
			path:    "acme/app",
			handler: jsonBody(`{"id":1,"full_name":"acme/app","visibility":"public","default_branch":"main","owner":{"id":2}}`),
			outcome: ForgeNotPublic,
		},
		{
			name:    "200 without visibility is not public",
			path:    "acme/app",
			handler: jsonBody(`{"id":1,"full_name":"acme/app","private":false,"default_branch":"main","owner":{"id":2}}`),
			outcome: ForgeNotPublic,
		},
		{
			name:    "37.04 rate-limit 403",
			path:    "acme/app",
			handler: statusBody(http.StatusForbidden, `{"message":"API rate limit exceeded"}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 rate-limit 429",
			path:    "acme/app",
			handler: statusBody(http.StatusTooManyRequests, `{}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 500",
			path:    "acme/app",
			handler: statusBody(http.StatusInternalServerError, `{}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 503",
			path:    "acme/app",
			handler: statusBody(http.StatusServiceUnavailable, `{}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 body that is not JSON",
			path:    "acme/app",
			handler: jsonBody(`<html>oops</html>`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 public body without id",
			path:    "acme/app",
			handler: jsonBody(`{"full_name":"acme/app","private":false,"visibility":"public","default_branch":"main","owner":{"id":2}}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 public body without owner.id",
			path:    "acme/app",
			handler: jsonBody(`{"id":1,"full_name":"acme/app","private":false,"visibility":"public","default_branch":"main","owner":{}}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 public body without default_branch",
			path:    "acme/app",
			handler: jsonBody(`{"id":1,"full_name":"acme/app","private":false,"visibility":"public","owner":{"id":2}}`),
			outcome: ForgeUnavailable,
		},
		{
			name:    "37.04 public body without full_name",
			path:    "acme/app",
			handler: jsonBody(`{"id":1,"private":false,"visibility":"public","default_branch":"main","owner":{"id":2}}`),
			outcome: ForgeUnavailable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := startFakeGitHub(t, "", tc.handler)
			got := NewGitHubClient().PublicCheck(context.Background(), tc.path)
			if got.Outcome != tc.outcome {
				t.Fatalf("outcome = %d, want %d", got.Outcome, tc.outcome)
			}
			if tc.identity == nil {
				if got.Identity != nil {
					t.Fatalf("identity = %+v, want none", *got.Identity)
				}
			} else if got.Identity == nil || *got.Identity != *tc.identity {
				t.Fatalf("identity = %+v, want %+v", got.Identity, *tc.identity)
			}
			reqs := fake.recorded()
			if len(reqs) != 1 {
				t.Fatalf("forge requests = %d, want 1", len(reqs))
			}
			if want := "/repos/" + tc.path; reqs[0].URL.Path != want || reqs[0].Method != http.MethodGet {
				t.Fatalf("request = %s %s, want GET %s", reqs[0].Method, reqs[0].URL.Path, want)
			}
			if a := reqs[0].Header.Get("Accept"); a != "application/vnd.github+json" {
				t.Fatalf("Accept = %q", a)
			}
		})
	}
}

// Verifies: PLAT-DATA-37.02
func TestGitHubPublicCheckTokenDoesNotMakePrivateAcceptable(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("fake-token-one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Anonymous callers get 404; the token can read the private repository.
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			statusBody(http.StatusNotFound, `{"message":"Not Found"}`)(w, r)
			return
		}
		jsonBody(`{"id":9,"full_name":"acme/secret","private":true,"visibility":"private",`+
			`"default_branch":"main","owner":{"id":8}}`)(w, r)
	}
	for _, tc := range []struct {
		name      string
		tokenFile string
		wantAuth  string
	}{
		{name: "anonymous", tokenFile: "", wantAuth: ""},
		{name: "with token", tokenFile: tokenFile, wantAuth: "Bearer fake-token-one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := startFakeGitHub(t, tc.tokenFile, handler)
			got := NewGitHubClient().PublicCheck(context.Background(), "acme/secret")
			if got.Outcome != ForgeNotPublic || got.Identity != nil {
				t.Fatalf("result = %+v, want ForgeNotPublic with no identity", got)
			}
			if a := fake.recorded()[0].Header.Get("Authorization"); a != tc.wantAuth {
				t.Fatalf("Authorization header mismatch (set=%t, want set=%t)", a != "", tc.wantAuth != "")
			}
		})
	}
}

// Verifies: PLAT-DATA-37.04
func TestGitHubPublicCheckTimeoutAndNetworkError(t *testing.T) {
	t.Run("no answer before the client timeout", func(t *testing.T) {
		release := make(chan struct{})
		startFakeGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-release:
			}
		})
		t.Cleanup(func() { close(release) })
		c := &GitHubClient{HTTP: &http.Client{Timeout: 100 * time.Millisecond}}
		start := time.Now()
		got := c.PublicCheck(context.Background(), "acme/app")
		if got.Outcome != ForgeUnavailable || got.Identity != nil {
			t.Fatalf("result = %+v, want ForgeUnavailable", got)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Fatalf("public check took %s", d)
		}
	})
	t.Run("caller context deadline", func(t *testing.T) {
		release := make(chan struct{})
		startFakeGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-release:
			}
		})
		t.Cleanup(func() { close(release) })
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if got := NewGitHubClient().PublicCheck(ctx, "acme/app"); got.Outcome != ForgeUnavailable {
			t.Fatalf("outcome = %d, want ForgeUnavailable", got.Outcome)
		}
	})
	t.Run("connection refused", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		base := srv.URL
		srv.Close()
		useSettings(t, Settings{ConfiguredMode: ModeEnforce, InstanceURL: "https://h.example", GitHubAPIBase: base})
		if got := NewGitHubClient().PublicCheck(context.Background(), "acme/app"); got.Outcome != ForgeUnavailable {
			t.Fatalf("outcome = %d, want ForgeUnavailable", got.Outcome)
		}
	})
	t.Run("default client waits at most 10 seconds", func(t *testing.T) {
		if c := NewGitHubClient(); c.HTTP == nil || c.HTTP.Timeout != 10*time.Second {
			t.Fatalf("NewGitHubClient timeout is not 10s")
		}
	})
}

// Verifies: PLAT-DATA-37.05
func TestHostSupported(t *testing.T) {
	cases := []struct {
		provider string
		url      string
		want     bool
	}{
		{"github", "https://github.com/acme/app", true},
		{"github", "https://GitHub.com/acme/app", true},
		{"github", "https://gitlab.com/acme/app", false},
		{"github", "https://github.example.com/acme/app", false},
		{"github", "https://api.github.com/acme/app", false},
		{"github", "https://github.com.evil.example/acme/app", false},
		{"github", "https://github.com:8443/acme/app", false},
		{"gitlab", "https://gitlab.com/acme/app", false},
		{"gitlab", "https://github.com/acme/app", false},
		{"", "https://github.com/acme/app", false},
		{"github", "://bad", false},
		{"github", "git@github.com:acme/app.git", true},
		{"github", "git@GitHub.com:acme/app", true},
		{"github", "git@gitlab.com:acme/app.git", false},
		{"github", "https://github.com/acme/app.git/", true},
		{"github", "https://github.com/acme", false},
	}
	for _, tc := range cases {
		t.Run(tc.provider+" "+tc.url, func(t *testing.T) {
			if got := HostSupported(tc.provider, tc.url); got != tc.want {
				t.Fatalf("HostSupported(%q, %q) = %t, want %t", tc.provider, tc.url, got, tc.want)
			}
		})
	}
}

// Verifies: PLAT-DATA-37.06
func TestGitHubPublicCheckRenamedRepository(t *testing.T) {
	renamed := `{"id":123,"full_name":"acme/new","private":false,"visibility":"public",` +
		`"default_branch":"main","owner":{"id":456}}`
	fake := startFakeGitHub(t, "", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/old":
			http.Redirect(w, r, "/repositories/123", http.StatusMovedPermanently)
		case "/repositories/123":
			jsonBody(renamed)(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	got := NewGitHubClient().PublicCheck(context.Background(), "acme/old")
	if got.Outcome != ForgeNotCanonical {
		t.Fatalf("outcome = %d, want ForgeNotCanonical", got.Outcome)
	}
	want := ForgeIdentity{RepositoryID: "123", OwnerID: "456", FullName: "acme/new", DefaultBranch: "main"}
	if got.Identity == nil || *got.Identity != want {
		t.Fatalf("identity = %+v, want %+v", got.Identity, want)
	}
	if got.FullName != "acme/new" {
		t.Fatalf("full_name = %q, want acme/new", got.FullName)
	}
	reqs := fake.recorded()
	if len(reqs) != 2 || reqs[0].URL.Path != "/repos/acme/old" || reqs[1].URL.Path != "/repositories/123" {
		t.Fatalf("the client did not follow the redirect: %d requests", len(reqs))
	}
}

// A redirect to a public repository whose body lacks an identity field is
// still not canonical: that row comes before the missing-fields row of
// "Result by mode", and no identity is recorded (PLAT-DATA-37).
// Verifies: PLAT-DATA-37.06
func TestGitHubPublicCheckRenamedRepositoryWithoutIdentity(t *testing.T) {
	startFakeGitHub(t, "", jsonBody(`{"full_name":"acme/new","private":false,"visibility":"public"}`))
	got := NewGitHubClient().PublicCheck(context.Background(), "acme/old")
	if got.Outcome != ForgeNotCanonical || got.Identity != nil || got.FullName != "acme/new" {
		t.Fatalf("result = %+v, want ForgeNotCanonical without identity for acme/new", got)
	}
}

// Verifies: PLAT-DATA-37.10
func TestGitHubPublicCheckUnreadableTokenFileIsAnonymous(t *testing.T) {
	const token = "fake-token-two"
	tokenFile := filepath.Join(t.TempDir(), "missing-token")
	logs := captureLogs(t)
	fake := startFakeGitHub(t, tokenFile, jsonBody(publicAcmeApp))

	got := NewGitHubClient().PublicCheck(context.Background(), "acme/app")
	if got.Outcome != ForgePublic {
		t.Fatalf("outcome = %d, want ForgePublic", got.Outcome)
	}
	reqs := fake.recorded()
	if len(reqs) != 1 {
		t.Fatalf("forge requests = %d, want 1", len(reqs))
	}
	if _, ok := reqs[0].Header["Authorization"]; ok {
		t.Fatalf("an unreadable token file sent an Authorization header")
	}
	out := logs.String()
	if !strings.Contains(out, "level=WARN") || !strings.Contains(out, EnvGitHubToken) {
		t.Fatalf("no warning that names %s was logged", EnvGitHubToken)
	}

	// The token file is read at each request, so a token written later is sent.
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logs.Reset()
	if got := NewGitHubClient().PublicCheck(context.Background(), "acme/app"); got.Outcome != ForgePublic {
		t.Fatalf("outcome = %d, want ForgePublic", got.Outcome)
	}
	reqs = fake.recorded()
	if len(reqs) != 2 {
		t.Fatalf("forge requests = %d, want 2", len(reqs))
	}
	if reqs[1].Header.Get("Authorization") != "Bearer "+token {
		t.Fatalf("the token written to the file was not sent")
	}
	if strings.Contains(logs.String(), token) {
		t.Fatalf("a log line contains the token")
	}

	// A directory is a set but unreadable token file too.
	useSettings(t, Settings{ConfiguredMode: ModeEnforce, InstanceURL: "https://h.example",
		GitHubAPIBase: Current().GitHubAPIBase, GitHubTokenFile: t.TempDir()})
	if got := NewGitHubClient().PublicCheck(context.Background(), "acme/app"); got.Outcome != ForgePublic {
		t.Fatalf("outcome = %d, want ForgePublic", got.Outcome)
	}
	if _, ok := fake.recorded()[2].Header["Authorization"]; ok {
		t.Fatalf("an unreadable token file sent an Authorization header")
	}
}

type stubForge struct{ result ForgeResult }

func (s stubForge) PublicCheck(context.Context, string) ForgeResult { return s.result }

func TestSetForgeForTestRestores(t *testing.T) {
	prev := Forge()
	stub := stubForge{result: ForgeResult{Outcome: ForgePublic}}
	restore := SetForgeForTest(stub)
	if Forge() != ForgeClient(stub) {
		t.Fatalf("Forge did not return the test client")
	}
	restore()
	if Forge() != prev {
		t.Fatalf("restore did not reinstall the previous client")
	}
}

// A path that is not <owner>/<name> sends no request (PLAT-DATA-37).
func TestGitHubPublicCheckRefusesOtherPaths(t *testing.T) {
	fake := startFakeGitHub(t, "", jsonBody(`{}`))
	for _, path := range []string{"acme/app/pulls/1", "acme", "acme/..", "/app"} {
		if got := NewGitHubClient().PublicCheck(context.Background(), path); got.Outcome != ForgeNotPublic {
			t.Errorf("PublicCheck(%q) = %d, want ForgeNotPublic", path, got.Outcome)
		}
	}
	if n := len(fake.recorded()); n != 0 {
		t.Fatalf("requests = %d, want 0", n)
	}
}

// A token that the forge rejects does not change the result: the request is
// sent once more anonymously, with one warning in 10 minutes. A rate-limited
// 403 is not a rejection and sends no anonymous request.
// Verifies: PLAT-DATA-37.13
func TestGitHubPublicCheckRejectedTokenFallsBackToAnonymous(t *testing.T) {
	const token = "fake-token-rejected"
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resetTokenWarningForTest()
	t.Cleanup(resetTokenWarningForTest)
	logs := captureLogs(t)
	fake := startFakeGitHub(t, tokenFile, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			statusBody(http.StatusUnauthorized, `{"message":"Bad credentials"}`)(w, r)
			return
		}
		jsonBody(publicAcmeApp)(w, r)
	})

	for i := 0; i < 2; i++ {
		got := NewGitHubClient().PublicCheck(context.Background(), "acme/app")
		if got.Outcome != ForgePublic || got.Identity == nil || got.Identity.RepositoryID != "123" {
			t.Fatalf("check %d: result = %+v, want ForgePublic with the identity of the anonymous response", i, got)
		}
	}
	reqs := fake.recorded()
	if len(reqs) != 4 {
		t.Fatalf("forge requests = %d, want 4 (token then anonymous, twice)", len(reqs))
	}
	for i, r := range reqs {
		_, hasAuth := r.Header["Authorization"]
		if hasAuth != (i%2 == 0) {
			t.Fatalf("request %d: Authorization set = %t", i, hasAuth)
		}
	}
	out := logs.String()
	if n := strings.Count(out, "the forge rejected the GitHub token"); n != 1 {
		t.Fatalf("warnings = %d, want 1 within 10 minutes", n)
	}
	if !strings.Contains(out, EnvGitHubToken) || strings.Contains(out, token) {
		t.Fatalf("the warning does not name %s or contains the token", EnvGitHubToken)
	}

	// A 403 without Retry-After and with remaining requests is a rejection too.
	resp := &http.Response{StatusCode: http.StatusForbidden, Header: http.Header{}}
	if !CredentialRejected(resp) {
		t.Fatal("a 403 that is not a rate limit is not a rejection")
	}
	resp.Header.Set("Retry-After", "60")
	if CredentialRejected(resp) {
		t.Fatal("a 403 with Retry-After is a rejection")
	}

	// A rate-limited 403 sends no anonymous request.
	limited := startFakeGitHub(t, tokenFile, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		statusBody(http.StatusForbidden, `{"message":"API rate limit exceeded"}`)(w, r)
	})
	if got := NewGitHubClient().PublicCheck(context.Background(), "acme/app"); got.Outcome != ForgeUnavailable {
		t.Fatalf("outcome = %d, want ForgeUnavailable", got.Outcome)
	}
	if n := len(limited.recorded()); n != 1 {
		t.Fatalf("forge requests on a rate limit = %d, want 1", n)
	}

	// After 10 minutes a rejection warns again.
	logs.Reset()
	warnTokenRejected(context.Background(), time.Now().Add(11*time.Minute))
	if !strings.Contains(logs.String(), "the forge rejected the GitHub token") {
		t.Fatal("no warning after 10 minutes")
	}
}
