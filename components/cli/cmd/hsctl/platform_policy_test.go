package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/commands"
	"github.com/openshift-online/hypershell/components/cli/pkg/apierror"
)

type recordedRequest struct {
	method string
	path   string
	query  string
	body   string
}

// policyServer serves canned responses keyed by "METHOD path" and records every
// request. HYPERSHELL_CONFIG points the CLI at it with a static token.
func policyServer(t *testing.T, responses map[string]func(w http.ResponseWriter)) (*[]recordedRequest, *sync.Mutex) {
	t.Helper()
	var (
		mu       sync.Mutex
		requests []recordedRequest
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, recordedRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, body: string(body)})
		mu.Unlock()
		respond, ok := responses[r.Method+" "+r.URL.Path]
		if !ok {
			http.Error(w, `{"code":"HYPERSHELL-404","reason":"not found"}`, http.StatusNotFound)
			return
		}
		respond(w)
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
	return &requests, &mu
}

func runHsctl(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	if err := commands.ResetFlags(root); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root.SetArgs(argv)
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetIn(strings.NewReader(""))
	t.Cleanup(func() {
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
		root.SetIn(nil)
	})
	err := root.Execute()
	return out.String(), err
}

const policyWithStatus = `{
  "kind": "PlatformGatewayPolicy",
  "id": "p1",
  "name": "cpu-cap",
  "cedar": "forbid (principal, action, resource) when { context.cpuRequestMillis > 4000 };",
  "enforcement_mode": "audit",
  "effective_mode": "audit",
  "status": {
    "rollout": {"total": 2, "applied": 1, "pending": 1, "unsupported": 0},
    "findings_last_24h": {"would_reject": 7, "would_add_defaults": 3}
  }
}`

// hsctl get platform-gateway-policy (the spec's hyphenated name is an alias of
// the camelCase command, like the sibling extension commands) calls the
// extension get-by-id path and renders the read-only status: the rollout
// counts, including total, and the 24-hour finding counts. Per-gateway rows
// are not part of the policy; they are a paginated sub-collection, so get
// makes exactly one request and renders no per-gateway rows.
// Verifies: CLI-EXT-06.01
func TestPlatformGatewayPolicyGetRendersStatus(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/ext/platform_gateway_policies/p1": func(w http.ResponseWriter) {
			_, _ = io.WriteString(w, policyWithStatus)
		},
	})

	out, err := runHsctl(t, "get", "platform-gateway-policy", "p1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	var got struct {
		Status struct {
			Gateways json.RawMessage `json:"gateways"`
			Rollout  struct {
				Total   int `json:"total"`
				Applied int `json:"applied"`
				Pending int `json:"pending"`
			} `json:"rollout"`
			Findings struct {
				WouldReject      int `json:"would_reject"`
				WouldAddDefaults int `json:"would_add_defaults"`
			} `json:"findings_last_24h"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("get output is not the policy JSON: %v\n%s", err, out)
	}
	if got.Status.Gateways != nil {
		t.Errorf("get rendered per-gateway rows %s, want only rollout counts", got.Status.Gateways)
	}
	if got.Status.Rollout.Total != 2 || got.Status.Rollout.Applied != 1 || got.Status.Rollout.Pending != 1 {
		t.Errorf("rollout counts missing from output: %+v", got.Status.Rollout)
	}
	if got.Status.Findings.WouldReject != 7 || got.Status.Findings.WouldAddDefaults != 3 {
		t.Errorf("24-hour finding counts missing from output: %+v", got.Status.Findings)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 1 || (*requests)[0].path != "/api/hypershell/ext/platform_gateway_policies/p1" {
		t.Errorf("requests = %+v, want one GET of the extension get-by-id path", *requests)
	}
}

// The policy toggle and a gateway's effective policies are read through the
// same registrar, from the paths the API serves.
// Verifies: CLI-EXT-06.01
func TestPlatformPolicyReadCommandsCallTheirPaths(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		path string
	}{
		{[]string{"list", "platform-gateway-policies", "--output", "json"}, "/api/hypershell/ext/platform_gateway_policies"},
		{[]string{"get", "platform-policy-settings"}, "/api/hypershell/ext/platform_policy_settings"},
		{[]string{"get", "effective-policies", "g1"}, "/api/hypershell/v1/gateways/g1/effective_policies"},
	} {
		t.Run(strings.Join(tc.argv[:2], " "), func(t *testing.T) {
			requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
				"GET " + tc.path: func(w http.ResponseWriter) {
					_, _ = io.WriteString(w, `{"kind":"List","page":1,"size":0,"total":0,"items":[]}`)
				},
			})
			if _, err := runHsctl(t, tc.argv...); err != nil {
				t.Fatalf("%v: %v", tc.argv, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(*requests) == 0 || (*requests)[0].method != http.MethodGet || (*requests)[0].path != tc.path {
				t.Errorf("requests = %+v, want GET %s", *requests, tc.path)
			}
		})
	}
}

// hsctl list platformGatewayPolicyGateways requests exactly the page the user
// asked for from the policy's gateways sub-collection and prints its rows. The
// flags pass through unchanged: an out-of-range --size is not rejected or
// clamped by the CLI, so the API 400 naming size reaches the user.
// Verifies: CLI-EXT-06.03
func TestPlatformGatewayPolicyGatewaysListsOnePage(t *testing.T) {
	const path = "/api/hypershell/ext/platform_gateway_policies/p1/gateways"
	var items []string
	for i := 51; i <= 100; i++ {
		items = append(items, fmt.Sprintf(`{"gateway_id":"g%03d","gateway_name":"gw-%03d","condition":"Applied","revision":3,"applied_revision":3,"effective_mode":"audit","message":"","non_compliant_sandbox_count":0,"non_compliant_sandboxes":[],"would_reject_24h":%d}`, i, i, i))
	}
	page2 := fmt.Sprintf(`{"kind":"PlatformGatewayPolicyGatewayList","page":2,"size":50,"total":500,"items":[%s]}`, strings.Join(items, ","))

	t.Run("page 2 of size 50", func(t *testing.T) {
		requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
			"GET " + path: func(w http.ResponseWriter) { _, _ = io.WriteString(w, page2) },
		})
		out, err := runHsctl(t, "list", "platformGatewayPolicyGateways", "p1", "--size", "50", "--page", "2",
			"--search", "condition = 'Applied'", "--order-by", "would_reject_24h desc")
		if err != nil {
			t.Fatalf("list: %v", err)
		}

		mu.Lock()
		defer mu.Unlock()
		if len(*requests) != 1 || (*requests)[0].method != http.MethodGet || (*requests)[0].path != path {
			t.Fatalf("requests = %+v, want exactly one GET %s", *requests, path)
		}
		query, err := url.ParseQuery((*requests)[0].query)
		if err != nil {
			t.Fatal(err)
		}
		want := url.Values{"page": {"2"}, "size": {"50"}, "search": {"condition = 'Applied'"}, "orderBy": {"would_reject_24h desc"}}
		for key, value := range want {
			if query.Get(key) != value[0] {
				t.Errorf("query %s = %q, want %q (full query %q)", key, query.Get(key), value[0], (*requests)[0].query)
			}
		}

		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 51 {
			t.Fatalf("output has %d lines, want a header and 50 rows:\n%s", len(lines), out)
		}
		if !strings.Contains(lines[0], "GATEWAY ID") || !strings.Contains(lines[0], "WOULD REJECT 24H") {
			t.Errorf("header = %q, want the gateway_id column", lines[0])
		}
		if !strings.Contains(lines[1], "g051") || !strings.Contains(lines[50], "g100") {
			t.Errorf("rows are not page 2: first %q, last %q", lines[1], lines[50])
		}
	})

	t.Run("size 101 surfaces the API 400", func(t *testing.T) {
		requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
			"GET " + path: func(w http.ResponseWriter) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"kind":"Error","code":"HYPERSHELL-400","reason":"size must be between 1 and 100"}`)
			},
		})
		_, err := runHsctl(t, "list", "platform-gateway-policy-gateways", "p1", "--size", "101")
		if err == nil {
			t.Fatal("list --size 101 succeeded, want the API 400")
		}
		for _, want := range []string{"400", "size"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not contain %q", err, want)
			}
		}

		mu.Lock()
		defer mu.Unlock()
		if len(*requests) != 1 {
			t.Fatalf("requests = %+v, want the CLI to send --size 101 to the API once", *requests)
		}
		if q, _ := url.ParseQuery((*requests)[0].query); q.Get("size") != "101" {
			t.Errorf("size = %q, want 101 passed through unchanged", q.Get("size"))
		}
	})
}

// A policy create, update, delete, or toggle change by a caller without
// platform-policy:admin or platform:admin gets the API 403, which the command
// surfaces as a denied operation rather than a retryable error.
// Verifies: CLI-EXT-06.02
func TestPlatformPolicyWritesSurface403AsDenied(t *testing.T) {
	cedarFile := filepath.Join(t.TempDir(), "cpu-cap.cedar")
	if err := os.WriteFile(cedarFile, []byte("forbid (principal, action, resource);"), 0o600); err != nil {
		t.Fatal(err)
	}
	forbidden := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"kind":"Error","code":"HYPERSHELL-403","reason":"platform-policy:admin required"}`)
	}

	for _, tc := range []struct {
		name   string
		argv   []string
		method string
		path   string
	}{
		{"create", []string{"create", "platform-gateway-policy", "--name", "cpu-cap", "--cedar-file", cedarFile, "--gateway-id", "g1"},
			http.MethodPost, "/api/hypershell/ext/platform_gateway_policies"},
		{"update", []string{"update", "platform-gateway-policy", "p1", "--enforcement-mode", "enforce"},
			http.MethodPatch, "/api/hypershell/ext/platform_gateway_policies/p1"},
		{"delete", []string{"delete", "platform-gateway-policy", "p1", "--yes"},
			http.MethodDelete, "/api/hypershell/ext/platform_gateway_policies/p1"},
		{"toggle", []string{"update", "platform-policy-settings", "--mode", "enforce"},
			http.MethodPatch, "/api/hypershell/ext/platform_policy_settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
				tc.method + " " + tc.path: forbidden,
			})

			_, err := runHsctl(t, tc.argv...)
			if err == nil {
				t.Fatalf("%v succeeded, want a denied error", tc.argv)
			}
			if !apierror.IsDenied(err) {
				t.Fatalf("error %q (%T) is not a denied error", err, err)
			}
			msg := err.Error()
			for _, want := range []string{"permission denied", "platform-policy:admin", "retrying will not succeed"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q does not contain %q", msg, want)
				}
			}

			mu.Lock()
			defer mu.Unlock()
			if len(*requests) != 1 || (*requests)[0].method != tc.method || (*requests)[0].path != tc.path {
				t.Errorf("requests = %+v, want exactly one %s %s (no retry)", *requests, tc.method, tc.path)
			}
		})
	}
}

// create and update send the documented body: create always carries name and
// cedar plus the target; update sends only the fields that were set.
func TestPlatformGatewayPolicyWriteBodies(t *testing.T) {
	cedarFile := filepath.Join(t.TempDir(), "cpu-cap.cedar")
	if err := os.WriteFile(cedarFile, []byte("forbid (principal, action, resource);"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok := func(status int) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"id":"p1"}`)
		}
	}
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"POST /api/hypershell/ext/platform_gateway_policies":     ok(http.StatusCreated),
		"PATCH /api/hypershell/ext/platform_gateway_policies/p2": ok(http.StatusOK),
	})

	if _, err := runHsctl(t, "create", "platformGatewayPolicy", "--name", "cpu-cap", "--cedar-file", cedarFile,
		"--user-message", "CPU capped", "--gateway-id", "g1,g2", "--exclude", "g3"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := runHsctl(t, "update", "platformGatewayPolicy", "p2", "--description", "new"); err != nil {
		t.Fatalf("update: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 2 {
		t.Fatalf("requests = %+v, want 2", *requests)
	}
	var created map[string]interface{}
	if err := json.Unmarshal([]byte((*requests)[0].body), &created); err != nil {
		t.Fatal(err)
	}
	target, _ := created["target"].(map[string]interface{})
	if created["name"] != "cpu-cap" || created["cedar"] != "forbid (principal, action, resource);" ||
		created["user_message"] != "CPU capped" || target["all"] != false ||
		len(target["gateway_ids"].([]interface{})) != 2 || len(target["exclude"].([]interface{})) != 1 {
		t.Errorf("create body = %s", (*requests)[0].body)
	}
	if got := (*requests)[1].body; got != `{"description":"new"}` {
		t.Errorf("update body = %s, want only the description", got)
	}
}
