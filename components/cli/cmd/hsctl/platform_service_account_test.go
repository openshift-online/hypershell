package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

const (
	psaCollection = "/api/hypershell/v1/platform_service_accounts"
	importedID    = "psa-imported"
	restID        = "psa-rest"
)

const gatewayDocument = `apiVersion: hypershell.redhat.io/v1
kind: Gateway
metadata:
  name: gw-a
spec:
  managed_cluster_id: mc-1
`

const accountDocument = `apiVersion: hypershell.redhat.io/v1
kind: PlatformServiceAccount
metadata:
  name: fullsend-hosted
`

const importedAccount = `{
  "kind": "PlatformServiceAccount",
  "id": "psa-imported",
  "name": "fullsend-hosted",
  "client_id": "hs-psa-psa-imported",
  "status": "ready",
  "subject": "service-account-hs-psa-psa-imported",
  "created_by_user_id": null,
  "repository_id": "R1",
  "repository_url": "https://github.com/openshift-online/hypershell",
  "federated_credentials": [
    {"name": "fullsend-main", "provider": "github", "subject": {"repository": "openshift-online/hypershell", "ref": "refs/heads/main", "ref_protected": true}}
  ]
}`

const restAccount = `{
  "kind": "PlatformServiceAccount",
  "id": "psa-rest",
  "name": "fleet-bot",
  "client_id": "hs-psa-psa-rest",
  "status": "ready",
  "subject": "service-account-hs-psa-psa-rest",
  "created_by_user_id": "u1",
  "repository_id": null,
  "repository_url": null,
  "federated_credentials": []
}`

func respondJSON(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func refusal(code string) func(http.ResponseWriter) {
	return respondJSON(http.StatusConflict, `{"kind":"Error","code":"`+code+`","reason":"refused by the API"}`)
}

// captureStdout returns what fn writes to os.Stdout; the generated commands and
// apply print there and not to the command's writer.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = writer
	var (
		wg  sync.WaitGroup
		out []byte
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		out, _ = io.ReadAll(reader)
	}()
	defer func() {
		os.Stdout = saved
	}()
	fn()
	_ = writer.Close()
	wg.Wait()
	_ = reader.Close()
	return string(out)
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertApplyRefused(t *testing.T, err error, names ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("apply accepted a PlatformServiceAccount document")
	}
	for _, want := range append([]string{".hypershell", "Repository", "hsctl create platformServiceAccount"}, names...) {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

// hsctl apply refuses an input with a PlatformServiceAccount document before
// it sends any request, whatever the source (-f file, directory, stdin, -k)
// and also with --dry-run, and names each refused document.
// Verifies: PLAT-PSA-26.01, PLAT-PSA-26.03
func TestApplyRefusesPlatformServiceAccountDocuments(t *testing.T) {
	inputs := map[string]func(t *testing.T) (argv []string, names []string){
		"single document from -f": func(t *testing.T) ([]string, []string) {
			return []string{"-f", writeFile(t, t.TempDir(), "psa.yaml", accountDocument)}, []string{"fullsend-hosted"}
		},
		"account without federated credentials": func(t *testing.T) ([]string, []string) {
			doc := accountDocument + "spec:\n  description: no federated credentials\n"
			return []string{"-f", writeFile(t, t.TempDir(), "psa.yaml", doc)}, []string{"fullsend-hosted"}
		},
		"multi-document file from -f": func(t *testing.T) ([]string, []string) {
			doc := gatewayDocument + "---\n" + accountDocument + "---\n" + strings.Replace(accountDocument, "fullsend-hosted", "second-account", 1)
			return []string{"-f", writeFile(t, t.TempDir(), "all.yaml", doc)}, []string{"fullsend-hosted", "second-account"}
		},
		"directory from -f": func(t *testing.T) ([]string, []string) {
			dir := t.TempDir()
			writeFile(t, dir, "a-gateway.yaml", gatewayDocument)
			writeFile(t, dir, "b-account.yaml", accountDocument)
			return []string{"-f", dir}, []string{"fullsend-hosted"}
		},
		"multi-document input from -k": func(t *testing.T) ([]string, []string) {
			dir := t.TempDir()
			writeFile(t, dir, "kustomization.yaml", "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n- gateway.yaml\n- account.yaml\n")
			writeFile(t, dir, "gateway.yaml", gatewayDocument)
			writeFile(t, dir, "account.yaml", accountDocument)
			return []string{"-k", dir}, []string{"fullsend-hosted"}
		},
	}
	for name, input := range inputs {
		for _, dryRun := range []bool{false, true} {
			label := name
			if dryRun {
				label += " with --dry-run"
			}
			t.Run(label, func(t *testing.T) {
				requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
					"GET /api/hypershell/v1/gateways":  respondJSON(http.StatusOK, `{"kind":"GatewayList","page":1,"size":0,"total":0,"items":[]}`),
					"POST /api/hypershell/v1/gateways": respondJSON(http.StatusCreated, `{"id":"g1","name":"gw-a"}`),
				})
				argv, names := input(t)
				argv = append([]string{"apply"}, argv...)
				if dryRun {
					argv = append(argv, "--dry-run")
				}
				var err error
				stdout := captureStdout(t, func() { _, err = runHsctl(t, argv...) })
				assertApplyRefused(t, err, names...)
				mu.Lock()
				defer mu.Unlock()
				if len(*requests) != 0 {
					t.Fatalf("apply sent %d request(s) for a refused input: %+v", len(*requests), *requests)
				}
				if strings.Contains(stdout, "gw-a") {
					t.Fatalf("apply reported gw-a for a refused input: %q", stdout)
				}
			})
		}
	}
}

// The same input from standard input is refused the same way.
// Verifies: PLAT-PSA-26.03
func TestApplyRefusesPlatformServiceAccountFromStdin(t *testing.T) {
	requests, mu := policyServer(t, nil)
	stdin := writeFile(t, t.TempDir(), "stdin.yaml", gatewayDocument+"---\n"+accountDocument)
	file, err := os.Open(stdin)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	saved := os.Stdin
	os.Stdin = file
	defer func() { os.Stdin = saved }()
	_, err = runHsctl(t, "apply", "-f", "-")
	assertApplyRefused(t, err, "fullsend-hosted")
	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 0 {
		t.Fatalf("apply sent %d request(s) for a refused input", len(*requests))
	}
}

// Without the PlatformServiceAccount document the input applies gw-a as before.
// Verifies: PLAT-PSA-26.03
func TestApplyWithoutPlatformServiceAccountStillApplies(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways":  respondJSON(http.StatusOK, `{"kind":"GatewayList","page":1,"size":0,"total":0,"items":[]}`),
		"POST /api/hypershell/v1/gateways": respondJSON(http.StatusCreated, `{"id":"g1","name":"gw-a"}`),
	})
	path := writeFile(t, t.TempDir(), "gw.yaml", gatewayDocument)
	var err error
	stdout := captureStdout(t, func() { _, err = runHsctl(t, "apply", "-f", path) })
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !strings.Contains(stdout, "gateway/gw-a created") {
		t.Fatalf("stdout = %q, want gw-a created", stdout)
	}
	mu.Lock()
	defer mu.Unlock()
	var created bool
	for _, r := range *requests {
		if r.method == http.MethodPost && r.path == "/api/hypershell/v1/gateways" && strings.Contains(r.body, `"gw-a"`) {
			created = true
		}
	}
	if !created {
		t.Fatalf("gw-a was not created: %+v", *requests)
	}
}

// get and list print every field of the API representation, so an imported
// account shows its repository_id, repository_url and read-only federated
// credentials, and a REST-created account shows repository_id null.
// Verifies: PLAT-PSA-15.02
func TestImportedAccountGetAndListShowRepositoryFields(t *testing.T) {
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET " + psaCollection + "/" + importedID: respondJSON(http.StatusOK, importedAccount),
		"GET " + psaCollection: respondJSON(http.StatusOK,
			`{"kind":"PlatformServiceAccountList","page":1,"size":2,"total":2,"items":[`+importedAccount+`,`+restAccount+`]}`),
	})
	var err error
	got := captureStdout(t, func() { _, err = runHsctl(t, "get", "platformServiceAccount", importedID) })
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	for _, want := range []string{`"repository_id": "R1"`, `"repository_url": "https://github.com/openshift-online/hypershell"`, `"federated_credentials"`, `"fullsend-main"`, `"provider": "github"`, `"repository": "openshift-online/hypershell"`, `"ref": "refs/heads/main"`} {
		if !strings.Contains(got, want) {
			t.Errorf("get output lacks %s:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"connection", "client_secret"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("get output contains %q for an imported account", unwanted)
		}
	}

	list, err := runHsctl(t, "list", "platformServiceAccounts")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, want := range []string{`"repository_id": "R1"`, `"fullsend-main"`, `"repository_id": null`, `"repository_url": null`, `"federated_credentials": []`} {
		if !strings.Contains(list, want) {
			t.Errorf("list output lacks %s:\n%s", want, list)
		}
	}
}

func assertManagedByRepository(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatal("the command succeeded after the API refused it")
	}
	var managed *psa.RepositoryManagedError
	if !errors.As(err, &managed) || managed.Code != code {
		t.Fatalf("error = %v, want a RepositoryManagedError for %s", err, code)
	}
	for _, want := range []string{"managed by its Repository", code} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if code == psa.CodeFederationOnly {
		for _, want := range []string{"no client secret", "CI token broker"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not say %q", err, want)
			}
		}
	}
}

// A refused command that writes --output-file removes the file it created
// before the request, for both refusal codes.
// Verifies: PLAT-PSA-15.03
func TestRefusedOutputFileCommandsLeaveNoFile(t *testing.T) {
	for _, code := range []string{psa.CodeFederationOnly, psa.CodeManagedByRepository} {
		for name, command := range map[string]struct {
			route string
			argv  []string
		}{
			"regenerate": {"POST " + psaCollection + "/" + importedID + "/regenerate_secret", []string{"regenerate", "platformServiceAccountSecret", importedID}},
			"create":     {"POST " + psaCollection, []string{"create", "platformServiceAccount", "--name", "fullsend-hosted"}},
		} {
			t.Run(name+" "+code, func(t *testing.T) {
				requests, mu := policyServer(t, map[string]func(http.ResponseWriter){command.route: refusal(code)})
				output := filepath.Join(t.TempDir(), "fs.json")
				_, err := runHsctl(t, append(command.argv, "--output-file", output)...)
				assertManagedByRepository(t, err, code)
				if _, statErr := os.Stat(output); !os.IsNotExist(statErr) {
					t.Fatalf("the refused command left %s (stat error: %v)", output, statErr)
				}
				mu.Lock()
				defer mu.Unlock()
				if len(*requests) != 1 {
					t.Fatalf("requests = %+v, want the one refused request", *requests)
				}
			})
		}
	}
}

// update, delete and owner create of an imported account are refused with
// 409 service_account_managed_by_repository; hsctl says that its Repository
// manages the account and names the code.
// Verifies: PLAT-PSA-15.04
func TestChangeOfImportedAccountIsRefused(t *testing.T) {
	item := psaCollection + "/" + importedID
	for name, command := range map[string]struct {
		route string
		argv  []string
	}{
		"update":       {"PATCH " + item, []string{"update", "platformServiceAccount", importedID, "--description", "x"}},
		"delete":       {"DELETE " + item, []string{"delete", "platformServiceAccount", importedID, "--yes"}},
		"owner create": {"PUT " + item + "/owners/u2", []string{"create", "platformServiceAccountOwner", "--service-account-id", importedID, "--user-id", "u2"}},
		"owner delete": {"DELETE " + item + "/owners/u2", []string{"delete", "platformServiceAccountOwner", "--service-account-id", importedID, "--user-id", "u2"}},
	} {
		t.Run(name, func(t *testing.T) {
			policyServer(t, map[string]func(http.ResponseWriter){command.route: refusal(psa.CodeManagedByRepository)})
			var err error
			captureStdout(t, func() { _, err = runHsctl(t, command.argv...) })
			assertManagedByRepository(t, err, psa.CodeManagedByRepository)
		})
	}
}

// Disable and enable work for an imported account and print the account the
// API returns.
// Verifies: PLAT-PSA-15.05
func TestImportedAccountDisableAndEnable(t *testing.T) {
	disabled := strings.Replace(importedAccount, `"status": "ready"`, `"status": "disabled"`, 1)
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"POST " + psaCollection + "/" + importedID + "/disable": respondJSON(http.StatusOK, disabled),
		"POST " + psaCollection + "/" + importedID + "/enable":  respondJSON(http.StatusOK, importedAccount),
	})
	out, err := runHsctl(t, "disable", "platformServiceAccount", importedID)
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if !strings.Contains(out, `"status": "disabled"`) || !strings.Contains(out, `"repository_id": "R1"`) {
		t.Fatalf("disable output = %s", out)
	}
	out, err = runHsctl(t, "enable", "platformServiceAccount", importedID)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if !strings.Contains(out, `"status": "ready"`) || !strings.Contains(out, `"repository_id": "R1"`) {
		t.Fatalf("enable output = %s", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 2 || (*requests)[0].body != "" || (*requests)[1].body != "" {
		t.Fatalf("requests = %+v, want one bodyless disable and one bodyless enable", *requests)
	}
}
