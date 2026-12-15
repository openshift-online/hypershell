package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/commands"
	"github.com/openshift-online/hypershell/components/cli/pkg/apierror"
)

// Tests of hsctl register repository (CLI-RVER-06).

const repositoriesPath = "/api/hypershell/ext/repositories"

func registrationCase(t *testing.T) guidanceCase {
	t.Helper()
	for _, c := range loadGuidanceCases(t) {
		if c.Name == "add-file-one-owner-from-registrant" {
			return c
		}
	}
	t.Fatal("golden case add-file-one-owner-from-registrant not found")
	return guidanceCase{}
}

func requestBody(t *testing.T, body string) map[string]interface{} {
	t.Helper()
	var got map[string]interface{}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("request body %q: %v", body, err)
	}
	return got
}

// The registrant registers the Git form of a URL: the request has the
// normalized URL, the default name, and the provider github and nothing else;
// standard output is the created Repository and standard error the guidance.
// Verifies: CLI-RVER-06, CLI-RVER-06.01, CLI-RVER-05
func TestRegisterRepositoryCreatesAndWritesGuidance(t *testing.T) {
	c := registrationCase(t)
	created, err := json.Marshal(c.Repository)
	if err != nil {
		t.Fatal(err)
	}
	for _, alias := range []string{"repository", "repositories"} {
		t.Run(alias, func(t *testing.T) {
			requests, mu := repoServer(t, c.Username, map[string]func(http.ResponseWriter){
				"POST " + repositoriesPath: respondJSON(http.StatusCreated, string(created)),
			})
			stdout, stderr, err := runCaptured(t, "register", alias, "git@github.com:acme/app.git")
			if err != nil {
				t.Fatalf("register repository: %v\n%s", err, stderr)
			}
			doc, _ := oneJSONDocument(t, stdout).(map[string]interface{})
			if doc["id"] != c.Repository["id"] {
				t.Errorf("stdout id = %v, want %v", doc["id"], c.Repository["id"])
			}
			for _, want := range []*string{c.Expected.FileContent, c.Expected.NewFileLink} {
				if want == nil {
					t.Fatal("the golden case has no file content or new-file link")
				}
				if !strings.Contains(stderr, *want) {
					t.Errorf("stderr does not contain %q:\n%s", *want, stderr)
				}
			}
			if want := "hsctl verify repository " + str(c.Repository["id"]); !strings.Contains(stderr, want) {
				t.Errorf("stderr does not contain %q:\n%s", want, stderr)
			}
			if strings.Contains(stdout, "verification state") {
				t.Errorf("guidance is on standard output:\n%s", stdout)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(*requests) != 1 || (*requests)[0].method != http.MethodPost || (*requests)[0].path != repositoriesPath {
				t.Fatalf("requests = %+v, want one POST %s", *requests, repositoriesPath)
			}
			got := requestBody(t, (*requests)[0].body)
			want := map[string]interface{}{"url": "https://github.com/acme/app", "name": "acme/app", "provider": "github"}
			if len(got) != len(want) {
				t.Errorf("request body = %v, want only %v", got, want)
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("request %s = %v, want %v", k, got[k], v)
				}
			}
		})
	}
}

// --name sets the name, trimmed; an empty name falls back to the repository
// path; a URL outside the accepted forms names them and sends no request.
// Verifies: CLI-RVER-06, CLI-RVER-06.02, CLI-RVER-05
func TestRegisterRepositoryNameAndURLCheck(t *testing.T) {
	for _, tc := range []struct {
		argv     []string
		wantName string
		wantURL  string
	}{
		{argv: []string{"https://github.com/acme/app", "--name", "App repo"}, wantName: "App repo", wantURL: "https://github.com/acme/app"},
		{argv: []string{"https://GitHub.com/acme/app.git/", "--name", "  App repo  "}, wantName: "App repo", wantURL: "https://github.com/acme/app"},
		{argv: []string{"https://github.com/acme/app", "--name", "   "}, wantName: "acme/app", wantURL: "https://github.com/acme/app"},
		{argv: []string{"https://gitlab.example.com/group/app"}, wantName: "group/app", wantURL: "https://gitlab.example.com/group/app"},
	} {
		t.Run(strings.Join(tc.argv, " "), func(t *testing.T) {
			requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
				"POST " + repositoriesPath: respondJSON(http.StatusCreated, string(pendingRepository(t))),
			})
			if _, stderr, err := runCaptured(t, append([]string{"register", "repository"}, tc.argv...)...); err != nil {
				t.Fatalf("register repository: %v\n%s", err, stderr)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(*requests) != 1 {
				t.Fatalf("requests = %+v, want one", *requests)
			}
			got := requestBody(t, (*requests)[0].body)
			if got["name"] != tc.wantName || got["url"] != tc.wantURL || got["provider"] != "github" {
				t.Errorf("request body = %v, want name %q url %q", got, tc.wantName, tc.wantURL)
			}
		})
	}
	for _, bad := range []string{"https://github.com/acme", "http://github.com/acme/app", "https://github.com/acme/app?tab=1", "acme/app", "https://user@github.com/acme/app"} {
		t.Run("invalid "+bad, func(t *testing.T) {
			requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
				"POST " + repositoriesPath: respondJSON(http.StatusCreated, string(pendingRepository(t))),
			})
			stdout, _, err := runCaptured(t, "register", "repository", bad)
			if err == nil {
				t.Fatal("an invalid URL did not fail")
			}
			for _, want := range []string{"https://github.com/acme/app", "git@github.com:acme/app.git"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error does not name the accepted form %q: %v", want, err)
				}
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(*requests) != 0 {
				t.Errorf("requests = %+v, want none", *requests)
			}
		})
	}
}

// Each refused create of CLI-RVER-06 writes nothing to standard output, names
// the API error code, and exits non-zero; a status with another code is "any
// other response".
// Verifies: CLI-RVER-06, CLI-RVER-06.03, CLI-RVER-06.04, CLI-RVER-05
func TestRegisterRepositoryResponses(t *testing.T) {
	problem := func(code, reason string) string {
		return `{"kind":"Error","code":"` + code + `","reason":"` + reason + `"}`
	}
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		wantStderr []string
		notStderr  []string
		denied     bool
	}{
		{name: "not public", status: http.StatusBadRequest, body: problem("HYPERSHELL-400", "repository_not_public: https://github.com/acme/app"),
			wantStderr: []string{"repository_not_public", "not public on GitHub", "cannot be read without signing in", "only a public repository can be registered"}},
		{name: "not canonical", status: http.StatusBadRequest,
			body:       problem("HYPERSHELL-400", "repository_url_not_canonical: https://github.com/acme/old: register the canonical url https://github.com/acme/new"),
			wantStderr: []string{"repository_url_not_canonical", "has moved", "hsctl register repository https://github.com/acme/new"}},
		{name: "not canonical without a URL", status: http.StatusBadRequest, body: problem("HYPERSHELL-400", "repository_url_not_canonical: moved"),
			wantStderr: []string{"repository_url_not_canonical", "has moved"}, notStderr: []string{"hsctl register repository moved"}},
		{name: "host not supported", status: http.StatusBadRequest, body: problem("HYPERSHELL-400", "repository_host_not_supported: gitlab.example.com"),
			wantStderr: []string{"repository_host_not_supported", "only repositories on github.com"}},
		{name: "conflict", status: http.StatusConflict, body: problem("HYPERSHELL-409", "repository_url_conflict: https://github.com/acme/tools"),
			wantStderr: []string{"repository_url_conflict", "already has a Verified registration", "cannot be registered again", "hsctl list repositories", "only its registrant, its owners, and platform admins see it"}},
		{name: "pending limit", status: http.StatusTooManyRequests, body: problem("HYPERSHELL-429", "repository_pending_limit: you hold 10 pending registrations; delete one or verify it first"),
			wantStderr: []string{"repository_pending_limit", "most Pending registrations", "delete one or verify it first"}},
		{name: "forge unavailable", status: http.StatusServiceUnavailable, body: problem("HYPERSHELL-503", "forge_unavailable: github did not answer"),
			wantStderr: []string{"forge_unavailable", "GitHub did not answer", "try again later"}},
		{name: "403", status: http.StatusForbidden, body: problem("HYPERSHELL-403", "not allowed"), denied: true,
			wantStderr: []string{"permission denied", "register a repository", "gateway creators and platform admins register repositories", "HYPERSHELL-403"}},
		{name: "400 invalid url", status: http.StatusBadRequest, body: problem("HYPERSHELL-400", "invalid url: the url has a query"),
			wantStderr: []string{"API returned 400", "invalid url: the url has a query"}, notStderr: []string{"not public", "has moved"}},
		{name: "409 other code", status: http.StatusConflict, body: problem("HYPERSHELL-409", "conflict"),
			wantStderr: []string{"API returned 409", "HYPERSHELL-409"}, notStderr: []string{"Verified registration"}},
		{name: "429 other code", status: http.StatusTooManyRequests, body: problem("HYPERSHELL-429", "rate_limited: slow down"),
			wantStderr: []string{"API returned 429", "rate_limited"}, notStderr: []string{"most Pending"}},
		{name: "503 from a router", status: http.StatusServiceUnavailable, body: "upstream connect error",
			wantStderr: []string{"API returned 503", "upstream connect error"}, notStderr: []string{"GitHub did not answer"}},
		{name: "500", status: http.StatusInternalServerError, body: problem("HYPERSHELL-500", "database unavailable"),
			wantStderr: []string{"API returned 500", "database unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoServer(t, "user-a", map[string]func(http.ResponseWriter){
				"POST " + repositoriesPath: verifyResponse(tc.status, "", tc.body),
			})
			stdout, stderr, err := runCaptured(t, "register", "repository", "https://github.com/acme/app")
			if err == nil {
				t.Fatalf("a %d response did not fail", tc.status)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			stderr += err.Error()
			if tc.denied != apierror.IsDenied(err) {
				t.Errorf("denied = %t, want %t: %v", apierror.IsDenied(err), tc.denied, err)
			}
			for _, want := range tc.wantStderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr does not contain %q:\n%s", want, stderr)
				}
			}
			for _, unwanted := range tc.notStderr {
				if strings.Contains(stderr, unwanted) {
					t.Errorf("stderr contains %q:\n%s", unwanted, stderr)
				}
			}
		})
	}
}

// A create that gets no response may have created the registration: the error
// says so and names hsctl list repositories, and standard output is empty.
// Verifies: CLI-RVER-06, CLI-RVER-06.05, CLI-RVER-05
func TestRegisterRepositoryNoResponse(t *testing.T) {
	repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"POST " + repositoriesPath: func(http.ResponseWriter) { panic(http.ErrAbortHandler) },
	})
	stdout, _, err := runCaptured(t, "register", "repository", "https://github.com/acme/app")
	if err == nil {
		t.Fatal("a create with no response did not fail")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	for _, want := range []string{"no response", "may have been created", "hsctl list repositories"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not contain %q: %v", want, err)
		}
	}
}

// hsctl register repository runs in the browser build too: it is not
// local-only.
// Verifies: CLI-RVER-06, CLI-WASM-04
func TestRegisterRepositoryIsNotLocalOnly(t *testing.T) {
	for _, path := range []string{"register", "register repository"} {
		if commands.IsLocalOnlyPath(path) {
			t.Errorf("hsctl %s is local-only", path)
		}
	}
}
