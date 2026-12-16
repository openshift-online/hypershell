package agentRuntimes

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
)

// TestAgentRuntimeImportRecordsSourcePath proves only an import write sets
// source_path, from the source_path of the request: an import create stores it, a
// direct create ignores it, an import update stores a moved path that the gRPC
// presenter carries, a write outside an import context keeps the stored value, and
// an invalid path is InvalidArgument and writes nothing.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestAgentRuntimeImportRecordsSourcePath(t *testing.T) {
	path := ".hypershell/base/gateways/team/agent-runtime.yaml"
	invalid := "/.hypershell/agent-runtime.yaml"
	svc := &captureAgentRuntimeService{}
	h := &agentRuntimeGRPCHandler{service: svc}

	if _, err := h.CreateAgentRuntime(importCtx("repo-1"), &pb.CreateAgentRuntimeRequest{Name: "amber", GatewayId: "gw-1", SourcePath: &path}); err != nil {
		t.Fatalf("import create: %v", err)
	}
	if got := svc.created.SourcePath; got == nil || *got != path {
		t.Fatalf("import create source_path = %v, want %s", got, path)
	}

	if _, err := h.CreateAgentRuntime(context.Background(), &pb.CreateAgentRuntimeRequest{Name: "amber", GatewayId: "gw-1", SourcePath: &path}); err != nil {
		t.Fatalf("direct create: %v", err)
	}
	if svc.created.SourcePath != nil {
		t.Fatalf("direct create source_path = %s, want nil", *svc.created.SourcePath)
	}

	svc.created = nil
	if _, err := h.CreateAgentRuntime(importCtx("repo-1"), &pb.CreateAgentRuntimeRequest{Name: "amber", GatewayId: "gw-1", SourcePath: &invalid}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import create with %q = %v, want InvalidArgument", invalid, err)
	}
	if svc.created != nil {
		t.Fatal("an import create with an invalid source_path reached the service")
	}

	repo := "repo-1"
	found := &AgentRuntime{Name: "amber", GatewayId: "gw-1", RepositoryId: &repo, SourcePath: &path}
	found.ID = "ar-1"
	svc.getResult = found
	moved := ".hypershell/moved/agent-runtime.yaml"
	resp, err := h.UpdateAgentRuntime(importCtx("repo-1"), &pb.UpdateAgentRuntimeRequest{Id: "ar-1", SourcePath: &moved})
	if err != nil {
		t.Fatalf("import update: %v", err)
	}
	if got := resp.GetAgentRuntime().GetSourcePath(); got != moved {
		t.Fatalf("import update source_path = %q, want %s", got, moved)
	}

	other := ".hypershell/other.yaml"
	if _, err := h.UpdateAgentRuntime(context.Background(), &pb.UpdateAgentRuntimeRequest{Id: "ar-1", SourcePath: &other}); err != nil {
		t.Fatalf("non-import update: %v", err)
	}
	if got := svc.replaced.SourcePath; got == nil || *got != moved {
		t.Fatalf("non-import update source_path = %v, want the stored %s", got, moved)
	}

	svc.replaced = nil
	if _, err := h.UpdateAgentRuntime(importCtx("repo-1"), &pb.UpdateAgentRuntimeRequest{Id: "ar-1", SourcePath: &invalid}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import update with %q = %v, want InvalidArgument", invalid, err)
	}
	if svc.replaced != nil {
		t.Fatal("an import update with an invalid source_path reached the service")
	}
}

// TestAgentRuntimeRESTSourcePathIsReadOnly proves the REST conversion ignores a
// source_path in the body and the REST presenter shows the stored value or an
// explicit null.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestAgentRuntimeRESTSourcePathIsReadOnly(t *testing.T) {
	body := *openapi.NewAgentRuntime("amber", "gw-1")
	body.SetSourcePath(".hypershell/body.yaml")
	converted := ConvertAgentRuntime(body)
	if converted.SourcePath != nil {
		t.Fatalf("ConvertAgentRuntime copied source_path %s from the body", *converted.SourcePath)
	}
	presented := PresentAgentRuntime(converted)
	if value, set := presented.GetSourcePathOk(); !set || value != nil {
		t.Fatalf("PresentAgentRuntime source_path = %v (set %v), want explicit null", value, set)
	}
	stored := ".hypershell/stored.yaml"
	converted.SourcePath = &stored
	presentedStored := PresentAgentRuntime(converted)
	if got := presentedStored.GetSourcePath(); got != stored {
		t.Fatalf("PresentAgentRuntime source_path = %q, want %s", got, stored)
	}
}
