package api

import (
	"testing"

	"gopkg.in/yaml.v3"
)

type openAPIOperation struct {
	OperationID string `yaml:"operationId"`
}

type openAPIPathItem struct {
	Get    *openAPIOperation `yaml:"get"`
	Post   *openAPIOperation `yaml:"post"`
	Patch  *openAPIOperation `yaml:"patch"`
	Delete *openAPIOperation `yaml:"delete"`
}

func TestGetOpenAPISpecReturnsCompleteContract(t *testing.T) {
	data, err := GetOpenAPISpec()
	if err != nil {
		t.Fatalf("read embedded OpenAPI document: %v", err)
	}

	var spec struct {
		OpenAPI string                     `yaml:"openapi"`
		Paths   map[string]openAPIPathItem `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse embedded OpenAPI document: %v", err)
	}
	if spec.OpenAPI != "3.0.3" {
		t.Fatalf("OpenAPI version = %q, want 3.0.3", spec.OpenAPI)
	}

	operationIDs := make(map[string]string)
	operationCount := 0
	for path, item := range spec.Paths {
		operations := map[string]*openAPIOperation{
			"GET": item.Get, "POST": item.Post, "PATCH": item.Patch, "DELETE": item.Delete,
		}
		for method, operation := range operations {
			if operation == nil {
				continue
			}
			operationCount++
			if operation.OperationID == "" {
				t.Errorf("%s %s has no operationId", method, path)
				continue
			}
			if previous, exists := operationIDs[operation.OperationID]; exists {
				t.Errorf("operationId %q is used by both %s and %s %s", operation.OperationID, previous, method, path)
			}
			operationIDs[operation.OperationID] = method + " " + path
		}
	}
	// 117 includes the owner directory search, add owner by username
	// (PLAT-PSA-21, PLAT-PSA-22), the client ID lookup (GTW-ACC-16), the
	// Repository verification request (PLAT-DATA-43), and the CI trust options
	// of a gateway (PLAT-CITR-27).
	if operationCount != 117 {
		t.Fatalf("embedded operation count = %d, want 117", operationCount)
	}
	if operation := spec.Paths["/api/hypershell/ext/ci_trusts/options"].Get; operation == nil {
		t.Fatal("embedded specification is missing the CI trust options endpoint")
	}
	if operation := spec.Paths["/api/hypershell/v1/gateways/{gateway_id}/sandbox_events"].Get; operation == nil || operation.OperationID != "listGatewaySandboxEvents" {
		t.Fatal("embedded specification is missing the sandbox events endpoint")
	}

	expectedDeletes := map[string]string{
		"/api/hypershell/v1/gateways/{id}":                                               "deleteGateway",
		"/api/hypershell/v1/managed_clusters/{id}":                                       "deleteManagedCluster",
		"/api/hypershell/v1/role_bindings/{id}":                                          "deleteRoleBinding",
		"/api/hypershell/v1/gateways/{gateway_id}/service_accounts/{service_account_id}": "deleteGatewayServiceAccount",
		"/api/hypershell/ext/repositories/{id}":                                          "deleteRepository",
		"/api/hypershell/ext/platform_gateway_policies/{id}":                             "deletePlatformGatewayPolicy",
	}
	for path, expectedOperationID := range expectedDeletes {
		operation := spec.Paths[path].Delete
		if operation == nil {
			t.Errorf("DELETE %s is missing", path)
			continue
		}
		if operation.OperationID != expectedOperationID {
			t.Errorf("DELETE %s operationId = %q, want %q", path, operation.OperationID, expectedOperationID)
		}
	}
}
