package inferenceRoutes

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// sourcePathImportContext returns the incoming gRPC context of an import write
// for the Repository repositoryID; commit is sent as x-hypershell-import-commit-sha
// unless it is empty (a legacy import).
func sourcePathImportContext(repositoryID, commit string) context.Context {
	pairs := []string{pkgrbac.ImportRepositoryMetadataKey, repositoryID}
	if commit != "" {
		pairs = append(pairs, pkgrbac.ImportCommitMetadataKey, commit)
	}
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(pairs...))
}

func sourcePathOf(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// TestInferenceRouteImportRecordsSourcePath proves that only an import write sets
// source_path, from the source_path of the request: an import create stores it,
// a direct create ignores it, an invalid path is InvalidArgument and writes
// nothing.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestInferenceRouteImportRecordsSourcePath(t *testing.T) {
	repo := "repo-1"
	path := ".hypershell/base/platform/declaration.yaml"
	invalid := "../outside.yaml"
	importCtx := sourcePathImportContext(repo, strings.Repeat("c1", 20))
	svc := &stubInferenceRouteService{ret: sampleInferenceRoute()}
	h := &inferenceRouteGRPCHandler{service: svc}

	if _, err := h.CreateInferenceRoute(importCtx, &pb.CreateInferenceRouteRequest{WorkspaceId: "ws-1", ProviderBindingId: "pb-1", Model: "claude", SourcePath: &path}); err != nil {
		t.Fatalf("import create: %v", err)
	}
	if got := sourcePathOf(svc.got.SourcePath); got != path {
		t.Fatalf("import create source_path = %s, want %s", got, path)
	}

	if _, err := h.CreateInferenceRoute(context.Background(), &pb.CreateInferenceRouteRequest{WorkspaceId: "ws-1", ProviderBindingId: "pb-1", Model: "claude", SourcePath: &path}); err != nil {
		t.Fatalf("direct create: %v", err)
	}
	if svc.got.SourcePath != nil {
		t.Fatalf("direct create source_path = %s, want nil", *svc.got.SourcePath)
	}

	svc.got = nil
	if _, err := h.CreateInferenceRoute(importCtx, &pb.CreateInferenceRouteRequest{WorkspaceId: "ws-1", ProviderBindingId: "pb-1", Model: "claude", SourcePath: &invalid}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import create with %q = %v, want InvalidArgument", invalid, err)
	}
	if svc.got != nil {
		t.Fatal("an import create with an invalid source_path reached the service")
	}
}

// TestInferenceRouteRESTSourcePathIsReadOnly proves the REST create conversion ignores a
// source_path in the request body, and the REST presenter shows the stored value,
// or an explicit null.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestInferenceRouteRESTSourcePathIsReadOnly(t *testing.T) {
	body := *openapi.NewInferenceRoute("ws-1", "pb-1", "claude")
	body.SetSourcePath(".hypershell/body.yaml")
	converted := ConvertInferenceRoute(body)
	if converted.SourcePath != nil {
		t.Fatalf("ConvertInferenceRoute copied source_path %s from the body", *converted.SourcePath)
	}
	presented := PresentInferenceRoute(converted)
	if value, set := presented.GetSourcePathOk(); !set || value != nil {
		t.Fatalf("PresentInferenceRoute source_path = %v (set %v), want explicit null", value, set)
	}

	stored := sampleInferenceRoute()
	path := ".hypershell/stored.yaml"
	stored.SourcePath = &path
	presentedStored := PresentInferenceRoute(stored)
	if got := presentedStored.GetSourcePath(); got != path {
		t.Fatalf("PresentInferenceRoute source_path = %q, want %s", got, path)
	}
}
