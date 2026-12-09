package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func created(body string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(body))
	}
}

func jsonBody(t *testing.T, raw string) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("request body %q is not JSON: %v", raw, err)
	}
	return out
}

// Verifies: GTW-BKP-17.01
func TestCreateGatewayRestoreOntoNamedCluster(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(w http.ResponseWriter){
		"POST /api/hypershell/v1/gateway_restores": created(`{"kind":"GatewayRestore","id":"rs-1","backup_id":"X","target_cluster":"hyp0-spoke2","phase":"Pending"}`),
	})
	if _, err := runHsctl(t, "create", "gatewayRestore", "--backup-id", "X", "--target-cluster", "hyp0-spoke2"); err != nil {
		t.Fatalf("create gatewayRestore: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 1 {
		t.Fatalf("got %d requests, want 1", len(*requests))
	}
	body := jsonBody(t, (*requests)[0].body)
	if body["backup_id"] != "X" || body["target_cluster"] != "hyp0-spoke2" {
		t.Errorf("create body = %v, want backup_id X and target_cluster hyp0-spoke2", body)
	}
}

func TestCreateGatewayBackup(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(w http.ResponseWriter){
		"POST /api/hypershell/v1/gateway_backups": created(`{"kind":"GatewayBackup","id":"bk-1","gateway_id":"gw-1","phase":"Pending"}`),
	})
	if _, err := runHsctl(t, "create", "gatewayBackup", "--gateway-id", "gw-1"); err != nil {
		t.Fatalf("create gatewayBackup: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if body := jsonBody(t, (*requests)[0].body); body["gateway_id"] != "gw-1" {
		t.Errorf("create body = %v, want gateway_id gw-1", body)
	}
}

func TestRebuildGatewayRestoreSandboxes(t *testing.T) {
	accepted := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"kind":"GatewayRestore","id":"rs-1","sandboxes":[{"workspace":"dev","name":"agent-1","rebuild_state":"requested"}]}`))
	}
	requests, mu := policyServer(t, map[string]func(w http.ResponseWriter){
		"POST /api/hypershell/v1/gateway_restores/rs-1/rebuild_sandboxes": accepted,
	})
	out, err := runHsctl(t, "rebuild", "gatewayRestore", "rs-1", "--sandbox", "dev/agent-1", "--sandbox", "ci/runner")
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if out == "" {
		t.Error("rebuild printed nothing")
	}
	if _, err := runHsctl(t, "rebuild", "gatewayRestore", "rs-1", "--all"); err != nil {
		t.Fatalf("rebuild --all: %v", err)
	}
	if _, err := runHsctl(t, "rebuild", "gatewayRestore", "rs-1"); err == nil {
		t.Error("rebuild without --sandbox or --all should fail")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 2 {
		t.Fatalf("got %d requests, want 2", len(*requests))
	}
	first := jsonBody(t, (*requests)[0].body)
	sandboxes, _ := first["sandboxes"].([]interface{})
	if len(sandboxes) != 2 || sandboxes[0] != "dev/agent-1" || sandboxes[1] != "ci/runner" {
		t.Errorf("first rebuild body = %v", first)
	}
	if second := jsonBody(t, (*requests)[1].body); second["all"] != true {
		t.Errorf("second rebuild body = %v, want all", second)
	}
}

func TestApplyGatewayRestoreCreatesARequest(t *testing.T) {
	requests, mu := policyServer(t, map[string]func(w http.ResponseWriter){
		"POST /api/hypershell/v1/gateway_restores": created(`{"kind":"GatewayRestore","id":"rs-9","backup_id":"X"}`),
	})
	manifest := filepath.Join(t.TempDir(), "restore.yaml")
	if err := os.WriteFile(manifest, []byte(`apiVersion: hypershell.redhat.io/v1
kind: GatewayRestore
metadata:
  name: restore-gw
spec:
  backup_id: X
  target_cluster: hyp0-spoke2
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runHsctl(t, "apply", "-f", manifest); err != nil {
		t.Fatalf("apply: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*requests) != 1 || (*requests)[0].method != http.MethodPost {
		t.Fatalf("apply sent %v, want one POST and no find-by-name list", *requests)
	}
	body := jsonBody(t, (*requests)[0].body)
	if body["backup_id"] != "X" || body["target_cluster"] != "hyp0-spoke2" {
		t.Errorf("apply body = %v", body)
	}
	if _, hasName := body["name"]; hasName {
		t.Errorf("apply body = %v; a restore has no name field", body)
	}
}
