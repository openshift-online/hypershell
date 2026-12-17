//go:build js && wasm

package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall/js"
	"testing"
	"time"

	"github.com/spf13/pflag"
)

const testOrigin = "https://console.example.com"

func TestMain(m *testing.M) {
	// A dedicated worker has the page location; the Node.js test runner has none.
	js.Global().Set("location", js.ValueOf(map[string]any{"origin": testOrigin}))
	os.Exit(m.Run())
}

// recordedRequest is one request the module sent.
type recordedRequest struct {
	method string
	url    string
	header http.Header
}

// recorder is the http.RoundTripper of the tests. Go disables the fetch
// transport under Node.js, so the tests inject this one where the worker uses
// http.DefaultTransport.
type recorder struct {
	mu       sync.Mutex
	requests []recordedRequest
	respond  func(*http.Request) (*http.Response, error)
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.requests = append(r.requests, recordedRequest{method: req.Method, url: req.URL.String(), header: req.Header.Clone()})
	respond := r.respond
	r.mu.Unlock()
	if req.Body != nil {
		_ = req.Body.Close()
	}
	if respond == nil {
		return jsonResponse(req, http.StatusOK, `{"kind":"GatewayList","page":1,"size":0,"total":0,"items":[]}`), nil
	}
	return respond(req)
}

func (r *recorder) sent() []recordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedRequest(nil), r.requests...)
}

func jsonResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

// install makes a bridge with the recorder the global hsctlRun, as main does.
func install(t *testing.T) *recorder {
	t.Helper()
	rec := &recorder{}
	fn := newBridge(rec).jsFunc()
	js.Global().Set("hsctlRun", fn)
	t.Cleanup(func() {
		js.Global().Delete("hsctlRun")
		fn.Release()
	})
	return rec
}

type runResult struct {
	stdout, stderr string
	exitCode       int
	mutated        bool
}

// call calls the global hsctlRun like the worker script does and waits for the
// promise.
func call(t *testing.T, args ...any) js.Value {
	t.Helper()
	return js.Global().Call("hsctlRun", args...)
}

func await(t *testing.T, promise js.Value) runResult {
	t.Helper()
	done := make(chan js.Value, 1)
	then := js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- args[0]
		return nil
	})
	defer then.Release()
	promise.Call("then", then)
	select {
	case v := <-done:
		for _, key := range []string{"stdout", "stderr"} {
			if v.Get(key).Type() != js.TypeString {
				t.Fatalf("result %s is %s, want a string", key, v.Get(key).Type())
			}
		}
		if v.Get("exitCode").Type() != js.TypeNumber || v.Get("mutated").Type() != js.TypeBoolean {
			t.Fatalf("result exitCode/mutated have types %s/%s, want number/boolean", v.Get("exitCode").Type(), v.Get("mutated").Type())
		}
		return runResult{
			stdout:   v.Get("stdout").String(),
			stderr:   v.Get("stderr").String(),
			exitCode: v.Get("exitCode").Int(),
			mutated:  v.Get("mutated").Bool(),
		}
	case <-time.After(30 * time.Second):
		t.Fatal("hsctlRun did not resolve")
		return runResult{}
	}
}

func run(t *testing.T, argv ...string) runResult {
	t.Helper()
	values := make([]any, len(argv))
	for i, arg := range argv {
		values[i] = arg
	}
	return await(t, call(t, js.ValueOf(values)))
}

// Verifies: CLI-WASM-02, CLI-WASM-06
func TestBridgeRejectsInvalidArgv(t *testing.T) {
	rec := install(t)
	for name, args := range map[string][]any{
		"no argument":       {},
		"string":            {"list gateways"},
		"number":            {42},
		"object":            {map[string]any{"0": "list"}},
		"non-string item":   {[]any{"list", 7}},
		"two arrays":        {[]any{"list"}, []any{"gateways"}},
		"null item":         {[]any{"list", nil}},
		"undefined (empty)": {js.Undefined()},
		"number stdin":      {[]any{"apply", "-f", "-"}, 42},
		"null stdin":        {[]any{"apply", "-f", "-"}, nil},
		"array stdin":       {[]any{"apply", "-f", "-"}, []any{"kind: Repository"}},
		"three arguments":   {[]any{"apply", "-f", "-"}, "kind: Repository\n", "x"},
	} {
		t.Run(name, func(t *testing.T) {
			res := await(t, call(t, args...))
			if res.exitCode != 2 {
				t.Errorf("exit code = %d, want 2", res.exitCode)
			}
			if !strings.Contains(res.stderr, "array of strings") {
				t.Errorf("stderr = %q, want a usage message", res.stderr)
			}
			if res.stdout != "" || res.mutated {
				t.Errorf("stdout = %q, mutated = %t, want empty and false", res.stdout, res.mutated)
			}
		})
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %d requests for invalid input, want none", len(sent))
	}
	if js.Global().Get("hsctlRun").Type() != js.TypeFunction {
		t.Error("hsctlRun is not a global function")
	}
}

// Verifies: CLI-WASM-02.04, CLI-WASM-06
func TestNonStringStdinIsAUsageError(t *testing.T) {
	rec := install(t)
	res := await(t, call(t, js.ValueOf([]any{"apply", "-f", "-"}), 42))
	if res.exitCode != 2 || !strings.Contains(res.stderr, "stdin is optional and must be a string") {
		t.Errorf("hsctlRun with stdin 42 = %+v, want exit code 2 and the usage message", res)
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}

	// An undefined stdin is the same as no stdin.
	res = await(t, call(t, js.ValueOf([]any{"list", "gateways"}), js.Undefined()))
	if res.exitCode != 0 {
		t.Errorf("list gateways with undefined stdin = %+v, want success", res)
	}
}

// Verifies: CLI-WASM-02.01, CLI-WASM-06
func TestFlagsDoNotLeakBetweenCalls(t *testing.T) {
	rec := install(t)
	if res := run(t, "list", "gateways", "--search", "name like 'prod%'"); res.exitCode != 0 {
		t.Fatalf("first call failed: %+v", res)
	}
	if res := run(t, "list", "gateways"); res.exitCode != 0 {
		t.Fatalf("second call failed: %+v", res)
	}
	sent := rec.sent()
	if len(sent) != 2 {
		t.Fatalf("sent %d requests, want 2", len(sent))
	}
	if !strings.Contains(sent[0].url, "search=") {
		t.Errorf("first request %s carries no search filter", sent[0].url)
	}
	if strings.Contains(sent[1].url, "search") {
		t.Errorf("second request %s carries the search filter of the first call", sent[1].url)
	}
}

// Verifies: CLI-WASM-02, CLI-WASM-06
func TestCallWhileBusyResolvesAtOnce(t *testing.T) {
	rec := install(t)
	release := make(chan struct{})
	rec.respond = func(req *http.Request) (*http.Response, error) {
		<-release
		return jsonResponse(req, http.StatusOK, `{"kind":"GatewayList","page":1,"size":0,"total":0,"items":[]}`), nil
	}

	first := call(t, js.ValueOf([]any{"list", "gateways"}))
	busy := await(t, call(t, js.ValueOf([]any{"delete", "gateway", "3f2a", "--yes"})))
	if busy.exitCode != 1 || !strings.Contains(busy.stderr, "still running") {
		t.Errorf("busy call = %+v, want exit code 1 and a busy message", busy)
	}
	if busy.mutated {
		t.Error("busy call reports mutated")
	}
	close(release)
	if res := await(t, first); res.exitCode != 0 {
		t.Fatalf("first call = %+v, want success", res)
	}
	sent := rec.sent()
	if len(sent) != 1 || sent[0].method != http.MethodGet {
		t.Errorf("sent %+v, want only the GET of the first call", sent)
	}

	// The next call after the first finished runs again.
	rec.respond = nil
	if res := run(t, "list", "gateways"); res.exitCode != 0 {
		t.Errorf("call after the busy one = %+v, want success", res)
	}
}

// Verifies: CLI-WASM-02, CLI-WASM-06
func TestMutatedReportsStateChangingRequests(t *testing.T) {
	rec := install(t)
	res := run(t, "list", "gateways")
	if res.exitCode != 0 || res.mutated {
		t.Errorf("list = %+v, want success with mutated false", res)
	}

	rec.respond = func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, http.StatusNoContent, ""), nil
	}
	res = run(t, "delete", "gateway", "3f2a", "--yes")
	if res.exitCode != 0 || !res.mutated {
		t.Errorf("delete --yes = %+v, want success with mutated true", res)
	}
	if res.stdout != "Gateway 3f2a deleted.\n" {
		t.Errorf("stdout = %q, want the native output", res.stdout)
	}
	sent := rec.sent()
	if last := sent[len(sent)-1]; last.method != http.MethodDelete || last.url != testOrigin+"/api/hypershell/v1/gateways/3f2a" {
		t.Errorf("last request = %s %s, want DELETE of the gateway", last.method, last.url)
	}

	// A failed state-changing request was still sent.
	rec.respond = func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, http.StatusConflict, `{"reason":"busy"}`), nil
	}
	res = run(t, "delete", "gateway", "3f2a", "--yes")
	if res.exitCode != 1 || !res.mutated {
		t.Errorf("failed delete = %+v, want exit code 1 with mutated true", res)
	}
}

// Verifies: CLI-WASM-02.02, CLI-WASM-02
func TestConfirmationNeedsYes(t *testing.T) {
	rec := install(t)
	res := run(t, "delete", "gateway", "3f2a")
	if res.exitCode == 0 {
		t.Errorf("exit code = 0, want non-zero")
	}
	if want := "Error: confirmation required but stdin is not a terminal, pass --yes to proceed\n"; res.stderr != want {
		t.Errorf("stderr = %q, want the native message %q", res.stderr, want)
	}
	if res.mutated {
		t.Error("mutated = true, want false")
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}

	// Commands that prompt on standard input read end of file and cancel, as a
	// native hsctl does with empty standard input.
	res = run(t, "delete", "agentRuntime", "2abc")
	if res.exitCode != 0 || !strings.Contains(res.stderr, "Cancelled.") {
		t.Errorf("prompting delete = %+v, want the native cancellation", res)
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}
}

// Verifies: CLI-WASM-03.01, CLI-WASM-03, CLI-WASM-06
func TestRequestsUseTheConsoleSession(t *testing.T) {
	// A saved native login must be neither read nor used, and no file written.
	dir := t.TempDir()
	saved := filepath.Join(dir, "config.json")
	const savedConfig = `{"access_token":"file-token","url":"https://api.example.com"}`
	if err := os.WriteFile(saved, []byte(savedConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HYPERSHELL_CONFIG", saved)
	t.Setenv("HOME", dir)

	rec := install(t)
	if res := run(t, "list", "gateways"); res.exitCode != 0 {
		t.Fatalf("list gateways = %+v, want success", res)
	}
	if res := run(t, "list", "agentRuntimes"); res.exitCode != 0 {
		t.Fatalf("list agentRuntimes = %+v, want success", res)
	}
	sent := rec.sent()
	if len(sent) != 2 {
		t.Fatalf("sent %d requests, want 2", len(sent))
	}
	for i, prefix := range []string{
		testOrigin + "/api/hypershell/v1/gateways?",
		testOrigin + "/api/hypershell/ext/agent_runtimes?",
	} {
		req := sent[i]
		if !strings.HasPrefix(req.url, prefix) {
			t.Errorf("request %d = %s, want %s...", i, req.url, prefix)
		}
		if v, ok := req.header["Authorization"]; ok {
			t.Errorf("request %d carries Authorization %q", i, v)
		}
		if got := req.header.Get("js.fetch:credentials"); got != "same-origin" {
			t.Errorf("request %d js.fetch:credentials = %q, want same-origin", i, got)
		}
		if got := req.header.Get("js.fetch:mode"); got != "same-origin" {
			t.Errorf("request %d js.fetch:mode = %q, want same-origin", i, got)
		}
		if got := req.header.Get("js.fetch:redirect"); got != "error" {
			t.Errorf("request %d js.fetch:redirect = %q, want error", i, got)
		}
	}

	data, err := os.ReadFile(saved)
	if err != nil || string(data) != savedConfig {
		t.Errorf("config file changed: %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("config directory has %d entries (%v), want only the saved file", len(entries), err)
	}
}

// Verifies: CLI-WASM-03
func TestExpiredSessionAsksToSignInAgain(t *testing.T) {
	rec := install(t)
	rec.respond = func(req *http.Request) (*http.Response, error) {
		resp := jsonResponse(req, http.StatusUnauthorized,
			`{"error":"reauth_required","login_url":"/auth/login","message":"Sign in again"}`)
		resp.Header.Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		return resp, nil
	}
	res := run(t, "list", "gateways")
	if res.exitCode != 1 {
		t.Errorf("exit code = %d, want 1", res.exitCode)
	}
	if !strings.Contains(res.stderr, "console session expired") || !strings.Contains(res.stderr, "sign in to the console again") {
		t.Errorf("stderr = %q, want the expired-session message", res.stderr)
	}

	// Another 401 keeps the native error text.
	rec.respond = func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, http.StatusUnauthorized, `{"reason":"denied"}`), nil
	}
	res = run(t, "list", "gateways")
	if res.exitCode != 1 || !strings.Contains(res.stderr, `API returned 401: {"reason":"denied"}`) {
		t.Errorf("plain 401 = %+v, want the native API error", res)
	}
}

// Verifies: CLI-WASM-03
func TestStateChangingRequestsAreNotRetried(t *testing.T) {
	rec := install(t)
	rec.respond = func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network down")
	}
	res := run(t, "delete", "gateway", "3f2a", "--yes")
	if res.exitCode != 1 || !strings.Contains(res.stderr, "network down") {
		t.Errorf("delete = %+v, want the transport error", res)
	}
	if sent := rec.sent(); len(sent) != 1 {
		t.Errorf("sent %d requests, want exactly 1", len(sent))
	}
}

// Verifies: CLI-WASM-04
func TestShellCompletionRequestIsRefused(t *testing.T) {
	rec := install(t)
	for _, argv := range [][]string{
		{"__complete", "get", ""},
		{"__completeNoDesc", "get", ""},
		{"--help=false", "__complete", "get", ""},
	} {
		res := run(t, argv...)
		if res.exitCode != 1 {
			t.Errorf("%v: exit code = %d, want 1", argv, res.exitCode)
		}
		if !strings.Contains(res.stderr, "shell completion needs the installed hsctl") {
			t.Errorf("%v: stderr = %q, want the installed-hsctl message", argv, res.stderr)
		}
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}
}

// Verifies: CLI-WASM-04.01, CLI-WASM-06
func TestLoginExplainsTheBrowserSession(t *testing.T) {
	rec := install(t)
	res := run(t, "login")
	if res.exitCode != 1 {
		t.Errorf("exit code = %d, want 1", res.exitCode)
	}
	for _, want := range []string{"browser terminal uses the console sign-in", "hsctl login needs the installed hsctl", "/docs/cli/install-hsctl"} {
		if !strings.Contains(res.stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", res.stderr, want)
		}
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}
}

// Verifies: CLI-WASM-04, CLI-WASM-06
func TestLocalOnlyCommandsAndFlags(t *testing.T) {
	rec := install(t)
	for _, tc := range []struct {
		argv   []string
		signIn bool
	}{
		{[]string{"logout"}, true},
		{[]string{"whoami"}, true},
		{[]string{"login", "--url", "https://api.example.com", "--token-file", "/dev/stdin"}, true},
		{[]string{"config"}, false},
		{[]string{"completion", "bash"}, false},
		{[]string{"completion"}, false},
		{[]string{"tui"}, false},
		{[]string{"apply", "-f", "gateway.yaml"}, false},
		{[]string{"apply", "-k", "overlays/dev"}, false},
		{[]string{"secret-source", "upload", "key", "--value-file", "key.pem"}, false},
		{[]string{"secret-source", "upload", "key", "--value-stdin"}, false},
		{[]string{"create", "gateway", "--body", "gateway.json"}, false},
		{[]string{"update", "gateway", "3f2a", "--body", "gateway.json"}, false},
		{[]string{"create", "platformGatewayPolicy", "--name", "p", "--cedar-file", "-"}, false},
		{[]string{"create", "serviceAccount", "--gateway-id", "g1", "--name", "ci", "--output-file", "bundle.json"}, false},
		{[]string{"apply", "--filename", "./resources/"}, false},
		// A flag error must not hide the installed-hsctl message.
		{[]string{"login", "--token-file"}, true},
	} {
		t.Run(strings.Join(tc.argv, " "), func(t *testing.T) {
			res := run(t, tc.argv...)
			if res.exitCode != 1 {
				t.Errorf("exit code = %d, want 1 (stderr %q)", res.exitCode, res.stderr)
			}
			if !strings.Contains(res.stderr, "needs the installed hsctl") || !strings.Contains(res.stderr, "/docs/cli/install-hsctl") {
				t.Errorf("stderr = %q, want the installed-hsctl message", res.stderr)
			}
			if got := strings.Contains(res.stderr, "console sign-in"); got != tc.signIn {
				t.Errorf("stderr = %q, mentions the console sign-in: %t, want %t", res.stderr, got, tc.signIn)
			}
			if res.mutated {
				t.Error("mutated = true, want false")
			}
		})
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("local-only commands sent %+v, want no request", sent)
	}
}

// Verifies: CLI-WASM-02, CLI-WASM-06
func TestLocalOnlyFlagDoesNotBlockLaterRuns(t *testing.T) {
	rec := install(t)
	if res := run(t, "create", "gateway", "--body", "gateway.json"); res.exitCode != 1 ||
		!strings.Contains(res.stderr, "--body needs the installed hsctl") {
		t.Fatalf("create --body = %+v, want exit code 1 and the installed-hsctl message", res)
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Fatalf("create --body sent %+v, want no request", sent)
	}

	rec.respond = func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, http.StatusCreated, `{"kind":"Gateway","id":"g1","name":"foo"}`), nil
	}
	res := run(t, "create", "gateway", "--name", "foo")
	if strings.Contains(res.stderr, "needs the installed hsctl") {
		t.Fatalf("second create = %+v, still refused by the local-only flag of the first call", res)
	}
	if res.exitCode != 0 || !res.mutated {
		t.Errorf("second create = %+v, want success with mutated true", res)
	}
	sent := rec.sent()
	if len(sent) != 1 || sent[0].method != http.MethodPost {
		t.Errorf("second create sent %+v, want one POST", sent)
	}
}

// Verifies: CLI-WASM-04, CLI-WASM-06
func TestOutputFileToStdoutRunsInTheBrowser(t *testing.T) {
	for _, value := range []string{"", "-"} {
		t.Run("output-file="+value, func(t *testing.T) {
			rec := install(t)
			rec.respond = func(req *http.Request) (*http.Response, error) {
				return jsonResponse(req, http.StatusCreated, `{"kind":"ServiceAccount","id":"sa1","name":"ci"}`), nil
			}
			res := run(t, "create", "serviceAccount", "--gateway-id", "g1", "--name", "ci", "--output-file="+value)
			if strings.Contains(res.stderr, "needs the installed hsctl") {
				t.Fatalf("--output-file=%q = %+v, refused as local-only", value, res)
			}
			if sent := rec.sent(); len(sent) != 1 || sent[0].method != http.MethodPost {
				t.Errorf("--output-file=%q sent %+v, want one POST", value, sent)
			}
		})
	}
}

// Verifies: CLI-WASM-04, CLI-WASM-02
func TestHelpVersionAndErrorsMatchNative(t *testing.T) {
	rec := install(t)
	res := run(t, "help")
	if res.exitCode != 0 || !strings.Contains(res.stdout, "Available Commands:") || !strings.Contains(res.stdout, "tui") {
		t.Errorf("help = %+v, want the command list", res)
	}
	res = run(t)
	if res.exitCode != 0 || !strings.Contains(res.stdout, "Command line tool for the HyperShell API server.") {
		t.Errorf("no arguments = %+v, want the root help", res)
	}
	res = run(t, "login", "--help")
	if res.exitCode != 0 || !strings.Contains(res.stdout, "--token-file") {
		t.Errorf("login --help = %+v, want the native help", res)
	}
	res = run(t, "version")
	if res.exitCode != 0 || strings.TrimSpace(res.stdout) == "" {
		t.Errorf("version = %+v, want the version", res)
	}
	res = run(t, "version", "extra")
	if want := "Error: unknown command \"extra\" for \"hsctl version\"\n"; res.exitCode != 1 || res.stderr != want {
		t.Errorf("version extra = %+v, want exit code 1 and %q", res, want)
	}
	res = run(t, "get", "gateway")
	if want := "Error: accepts 1 arg(s), received 0\n"; res.exitCode != 1 || res.stderr != want {
		t.Errorf("get gateway = %+v, want exit code 1 and %q", res, want)
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}

	rec.respond = func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, http.StatusNotFound, `{"reason":"not found"}`), nil
	}
	res = run(t, "get", "gateway", "3f2a")
	if res.exitCode != 1 || !strings.HasPrefix(res.stderr, "Error: ") || !strings.Contains(res.stderr, "404") {
		t.Errorf("get missing gateway = %+v, want the native API error", res)
	}
}

// Verifies: CLI-WASM-01.02, CLI-WASM-06.01
func TestBrowserTreeHasTUIOnlyAsLocalOnlyStub(t *testing.T) {
	install(t)
	tui, _, err := sharedRoot().Find([]string{"tui"})
	if err != nil || tui.Name() != "tui" {
		t.Fatalf("tui is not in the browser tree: %v", err)
	}
	tui.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Name != "help" {
			t.Errorf("the browser tui has the flag --%s; it must be the local-only stub, not the native command", f.Name)
		}
	})
}

// IDs are joined into request paths as given, and the browser resolves dot
// segments before it sends a request, so a traversal ID must never leave the
// API paths with the session cookie.
// Verifies: CLI-WASM-03
func TestTraversalIDsSendNoRequest(t *testing.T) {
	rec := install(t)
	for _, argv := range [][]string{
		{"get", "gateway", "../../../../auth/logout"},
		{"get", "gateway", ".."},
		{"get", "gateway", "."},
		{"get", "gateway", "%2e%2e/%2e%2e/%2e%2e/%2e%2e/auth/logout"},
		{"get", "gateway", "%2E%2E%2F%2E%2E%2Ftelemetry"},
		{"get", "gateway", ".%2e/.%2e/telemetry"},
		{"get", "gateway", "%252e%252e/%252e%252e/auth/logout"},
		{"get", "gateway", `..\..\..\..\auth\logout`},
		{"get", "agentRuntime", "../../../telemetry"},
		{"delete", "gateway", "../../../../auth/logout", "--yes"},
	} {
		t.Run(strings.Join(argv, " "), func(t *testing.T) {
			res := run(t, argv...)
			if res.exitCode != 1 {
				t.Errorf("exit code = %d, want 1 (stderr %q)", res.exitCode, res.stderr)
			}
			if !strings.Contains(res.stderr, "browser terminal refuses the request path") {
				t.Errorf("stderr = %q, want the refused-path message", res.stderr)
			}
			if res.mutated {
				t.Error("mutated = true for a refused request")
			}
		})
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("traversal IDs sent %+v, want no request", sent)
	}
}

// Verifies: CLI-WASM-03
func TestSessionClientRefusesPathsOutsideTheAPI(t *testing.T) {
	rec := &recorder{}
	client := newSessionClient(testOrigin, rec, &callState{})
	for _, path := range []string{
		"/auth/logout",
		"/telemetry",
		"/",
		"/api/hypershell/v1beta/gateways",
		"/api/hypershell/extensions",
		"/api/hypershell",
	} {
		req, err := http.NewRequest(http.MethodGet, testOrigin+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Do(req); err == nil || !strings.Contains(err.Error(), "only to /api/hypershell/v1/ and /api/hypershell/ext/") {
			t.Errorf("%s: err = %v, want the API-path refusal", path, err)
		}
	}
	for _, path := range []string{"/api/hypershell/v1", "/api/hypershell/v1/gateways", "/api/hypershell/ext/agent_runtimes/a1"} {
		req, err := http.NewRequest(http.MethodGet, testOrigin+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Errorf("%s: err = %v, want the request sent", path, err)
			continue
		}
		_ = resp.Body.Close()
	}
	if sent := rec.sent(); len(sent) != 3 {
		t.Errorf("sent %d requests, want only the 3 API requests", len(sent))
	}
}

// Verifies: CLI-WASM-03.02
func TestSessionClientDoesNotFollowRedirects(t *testing.T) {
	rec := &recorder{respond: func(req *http.Request) (*http.Response, error) {
		resp := jsonResponse(req, http.StatusFound, `{}`)
		resp.Header.Set("Location", testOrigin+"/auth/logout")
		return resp, nil
	}}
	client := newSessionClient(testOrigin, rec, &callState{})
	req, err := http.NewRequest(http.MethodGet, testOrigin+"/api/hypershell/v1/gateways", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("redirect followed, want an error")
	}
	if !strings.Contains(err.Error(), "does not follow redirects") {
		t.Errorf("err = %v, want the redirect refusal", err)
	}
	sent := rec.sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d requests, want only the first API request", len(sent))
	}
	if got := sent[0].header.Get("js.fetch:redirect"); got != "error" {
		t.Errorf("js.fetch:redirect = %q, want error", got)
	}
}

const repositoryManifest = `apiVersion: hypershell.redhat.io/v1
kind: Repository
metadata:
  name: app
spec:
  url: https://github.com/acme/app
  provider: github
`

const createdRepository = `{"id":"r1","kind":"Repository","href":"/api/hypershell/ext/repositories/r1","name":"app",` +
	`"url":"https://github.com/acme/app","provider":"github","instance_url":"https://api.hyp0.infra.hypershell.app",` +
	`"forge_repository_id":"123456789","forge_owner_id":"42","forge_full_name":"acme/app","forge_default_branch":"main",` +
	`"challenge_id":"hsreg-r1","challenge":"hsrc_abc","registrant":"user-a","owners":[],"verification_state":"Pending",` +
	`"verification_reason":"AwaitingProof","verification_mode":"enforce","enforce_would_block":["repository_not_verified"],` +
	`"pull_request":null,"verified_commit_sha":"","verified_at":null,"pending_expires_at":"2026-12-25T06:00:00Z",` +
	`"import_source":"none","import_allowed":false,"verification_requested_at":null,"status":""}`

// respondToRepositoryApply answers the lookup and the create of apply for a new
// Repository.
func respondToRepositoryApply(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodPost {
		return jsonResponse(req, http.StatusCreated, createdRepository), nil
	}
	return jsonResponse(req, http.StatusOK, `{"kind":"RepositoryList","page":1,"size":0,"total":0,"items":[]}`), nil
}

func runWithStdin(t *testing.T, stdin string, argv ...string) runResult {
	t.Helper()
	values := make([]any, len(argv))
	for i, arg := range argv {
		values[i] = arg
	}
	return await(t, call(t, js.ValueOf(values), stdin))
}

// Verifies: CLI-WASM-02.03, CLI-WASM-04, CLI-WASM-06
func TestApplyReadsStdinOnce(t *testing.T) {
	rec := install(t)
	rec.respond = respondToRepositoryApply
	res := runWithStdin(t, repositoryManifest, "apply", "-f", "-")
	if res.exitCode != 0 || !res.mutated {
		t.Fatalf("apply -f - = %+v, want success with mutated true", res)
	}
	result := strings.Index(res.stdout, "repository/app created\n")
	if result < 0 || !strings.Contains(res.stdout[result:], "verification state") {
		t.Errorf("stdout = %q, want the result line followed by the registration guidance (CLI-RVER-01)", res.stdout)
	}
	sent := rec.sent()
	if len(sent) != 2 || sent[1].method != http.MethodPost ||
		sent[1].url != testOrigin+"/api/hypershell/ext/repositories" {
		t.Fatalf("sent %+v, want the lookup and one POST of the Repository", sent)
	}

	// The next call has no stdin; nothing of the first call's input is left.
	res = run(t, "apply", "-f", "-")
	if res.exitCode != 1 || !strings.Contains(res.stderr, "give the manifest as a here-document") {
		t.Errorf("apply -f - without stdin = %+v, want exit code 1 and the here-document message", res)
	}
	if res.mutated {
		t.Error("apply -f - without stdin reports mutated")
	}
	if sent := rec.sent(); len(sent) != 2 {
		t.Errorf("apply -f - without stdin sent %+v, want no request", sent[2:])
	}
}

// Verifies: CLI-WASM-04.03, CLI-WASM-04.06, CLI-WASM-04, CLI-WASM-06
func TestApplyWithNoManifestIsNotASuccess(t *testing.T) {
	rec := install(t)
	rec.respond = respondToRepositoryApply
	for name, stdin := range map[string]*string{
		"no stdin":       nil,
		"empty stdin":    ptr(""),
		"blank lines":    ptr("\n\n"),
		"comments only":  ptr("# a Repository goes here\n---\n# nothing\n"),
		"no kind":        ptr("metadata:\n  name: app\n"),
		"long form flag": nil,
	} {
		t.Run(name, func(t *testing.T) {
			argv := []string{"apply", "-f", "-"}
			if name == "long form flag" {
				argv = []string{"apply", "--filename=-"}
			}
			var res runResult
			if stdin == nil {
				res = run(t, argv...)
			} else {
				res = runWithStdin(t, *stdin, argv...)
			}
			if res.exitCode != 1 {
				t.Errorf("exit code = %d, want 1 (stderr %q)", res.exitCode, res.stderr)
			}
			if !strings.Contains(res.stderr, "give the manifest as a here-document") ||
				!strings.Contains(res.stderr, "hsctl apply -f - <<'EOF'") {
				t.Errorf("stderr = %q, want the here-document message", res.stderr)
			}
			if res.mutated {
				t.Error("mutated = true, want false")
			}
		})
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}
}

func ptr(s string) *string { return &s }

// Verifies: CLI-WASM-04.02, CLI-WASM-04.04, CLI-WASM-04, CLI-WASM-06
func TestStdinIsRefusedOutsideApplyFromStdin(t *testing.T) {
	rec := install(t)
	rec.respond = func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, http.StatusNoContent, ""), nil
	}
	localOnly := [][]string{
		{"apply", "-f", "repository.yaml"},
		{"apply", "-k", "overlay"},
		{"apply", "-f", "-", "-k", "overlay"},
		{"secret-source", "upload", "s1", "--value-stdin"},
		{"secret-source", "upload", "s1", "--value-file", "key.pem"},
		{"login", "--token-file", "/dev/stdin"},
		{"create", "gateway", "--body", "-"},
		{"create", "platformGatewayPolicy", "--name", "p", "--cedar-file", "-"},
	}
	for _, argv := range localOnly {
		t.Run(strings.Join(argv, " "), func(t *testing.T) {
			res := runWithStdin(t, "value\n", argv...)
			if res.exitCode != 1 || !strings.Contains(res.stderr, "needs the installed hsctl") ||
				!strings.Contains(res.stderr, "/docs/cli/install-hsctl") {
				t.Errorf("result = %+v, want exit code 1 and the installed-hsctl message", res)
			}
		})
	}
	notRead := [][]string{
		{"delete", "gatewayAccess", "u1", "--gateway-id", "g1"},
		{"delete", "gateway", "3f2a", "--yes"},
		{"list", "gateways"},
		{"apply", "--dry-run"},
		{"list"},
		{},
		{"version"},
		// Help skips the pre-run guard, so the help function refuses it.
		{"list", "gateways", "--help"},
		{"apply", "-h"},
		{"help", "list"},
	}
	for _, argv := range notRead {
		t.Run(strings.Join(argv, " "), func(t *testing.T) {
			res := runWithStdin(t, "y\n", argv...)
			if res.exitCode != 1 || !strings.Contains(res.stderr, "only hsctl apply -f - reads a here-document") {
				t.Errorf("result = %+v, want exit code 1 and the here-document refusal", res)
			}
			if res.mutated {
				t.Error("mutated = true, want false")
			}
		})
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}

	// The refusal does not carry over: the same command without stdin runs.
	res := run(t, "delete", "gateway", "3f2a", "--yes")
	if res.exitCode != 0 || !res.mutated {
		t.Errorf("delete --yes without stdin = %+v, want success", res)
	}
}

// Verifies: CLI-WASM-04, CLI-WASM-06
func TestApplyFlagErrorsSendNoRequest(t *testing.T) {
	rec := install(t)
	for _, argv := range [][]string{
		{"apply", "-f"},
		{"apply", "-k"},
		{"apply", "--no-such-flag"},
	} {
		t.Run(strings.Join(argv, " "), func(t *testing.T) {
			res := run(t, argv...)
			if res.exitCode != 1 || !strings.Contains(res.stderr, "flag") {
				t.Errorf("result = %+v, want exit code 1 and a flag error", res)
			}
			if res.mutated {
				t.Error("mutated = true, want false")
			}
		})
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}
}

// Verifies: CLI-WASM-04.05, CLI-WASM-04, CLI-WASM-06
func TestApplyFromStdinRefusesPlatformServiceAccounts(t *testing.T) {
	rec := install(t)
	rec.respond = respondToRepositoryApply
	stdin := repositoryManifest + `---
apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: deployer
spec:
  description: CI deployer
`
	res := runWithStdin(t, stdin, "apply", "-f", "-")
	if res.exitCode != 1 || !strings.Contains(res.stderr, "refusing to apply") || !strings.Contains(res.stderr, "deployer") {
		t.Errorf("apply = %+v, want the PLAT-PSA-26 refusal naming deployer", res)
	}
	if res.mutated {
		t.Error("mutated = true, want false")
	}
	if sent := rec.sent(); len(sent) != 0 {
		t.Errorf("sent %+v, want no request", sent)
	}
}

// A large manifest reaches apply whole, across many standard input reads.
// Verifies: CLI-WASM-02.03
func TestApplyReadsALargeStdin(t *testing.T) {
	rec := install(t)
	rec.respond = respondToRepositoryApply
	var stdin strings.Builder
	stdin.WriteString(repositoryManifest)
	stdin.WriteString("  description: \"")
	stdin.WriteString(strings.Repeat("x", 200*1024))
	stdin.WriteString("\"\n")
	res := runWithStdin(t, stdin.String(), "apply", "-f", "-")
	if res.exitCode != 0 || !strings.Contains(res.stdout, "repository/app created") {
		t.Fatalf("apply of a 200 KiB manifest = %+v, want success", res)
	}
	if sent := rec.sent(); len(sent) != 2 {
		t.Errorf("sent %d requests, want the lookup and the POST", len(sent))
	}
}
