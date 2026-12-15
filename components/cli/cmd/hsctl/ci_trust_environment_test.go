package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
)

// Tests of the hsctl part of specs/platform/ci-trust-ext-api.spec.md
// PLAT-CITR-26: the subject keys events and environment, the
// required-environment line on standard error, and the subject refusals.

const ciTrustsPath = "/api/hypershell/ext/ci_trusts"

const prodTrust = `{
  "kind": "CITrust",
  "id": "t1",
  "name": "app-ci",
  "ci_provider_id": "p1",
  "gateway_id": "gw-1",
  "role": "openshell-user",
  "subject": {"repository": "acme/app", "events": ["issues", "push"], "environment": "prod"},
  "enforce_would_block": []
}`

const prodTrustLine = `CI trust app-ci requires environment "prod"`

// subjectOf returns the subject object of a recorded JSON request body.
func subjectOf(t *testing.T, body string) map[string]interface{} {
	t.Helper()
	var request map[string]interface{}
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatalf("request body is not JSON: %v\n%s", err, body)
	}
	subject, ok := request["subject"].(map[string]interface{})
	if !ok {
		t.Fatalf("request body has no subject object: %s", body)
	}
	return subject
}

// lastBody returns the body of the last recorded request with method and path.
func lastBody(t *testing.T, requests *[]recordedRequest, method, path string) string {
	t.Helper()
	for i := len(*requests) - 1; i >= 0; i-- {
		if r := (*requests)[i]; r.method == method && r.path == path {
			return r.body
		}
	}
	t.Fatalf("no %s %s request: %+v", method, path, *requests)
	return ""
}

// assertOneLine fails unless stderr has exactly one line equal to want.
func assertOneLine(t *testing.T, stderr, want string) {
	t.Helper()
	if got := strings.Count(stderr, want); got != 1 {
		t.Errorf("standard error has %d lines %q, want 1:\n%s", got, want, stderr)
	}
}

// hsctl create ciTrust sends --events as subject.events, in the comma-separated
// form and when the flag is repeated, sends --environment as
// subject.environment, and writes the required-environment line to standard
// error while standard output stays the API object.
// Verifies: PLAT-CITR-26.03
func TestCITrustCreateSendsEventsAndEnvironment(t *testing.T) {
	base := []string{"create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "gw-1", "--role", "openshell-user", "--repository", "acme/app"}
	for name, flags := range map[string][]string{
		"comma-separated":  {"--events", "issues,push", "--environment", "prod"},
		"repeated":         {"--events", "issues", "--events", "push", "--environment", "prod"},
		"spaces and empty": {"--events", " issues, push ,", "--environment", "prod"},
	} {
		t.Run(name, func(t *testing.T) {
			requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
				"POST " + ciTrustsPath: respondJSON(http.StatusCreated, prodTrust),
			})
			stdout, stderr, err := runCaptured(t, append(append([]string{}, base...), flags...)...)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			mu.Lock()
			subject := subjectOf(t, lastBody(t, requests, http.MethodPost, ciTrustsPath))
			mu.Unlock()
			if got, want := subject["events"], []interface{}{"issues", "push"}; !reflect.DeepEqual(got, want) {
				t.Errorf("subject.events = %v, want %v", got, want)
			}
			if subject["environment"] != "prod" {
				t.Errorf("subject.environment = %v, want prod", subject["environment"])
			}
			if doc, _ := oneJSONDocument(t, stdout).(map[string]interface{}); doc["id"] != "t1" {
				t.Errorf("stdout is not the trust: %s", stdout)
			}
			assertOneLine(t, stderr, prodTrustLine)
		})
	}

	t.Run("no events flag sends no events key", func(t *testing.T) {
		requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
			"POST " + ciTrustsPath: respondJSON(http.StatusCreated, `{"kind":"CITrust","id":"t2","name":"plain","subject":{"repository":"acme/app"}}`),
		})
		_, stderr, err := runCaptured(t, base...)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		mu.Lock()
		subject := subjectOf(t, lastBody(t, requests, http.MethodPost, ciTrustsPath))
		mu.Unlock()
		if _, ok := subject["events"]; ok {
			t.Errorf("subject has an events key without --events: %v", subject)
		}
		if strings.Contains(stderr, "requires environment") {
			t.Errorf("a trust without environment wrote the line:\n%s", stderr)
		}
	})
}

// The help of --events names the default list, says that pull_request_target
// cannot be listed, and says that only the CI token broker applies the list.
// Verifies: PLAT-CITR-26
func TestCITrustCreateEventsHelp(t *testing.T) {
	create := subcommand(root, "create")
	if create == nil {
		t.Fatal("create is not registered")
	}
	cmd, _, err := create.Find([]string{"ciTrust"})
	if err != nil {
		t.Fatalf("create ciTrust: %v", err)
	}
	flag := cmd.Flags().Lookup("events")
	if flag == nil {
		t.Fatal("create ciTrust has no --events flag")
	}
	for _, want := range []string{"push, schedule, workflow_dispatch", "pull_request_target cannot be listed",
		"CI token broker", "The direct Keycloak exchange does not check events"} {
		if !strings.Contains(flag.Usage, want) {
			t.Errorf("--events help %q does not contain %q", flag.Usage, want)
		}
	}
}

// hsctl get ciTrust prints subject.events and subject.environment and writes
// the required-environment line to standard error; a trust without
// environment gets no line.
// Verifies: PLAT-CITR-26.03
func TestCITrustGetWritesRequiredEnvironment(t *testing.T) {
	repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"GET " + ciTrustsPath + "/t1": respondJSON(http.StatusOK, prodTrust),
		"GET " + ciTrustsPath + "/t2": respondJSON(http.StatusOK, `{"kind":"CITrust","id":"t2","name":"plain","subject":{"repository":"acme/app"}}`),
	})
	stdout, stderr, err := runCaptured(t, "get", "ciTrust", "t1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	doc, _ := oneJSONDocument(t, stdout).(map[string]interface{})
	subject, _ := doc["subject"].(map[string]interface{})
	if !reflect.DeepEqual(subject["events"], []interface{}{"issues", "push"}) || subject["environment"] != "prod" {
		t.Errorf("stdout does not show subject.events and subject.environment: %s", stdout)
	}
	assertOneLine(t, stderr, prodTrustLine)

	_, stderr, err = runCaptured(t, "get", "ciTrust", "t2")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(stderr, "requires environment") {
		t.Errorf("a trust without environment wrote the line:\n%s", stderr)
	}
}

// A write that the API refuses with event_not_allowed: or
// field_not_supported_by_provider: exits with a non-zero status, prints the
// API reason, and writes nothing to standard output.
// Verifies: PLAT-CITR-26.03
func TestCITrustSubjectRefusalPrintsReason(t *testing.T) {
	for _, reason := range []string{
		"event_not_allowed: subject.events: pull_request_target cannot be listed",
		"field_not_supported_by_provider: subject.events: not supported by the gitlab provider",
	} {
		t.Run(strings.SplitN(reason, ":", 2)[0], func(t *testing.T) {
			repoServer(t, "user-a", map[string]func(http.ResponseWriter){
				"POST " + ciTrustsPath: respondJSON(http.StatusBadRequest, `{"kind":"Error","code":"HYPERSHELL-400","reason":"`+reason+`"}`),
			})
			stdout, _, err := runCaptured(t, "create", "ciTrust", "--ci-provider-id", "p1", "--gateway-id", "gw-1", "--role", "openshell-user", "--repository", "acme/app", "--events", "pull_request_target")
			if err == nil {
				t.Fatal("refused create succeeded")
			}
			if !strings.Contains(err.Error(), reason) {
				t.Errorf("error does not print the API reason %q:\n%v", reason, err)
			}
			if stdout != "" {
				t.Errorf("refused create wrote standard output %q", stdout)
			}
		})
	}
}

// hsctl apply sends spec.subject.events and spec.subject.environment of a
// CITrust manifest unchanged and writes the required-environment line.
// Verifies: PLAT-CITR-26
func TestApplyCITrustSendsEventsAndEnvironment(t *testing.T) {
	manifest := `apiVersion: hypershell.redhat.io/v1
kind: CITrust
metadata:
  name: app-ci
spec:
  ci_provider_id: p1
  gateway_id: gw-1
  role: openshell-user
  subject:
    repository: acme/app
    events: [issues, push]
    environment: prod
`
	path := writeFile(t, t.TempDir(), "trust.yaml", manifest)
	requests, mu := repoServer(t, "user-a", map[string]func(http.ResponseWriter){
		"GET " + ciTrustsPath:  respondJSON(http.StatusOK, `{"kind":"CITrustList","page":1,"size":0,"total":0,"items":[]}`),
		"POST " + ciTrustsPath: respondJSON(http.StatusCreated, prodTrust),
	})
	stdout, stderr, err := runCaptured(t, "apply", "-f", path)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !strings.Contains(stdout, "citrust/app-ci created") {
		t.Errorf("stdout = %q, want citrust/app-ci created", stdout)
	}
	mu.Lock()
	subject := subjectOf(t, lastBody(t, requests, http.MethodPost, ciTrustsPath))
	mu.Unlock()
	if !reflect.DeepEqual(subject["events"], []interface{}{"issues", "push"}) || subject["environment"] != "prod" {
		t.Errorf("apply changed the subject: %v", subject)
	}
	assertOneLine(t, stderr, prodTrustLine)
	if strings.Contains(stdout, "requires environment") {
		t.Errorf("the required-environment line went to standard output:\n%s", stdout)
	}
}

// hsctl get platformServiceAccount prints the same standard output as the
// generated command (the API object) and writes one required-environment line
// for each federated credential that sets environment, naming the credential.
// Verifies: PLAT-PSA-15.02, PLAT-CITR-26
func TestPlatformServiceAccountGetWritesRequiredEnvironments(t *testing.T) {
	account := `{
  "kind": "PlatformServiceAccount",
  "id": "psa-imported",
  "name": "fullsend-hosted",
  "repository_id": "R1",
  "repository_url": "https://github.com/acme/app",
  "federated_credentials": [
    {"name": "fullsend-main", "provider": "github", "subject": {"repository": "acme/app", "events": ["issues", "push"], "environment": "fullsend"}},
    {"name": "nightly", "provider": "github", "subject": {"repository": "acme/app"}},
    {"name": "release", "provider": "github", "subject": {"repository": "acme/app", "environment": "release"}}
  ]
}`
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET " + psaCollection + "/" + importedID: respondJSON(http.StatusOK, account),
		"GET " + psaCollection + "/" + restID:     respondJSON(http.StatusOK, restAccount),
	})
	stdout, stderr, err := runCaptured(t, "get", "platformServiceAccount", importedID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	var want bytes.Buffer
	if err := dump.Pretty(&want, []byte(account)); err != nil {
		t.Fatal(err)
	}
	if stdout != want.String() {
		t.Errorf("stdout is not the generated output:\ngot:\n%s\nwant:\n%s", stdout, want.String())
	}
	assertOneLine(t, stderr, `Federated credential fullsend-main of platform service account fullsend-hosted requires environment "fullsend"`)
	assertOneLine(t, stderr, `Federated credential release of platform service account fullsend-hosted requires environment "release"`)
	if strings.Contains(stderr, "nightly") {
		t.Errorf("a credential without environment wrote a line:\n%s", stderr)
	}

	_, stderr, err = runCaptured(t, "get", "platformServiceAccount", restID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(stderr, "requires environment") {
		t.Errorf("an account without federated credentials wrote a line:\n%s", stderr)
	}
}
