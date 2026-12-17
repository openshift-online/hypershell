package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/commands"
)

const legacyInventory = `{
  "state": "legacy_routing",
  "reason": "cutover_available",
  "pending": false,
  "cutover": {"allowed": true, "reason": "cutover_available", "version": "rev-1", "affected_services": 2, "restart_required": ["b"]},
  "page": 1, "size": 100, "total": 2,
  "items": [
    {"id": "aaaaaaaaaaaaaaaa", "gateway_id": "gw1", "gateway": "blue", "host": "aaaaaaaaaaaaaaaa.apps.example.test", "workspace": "default", "sandbox": "a", "name": "web", "access": "authenticated", "version": "1", "applied": true, "legacy_url": "https://default--a.gateway.example.test/"},
    {"id": "bbbbbbbbbbbbbbbb", "gateway_id": "gw1", "gateway": "blue", "host": "bbbbbbbbbbbbbbbb.apps.example.test", "workspace": "default", "sandbox": "b", "name": "api", "access": "authenticated", "version": "1", "applied": true, "legacy_url": "https://default--b.gateway.example.test/"}
  ]
}`

func respond(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

// runHsctlStreams runs hsctl and returns standard output and standard error.
func runHsctlStreams(t *testing.T, argv ...string) (string, string, error) {
	t.Helper()
	if err := commands.ResetFlags(root); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	root.SetArgs(argv)
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader(""))
	t.Cleanup(func() {
		root.SetArgs(nil)
		root.SetOut(nil)
		root.SetErr(nil)
		root.SetIn(nil)
	})
	err := root.Execute()
	return out.String(), errOut.String(), err
}

func posted(requests []recordedRequest) []recordedRequest {
	var out []recordedRequest
	for _, r := range requests {
		if r.method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

// Verifies: OSG-SVXT-06.01, OSG-SVXT-02.08
func TestCutoverWithoutConfirmationPrintsTheReviewAndSendsNothing(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways/gw1/services": respond(200, legacyInventory),
	})
	out, _, err := runHsctlStreams(t, "update", "gateway", "gw1", "--service-routing=direct")
	if err == nil || !strings.Contains(err.Error(), "--confirm-cutover") {
		t.Fatalf("expected a non-zero exit that names --confirm-cutover, got %v", err)
	}
	for _, want := range []string{
		"Affected services: 2",
		"https://default--a.gateway.example.test/",
		"https://default--b.gateway.example.test/",
		"stops working permanently",
		"*.openshell.localhost",
		"sign-in required",
		"restarts once",
		"Sandboxes that need a restart (1): b",
		"stay unreachable until each one is restarted after the cutover completes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("review is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "(1): a") || strings.Contains(out, ": a, b") {
		t.Errorf("sandbox a has an application listener and must not be listed for a restart:\n%s", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if writes := posted(*requests); len(writes) != 0 {
		t.Fatalf("no cutover request may be sent without --confirm-cutover, got %+v", writes)
	}
}

// Verifies: OSG-SVXT-06
func TestConfirmedCutoverSendsTheReviewedVersion(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways/gw1/services":          respond(200, legacyInventory),
		"POST /api/hypershell/v1/gateways/gw1/services/cutover": respond(202, `{"accepted": true, "phase": "requested"}`),
	})
	out, _, err := runHsctlStreams(t, "update", "gateway", "gw1", "--service-routing=direct", "--confirm-cutover")
	if err != nil {
		t.Fatalf("confirmed cutover failed: %v", err)
	}
	if !strings.Contains(out, "phase: requested") {
		t.Errorf("output does not report the phase:\n%s", out)
	}
	mu.Lock()
	defer mu.Unlock()
	writes := posted(*requests)
	if len(writes) != 1 || writes[0].path != "/api/hypershell/v1/gateways/gw1/services/cutover" {
		t.Fatalf("expected one cutover request, got %+v", writes)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(writes[0].body), &body); err != nil {
		t.Fatal(err)
	}
	if body["version"] != "rev-1" || body["confirm"] != true {
		t.Fatalf("cutover body = %v, want the reviewed version with confirm true", body)
	}
}

// Verifies: OSG-SVXT-06, OSG-SVXT-02.03
func TestCutoverConflictReportsReasonAndRecovery(t *testing.T) {
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways/gw1/services": respond(200, legacyInventory),
		"POST /api/hypershell/v1/gateways/gw1/services/cutover": respond(409,
			`{"kind": "Error", "code": "cutover_review_stale", "reason": "The services or the deployed configuration changed after you loaded the review. Review the cutover again."}`),
	})
	_, _, err := runHsctlStreams(t, "update", "gateway", "gw1", "--service-routing=direct", "--confirm-cutover")
	if err == nil {
		t.Fatal("a 409 must exit non-zero")
	}
	for _, want := range []string{"409", "cutover_review_stale", "Run the command again to review the cutover"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q is missing %q", err, want)
		}
	}
}

// Verifies: OSG-SVXT-06
func TestOtherServiceRoutingValuesAreRejectedWithoutAPICalls(t *testing.T) {
	for _, value := range []string{"legacy", "gateway", "on", ""} {
		requests, mu := policyServer(t, map[string]func(http.ResponseWriter){})
		_, _, err := runHsctlStreams(t, "update", "gateway", "gw1", "--service-routing="+value, "--confirm-cutover")
		if err == nil || !strings.Contains(err.Error(), "direct") {
			t.Errorf("--service-routing=%q must be rejected, got %v", value, err)
		}
		mu.Lock()
		if len(*requests) != 0 {
			t.Errorf("--service-routing=%q called the API: %+v", value, *requests)
		}
		mu.Unlock()
	}
}

// Verifies: OSG-SVXT-06
func TestGetGatewayShowsServiceRoutingAndCutoverPhase(t *testing.T) {
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways/gw1": respond(200, `{"id": "gw1", "workspace_mode": "managed", "gateway_service_routing": "legacy",
			"service_routing_cutover_phase": "blocked", "service_routing_cutover_reason": "application_ingress_not_configured"}`),
	})
	out, errOut, err := runHsctlStreams(t, "get", "gateway", "gw1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"gateway_service_routing"`) {
		t.Errorf("standard output must keep the gateway JSON:\n%s", out)
	}
	for _, want := range []string{"Service routing: legacy", "Service routing cutover: blocked", "application_ingress_not_configured", "Application ingress is not configured"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("summary is missing %q:\n%s", want, errOut)
		}
	}
}

// Verifies: OSG-SVXT-06, OSG-SVXT-04.01
func TestOptOutOnLegacyGatewayWarnsOnStandardError(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways/gw1":   respond(200, `{"id": "gw1", "workspace_mode": "managed", "gateway_service_routing": "legacy"}`),
		"PATCH /api/hypershell/v1/gateways/gw1": respond(200, `{"id": "gw1", "service_discovery_enabled": false}`),
	})
	_, errOut, err := runHsctlStreams(t, "update", "gateway", "gw1", "--service-discovery-enabled=false")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut, "current gateway URLs stop working permanently") {
		t.Errorf("standard error must warn that the gateway URLs stop working permanently:\n%s", errOut)
	}
	mu.Lock()
	defer mu.Unlock()
	writes := posted(*requests)
	if len(writes) != 1 || writes[0].method != http.MethodPatch || !strings.Contains(writes[0].body, `"service_discovery_enabled":false`) {
		t.Fatalf("expected the opt-out PATCH, got %+v", writes)
	}
}

// Verifies: OSG-SVXT-06
func TestOptOutOnDirectGatewayDoesNotWarn(t *testing.T) {
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/gateways/gw1":   respond(200, `{"id": "gw1", "workspace_mode": "managed", "gateway_service_routing": "disabled"}`),
		"PATCH /api/hypershell/v1/gateways/gw1": respond(200, `{"id": "gw1"}`),
	})
	_, errOut, err := runHsctlStreams(t, "update", "gateway", "gw1", "--service-discovery-enabled=false")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(errOut, "legacy routing") {
		t.Errorf("a direct gateway must not get the legacy warning:\n%s", errOut)
	}
}

// Verifies: OSG-SVXT-06
func TestListServicesShowsLegacyRoutingStatus(t *testing.T) {
	policyServer(t, map[string]func(http.ResponseWriter){
		"GET /api/hypershell/v1/services": respond(200, `{"kind": "SandboxServiceList", "page": 1, "size": 100, "total": 1, "items": [
			{"id": "aaaaaaaaaaaaaaaa", "gateway_id": "gw1", "gateway": "blue", "host": "aaaaaaaaaaaaaaaa.apps.example.test", "workspace": "default", "sandbox": "a", "name": "web", "access": "authenticated", "version": "1", "applied": true, "legacy_url": "https://default--a.gateway.example.test/"}]}`),
	})
	out, _, err := runHsctlStreams(t, "list", "services")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"STATUS", "legacy routing", "https://default--a.gateway.example.test/"} {
		if !strings.Contains(out, want) {
			t.Errorf("list services is missing %q:\n%s", want, out)
		}
	}
}
