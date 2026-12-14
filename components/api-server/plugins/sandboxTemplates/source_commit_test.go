package sandboxTemplates

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/metadata"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

var (
	sourceCommitC1 = strings.Repeat("c1", 20)
	sourceCommitC2 = strings.Repeat("c2", 20)
)

// importContext returns the incoming gRPC context of an import write for the
// Repository repositoryID; commit is sent as x-hypershell-import-commit-sha unless
// it is empty (a legacy import that carries no commit).
func importContext(repositoryID, commit string) context.Context {
	pairs := []string{pkgrbac.ImportRepositoryMetadataKey, repositoryID}
	if commit != "" {
		pairs = append(pairs, pkgrbac.ImportCommitMetadataKey, commit)
	}
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs(pairs...))
}

func sourceCommitOf(st *SandboxTemplate) string {
	if st.SourceCommitSha == nil {
		return "<nil>"
	}
	return *st.SourceCommitSha
}

// TestSandboxTemplateImportRecordsSourceCommit proves the import create and update
// handlers set source_commit_sha only from the import metadata: an import create at
// C1 stores C1, an import update at C2 stores C2, a legacy import update that carries
// no commit stores nil, and a write outside an import context keeps the stored value.
// The gRPC presenter carries the stored value to the control plane.
// Verifies: PLAT-DATA-11.08
func TestSandboxTemplateImportRecordsSourceCommit(t *testing.T) {
	stored := sampleSandboxTemplate()
	repo := "repo-1"
	stored.RepositoryId = &repo
	svc := &stubSandboxTemplateService{ret: stored}
	h := &sandboxTemplateGRPCHandler{service: svc}

	// Import create at C1 (sent upper-case; stored lower-case).
	if _, err := h.CreateSandboxTemplate(importContext(repo, strings.ToUpper(sourceCommitC1)), &pb.CreateSandboxTemplateRequest{
		Name: "st-1", Image: "img",
	}); err != nil {
		t.Fatalf("import create: %v", err)
	}
	if got := sourceCommitOf(svc.got); got != sourceCommitC1 {
		t.Fatalf("import create source_commit_sha = %s, want %s", got, sourceCommitC1)
	}
	stored.SourceCommitSha = svc.got.SourceCommitSha

	// Import update at C2 records the new commit.
	image := "img:v2"
	if _, err := h.UpdateSandboxTemplate(importContext(repo, sourceCommitC2), &pb.UpdateSandboxTemplateRequest{Id: "st-1", Image: &image}); err != nil {
		t.Fatalf("import update at C2: %v", err)
	}
	if got := sourceCommitOf(svc.got); got != sourceCommitC2 {
		t.Fatalf("import update source_commit_sha = %s, want %s", got, sourceCommitC2)
	}
	if got := sandboxTemplateToProto(svc.got).GetSourceCommitSha(); got != sourceCommitC2 {
		t.Fatalf("gRPC presenter source_commit_sha = %q, want %s", got, sourceCommitC2)
	}

	// A write outside an import context (no import metadata) keeps the stored value.
	if _, err := h.UpdateSandboxTemplate(context.Background(), &pb.UpdateSandboxTemplateRequest{Id: "st-1", Image: &image}); err != nil {
		t.Fatalf("non-import update: %v", err)
	}
	if got := sourceCommitOf(svc.got); got != sourceCommitC2 {
		t.Fatalf("non-import update source_commit_sha = %s, want the stored %s", got, sourceCommitC2)
	}

	// A legacy import update that carries no commit stores nil.
	if _, err := h.UpdateSandboxTemplate(importContext(repo, ""), &pb.UpdateSandboxTemplateRequest{Id: "st-1", Image: &image}); err != nil {
		t.Fatalf("legacy import update: %v", err)
	}
	if svc.got.SourceCommitSha != nil {
		t.Fatalf("legacy import update source_commit_sha = %s, want nil", *svc.got.SourceCommitSha)
	}
}

// TestCreateSandboxTemplate_NoImportContextLeavesSourceCommitUnset proves a direct
// gRPC create (no import metadata) stores no source commit, even when a commit
// header is present without the import binding.
// Verifies: PLAT-DATA-11.08
func TestCreateSandboxTemplate_NoImportContextLeavesSourceCommitUnset(t *testing.T) {
	svc := &stubSandboxTemplateService{ret: sampleSandboxTemplate()}
	h := &sandboxTemplateGRPCHandler{service: svc}
	ctx := metadata.NewIncomingContext(context.Background(),
		metadata.Pairs(pkgrbac.ImportCommitMetadataKey, sourceCommitC1))

	if _, err := h.CreateSandboxTemplate(ctx, &pb.CreateSandboxTemplateRequest{Name: "n", Image: "img"}); err != nil {
		t.Fatalf("CreateSandboxTemplate: %v", err)
	}
	if svc.got.SourceCommitSha != nil {
		t.Fatalf("source_commit_sha = %s, want nil outside an import context", *svc.got.SourceCommitSha)
	}
}

// TestSandboxTemplateRESTSourceCommitIsReadOnly proves the REST create conversion
// ignores a source_commit_sha in the request body (the REST create handler stores
// the converted model, so the created resource has an empty source commit), while
// the REST presenter shows the stored value.
// Verifies: PLAT-DATA-11.08
func TestSandboxTemplateRESTSourceCommitIsReadOnly(t *testing.T) {
	body := openapi.SandboxTemplate{Name: "n", Image: "img"}
	body.SetSourceCommitSha(sourceCommitC1)

	converted := ConvertSandboxTemplate(body)
	if converted.SourceCommitSha != nil {
		t.Fatalf("ConvertSandboxTemplate copied source_commit_sha %s from the body", *converted.SourceCommitSha)
	}

	presented := PresentSandboxTemplate(converted)
	if value, set := presented.GetSourceCommitShaOk(); !set || value != nil {
		t.Fatalf("PresentSandboxTemplate source_commit_sha = %v (set %v), want explicit null", value, set)
	}

	stored := sampleSandboxTemplate()
	commit := sourceCommitC2
	stored.SourceCommitSha = &commit
	presentedStored := PresentSandboxTemplate(stored)
	if got := presentedStored.GetSourceCommitSha(); got != sourceCommitC2 {
		t.Fatalf("PresentSandboxTemplate source_commit_sha = %q, want %s", got, sourceCommitC2)
	}
}
