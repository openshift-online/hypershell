package platformserviceaccount

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
)

const testSecret = "test-only-secret-value"

func login(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("HYPERSHELL_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	if err := config.Save(&config.Config{URL: server.URL, AccessToken: "test-token"}); err != nil {
		t.Fatal(err)
	}
}

// Verifies: PLAT-PSA-15.01
func TestCredentialBundleGoesOnlyToAPrivateFile(t *testing.T) {
	var request map[string]any
	login(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/hypershell/v1/platform_service_accounts" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "psa1", "credential": map[string]string{"client_id": "hs-psa-psa1", "client_secret": testSecret}})
	})
	output := filepath.Join(t.TempDir(), "fleet-bot.json")
	var stdout bytes.Buffer
	if err := CallWithSecret(&stdout, output, http.MethodPost, CollectionPath(), map[string]any{"name": "fleet-bot"}, http.StatusCreated); err != nil {
		t.Fatalf("create: %v", err)
	}
	if request["name"] != "fleet-bot" {
		t.Fatalf("request body = %v", request)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("output mode = %v, want 0600", info.Mode().Perm())
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(testSecret)) || !bytes.Contains(data, []byte("hs-psa-psa1")) {
		t.Fatal("the output file lacks the client ID or client secret")
	}
	if strings.Contains(stdout.String(), testSecret) {
		t.Fatal("standard output contains the client secret")
	}
}

func TestExistingOutputFileIsRefusedBeforeAnyRequest(t *testing.T) {
	requests := 0
	login(t, func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusCreated)
	})
	output := filepath.Join(t.TempDir(), "existing.json")
	if err := os.WriteFile(output, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CallWithSecret(&bytes.Buffer{}, output, http.MethodPost, CollectionPath(), nil, http.StatusCreated); err == nil {
		t.Fatal("an existing output file was accepted")
	}
	if requests != 0 {
		t.Fatal("a secret was requested with no place to write it")
	}
	if data, _ := os.ReadFile(output); string(data) != "keep" {
		t.Fatal("the existing file was changed")
	}
}

func TestFailedRequestLeavesNoOutputFile(t *testing.T) {
	login(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": "service_account_name_exists", "reason": "name is taken"})
	})
	output := filepath.Join(t.TempDir(), "out.json")
	err := CallWithSecret(&bytes.Buffer{}, output, http.MethodPost, CollectionPath(), nil, http.StatusCreated)
	if err == nil || !strings.Contains(err.Error(), "service_account_name_exists") {
		t.Fatalf("error = %v, want the API error code", err)
	}
	if _, statErr := os.Stat(output); !os.IsNotExist(statErr) {
		t.Fatal("an empty output file was left behind, which would block a retry")
	}
}

func TestPathsAndCostCenter(t *testing.T) {
	if got := OwnerPath("a/b", "u 1"); got != "/api/hypershell/v1/platform_service_accounts/a%2Fb/owners/u%201" {
		t.Fatalf("OwnerPath = %q", got)
	}
	if got := ActionPath("psa1", "regenerate_secret"); got != "/api/hypershell/v1/platform_service_accounts/psa1/regenerate_secret" {
		t.Fatalf("ActionPath = %q", got)
	}
	for value, valid := range map[string]bool{"cc-1042": true, "A.b_c-1": true, "": false, "cc 1042/eu": false, strings.Repeat("a", 65): false} {
		if err := ValidateCostCenter(value); (err == nil) != valid {
			t.Errorf("ValidateCostCenter(%q) error = %v, want valid = %v", value, err, valid)
		}
	}
}

// Only the two imported-account refusals are explained; every other error,
// including another 409, is returned unchanged.
// Verifies: PLAT-PSA-15.04
func TestExplainOnlyRewritesImportedAccountRefusals(t *testing.T) {
	if Explain(nil) != nil {
		t.Fatal("Explain(nil) is not nil")
	}
	other := errors.New("API returned 409 (service_account_name_exists): name is taken")
	if got := Explain(other); got != other {
		t.Fatalf("Explain changed an unrelated error: %v", got)
	}
	raw := errors.New(`API returned 409: {"code":"service_account_managed_by_repository","reason":"x"}`)
	var managed *RepositoryManagedError
	if got := Explain(raw); !errors.As(got, &managed) || managed.Code != CodeManagedByRepository || !errors.Is(got, raw) {
		t.Fatalf("Explain(%v) = %v, want a RepositoryManagedError wrapping it", raw, got)
	}
}
