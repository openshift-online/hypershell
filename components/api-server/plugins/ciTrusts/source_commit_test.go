package ciTrusts

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/metadata"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// importCommitCtx returns an import context for repositoryID that carries commit
// as x-hypershell-import-commit-sha.
func importCommitCtx(repositoryID, commit string) context.Context {
	md := metadata.Pairs(pkgrbac.ImportRepositoryMetadataKey, repositoryID, pkgrbac.ImportCommitMetadataKey, commit)
	return metadata.NewIncomingContext(context.Background(), md)
}

// TestCITrustImportRecordsSourceCommit proves the import create and update
// handlers set source_commit_sha only from the import metadata, a write outside an
// import context keeps the stored value, and the gRPC presenter carries it.
// Verifies: PLAT-DATA-11.08
func TestCITrustImportRecordsSourceCommit(t *testing.T) {
	c1, c2 := strings.Repeat("c1", 20), strings.Repeat("c2", 20)

	svc := &captureCITrustService{gatewayOwner: strPtr("repo-1"), gatewayFound: true}
	h := &ciTrustGRPCHandler{service: svc}
	if _, err := h.CreateCITrust(importCommitCtx("repo-1", strings.ToUpper(c1)), importCreateReq()); err != nil {
		t.Fatalf("import create: %v", err)
	}
	if got := svc.created.SourceCommitSha; got == nil || *got != c1 {
		t.Fatalf("import create source_commit_sha = %v, want %s", got, c1)
	}

	direct := &captureCITrustService{gatewayOwner: strPtr("repo-1"), gatewayFound: true}
	if _, err := (&ciTrustGRPCHandler{service: direct}).CreateCITrust(context.Background(), importCreateReq()); err != nil {
		t.Fatalf("direct create: %v", err)
	}
	if direct.created.SourceCommitSha != nil {
		t.Fatalf("direct create source_commit_sha = %s, want nil", *direct.created.SourceCommitSha)
	}

	owned := &CITrust{Name: "ct", RepositoryID: strPtr("repo-1"), Role: "openshell-user", SourceCommitSha: strPtr(c1)}
	owned.ID = "ct-1"
	svc.getResult = owned
	role := "openshell-user"
	resp, err := h.UpdateCITrust(importCommitCtx("repo-1", c2), &pb.UpdateCITrustRequest{Id: "ct-1", Role: &role})
	if err != nil {
		t.Fatalf("import update: %v", err)
	}
	if got := resp.GetCiTrust().GetSourceCommitSha(); got != c2 {
		t.Fatalf("import update source_commit_sha = %q, want %s", got, c2)
	}

	if _, err := h.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", Role: &role}); err != nil {
		t.Fatalf("non-import update: %v", err)
	}
	if got := svc.replaced.SourceCommitSha; got == nil || *got != c2 {
		t.Fatalf("non-import update source_commit_sha = %v, want the stored %s", got, c2)
	}
}
