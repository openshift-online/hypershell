package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// Tests of specs/platform/hsctl-extension-commands.spec.md CLI-EXT-07: the
// source lines that hsctl get writes for an imported resource.

const (
	sourceCommit = "0123456789abcdef0123456789abcdef01234567"
	sourcePSA    = ".hypershell/base/platform/fullsend-hosted-psa.yaml"
	sourceRepoID = "R1"
	sourceRepo   = `{"kind":"Repository","id":"R1","name":"hypershell","provider":"github",` +
		`"url":"https://github.com/openshift-online/hypershell","forge_full_name":"openshift-online/hypershell",` +
		`"forge_default_branch":"main","import_source":"verified_commit","import_path":".hypershell",` +
		`"registrant":"r1-registrant","owners":["r1-owner"]}`
)

var sourceRepoPath = urls.RepositoryPath(sourceRepoID)

// importedResource is the JSON object of an imported resource of R1.
func importedResource(kind, id, path string) string {
	return `{"kind":"` + kind + `","id":"` + id + `","name":"` + id + `","repository_id":"R1",` +
		`"source_commit_sha":"` + sourceCommit + `","source_path":"` + path + `"}`
}

// pretty is the standard output of the generated get command for body.
func pretty(t *testing.T, body string) string {
	t.Helper()
	var b bytes.Buffer
	if err := dump.Pretty(&b, []byte(body)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func repositoryReads(requests *[]recordedRequest) int {
	n := 0
	for _, r := range *requests {
		if r.method == http.MethodGet && strings.HasPrefix(r.path, urls.RepositoriesPath+"/") {
			n++
		}
	}
	return n
}

// hsctl get of an imported PlatformServiceAccount keeps the JSON object on
// standard output and writes the Source, View, and Edit lines to standard
// error.
// Verifies: CLI-EXT-07.01, CLI-EXT-07, PLAT-PSA-15
func TestGetImportedAccountWritesSourceLines(t *testing.T) {
	account := importedResource("PlatformServiceAccount", "fullsend-hosted", sourcePSA)
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET " + urls.PlatformServiceAccountPath("fullsend-hosted"): respondJSON(http.StatusOK, account),
		"GET " + sourceRepoPath: respondJSON(http.StatusOK, sourceRepo),
	})
	stdout, stderr, err := runCaptured(t, "get", "platformServiceAccount", "fullsend-hosted")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stdout != pretty(t, account) {
		t.Errorf("stdout is not the JSON object:\n%s", stdout)
	}
	doc, _ := oneJSONDocument(t, stdout).(map[string]interface{})
	if doc["source_path"] != sourcePSA || doc["source_commit_sha"] != sourceCommit {
		t.Errorf("stdout has no source_path and source_commit_sha: %s", stdout)
	}
	for _, want := range []string{
		"Source: openshift-online/hypershell/" + sourcePSA + " @ 0123456",
		"View: https://github.com/openshift-online/hypershell/blob/" + sourceCommit + "/" + sourcePSA,
		"Edit: https://github.com/openshift-online/hypershell/edit/main/" + sourcePSA,
	} {
		assertOneLine(t, stderr, want)
	}
	if strings.Contains(stdout, "Source:") {
		t.Errorf("source lines went to standard output:\n%s", stdout)
	}
}

// A caller whose read of the Repository returns 404 or 403 gets the JSON
// object, no source line and no field of the Repository, and exit status 0.
// Verifies: CLI-EXT-07.02, CLI-EXT-07
func TestGetImportedAccountWithoutRepositoryAccess(t *testing.T) {
	account := importedResource("PlatformServiceAccount", "fullsend-hosted", sourcePSA)
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		requests, _ := policyServer(t, map[string]func(http.ResponseWriter){
			"GET " + urls.PlatformServiceAccountPath("fullsend-hosted"): respondJSON(http.StatusOK, account),
			"GET " + sourceRepoPath: respondJSON(status, `{"kind":"Error","reason":"not found r1-owner"}`),
		})
		stdout, stderr, err := runCaptured(t, "get", "platformServiceAccount", "fullsend-hosted")
		if err != nil {
			t.Fatalf("%d: get: %v", status, err)
		}
		if stdout != pretty(t, account) {
			t.Errorf("%d: stdout is not the JSON object:\n%s", status, stdout)
		}
		for _, forbidden := range []string{"Source:", "View:", "Edit:", "r1-owner", "openshift-online/hypershell", "could not be read"} {
			if strings.Contains(stderr, forbidden) {
				t.Errorf("%d: stderr contains %q:\n%s", status, forbidden, stderr)
			}
		}
		if repositoryReads(requests) != 1 {
			t.Errorf("%d: %d Repository reads, want 1", status, repositoryReads(requests))
		}
	}
}

// A resource without a file names the import root and links to it, with no
// Edit line; a REST-created resource sends no Repository request.
// Verifies: CLI-EXT-07.03, CLI-EXT-07
func TestGetSandboxTemplateWithoutFileAndRESTCreated(t *testing.T) {
	remote := importedResource("SandboxTemplate", "st-remote", "")
	local := `{"kind":"SandboxTemplate","id":"st-local","name":"st-local","repository_id":null,"source_commit_sha":null,"source_path":null}`
	requests, _ := policyServer(t, map[string]func(http.ResponseWriter){
		"GET " + urls.SandboxTemplatePath("st-remote"): respondJSON(http.StatusOK, remote),
		"GET " + urls.SandboxTemplatePath("st-local"):  respondJSON(http.StatusOK, local),
		"GET " + sourceRepoPath:                        respondJSON(http.StatusOK, sourceRepo),
	})
	stdout, stderr, err := runCaptured(t, "get", "sandboxTemplate", "st-remote")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stdout != pretty(t, remote) {
		t.Errorf("stdout is not the JSON object:\n%s", stdout)
	}
	if !strings.Contains(stderr, "Source: openshift-online/hypershell/.hypershell/ @ 0123456") ||
		!strings.Contains(stderr, "no file of the repository declares this resource") {
		t.Errorf("no Source line for the import root:\n%s", stderr)
	}
	assertOneLine(t, stderr, "View: https://github.com/openshift-online/hypershell/tree/"+sourceCommit+"/.hypershell")
	if strings.Contains(stderr, "Edit:") {
		t.Errorf("a resource without a file has an Edit line:\n%s", stderr)
	}

	before := repositoryReads(requests)
	stdout, stderr, err = runCaptured(t, "get", "sandboxTemplate", "st-local")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if stdout != pretty(t, local) || stderr != "" {
		t.Errorf("REST-created resource: stdout\n%s\nstderr\n%s", stdout, stderr)
	}
	if repositoryReads(requests) != before {
		t.Errorf("a REST-created resource sent a Repository request")
	}
}

// Every importable Kind's get writes the source lines, and a failed read of
// the Repository writes one line and keeps standard output and exit status 0.
// hsctl get gateway keeps the standard output of the generated command.
// Verifies: CLI-EXT-07
func TestGetEveryImportableKindWritesSourceLines(t *testing.T) {
	kinds := []struct{ arg, kind, path string }{
		{"agentRuntime", "AgentRuntime", urls.AgentRuntimePath("x1")},
		{"sandboxTemplate", "SandboxTemplate", urls.SandboxTemplatePath("x1")},
		{"providerSpec", "ProviderSpec", urls.ProviderSpecPath("x1")},
		{"providerBinding", "ProviderBinding", urls.ProviderBindingPath("x1")},
		{"inferenceRoute", "InferenceRoute", urls.InferenceRoutePath("x1")},
		{"secretSource", "SecretSource", urls.SecretSourcePath("x1")},
		{"gateway", "Gateway", urls.GatewayPath("x1")},
		{"ciTrust", "CITrust", urls.CITrustPath("x1")},
		{"platformServiceAccount", "PlatformServiceAccount", urls.PlatformServiceAccountPath("x1")},
	}
	for _, k := range kinds {
		t.Run(k.arg, func(t *testing.T) {
			file := ".hypershell/" + k.arg + ".yaml"
			body := importedResource(k.kind, "x1", file)
			policyServer(t, map[string]func(http.ResponseWriter){
				"GET " + k.path:         respondJSON(http.StatusOK, body),
				"GET " + sourceRepoPath: respondJSON(http.StatusOK, sourceRepo),
			})
			stdout, stderr, err := runCaptured(t, "get", k.arg, "x1")
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if stdout != pretty(t, body) {
				t.Errorf("stdout is not the generated output:\n%s", stdout)
			}
			assertOneLine(t, stderr, "Source: openshift-online/hypershell/"+file+" @ 0123456")
			assertOneLine(t, stderr, "Edit: https://github.com/openshift-online/hypershell/edit/main/"+file)

			policyServer(t, map[string]func(http.ResponseWriter){
				"GET " + k.path:         respondJSON(http.StatusOK, body),
				"GET " + sourceRepoPath: respondJSON(http.StatusInternalServerError, `{"kind":"Error","reason":"database unavailable"}`),
			})
			stdout, stderr, err = runCaptured(t, "get", k.arg, "x1")
			if err != nil {
				t.Fatalf("get with a failed Repository read: %v", err)
			}
			if stdout != pretty(t, body) {
				t.Errorf("stdout changed with a failed Repository read:\n%s", stdout)
			}
			assertOneLine(t, stderr, "The source of the resource could not be read: can't read the repository: API returned 500: database unavailable")
			if strings.Contains(stderr, "Source:") {
				t.Errorf("a failed read wrote a Source line:\n%s", stderr)
			}
		})
	}
}
