package forgeid

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

func ptr(s string) *string { return &s }

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestSettingsFromEnv(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("ghs_secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(dir, "empty")
	if err := os.WriteFile(emptyFile, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		env     map[string]string
		want    Settings
		wantErr string
	}{
		{name: "defaults", env: nil, want: Settings{GitHubAPIURL: DefaultGitHubAPIURL}},
		{name: "custom url and token", env: map[string]string{EnvGitHubAPIURL: "https://ghe.example.com/api/v3/", EnvGitHubTokenFile: tokenFile},
			want: Settings{GitHubAPIURL: "https://ghe.example.com/api/v3", GitHubTokenFile: tokenFile}},
		{name: "http url", env: map[string]string{EnvGitHubAPIURL: "http://api.github.com"}, wantErr: EnvGitHubAPIURL},
		{name: "not a url", env: map[string]string{EnvGitHubAPIURL: "api.github.com"}, wantErr: EnvGitHubAPIURL},
		{name: "missing token file", env: map[string]string{EnvGitHubTokenFile: filepath.Join(dir, "nope")}, wantErr: EnvGitHubTokenFile},
		{name: "empty token file", env: map[string]string{EnvGitHubTokenFile: emptyFile}, wantErr: EnvGitHubTokenFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SettingsFromEnv(env(tt.env))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one naming %s", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), "ghs_secret") {
					t.Fatal("error carries the token")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("settings = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestResolveGitHub(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte("ghs_secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		switch r.URL.Path {
		case "/repos/acme/app":
			_, _ = w.Write([]byte(`{"id": 123, "full_name": "Acme/App", "owner": {"id": 456}}`))
		case "/repos/acme/big":
			_, _ = w.Write([]byte(`{"id": 9007199254740993, "full_name": "acme/big", "owner": {"id": 1}}`))
		case "/repos/acme/gone":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/acme/old-name":
			http.Redirect(w, r, "/repos/acme/app", http.StatusMovedPermanently)
		case "/repos/acme/other":
			_, _ = w.Write([]byte(`{"id": 1, "full_name": "acme/another", "owner": {"id": 2}}`))
		case "/repos/acme/limited":
			w.WriteHeader(http.StatusForbidden)
		case "/repos/acme/many":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/repos/acme/broken":
			w.WriteHeader(http.StatusBadGateway)
		case "/repos/acme/garbage":
			_, _ = w.Write([]byte(`not json`))
		case "/repos/acme/noid":
			_, _ = w.Write([]byte(`{"full_name": "acme/noid"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()

	r := New(Settings{GitHubAPIURL: srv.URL, GitHubTokenFile: tokenFile}, nil)
	ids, err := r.Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr("acme/app")})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if want := (cisubject.IDs{RepositoryID: "123", RepositoryOwnerID: "456"}); ids != want {
		t.Fatalf("ids = %+v, want %+v", ids, want)
	}
	if gotAuth != "Bearer ghs_secret" || gotPath != "/repos/acme/app" {
		t.Fatalf("request auth=%q path=%q", gotAuth, gotPath)
	}
	ids, err = r.Resolve(context.Background(), "GitHub", "", cisubject.Subject{Repository: ptr("acme/big")})
	if err != nil || ids.RepositoryID != "9007199254740993" {
		t.Fatalf("large id: ids=%+v err=%v", ids, err)
	}

	for _, tt := range []struct {
		repo string
		want error
	}{
		{"acme/gone", ErrNotFound},
		{"acme/old-name", ErrNotFound},
		{"acme/other", ErrNotFound},
		{"acme/limited", ErrUnavailable},
		{"acme/many", ErrUnavailable},
		{"acme/broken", ErrUnavailable},
		{"acme/garbage", ErrUnavailable},
		{"acme/noid", ErrUnavailable},
		{"no-slash", ErrNotFound},
	} {
		t.Run(tt.repo, func(t *testing.T) {
			_, err := r.Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr(tt.repo)})
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if !strings.Contains(err.Error(), "subject.repository") {
				t.Fatalf("error %q does not name subject.repository", err)
			}
			if strings.Contains(err.Error(), "ghs_secret") {
				t.Fatal("error carries the token")
			}
			if strings.Contains(err.Error(), GitHubTokenHint) {
				t.Fatalf("error %q carries the token hint although a token is set", err)
			}
		})
	}
}

func TestResolveGitHubAnonymous(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("anonymous lookup sent Authorization")
		}
		_, _ = w.Write([]byte(`{"id": 7, "full_name": "a/b", "owner": {"id": 8}}`))
	}))
	defer srv.Close()
	ids, err := New(Settings{GitHubAPIURL: srv.URL}, nil).Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr("a/b")})
	if err != nil || ids != (cisubject.IDs{RepositoryID: "7", RepositoryOwnerID: "8"}) {
		t.Fatalf("ids=%+v err=%v", ids, err)
	}
}

func TestResolveGitHubHintsAndRateLimits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/a/private":
			w.WriteHeader(http.StatusNotFound)
		case "/repos/a/exhausted":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		case "/repos/a/secondary":
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusForbidden)
		case "/repos/a/many":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/repos/a/denied":
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	r := New(Settings{GitHubAPIURL: srv.URL}, nil)
	_, err := r.Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr("a/private")})
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), GitHubTokenHint) {
		t.Fatalf("anonymous not found: error = %v, want ErrNotFound with the token hint", err)
	}
	for _, tt := range []struct {
		repo    string
		limited bool
	}{
		{"a/exhausted", true},
		{"a/secondary", true},
		{"a/many", true},
		{"a/denied", false},
	} {
		t.Run(tt.repo, func(t *testing.T) {
			_, err := r.Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr(tt.repo)})
			if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrRateLimited) != tt.limited {
				t.Fatalf("error = %v, want ErrUnavailable with rate limited = %v", err, tt.limited)
			}
		})
	}
}

func TestResolveGitHubUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	_, err := New(Settings{GitHubAPIURL: url}, nil).Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr("a/b")})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable", err)
	}
}

func TestResolveGitHubTokenFileRemoved(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("no call expected")
	}))
	defer srv.Close()
	_, err := New(Settings{GitHubAPIURL: srv.URL, GitHubTokenFile: filepath.Join(t.TempDir(), "gone")}, nil).
		Resolve(context.Background(), "github", "", cisubject.Subject{Repository: ptr("a/b")})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want ErrUnavailable", err)
	}
}

func TestResolveGitLab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("GitLab lookup must be anonymous")
		}
		switch r.URL.EscapedPath() {
		case "/api/v4/projects/group%2Fsub%2Fproject":
			_, _ = w.Write([]byte(`{"id": 42, "path_with_namespace": "Group/Sub/Project", "namespace": {"id": 77}}`))
		case "/api/v4/projects/group%2Fgone":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v4/projects/group%2Fmoved":
			w.Header().Set("Location", "/api/v4/projects/1")
			w.WriteHeader(http.StatusFound)
		case "/api/v4/projects/group%2Fmismatch":
			_, _ = w.Write([]byte(`{"id": 1, "path_with_namespace": "group/other", "namespace": {"id": 2}}`))
		case "/api/v4/projects/group%2Fdown":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			t.Errorf("unexpected path %s", r.URL.EscapedPath())
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()
	r := New(Settings{}, nil)
	ids, err := r.Resolve(context.Background(), "gitlab", srv.URL+"/", cisubject.Subject{ProjectPath: ptr("group/sub/project")})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if want := (cisubject.IDs{ProjectID: "42", NamespaceID: "77"}); ids != want {
		t.Fatalf("ids = %+v, want %+v", ids, want)
	}
	for _, tt := range []struct {
		path string
		want error
	}{
		{"group/gone", ErrNotFound},
		{"group/moved", ErrNotFound},
		{"group/mismatch", ErrNotFound},
		{"group/down", ErrUnavailable},
	} {
		t.Run(tt.path, func(t *testing.T) {
			_, err := r.Resolve(context.Background(), "gitlab", srv.URL, cisubject.Subject{ProjectPath: ptr(tt.path)})
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if !strings.Contains(err.Error(), "subject.project_path") {
				t.Fatalf("error %q does not name subject.project_path", err)
			}
			if tt.path == "group/gone" && !strings.Contains(err.Error(), GitLabPrivateHint) {
				t.Fatalf("error %q does not carry the GitLab private project hint", err)
			}
		})
	}
	if _, err := r.Resolve(context.Background(), "gitlab", "not a url", cisubject.Subject{ProjectPath: ptr("a/b")}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("bad issuer: error = %v", err)
	}
}

func TestResolveForgejoMakesNoCall(t *testing.T) {
	ids, err := New(Settings{GitHubAPIURL: "https://invalid.invalid"}, nil).
		Resolve(context.Background(), "forgejo", "https://invalid.invalid", cisubject.Subject{Repository: ptr("a/b")})
	if err != nil || !ids.IsZero() {
		t.Fatalf("forgejo: ids=%+v err=%v", ids, err)
	}
}
