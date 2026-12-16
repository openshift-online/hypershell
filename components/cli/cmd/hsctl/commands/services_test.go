package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Verifies: OSG-SVCX-20
func TestServiceVerbs(t *testing.T) {
	list, get, update := &cobra.Command{Use: "list"}, &cobra.Command{Use: "get"}, &cobra.Command{Use: "update"}
	root := tree(list, get, update)
	wireServices(list, get, update)
	for _, path := range []string{"list services", "list apps", "get service", "update service"} {
		cmd, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) != 0 || !cmd.Runnable() || IsLocalOnlyPath(path) {
			t.Fatalf("missing shared command %s", path)
		}
	}
	root.SetArgs([]string{"update", "service", "example", "--authentication", "public"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "--confirm-public") {
		t.Fatal("public access must require explicit confirmation before requesting data")
	}
	root.SetArgs([]string{"update", "service", "example", "--authentication", "authenticated"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "required or public") {
		t.Fatal("an unknown --authentication value must be rejected before any API call")
	}
}

// Verifies: OSG-SVCX-20.03
func TestSignInValueMapsToAuthenticatedPolicy(t *testing.T) {
	if accessPolicy("required") != "authenticated" || accessPolicy("public") != "public" {
		t.Fatal("--authentication required must send the authenticated policy")
	}
	if accessLabel("authenticated") != "sign-in required" || accessLabel("public") != "public" {
		t.Fatal("the authenticated policy must display as sign-in required")
	}
}

// hsctl narrows the service collection with the collection search language;
// a value with quotes or LIKE wildcards matches only literally.
// Verifies: OSG-SVCX-16
func TestServiceSearchUsesSearchLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"abcdefghijklmnop.apps.example.test": "host = 'abcdefghijklmnop.apps.example.test'",
		"abcdefghijklmnop":                   "host like 'abcdefghijklmnop.%'",
		"a_b%c'd":                            `host like 'a\_b\%c''d.%'`,
		"o'neil.example":                     "host = 'o''neil.example'",
	} {
		if got := serviceSearch(in); got != want {
			t.Errorf("serviceSearch(%q) = %q, want %q", in, got, want)
		}
	}
}

const testServiceList = `{"total":1,"items":[{"id":"abcdefghijklmnop","gateway_id":"gw-1","gateway":"demo","host":"abcdefghijklmnop.apps.example.test","workspace":"default","sandbox":"alpha","name":"web","protocol":"http","access":"authenticated","version":"v1","applied":true}]}`

// serviceServer answers the service collection and a canned PATCH reply, and
// points the CLI at itself through HYPERSHELL_CONFIG.
func serviceServer(t *testing.T, patchCode int, patchBody string) *[]string {
	t.Helper()
	var patches []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/hypershell/v1/services":
			_, _ = io.WriteString(w, testServiceList)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/hypershell/v1/gateways/gw-1/services/abcdefghijklmnop":
			body, _ := io.ReadAll(r.Body)
			patches = append(patches, string(body))
			w.WriteHeader(patchCode)
			_, _ = io.WriteString(w, patchBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg, err := json.Marshal(map[string]string{"url": server.URL, "access_token": "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HYPERSHELL_CONFIG", cfgPath)
	return &patches
}

func runServiceCommand(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	list, get, update := &cobra.Command{Use: "list"}, &cobra.Command{Use: "get"}, &cobra.Command{Use: "update"}
	root := tree(list, get, update)
	wireServices(list, get, update)
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(argv)
	err := root.Execute()
	return out.String(), err
}

// The table and JSON output carry the protocol the API returns.
// Verifies: OSG-SVCX-20
func TestServiceOutputShowsProtocol(t *testing.T) {
	serviceServer(t, http.StatusAccepted, "{}")
	out, err := runServiceCommand(t, "list", "services")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected a header and one row, got %q", out)
	}
	header, row := strings.Fields(lines[0]), lines[1]
	want := []string{"ID", "GATEWAY", "WORKSPACE", "SANDBOX", "SERVICE", "PROTOCOL", "URL", "ACCESS", "STATUS"}
	if strings.Join(header, " ") != strings.Join(want, " ") {
		t.Fatalf("header = %v, want %v", header, want)
	}
	if !strings.Contains(row, " http ") || !strings.Contains(row, "sign-in required") {
		t.Fatalf("row lacks the protocol or access: %q", row)
	}
	out, err = runServiceCommand(t, "get", "service", "abcdefghijklmnop", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got["protocol"] != "http" {
		t.Fatalf("JSON output dropped the protocol: %s", out)
	}
}

// A 409 is reported as a stale version with the recovery step, and other
// rejections name the API reason code.
// Verifies: OSG-SVCX-20, OSG-SVCX-16
func TestUpdateServiceRejections(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want []string
	}{
		{"stale version", http.StatusConflict, `{"kind":"Error","code":"stale_version","reason":"The service installation changed after you loaded it. Refresh the inventory and review the new version."}`,
			[]string{"stale version", "stale_version", "hsctl get service abcdefghijklmnop", "repeat the update"}},
		{"inventory unavailable", http.StatusConflict, `{"kind":"Error","code":"inventory_unavailable","reason":"Service exposure is not enabled or the controller is disconnected."}`,
			[]string{"inventory_unavailable", "service discovery is enabled", "hsctl get service abcdefghijklmnop"}},
		{"other conflict", http.StatusConflict, `{"kind":"Error","code":"ineligible","reason":"Service exposure needs workspace_mode managed."}`,
			[]string{"ineligible", "hsctl get service abcdefghijklmnop", "retry"}},
		{"forbidden", http.StatusForbidden, `{"kind":"Error","code":"service_management_forbidden","reason":"Managing services requires gateway:owner or gateway:admin on this gateway."}`,
			[]string{"service_management_forbidden", "gateway:owner"}},
		{"not found", http.StatusNotFound, `{"kind":"Error","code":"service_not_found","reason":"The service is not in the current inventory."}`,
			[]string{"service_not_found", "hsctl list services"}},
		{"bad request", http.StatusBadRequest, `{"kind":"Error","code":"invalid_policy","reason":"Send version and access authenticated or public."}`,
			[]string{"invalid_policy", "Send version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patches := serviceServer(t, tc.code, tc.body)
			_, err := runServiceCommand(t, "update", "service", "abcdefghijklmnop", "--authentication", "required")
			if err == nil {
				t.Fatal("a rejected change must fail")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
			if len(*patches) != 1 || !strings.Contains((*patches)[0], `"version":"v1"`) {
				t.Errorf("expected one PATCH with the resolved version, got %v", *patches)
			}
		})
	}
}

// An accepted change reports the desired policy in CLI terms.
// Verifies: OSG-SVCX-20.03
func TestUpdateServiceAccepted(t *testing.T) {
	patches := serviceServer(t, http.StatusAccepted, `{"access":"authenticated","applied":false}`)
	out, err := runServiceCommand(t, "update", "service", "abcdefghijklmnop", "--authentication", "required")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "sign-in required (pending)") {
		t.Fatalf("unexpected output %q", out)
	}
	if len(*patches) != 1 || !strings.Contains((*patches)[0], `"access":"authenticated"`) {
		t.Fatalf("expected the authenticated policy, got %v", *patches)
	}
}
