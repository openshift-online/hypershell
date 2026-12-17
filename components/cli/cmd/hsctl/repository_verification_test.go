package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/commands"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/list/repositories"
	"github.com/openshift-online/hypershell/components/cli/pkg/apierror"
)

// Tests of specs/platform/hsctl-repository-verification.spec.md (CLI-RVER).

const goldenGuidancePath = "tests/fixtures/registration-guidance/golden.json"

type guidanceCase struct {
	Name       string                 `json:"name"`
	Repository map[string]interface{} `json:"repository"`
	Username   string                 `json:"username"`
	Expected   struct {
		Kind        string  `json:"kind"`
		FileContent *string `json:"file_content"`
		Entry       *string `json:"entry"`
		NewFileLink *string `json:"new_file_link"`
		EditLink    *string `json:"edit_link"`
	} `json:"expected"`
}

func loadGuidanceCases(t *testing.T) []guidanceCase {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, goldenGuidancePath))
		if err == nil {
			var file struct {
				Cases []guidanceCase `json:"cases"`
			}
			if err := json.Unmarshal(data, &file); err != nil {
				t.Fatalf("parse %s: %v", goldenGuidancePath, err)
			}
			return file.Cases
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("%s not found above the test directory", goldenGuidancePath)
		}
		dir = parent
	}
}

// testToken is an unsigned JWT with the preferred_username claim, or an opaque
// token when username is empty. hsctl reads the claim without verifying it.
func testToken(username string) string {
	if username == "" {
		return "opaque-test-token"
	}
	enc := base64.RawURLEncoding
	claims, _ := json.Marshal(map[string]string{"preferred_username": username, "sub": "sub-" + username})
	return enc.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + enc.EncodeToString(claims) + "." + enc.EncodeToString([]byte("sig"))
}

// repoServer is policyServer with a saved login of username.
func repoServer(t *testing.T, username string, responses map[string]func(w http.ResponseWriter)) (*[]recordedRequest, *sync.Mutex) {
	t.Helper()
	requests, mu := policyServer(t, responses)
	path := os.Getenv("HYPERSHELL_CONFIG")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["access_token"] = testToken(username)
	data, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return requests, mu
}

// runCaptured runs hsctl and returns everything it wrote to standard output
// and standard error: through the command's writers and through os.Stdout and
// os.Stderr, which apply uses.
func runCaptured(t *testing.T, argv ...string) (stdout, stderr string, err error) {
	t.Helper()
	if err := commands.ResetFlags(root); err != nil {
		t.Fatal(err)
	}
	pipe := func(target **os.File) (func() string, error) {
		reader, writer, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		saved := *target
		*target = writer
		var (
			wg  sync.WaitGroup
			out []byte
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, _ = io.ReadAll(reader)
		}()
		return func() string {
			*target = saved
			_ = writer.Close()
			wg.Wait()
			_ = reader.Close()
			return string(out)
		}, nil
	}
	stopOut, perr := pipe(&os.Stdout)
	if perr != nil {
		t.Fatal(perr)
	}
	stopErr, perr := pipe(&os.Stderr)
	if perr != nil {
		stopOut()
		t.Fatal(perr)
	}
	var cobraOut, cobraErr bytes.Buffer
	root.SetArgs(argv)
	root.SetOut(&cobraOut)
	root.SetErr(&cobraErr)
	root.SetIn(strings.NewReader(""))
	defer func() {
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
		root.SetIn(nil)
	}()
	err = root.Execute()
	osOut, osErr := stopOut(), stopErr()
	return osOut + cobraOut.String(), osErr + cobraErr.String(), err
}

// oneJSONDocument fails unless s is exactly one JSON document.
func oneJSONDocument(t *testing.T, s string) interface{} {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	var doc interface{}
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("standard output is not JSON: %v\n%s", err, s)
	}
	var extra interface{}
	if err := dec.Decode(&extra); err != io.EOF {
		t.Fatalf("standard output has more than one JSON document (%v):\n%s", err, s)
	}
	return doc
}

const prTitle = "Add <b>file</b>\u001b[2J\u202e"

// variant is one representation of the matrix of CLI-RVER-05: a golden case in a
// verification mode, with or without the challenge and the pull request.
type variant struct {
	c             guidanceCase
	mode          string
	dropChallenge bool
	withPR        bool
}

func (v variant) name() string {
	return fmt.Sprintf("%s/%s/challenge=%t/pr=%t", v.c.Name, v.mode, !v.dropChallenge, v.withPR)
}

func (v variant) body(t *testing.T) []byte {
	t.Helper()
	repo := map[string]interface{}{}
	for k, val := range v.c.Repository {
		repo[k] = val
	}
	repo["verification_mode"] = v.mode
	if v.dropChallenge {
		delete(repo, "challenge")
	}
	if v.withPR {
		repo["pull_request"] = map[string]interface{}{
			"number": 42, "url": "https://github.com/acme/app/pull/42", "title": prTitle, "author": "octo\u2066dev",
		}
	} else {
		delete(repo, "pull_request")
	}
	data, err := json.Marshal(repo)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// expectedKind is the golden kind; without the challenge each kind after step 4
// of "Guidance kind" becomes Hidden.
func (v variant) expectedKind() string {
	kind := v.c.Expected.Kind
	if v.dropChallenge {
		switch kind {
		case "not_read_yet", "change_file", "add_file", "hidden":
			return "hidden"
		}
	}
	return kind
}

func variants(t *testing.T) []variant {
	var out []variant
	for _, c := range loadGuidanceCases(t) {
		for _, mode := range []string{"observe", "enforce"} {
			for _, drop := range []bool{false, true} {
				for _, pr := range []bool{false, true} {
					out = append(out, variant{c: c, mode: mode, dropChallenge: drop, withPR: pr})
				}
			}
		}
	}
	return out
}

func str(v interface{}) string {
	s, _ := v.(string)
	return s
}

// checkGuidance checks the guidance text of one variant.
func checkGuidance(t *testing.T, v variant, guidance string) {
	t.Helper()
	repo := v.c.Repository
	id, state := str(repo["id"]), str(repo["verification_state"])
	if !strings.Contains(guidance, "Repository "+str(repo["name"])+" ("+id+"): verification state "+state) {
		t.Errorf("no state line with %s:\n%s", state, guidance)
	}
	if reason := str(repo["verification_reason"]); !strings.Contains(guidance, "reason "+reason) {
		t.Errorf("state line has no reason %s:\n%s", reason, guidance)
	}
	lines := strings.Split(guidance, "\n")
	switch v.mode {
	case "observe":
		if !strings.Contains(guidance, "verification is not enforced on this instance") {
			t.Errorf("observe guidance does not say that verification is not enforced:\n%s", guidance)
		}
		if !strings.Contains(guidance, "would block: repository_not_verified") && state != "Verified" {
			t.Errorf("observe guidance does not name enforce_would_block:\n%s", guidance)
		}
		for _, line := range lines {
			if strings.HasPrefix(line, "Error") || strings.HasPrefix(line, "Warning") {
				t.Errorf("observe guidance line starts with Error or Warning: %q", line)
			}
		}
	case "enforce":
		if !strings.Contains(guidance, "Verification mode enforce:") {
			t.Errorf("enforce guidance has no mode statement:\n%s", guidance)
		}
		if exp := str(repo["pending_expires_at"]); state == "Pending" && exp != "" && !strings.Contains(guidance, "expires at "+exp) {
			t.Errorf("enforce guidance of a Pending registration does not show pending_expires_at:\n%s", guidance)
		}
	}

	kind := v.expectedKind()
	fileContent, entry, newLink, editLink := "", "", "", ""
	if v.c.Expected.FileContent != nil {
		fileContent, entry, newLink, editLink = *v.c.Expected.FileContent, *v.c.Expected.Entry, *v.c.Expected.NewFileLink, *v.c.Expected.EditLink
	}
	hasLine := func(s string) bool { return strings.Contains("\n"+guidance, "\n"+s+"\n") }
	// The view link of PLAT-DATA-45 ("View link"); the golden repositories
	// have names and branches that Path keeps as they are.
	viewLink := "https://github.com/" + str(repo["forge_full_name"]) + "/blob/" + str(repo["forge_default_branch"]) + "/.hypershell/registration.yaml"
	switch kind {
	case "add_file":
		if !strings.Contains(guidance, "\n\n"+fileContent+"\n") {
			t.Errorf("no exact file content block:\n%s", guidance)
		}
		if !hasLine(newLink) {
			t.Errorf("no new-file link on its own line:\n%s", guidance)
		}
		if str(repo["verification_reason"]) == "AwaitingProof" {
			if !strings.Contains(guidance, "\n\n"+entry+"\n") || !hasLine(editLink) || !hasLine(viewLink) {
				t.Errorf("AwaitingProof has no entry, edit link, and view link:\n%s", guidance)
			}
		} else if strings.Contains(guidance, "/blob/") {
			t.Errorf("add-the-file guidance for %s shows a view link:\n%s", str(repo["verification_reason"]), guidance)
		}
	case "change_file":
		if !strings.Contains(guidance, "\n\n"+entry+"\n") || !hasLine(editLink) || !hasLine(viewLink) {
			t.Errorf("no exact entry block, edit link, and view link:\n%s", guidance)
		}
		if strings.Contains(guidance, "/new/") {
			t.Errorf("change-the-file guidance shows a new-file link:\n%s", guidance)
		}
	case "verified":
		// PLAT-DATA-45.10: the view link at verified_commit_sha and the edit
		// link on the default branch, where the owners change.
		atCommit := "https://github.com/" + str(repo["forge_full_name"]) + "/blob/" + str(repo["verified_commit_sha"]) + "/.hypershell/registration.yaml"
		edit := "https://github.com/" + str(repo["forge_full_name"]) + "/edit/" + str(repo["forge_default_branch"]) + "/.hypershell/registration.yaml"
		if !hasLine(atCommit) || !hasLine(edit) || !strings.Contains(guidance, "The owners change in the file") {
			t.Errorf("verified guidance has no view link at the verified commit and edit link:\n%s", guidance)
		}
		for _, forbidden := range []string{"apiVersion:", "- instance:", "https://github.com/acme/app/new/"} {
			if strings.Contains(guidance, forbidden) {
				t.Errorf("kind %s shows %q:\n%s", kind, forbidden, guidance)
			}
		}
	default:
		for _, forbidden := range []string{"apiVersion:", "- instance:", "https://github.com/acme/app/new/", "/edit/", "/blob/"} {
			if strings.Contains(guidance, forbidden) {
				t.Errorf("kind %s shows %q:\n%s", kind, forbidden, guidance)
			}
		}
	}
	switch kind {
	case "verified":
		if !strings.Contains(guidance, "Owners: ") || !strings.Contains(guidance, "Verified commit: "+str(repo["verified_commit_sha"])) {
			t.Errorf("verified guidance has no owners or commit:\n%s", guidance)
		}
	case "closed":
		if !strings.Contains(guidance, "cannot verify") {
			t.Errorf("closed guidance does not say that it cannot verify:\n%s", guidance)
		}
	case "disabled":
		if !strings.Contains(guidance, "Verification is disabled on this instance") {
			t.Errorf("disabled guidance:\n%s", guidance)
		}
	case "repository_problem":
		if !strings.Contains(guidance, "Next step: ") {
			t.Errorf("repository problem has no next step:\n%s", guidance)
		}
	case "hidden":
		if v.dropChallenge || v.c.Name == "hidden-no-challenge" {
			if !strings.Contains(guidance, "Only the registrant and the owners of this registration see the registration file content") {
				t.Errorf("hidden guidance does not say who sees the file:\n%s", guidance)
			}
		} else if !strings.Contains(guidance, "preferred_username") {
			t.Errorf("hidden guidance without a username does not say why:\n%s", guidance)
		}
	case "not_read_yet":
		if !strings.Contains(guidance, "has not read the repository yet") {
			t.Errorf("not-read-yet guidance:\n%s", guidance)
		}
	}

	showsLastCheck := state != "Superseded" && state != "Expired" && str(repo["instance_url"]) != ""
	if got := strings.Contains("\n"+guidance, "\nLast check: "); got != showsLastCheck {
		t.Errorf("last check shown = %t, want %t:\n%s", got, showsLastCheck, guidance)
	}
	if showsLastCheck && str(repo["last_checked_at"]) == "" && !hasLine(lastCheckNotYet) {
		t.Errorf("no last check line for a null last_checked_at:\n%s", guidance)
	}

	canVerify := (state == "Pending" || state == "Unverified") && str(repo["instance_url"]) != ""
	if got := strings.Contains(guidance, "hsctl verify repository "+id); got != canVerify {
		t.Errorf("verify hint shown = %t, want %t:\n%s", got, canVerify, guidance)
	}
	if canVerify && !strings.Contains(guidance, "up to one hour after the file is committed") {
		t.Errorf("verify hint does not say up to one hour:\n%s", guidance)
	}

	if v.withPR {
		if !strings.Contains(guidance, "Pull request 42 is open") || !hasLine("https://github.com/acme/app/pull/42") {
			t.Errorf("no pull request 42 with its link:\n%s", guidance)
		}
		if !strings.Contains(guidance, "Add <b>file</b>\ufffd[2J\ufffd") || !strings.Contains(guidance, "octo\ufffddev") {
			t.Errorf("pull request title or author not shown with U+FFFD:\n%q", guidance)
		}
	} else if strings.Contains(guidance, "Pull request") {
		t.Errorf("guidance shows a pull request without one:\n%s", guidance)
	}
	for _, r := range guidance {
		if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == 0x202e || r == 0x2066) {
			if !strings.Contains(fileContent, string(r)) {
				t.Errorf("guidance writes the control character %U", r)
			}
		}
	}
}

// hsctl get repository writes the JSON object to standard output and the
// guidance to standard error, for each guidance kind, in observe and enforce,
// with and without the challenge and the pull request, and exits 0.
// Verifies: CLI-RVER-01, CLI-RVER-01.02, CLI-RVER-01.04, CLI-RVER-01.05, CLI-RVER-01.06, CLI-RVER-05, PLAT-DATA-45.02, PLAT-DATA-45.03, PLAT-DATA-45.05, PLAT-DATA-45.06, PLAT-DATA-45.10
func TestGetRepositoryWritesJSONAndGuidance(t *testing.T) {
	for _, v := range variants(t) {
		t.Run(v.name(), func(t *testing.T) {
			body := v.body(t)
			repoServer(t, v.c.Username, map[string]func(http.ResponseWriter){
				"GET /api/hypershell/ext/repositories/r1": respondJSON(http.StatusOK, string(body)),
			})
			stdout, stderr, err := runCaptured(t, "get", "repository", "r1")
			if err != nil {
				t.Fatalf("get repository: %v\n%s", err, stderr)
			}
			doc, _ := oneJSONDocument(t, stdout).(map[string]interface{})
			if doc["verification_state"] != v.c.Repository["verification_state"] {
				t.Errorf("stdout verification_state = %v", doc["verification_state"])
			}
			if strings.Contains(stdout, "verification state") {
				t.Errorf("guidance is on standard output:\n%s", stdout)
			}
			checkGuidance(t, v, stderr)
		})
	}
}

// hsctl get repository of a registration that the user cannot see, and of an
// ID that names no Repository, gets 404: the same error on standard error
// apart from the ID, nothing on standard output, no guidance, and a non-zero
// exit.
// Verifies: CLI-RVER-01, CLI-RVER-01.08, CLI-RVER-05
func TestGetRepositoryNotFound(t *testing.T) {
	notFound := func(id string) func(http.ResponseWriter) {
		return respondJSON(http.StatusNotFound, `{"kind":"Error","code":"HYPERSHELL-7","reason":"Repository with id='`+id+`' not found"}`)
	}
	repoServer(t, "user-b", map[string]func(http.ResponseWriter){
		"GET /api/hypershell/ext/repositories/r1":      notFound("r1"),
		"GET /api/hypershell/ext/repositories/unknown": notFound("unknown"),
	})
	messages := map[string]string{}
	for _, id := range []string{"r1", "unknown"} {
		stdout, stderr, err := runCaptured(t, "get", "repository", id)
		if err == nil {
			t.Fatalf("get repository %s succeeded, want a non-zero exit", id)
		}
		if stdout != "" {
			t.Errorf("get repository %s wrote to standard output:\n%s", id, stdout)
		}
		if strings.Contains(stderr, "verification state") || strings.Contains(stderr, "hsctl verify repository") {
			t.Errorf("get repository %s wrote guidance:\n%s", id, stderr)
		}
		msg := err.Error()
		if !strings.Contains(msg, "repository registration "+id+" was not found") {
			t.Errorf("error = %q, want that the repository registration %s was not found", msg, id)
		}
		messages[id] = strings.ReplaceAll(msg, id, "<id>")
	}
	if messages["r1"] != messages["unknown"] {
		t.Errorf("errors differ: %q and %q", messages["r1"], messages["unknown"])
	}
}

func repositoryManifest() string {
	return `apiVersion: hypershell.redhat.io/v1
kind: Repository
metadata:
  name: app
spec:
  url: https://github.com/acme/app
  provider: github
`
}

// hsctl apply writes the guidance after the result line of each Repository it
// writes, to standard output in the text output, for each guidance kind and
// variant, and exits 0.
// Verifies: CLI-RVER-01, CLI-RVER-01.01, CLI-RVER-01.05, CLI-RVER-01.06, CLI-RVER-05
func TestApplyWritesGuidanceAfterTheResultLine(t *testing.T) {
	path := writeFile(t, t.TempDir(), "repository.yaml", repositoryManifest())
	for _, v := range variants(t) {
		t.Run(v.name(), func(t *testing.T) {
			body := v.body(t)
			repoServer(t, v.c.Username, map[string]func(http.ResponseWriter){
				"GET /api/hypershell/ext/repositories":  respondJSON(http.StatusOK, `{"kind":"RepositoryList","page":1,"size":0,"total":0,"items":[]}`),
				"POST /api/hypershell/ext/repositories": respondJSON(http.StatusCreated, string(body)),
			})
			stdout, stderr, err := runCaptured(t, "apply", "-f", path)
			if err != nil {
				t.Fatalf("apply: %v\n%s", err, stderr)
			}
			result := strings.Index(stdout, "repository/app created\n")
			state := strings.Index(stdout, "verification state")
			if result < 0 || state < result {
				t.Fatalf("the guidance does not follow the result line:\n%s", stdout)
			}
			checkGuidance(t, v, stdout[result:])
		})
	}
}

func pendingRepository(t *testing.T) []byte {
	t.Helper()
	for _, c := range loadGuidanceCases(t) {
		if c.Name == "add-file-one-owner-from-registrant" {
			c.Repository["verification_mode"] = "observe"
			data, err := json.Marshal(c.Repository)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	t.Fatal("golden case add-file-one-owner-from-registrant not found")
	return nil
}

// With -o json standard output is one JSON document and the guidance goes to
// standard error; --dry-run and a failed write show no guidance.
// Verifies: CLI-RVER-01, CLI-RVER-01.03, CLI-RVER-05
func TestApplyJSONDryRunAndFailedWrite(t *testing.T) {
	path := writeFile(t, t.TempDir(), "repository.yaml", repositoryManifest())
	emptyList := respondJSON(http.StatusOK, `{"kind":"RepositoryList","page":1,"size":0,"total":0,"items":[]}`)

	t.Run("json", func(t *testing.T) {
		repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"GET /api/hypershell/ext/repositories":  emptyList,
			"POST /api/hypershell/ext/repositories": respondJSON(http.StatusCreated, string(pendingRepository(t))),
		})
		stdout, stderr, err := runCaptured(t, "apply", "-f", path, "-o", "json")
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		oneJSONDocument(t, stdout)
		if !strings.Contains(stderr, "verification state Pending, reason AwaitingProof") || !strings.Contains(stderr, "hsctl verify repository r1") {
			t.Errorf("guidance is not on standard error:\n%s", stderr)
		}
	})
	t.Run("dry-run", func(t *testing.T) {
		requests, mu := repoServer(t, "user-a", nil)
		stdout, stderr, err := runCaptured(t, "apply", "-f", path, "--dry-run")
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if strings.Contains(stdout+stderr, "verification state") {
			t.Errorf("dry run shows guidance:\n%s%s", stdout, stderr)
		}
		mu.Lock()
		defer mu.Unlock()
		for _, r := range *requests {
			if r.method != http.MethodGet {
				t.Errorf("dry run sent %s %s", r.method, r.path)
			}
		}
	})
	t.Run("failed write", func(t *testing.T) {
		repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"GET /api/hypershell/ext/repositories":  emptyList,
			"POST /api/hypershell/ext/repositories": respondJSON(http.StatusInternalServerError, `{"code":"HYPERSHELL-500","reason":"boom"}`),
		})
		stdout, stderr, err := runCaptured(t, "apply", "-f", path)
		if err == nil {
			t.Fatal("apply of a failed write succeeded")
		}
		if strings.Contains(stdout+stderr, "verification state") {
			t.Errorf("failed write shows guidance:\n%s%s", stdout, stderr)
		}
	})
}

func verifyResponse(status int, retryAfter, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// hsctl verify repository sends an empty POST and handles each response row of
// CLI-RVER-02.
// Verifies: CLI-RVER-02, CLI-RVER-02.01, CLI-RVER-02.02, CLI-RVER-02.03, CLI-RVER-02.04, CLI-RVER-02.05, CLI-RVER-05, PLAT-DATA-45
func TestVerifyRepositoryResponses(t *testing.T) {
	const path = "/api/hypershell/ext/repositories/r1/verify"
	problem := func(code, reason string) string {
		return `{"kind":"Error","code":"` + code + `","reason":"` + reason + `"}`
	}
	for _, tc := range []struct {
		name       string
		alias      string
		respond    func(http.ResponseWriter)
		wantErr    bool
		wantStderr []string
		notStderr  []string
		denied     bool
	}{
		{name: "202", respond: verifyResponse(http.StatusAccepted, "", string(pendingRepository(t))),
			wantStderr: []string{"verification of repository r1 was requested", "within seconds", "also when HyperShell cannot read the repository",
				"hsctl get repository r1", "up to one hour after the file is committed"}},
		{name: "202 alias", alias: "repositories", respond: verifyResponse(http.StatusAccepted, "", string(pendingRepository(t))),
			wantStderr: []string{"was requested"}},
		{name: "429 Retry-After", respond: verifyResponse(http.StatusTooManyRequests, "40", problem("HYPERSHELL-429", "repository_verify_rate_limited: wait")),
			wantErr: true, wantStderr: []string{"repository_verify_rate_limited", "next check is possible in 40 seconds"}},
		{name: "429 no Retry-After", respond: verifyResponse(http.StatusTooManyRequests, "", problem("HYPERSHELL-429", "repository_verify_rate_limited: wait")),
			wantErr: true, wantStderr: []string{"repository_verify_rate_limited", "next check is possible in 60 seconds"}},
		{name: "429 bad Retry-After", respond: verifyResponse(http.StatusTooManyRequests, "-5", problem("HYPERSHELL-429", "repository_verify_rate_limited: wait")),
			wantErr: true, wantStderr: []string{"next check is possible in 60 seconds"}},
		{name: "429 date Retry-After", respond: verifyResponse(http.StatusTooManyRequests, "Wed, 21 Oct 2026 07:28:00 GMT", problem("HYPERSHELL-429", "repository_verify_rate_limited: wait")),
			wantErr: true, wantStderr: []string{"next check is possible in 60 seconds"}},
		{name: "409", respond: verifyResponse(http.StatusConflict, "", problem("HYPERSHELL-409", "repository_registration_closed: the registration is Expired")),
			wantErr: true, wantStderr: []string{"repository_registration_closed", "Superseded or Expired", "cannot verify", "new registration"}},
		{name: "503", respond: verifyResponse(http.StatusServiceUnavailable, "", problem("HYPERSHELL-503", "repository_verification_unavailable: HYPERSHELL_INSTANCE_URL is unset")),
			wantErr: true, wantStderr: []string{"repository_verification_unavailable", "verification is disabled on this instance"}},
		{name: "503 from a router", respond: verifyResponse(http.StatusServiceUnavailable, "", "upstream connect error"),
			wantErr: true, wantStderr: []string{"API returned 503", "upstream connect error"}, notStderr: []string{"disabled", "repository_verification_unavailable"}},
		{name: "503 other code", respond: verifyResponse(http.StatusServiceUnavailable, "", problem("HYPERSHELL-503", "session_store_unavailable: retry")),
			wantErr: true, wantStderr: []string{"API returned 503", "session_store_unavailable"}, notStderr: []string{"disabled"}},
		{name: "409 other code", respond: verifyResponse(http.StatusConflict, "", problem("HYPERSHELL-409", "conflict")),
			wantErr: true, wantStderr: []string{"API returned 409", "HYPERSHELL-409"}, notStderr: []string{"Superseded or Expired", "repository_registration_closed"}},
		{name: "403", respond: verifyResponse(http.StatusForbidden, "", problem("HYPERSHELL-403", "not allowed")),
			wantErr: true, denied: true, wantStderr: []string{"permission denied", "HYPERSHELL-403", "registrant", "owners", "platform admin"}},
		{name: "404", respond: verifyResponse(http.StatusNotFound, "", problem("HYPERSHELL-404", "not found")),
			wantErr: true, wantStderr: []string{"no repository has the ID r1", "API returned 404"}},
		{name: "500", respond: verifyResponse(http.StatusInternalServerError, "", problem("HYPERSHELL-500", "database unavailable")),
			wantErr: true, wantStderr: []string{"API returned 500", "HYPERSHELL-500", "database unavailable"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){"POST " + path: tc.respond})
			alias := tc.alias
			if alias == "" {
				alias = "repository"
			}
			stdout, stderr, err := runCaptured(t, "verify", alias, "r1")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}
			if err != nil {
				// main writes the error to standard error.
				stderr += err.Error()
				if stdout != "" {
					t.Errorf("refused request wrote standard output %q", stdout)
				}
			} else if doc, _ := oneJSONDocument(t, stdout).(map[string]interface{}); doc["id"] != "r1" {
				t.Errorf("stdout is not the repository: %s", stdout)
			}
			if tc.denied && !apierror.IsDenied(err) {
				t.Errorf("403 is not a denied operation: %v", err)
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
			mu.Lock()
			defer mu.Unlock()
			if len(*requests) != 1 || (*requests)[0].method != http.MethodPost || (*requests)[0].body != "" {
				t.Errorf("requests = %+v, want one POST with an empty body", *requests)
			}
		})
	}
}

const notRegisteredReason = `{"kind":"Error","code":"HYPERSHELL-400","reason":"repository_not_registered: acme/app has no Verified repository registration for the provider github"}`

const observeTrust = `{"kind":"CITrust","id":"t1","name":"app-ci","ci_provider_id":"p1","gateway_id":"g1","role":"openshell-user",` +
	`"subject":{"repository":"acme/app"},"registered_repository_id":"","repository_registration":"repository_not_registered",` +
	`"enforce_would_block":["repository_not_registered"]}`

func assertRegistrationSteps(t *testing.T, s string) {
	t.Helper()
	for _, want := range []string{"hsctl list repositories", "hsctl register repository <url>", "hsctl get repository <id>", "hsctl verify repository <id>"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing step %q:\n%s", want, s)
		}
	}
}

// A CITrust refused with repository_not_registered explains how to register
// and verify the repository, and a trust accepted in observe with a non-empty
// enforce_would_block gets an advisory that is not an error.
// Verifies: CLI-RVER-03, CLI-RVER-03.01, CLI-RVER-03.02, CLI-RVER-05
func TestCITrustNotRegisteredAndObserveAdvisory(t *testing.T) {
	t.Run("create refused", func(t *testing.T) {
		repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"POST /api/hypershell/ext/ci_trusts": respondJSON(http.StatusBadRequest, notRegisteredReason),
		})
		stdout, _, err := runCaptured(t, "create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "g1", "--role", "openshell-user", "--repository", "acme/app")
		if err == nil {
			t.Fatal("refused create succeeded")
		}
		if stdout != "" {
			t.Errorf("refused create wrote standard output %q", stdout)
		}
		msg := err.Error()
		for _, want := range []string{"acme/app", "repository_not_registered", "needs a Verified Repository registration"} {
			if !strings.Contains(msg, want) {
				t.Errorf("error does not contain %q:\n%s", want, msg)
			}
		}
		assertRegistrationSteps(t, msg)
	})
	t.Run("create observe", func(t *testing.T) {
		repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"POST /api/hypershell/ext/ci_trusts": respondJSON(http.StatusCreated, observeTrust),
		})
		stdout, stderr, err := runCaptured(t, "create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "g1", "--role", "openshell-user", "--repository", "acme/app")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if doc, _ := oneJSONDocument(t, stdout).(map[string]interface{}); doc["id"] != "t1" {
			t.Errorf("stdout is not the trust: %s", stdout)
		}
		for _, want := range []string{"not enforced on this instance", "repository_not_registered", "would refuse this trust"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("advisory does not contain %q:\n%s", want, stderr)
			}
		}
		assertRegistrationSteps(t, stderr)
		for _, line := range strings.Split(stderr, "\n") {
			if strings.HasPrefix(line, "Error") || strings.HasPrefix(line, "Warning") {
				t.Errorf("advisory line reads as an error: %q", line)
			}
		}
	})
	t.Run("create verified has no advisory", func(t *testing.T) {
		verified := strings.Replace(observeTrust, `"enforce_would_block":["repository_not_registered"]`, `"enforce_would_block":[]`, 1)
		repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"POST /api/hypershell/ext/ci_trusts": respondJSON(http.StatusCreated, verified),
		})
		_, stderr, err := runCaptured(t, "create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "g1", "--role", "openshell-user", "--repository", "acme/app")
		if err != nil || strings.Contains(stderr, "Advisory") {
			t.Errorf("err = %v, stderr = %q", err, stderr)
		}
	})

	manifest := `apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: app-ci
spec:
  ci_provider_id: p1
  gateway_id: g1
  role: openshell-user
  subject:
    repository: acme/app
---
apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-a
`
	path := writeFile(t, t.TempDir(), "trust.yaml", manifest)
	emptyTrusts := respondJSON(http.StatusOK, `{"kind":"CITrustList","page":1,"size":0,"total":0,"items":[]}`)
	emptyGateways := respondJSON(http.StatusOK, `{"kind":"GatewayList","page":1,"size":0,"total":0,"items":[]}`)

	t.Run("apply refused continues", func(t *testing.T) {
		requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"GET /api/hypershell/ext/ci_trusts":  emptyTrusts,
			"POST /api/hypershell/ext/ci_trusts": respondJSON(http.StatusBadRequest, notRegisteredReason),
			"GET /api/hypershell/v1/gateways":    emptyGateways,
			"POST /api/hypershell/v1/gateways":   respondJSON(http.StatusCreated, `{"id":"g2","name":"gw-a"}`),
		})
		stdout, stderr, err := runCaptured(t, "apply", "-f", path)
		if err == nil {
			t.Fatal("apply with a refused trust succeeded")
		}
		if !strings.Contains(stdout, "gateway/gw-a created") {
			t.Errorf("apply did not continue with the gateway:\n%s", stdout)
		}
		for _, want := range []string{"CITrust/app-ci", "acme/app", "repository_not_registered"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("stderr does not contain %q:\n%s", want, stderr)
			}
		}
		assertRegistrationSteps(t, stderr)
		mu.Lock()
		defer mu.Unlock()
		var gatewayPosted bool
		for _, r := range *requests {
			gatewayPosted = gatewayPosted || (r.method == http.MethodPost && r.path == "/api/hypershell/v1/gateways")
		}
		if !gatewayPosted {
			t.Error("apply did not write the gateway after the refused trust")
		}
	})
	t.Run("apply observe advisory", func(t *testing.T) {
		repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"GET /api/hypershell/ext/ci_trusts":  emptyTrusts,
			"POST /api/hypershell/ext/ci_trusts": respondJSON(http.StatusCreated, observeTrust),
			"GET /api/hypershell/v1/gateways":    emptyGateways,
			"POST /api/hypershell/v1/gateways":   respondJSON(http.StatusCreated, `{"id":"g2","name":"gw-a"}`),
		})
		stdout, stderr, err := runCaptured(t, "apply", "-f", path, "-o", "json")
		if err != nil {
			t.Fatalf("apply: %v\n%s", err, stderr)
		}
		oneJSONDocument(t, stdout)
		if !strings.Contains(stderr, "not enforced on this instance") || !strings.Contains(stderr, "would refuse this trust") {
			t.Errorf("no advisory on standard error:\n%s", stderr)
		}
		assertRegistrationSteps(t, stderr)
	})
}

// hsctl list repositories shows the verification state and reason by default,
// and no challenge column.
// Verifies: CLI-RVER-04, CLI-RVER-04.01, CLI-RVER-05
func TestListRepositoriesDefaultColumns(t *testing.T) {
	want := "id, name, url, provider, verification_state, verification_reason, status, created_at"
	if repositories.DefaultColumns != want {
		t.Errorf("default columns = %q, want %q", repositories.DefaultColumns, want)
	}
	if def := repositories.Cmd.Flag("columns").DefValue; def != want || strings.Contains(def, "challenge") {
		t.Errorf("--columns default = %q", def)
	}
	list := `{"kind":"RepositoryList","page":1,"size":2,"total":2,"items":[` +
		`{"id":"r1","name":"app","url":"https://github.com/acme/app","provider":"github","verification_state":"Pending","verification_reason":"RegistrationFileMissing","challenge":"hsrc_secret"},` +
		`{"id":"r2","name":"lib","url":"https://github.com/acme/lib","provider":"github","verification_state":"Verified","verification_reason":"Verified"}]}`
	repoServer(t, "user-b", map[string]func(http.ResponseWriter){
		"GET /api/hypershell/ext/repositories": respondJSON(http.StatusOK, list),
	})
	stdout, _, err := runCaptured(t, "list", "repositories")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 3 {
		t.Fatalf("table = %q, want a header and two rows", stdout)
	}
	for _, header := range []string{"VERIFICATION STATE", "VERIFICATION REASON"} {
		if !strings.Contains(lines[0], header) {
			t.Errorf("header %q missing: %q", header, lines[0])
		}
	}
	if strings.Contains(stdout, "CHALLENGE") || strings.Contains(stdout, "hsrc_secret") {
		t.Errorf("table shows the challenge:\n%s", stdout)
	}
	if !strings.Contains(lines[1], "Pending") || !strings.Contains(lines[1], "RegistrationFileMissing") {
		t.Errorf("row of r1 = %q", lines[1])
	}
	if strings.Count(lines[2], "Verified") != 2 {
		t.Errorf("row of r2 = %q", lines[2])
	}
	// --columns still selects other fields.
	stdout, _, err = runCaptured(t, "list", "repositories", "--columns", "id,registrant")
	if err != nil || !strings.Contains(stdout, "REGISTRANT") || strings.Contains(stdout, "VERIFICATION STATE") {
		t.Errorf("--columns: err = %v\n%s", err, stdout)
	}
}

// Without a preferred_username, as in the browser build, only a registration
// with no owners and no registrant is Hidden; R1 still gets its file content.
// Verifies: CLI-RVER-01.07, CLI-WASM-04
func TestGuidanceWithoutUsername(t *testing.T) {
	cases := map[string]guidanceCase{}
	for _, c := range loadGuidanceCases(t) {
		cases[c.Name] = c
	}
	r1, r2 := cases["add-file-one-owner-from-registrant"], cases["hidden-no-username"]
	if r1.Expected.FileContent == nil || r2.Repository == nil {
		t.Fatal("golden cases add-file-one-owner-from-registrant and hidden-no-username are needed")
	}
	for _, tc := range []struct {
		c      guidanceCase
		hidden bool
	}{{r1, false}, {r2, true}} {
		body, err := json.Marshal(tc.c.Repository)
		if err != nil {
			t.Fatal(err)
		}
		repoServer(t, "", map[string]func(http.ResponseWriter){
			"GET /api/hypershell/ext/repositories/r1": respondJSON(http.StatusOK, string(body)),
		})
		_, stderr, err := runCaptured(t, "get", "repository", "r1")
		if err != nil {
			t.Fatalf("%s: %v", tc.c.Name, err)
		}
		hasFile := strings.Contains(stderr, "apiVersion:") || strings.Contains(stderr, "https://github.com/")
		if tc.hidden && (hasFile || !strings.Contains(stderr, "preferred_username")) {
			t.Errorf("%s is not Hidden:\n%s", tc.c.Name, stderr)
		}
		if !tc.hidden && !strings.Contains(stderr, "\n\n"+*tc.c.Expected.FileContent+"\n") {
			t.Errorf("%s has no file content:\n%s", tc.c.Name, stderr)
		}
	}
}

const lastCheckNotYet = "Last check: HyperShell has not checked the repository yet."

// lastCheckRepository is the Pending R1 of PLAT-DATA-45.09 in observe: the
// golden case add-file-one-owner-from-registrant with the reason
// RegistrationFileMissing and the fields in set; a nil value is JSON null.
func lastCheckRepository(t *testing.T, set map[string]interface{}) []byte {
	t.Helper()
	repo := map[string]interface{}{}
	if err := json.Unmarshal(pendingRepository(t), &repo); err != nil {
		t.Fatal(err)
	}
	repo["verification_reason"] = "RegistrationFileMissing"
	for k, v := range set {
		repo[k] = v
	}
	data, err := json.Marshal(repo)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// getGuidance runs hsctl get repository r1 against body and returns standard
// output and the guidance on standard error.
func getGuidance(t *testing.T, body []byte) (string, string) {
	t.Helper()
	repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"GET /api/hypershell/ext/repositories/r1": respondJSON(http.StatusOK, string(body)),
	})
	stdout, stderr, err := runCaptured(t, "get", "repository", "r1")
	if err != nil {
		t.Fatalf("get repository: %v\n%s", err, stderr)
	}
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "Error") || strings.HasPrefix(line, "Warning") {
			t.Errorf("observe guidance line starts with Error or Warning: %q", line)
		}
	}
	return stdout, stderr
}

const (
	failedRead   = "HyperShell could not read the repository at that check"
	fromLastRead = "The verification state and reason come from the last check that read the repository."
	triesAgain   = "HyperShell tries again at the next check: a verification request, the hourly drift re-check, or the end of a forge rate-limit backoff."
	replaceCred  = "The forge rejected the HyperShell forge credential. A platform operator needs to replace it."
)

// The guidance shows the last check for each last_check_reason, for a null
// last_checked_at, and for an unanswered verification request, after the pull
// request and before the verification request command; it writes
// last_check_message with U+FFFD for control and bidirectional characters, and
// keeps the guidance kind of verification_reason. A closed registration and an
// instance without an instance URL show no last check.
// Verifies: CLI-RVER-01, CLI-RVER-05, PLAT-DATA-45, PLAT-DATA-45.09, PLAT-DATA-43
func TestGuidanceShowsTheLastCheck(t *testing.T) {
	const checked = "2026-12-14T20:54:02.123456Z"
	for _, tc := range []struct {
		name string
		set  map[string]interface{}
		want []string
		not  []string
	}{
		{name: "null last_checked_at", set: map[string]interface{}{"last_checked_at": nil, "last_check_reason": ""},
			want: []string{lastCheckNotYet}, not: []string{failedRead, "has not answered"}},
		{name: "absent last_checked_at", set: map[string]interface{}{},
			want: []string{lastCheckNotYet}},
		{name: "Observed", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "Observed"},
			want: []string{"Last check: 2026-12-14T20:54:02Z"}, not: []string{failedRead, triesAgain, replaceCred, lastCheckNotYet}},
		{name: "Observed with an offset", set: map[string]interface{}{"last_checked_at": "2026-12-14T21:54:02+01:00", "last_check_reason": "Observed"},
			want: []string{"Last check: 2026-12-14T20:54:02Z"}},
		{name: "ForgeUnavailable", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "ForgeUnavailable",
			"last_check_message": "The read of the default-branch commit failed\u001b[2J\u202e with a forge server error.\nError: injected"},
			want: []string{"Last check: 2026-12-14T20:54:02Z", failedRead + " (reason ForgeUnavailable).",
				"Message: The read of the default-branch commit failed\ufffd[2J\ufffd with a forge server error.\ufffdError: injected",
				fromLastRead, triesAgain},
			not: []string{replaceCred}},
		{name: "ForgeCredentialRejected", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "ForgeCredentialRejected",
			"last_check_message": "The forge rejected the credential for the read of the default-branch commit."},
			want: []string{"Last check: 2026-12-14T20:54:02Z", failedRead + " (reason ForgeCredentialRejected).",
				"Message: The forge rejected the credential for the read of the default-branch commit.", replaceCred, fromLastRead, triesAgain}},
		{name: "unknown reason", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "ForgeMelted\u202e"},
			want: []string{"Last check: 2026-12-14T20:54:02Z (reason ForgeMelted\ufffd)"}, not: []string{failedRead, triesAgain, fromLastRead}},
		{name: "unanswered request", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "Observed",
			"verification_requested_at": "2026-12-14T20:55:00.5Z", "verification_request_answered_at": nil},
			want: []string{"Last check: 2026-12-14T20:54:02Z", "HyperShell has not answered the verification request of 2026-12-14T20:55:00Z yet."}},
		{name: "request answered before it", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "ForgeUnavailable",
			"verification_requested_at": "2026-12-14T20:55:00Z", "verification_request_answered_at": checked},
			want: []string{failedRead + " (reason ForgeUnavailable).", "HyperShell has not answered the verification request of 2026-12-14T20:55:00Z yet."}},
		{name: "answered request", set: map[string]interface{}{"last_checked_at": checked, "last_check_reason": "ForgeUnavailable",
			"verification_requested_at": "2026-12-14T20:53:27Z", "verification_request_answered_at": checked},
			want: []string{failedRead + " (reason ForgeUnavailable).", triesAgain}, not: []string{"has not answered"}},
		{name: "Verified", set: map[string]interface{}{"verification_state": "Verified", "verification_reason": "", "last_checked_at": checked,
			"last_check_reason": "ForgeUnavailable"},
			want: []string{"Last check: 2026-12-14T20:54:02Z", failedRead + " (reason ForgeUnavailable)."}},
		{name: "Superseded", set: map[string]interface{}{"verification_state": "Superseded", "last_checked_at": checked, "last_check_reason": "ForgeUnavailable",
			"verification_requested_at": "2026-12-14T20:55:00Z"},
			not: []string{"Last check:", failedRead, "has not answered"}},
		{name: "Expired", set: map[string]interface{}{"verification_state": "Expired", "last_checked_at": nil},
			not: []string{"Last check:"}},
		{name: "no instance URL", set: map[string]interface{}{"instance_url": "", "last_checked_at": checked, "last_check_reason": "Observed"},
			not: []string{"Last check:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, guidance := getGuidance(t, lastCheckRepository(t, tc.set))
			doc, _ := oneJSONDocument(t, stdout).(map[string]interface{})
			for k, v := range tc.set {
				if fmt.Sprint(doc[k]) != fmt.Sprint(v) {
					t.Errorf("stdout %s = %v, want %v", k, doc[k], v)
				}
			}
			for _, want := range tc.want {
				if !strings.Contains("\n"+guidance, "\n"+want+"\n") {
					t.Errorf("guidance has no line %q:\n%s", want, guidance)
				}
			}
			for _, unwanted := range tc.not {
				if strings.Contains(guidance, unwanted) {
					t.Errorf("guidance contains %q:\n%s", unwanted, guidance)
				}
			}
		})
	}

	t.Run("order and kind", func(t *testing.T) {
		_, guidance := getGuidance(t, lastCheckRepository(t, map[string]interface{}{
			"last_checked_at": checked, "last_check_reason": "ForgeUnavailable",
			"pull_request": map[string]interface{}{"number": 42, "url": "https://github.com/acme/app/pull/42", "title": "Add file", "author": "octo"},
		}))
		pr, last, verify := strings.Index(guidance, "Pull request 42"), strings.Index(guidance, "\nLast check: "), strings.Index(guidance, "hsctl verify repository r1")
		if pr < 0 || last < pr || verify < last {
			t.Errorf("the last check is not between the pull request and the verification request:\n%s", guidance)
		}
		if !strings.Contains(guidance, "https://github.com/acme/app/new/main?filename=") {
			t.Errorf("a failed check changed the guidance kind Add the file:\n%s", guidance)
		}
	})
}

// A failed check is shown with the time of the check, under the guidance kind
// of verification_reason.
// Verifies: CLI-RVER-01.09, PLAT-DATA-45.09
func TestFailedCheckIsShownWithTheTimeOfTheCheck(t *testing.T) {
	const message = "The forge rejected the HyperShell forge credential for the read of the default-branch commit."
	var newFileLink, fileContent string
	for _, c := range loadGuidanceCases(t) {
		if c.Name == "add-file-one-owner-from-registrant" {
			newFileLink, fileContent = *c.Expected.NewFileLink, *c.Expected.FileContent
		}
	}
	stdout, guidance := getGuidance(t, lastCheckRepository(t, map[string]interface{}{
		"last_checked_at": "2026-12-14T20:54:02Z", "last_check_reason": "ForgeCredentialRejected", "last_check_message": message,
	}))
	doc, _ := oneJSONDocument(t, stdout).(map[string]interface{})
	if doc["last_checked_at"] != "2026-12-14T20:54:02Z" || doc["last_check_reason"] != "ForgeCredentialRejected" || doc["last_check_message"] != message {
		t.Errorf("stdout does not carry the last check: %s", stdout)
	}
	want := "Last check: 2026-12-14T20:54:02Z\n" +
		failedRead + " (reason ForgeCredentialRejected).\n" +
		"Message: " + message + "\n" +
		replaceCred + "\n" +
		fromLastRead + "\n" +
		triesAgain + "\n"
	if !strings.Contains(guidance, want) {
		t.Errorf("guidance has no failed check:\n%s\nwant\n%s", guidance, want)
	}
	if !strings.Contains(guidance, "\n\n"+fileContent+"\n") || !strings.Contains(guidance, "\n"+newFileLink+"\n") {
		t.Errorf("guidance has no file content and new-file link of Add the file:\n%s", guidance)
	}
}

// hsctl verify repository runs in the browser build too: it is not local-only.
// Verifies: CLI-RVER-02, CLI-WASM-04
func TestVerifyRepositoryIsNotLocalOnly(t *testing.T) {
	for _, path := range []string{"verify", "verify repository"} {
		if commands.IsLocalOnlyPath(path) {
			t.Errorf("hsctl %s is local-only", path)
		}
	}
}

const notVerifiedTrust = `{"kind":"CITrust","id":"t1","name":"app-ci","ci_provider_id":"p1","gateway_id":"g1","role":"openshell-user",` +
	`"subject":{"repository":"acme/app"},"registered_repository_id":"r1","repository_registration":"repository_not_verified",` +
	`"enforce_would_block":["repository_not_verified"]}`

// A CITrust carries enforce_would_block in both modes. For
// repository_not_verified hsctl reads the mode of the linked Repository once:
// observe gives the observe advisory, enforce a note that the broker refuses the
// trust until the registration is Verified, and a failed read a note that claims
// no mode. None of them is an error, and the command exits 0.
// Verifies: CLI-RVER-03, CLI-RVER-03.02, PLAT-DATA-42
func TestCITrustNotVerifiedAdvisoryFollowsTheMode(t *testing.T) {
	pending := func(mode string) func(http.ResponseWriter) {
		return respondJSON(http.StatusOK, `{"id":"r1","name":"app","verification_state":"Pending","verification_mode":"`+mode+`"}`)
	}
	for _, tc := range []struct {
		name     string
		get      func(http.ResponseWriter)
		want     []string
		notWant  []string
		manifest bool
	}{
		{name: "observe", get: pending("observe"),
			want: []string{"Advisory for CI trust app-ci", "not enforced on this instance", "repository_not_verified", "would refuse this trust"}},
		{name: "enforce", get: pending("enforce"),
			want:    []string{"Note for CI trust app-ci", "registration r1 of acme/app is not Verified", "This instance is in the mode enforce", "the CI token broker refuses this trust until the Repository registration is Verified", "hsctl get repository r1", "hsctl verify repository r1"},
			notWant: []string{"not enforced"}},
		{name: "get fails", get: respondJSON(http.StatusInternalServerError, `{"code":"HYPERSHELL-500","reason":"boom"}`),
			want:    []string{"Note for CI trust app-ci", "On an instance in the mode enforce, the CI token broker refuses this trust until the Repository registration is Verified", "hsctl verify repository r1"},
			notWant: []string{"not enforced", "This instance is in the mode enforce"}},
		{name: "registration not visible", get: respondJSON(http.StatusNotFound, `{"code":"HYPERSHELL-7","reason":"Repository with id='r1' not found"}`),
			want:    []string{"Note for CI trust app-ci", "On an instance in the mode enforce, the CI token broker refuses this trust until the Repository registration is Verified"},
			notWant: []string{"not enforced", "This instance is in the mode enforce"}},
		{name: "unknown mode", get: pending(""),
			want:    []string{"On an instance in the mode enforce, the CI token broker refuses this trust"},
			notWant: []string{"not enforced", "This instance is in the mode enforce"}},
		{name: "enforce apply", get: pending("enforce"), manifest: true,
			want:    []string{"This instance is in the mode enforce", "hsctl verify repository r1"},
			notWant: []string{"not enforced"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
				"GET /api/hypershell/ext/ci_trusts":       respondJSON(http.StatusOK, `{"kind":"CITrustList","page":1,"size":0,"total":0,"items":[]}`),
				"POST /api/hypershell/ext/ci_trusts":      respondJSON(http.StatusCreated, notVerifiedTrust),
				"GET /api/hypershell/ext/repositories/r1": tc.get,
			})
			argv := []string{"create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "g1", "--role", "openshell-user", "--repository", "acme/app"}
			if tc.manifest {
				path := writeFile(t, t.TempDir(), "trust.yaml", "apiVersion: hypershell.redhat.io/v1\nkind: CITrust\nmetadata:\n  name: app-ci\n"+
					"spec:\n  ci_provider_id: p1\n  gateway_id: g1\n  role: openshell-user\n  subject:\n    repository: acme/app\n")
				argv = []string{"apply", "-f", path}
			}
			stdout, stderr, err := runCaptured(t, argv...)
			if err != nil {
				t.Fatalf("%v: %v\n%s", argv, err, stderr)
			}
			if !tc.manifest {
				if doc, _ := oneJSONDocument(t, stdout).(map[string]interface{}); doc["id"] != "t1" {
					t.Errorf("stdout is not the trust: %s", stdout)
				}
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr does not contain %q:\n%s", want, stderr)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(stderr, notWant) {
					t.Errorf("stderr contains %q:\n%s", notWant, stderr)
				}
			}
			for _, line := range strings.Split(stderr, "\n") {
				if strings.HasPrefix(line, "Error") || strings.HasPrefix(line, "Warning") {
					t.Errorf("line reads as an error: %q", line)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			gets := 0
			for _, r := range *requests {
				if r.method == http.MethodGet && r.path == "/api/hypershell/ext/repositories/r1" {
					gets++
				}
			}
			if gets != 1 {
				t.Errorf("hsctl read the repository %d times, want once", gets)
			}
		})
	}
}

// A trust with repository_not_registered was created, so the instance is in
// observe (enforce refuses such a create): hsctl writes the observe advisory
// without reading a Repository.
// Verifies: CLI-RVER-03.02, PLAT-DATA-42
func TestCITrustNotRegisteredAdvisoryReadsNoRepository(t *testing.T) {
	requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"POST /api/hypershell/ext/ci_trusts": respondJSON(http.StatusCreated, observeTrust),
	})
	_, stderr, err := runCaptured(t, "create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "g1", "--role", "openshell-user", "--repository", "acme/app")
	if err != nil || !strings.Contains(stderr, "not enforced on this instance") {
		t.Fatalf("err = %v, stderr:\n%s", err, stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 1 {
		t.Errorf("requests = %+v, want only the POST", *requests)
	}
}

// An update that keeps repository_not_registered succeeds in enforce too
// (PLAT-DATA-42.04), so hsctl apply does not say that the rule is not
// enforced: it writes the note that claims neither mode, with the steps.
// Verifies: CLI-RVER-03, CLI-RVER-03.03, PLAT-DATA-42.04
func TestCITrustUpdateNotRegisteredClaimsNoMode(t *testing.T) {
	existing := `{"kind":"CITrustList","page":1,"size":1,"total":1,"items":[` + observeTrust + `]}`
	updated := strings.Replace(observeTrust, `"role":"openshell-user"`, `"role":"openshell-admin"`, 1)
	requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"GET /api/hypershell/ext/ci_trusts":      respondJSON(http.StatusOK, existing),
		"PATCH /api/hypershell/ext/ci_trusts/t1": respondJSON(http.StatusOK, updated),
	})
	path := writeFile(t, t.TempDir(), "trust.yaml", "apiVersion: hypershell.redhat.io/v1\nkind: CITrust\nmetadata:\n  name: app-ci\n"+
		"spec:\n  ci_provider_id: p1\n  gateway_id: g1\n  role: openshell-admin\n  subject:\n    repository: acme/app\n")
	stdout, stderr, err := runCaptured(t, "apply", "-f", path)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "citrust/app-ci configured") {
		t.Errorf("apply did not update the trust:\n%s", stdout)
	}
	for _, want := range []string{"Note for CI trust app-ci", "repository_not_registered", "On an instance in the mode enforce"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, stderr)
		}
	}
	assertRegistrationSteps(t, stderr)
	for _, notWant := range []string{"not enforced", "This instance is in the mode enforce"} {
		if strings.Contains(stderr, notWant) {
			t.Errorf("stderr contains %q:\n%s", notWant, stderr)
		}
	}
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "Error") || strings.HasPrefix(line, "Warning") {
			t.Errorf("line reads as an error: %q", line)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	var patched bool
	for _, r := range *requests {
		patched = patched || (r.method == http.MethodPatch && r.path == "/api/hypershell/ext/ci_trusts/t1")
		if r.method == http.MethodGet && strings.HasPrefix(r.path, "/api/hypershell/ext/repositories") {
			t.Errorf("hsctl read a repository: %+v", r)
		}
	}
	if !patched {
		t.Errorf("requests = %+v, want a PATCH of the trust", *requests)
	}
}

// A trust whose registered_repository_id names a deleted Repository reads as
// repository_not_registered and keeps the ID (PLAT-DATA-42). That
// registration can no longer be read or verified, so hsctl gives the steps to
// register the repository and does not name the stored ID.
// Verifies: CLI-RVER-03, CLI-RVER-03.04, PLAT-DATA-42
func TestCITrustDeletedRegistrationIsNotNamed(t *testing.T) {
	stored := strings.Replace(observeTrust, `"registered_repository_id":""`, `"registered_repository_id":"r-deleted"`, 1)
	existing := `{"kind":"CITrustList","page":1,"size":1,"total":1,"items":[` + stored + `]}`
	updated := strings.Replace(stored, `"role":"openshell-user"`, `"role":"openshell-admin"`, 1)
	requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"GET /api/hypershell/ext/ci_trusts":      respondJSON(http.StatusOK, existing),
		"PATCH /api/hypershell/ext/ci_trusts/t1": respondJSON(http.StatusOK, updated),
	})
	path := writeFile(t, t.TempDir(), "trust.yaml", "apiVersion: hypershell.redhat.io/v1\nkind: CITrust\nmetadata:\n  name: app-ci\n"+
		"spec:\n  ci_provider_id: p1\n  gateway_id: g1\n  role: openshell-admin\n  subject:\n    repository: acme/app\n")
	_, stderr, err := runCaptured(t, "apply", "-f", path)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "repository_not_registered") {
		t.Errorf("stderr does not name repository_not_registered:\n%s", stderr)
	}
	assertRegistrationSteps(t, stderr)
	for _, notWant := range []string{"r-deleted", "not enforced", "The trust needs no change"} {
		if strings.Contains(stderr, notWant) {
			t.Errorf("stderr contains %q:\n%s", notWant, stderr)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, r := range *requests {
		if r.method == http.MethodGet && strings.HasPrefix(r.path, "/api/hypershell/ext/repositories") {
			t.Errorf("hsctl read a repository: %+v", r)
		}
	}
}
