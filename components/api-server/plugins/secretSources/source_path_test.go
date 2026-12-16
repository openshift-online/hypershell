package secretSources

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

// TestSecretSourceImportRecordsSourcePath proves that only an import write sets
// source_path, from the source_path of the request: an import create stores it,
// a direct create ignores it, an invalid path is InvalidArgument and writes
// nothing, an import update stores a moved path, a legacy import update stores the empty path, and a non-import update keeps the stored value.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestSecretSourceImportRecordsSourcePath(t *testing.T) {
	repo := "repo-1"
	path := ".hypershell/base/platform/declaration.yaml"
	invalid := "../outside.yaml"
	importCtx := sourcePathImportContext(repo, strings.Repeat("c1", 20))
	svc := &stubSecretSourceService{ret: sampleSecretSource()}
	h := &secretSourceGRPCHandler{service: svc}

	if _, err := h.CreateSecretSource(importCtx, &pb.CreateSecretSourceRequest{Name: "gateway-oidc", AgentRuntimeId: "ar-1", Purpose: "gateway-identity", Backend: "kubernetes", SourcePath: &path}); err != nil {
		t.Fatalf("import create: %v", err)
	}
	if got := sourcePathOf(svc.got.SourcePath); got != path {
		t.Fatalf("import create source_path = %s, want %s", got, path)
	}

	if _, err := h.CreateSecretSource(context.Background(), &pb.CreateSecretSourceRequest{Name: "gateway-oidc", AgentRuntimeId: "ar-1", Purpose: "gateway-identity", Backend: "kubernetes", SourcePath: &path}); err != nil {
		t.Fatalf("direct create: %v", err)
	}
	if svc.got.SourcePath != nil {
		t.Fatalf("direct create source_path = %s, want nil", *svc.got.SourcePath)
	}

	svc.got = nil
	if _, err := h.CreateSecretSource(importCtx, &pb.CreateSecretSourceRequest{Name: "gateway-oidc", AgentRuntimeId: "ar-1", Purpose: "gateway-identity", Backend: "kubernetes", SourcePath: &invalid}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import create with %q = %v, want InvalidArgument", invalid, err)
	}
	if svc.got != nil {
		t.Fatal("an import create with an invalid source_path reached the service")
	}

	// An import update stores the moved path; the gRPC presenter carries it.
	stored := sampleSecretSource()
	stored.RepositoryId = &repo
	stored.SourcePath = &path
	svc.ret = stored
	moved := ".hypershell/moved/declaration.yaml"
	if _, err := h.UpdateSecretSource(importCtx, &pb.UpdateSecretSourceRequest{Id: stored.ID, SourcePath: &moved}); err != nil {
		t.Fatalf("import update: %v", err)
	}
	if got := sourcePathOf(svc.got.SourcePath); got != moved {
		t.Fatalf("import update source_path = %s, want %s", got, moved)
	}
	if got := secretSourceToProto(svc.got).GetSourcePath(); got != moved {
		t.Fatalf("gRPC presenter source_path = %q, want %s", got, moved)
	}

	// A legacy import update (no commit metadata) with an empty path stores the
	// empty path, not nil.
	empty := ""
	if _, err := h.UpdateSecretSource(sourcePathImportContext(repo, ""), &pb.UpdateSecretSourceRequest{Id: stored.ID, SourcePath: &empty}); err != nil {
		t.Fatalf("legacy import update: %v", err)
	}
	if got := svc.got.SourcePath; got == nil || *got != "" {
		t.Fatalf("legacy import update source_path = %s, want the empty path", sourcePathOf(got))
	}

	// A write outside an import context ignores the request value and keeps the
	// stored value.
	stored.SourcePath = &moved
	other := ".hypershell/other.yaml"
	if _, err := h.UpdateSecretSource(context.Background(), &pb.UpdateSecretSourceRequest{Id: stored.ID, SourcePath: &other}); err != nil {
		t.Fatalf("non-import update: %v", err)
	}
	if got := sourcePathOf(svc.got.SourcePath); got != moved {
		t.Fatalf("non-import update source_path = %s, want the stored %s", got, moved)
	}

	// An import update with an invalid path is InvalidArgument and writes nothing.
	svc.got = nil
	if _, err := h.UpdateSecretSource(importCtx, &pb.UpdateSecretSourceRequest{Id: stored.ID, SourcePath: &invalid}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import update with %q = %v, want InvalidArgument", invalid, err)
	}
	if svc.got != nil {
		t.Fatal("an import update with an invalid source_path reached the service")
	}
}

// TestSecretSourceRESTSourcePathIsReadOnly proves the REST create conversion ignores a
// source_path in the request body, and the REST presenter shows the stored value,
// or an explicit null.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestSecretSourceRESTSourcePathIsReadOnly(t *testing.T) {
	body := *openapi.NewSecretSource("gateway-oidc", "ar-1", "gateway-identity", "kubernetes")
	body.SetSourcePath(".hypershell/body.yaml")
	converted := ConvertSecretSource(body)
	if converted.SourcePath != nil {
		t.Fatalf("ConvertSecretSource copied source_path %s from the body", *converted.SourcePath)
	}
	presented := PresentSecretSource(converted)
	if value, set := presented.GetSourcePathOk(); !set || value != nil {
		t.Fatalf("PresentSecretSource source_path = %v (set %v), want explicit null", value, set)
	}

	stored := sampleSecretSource()
	path := ".hypershell/stored.yaml"
	stored.SourcePath = &path
	presentedStored := PresentSecretSource(stored)
	if got := presentedStored.GetSourcePath(); got != path {
		t.Fatalf("PresentSecretSource source_path = %q, want %s", got, path)
	}
}
