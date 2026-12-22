package ciTrusts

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

// TestCITrustImportRecordsSourcePath proves only an import write sets source_path,
// from the source_path of the request: an import create stores it, a direct create
// ignores it, an import update stores a moved path, a write outside an import
// context keeps the stored value, and an invalid path is InvalidArgument and writes
// nothing.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestCITrustImportRecordsSourcePath(t *testing.T) {
	c1 := strings.Repeat("c1", 20)
	path := ".hypershell/base/gateways/team/ci-trust.yaml"
	invalid := ".hypershell/./ci-trust.yaml"

	svc := &captureCITrustService{gatewayOwner: strPtr("repo-1"), gatewayFound: true}
	h := &ciTrustGRPCHandler{service: svc}
	req := importCreateReq()
	req.SourcePath = &path
	if _, err := h.CreateCITrust(importCommitCtx("repo-1", c1), req); err != nil {
		t.Fatalf("import create: %v", err)
	}
	if got := svc.created.SourcePath; got == nil || *got != path {
		t.Fatalf("import create source_path = %v, want %s", got, path)
	}

	direct := &captureCITrustService{gatewayOwner: strPtr("repo-1"), gatewayFound: true}
	if _, err := (&ciTrustGRPCHandler{service: direct}).CreateCITrust(context.Background(), req); err != nil {
		t.Fatalf("direct create: %v", err)
	}
	if direct.created.SourcePath != nil {
		t.Fatalf("direct create source_path = %s, want nil", *direct.created.SourcePath)
	}

	refused := &captureCITrustService{gatewayOwner: strPtr("repo-1"), gatewayFound: true}
	bad := importCreateReq()
	bad.SourcePath = &invalid
	if _, err := (&ciTrustGRPCHandler{service: refused}).CreateCITrust(importCommitCtx("repo-1", c1), bad); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import create with %q = %v, want InvalidArgument", invalid, err)
	}
	if refused.created != nil {
		t.Fatal("an import create with an invalid source_path reached the service")
	}

	owned := &CITrust{Name: "ct", RepositoryID: strPtr("repo-1"), Role: "openshell-user", SourcePath: strPtr(path)}
	owned.ID = "ct-1"
	svc.getResult = owned
	role := "openshell-user"
	moved := ".hypershell/moved/ci-trust.yaml"
	resp, err := h.UpdateCITrust(importCommitCtx("repo-1", c1), &pb.UpdateCITrustRequest{Id: "ct-1", Role: &role, SourcePath: &moved})
	if err != nil {
		t.Fatalf("import update: %v", err)
	}
	if got := resp.GetCiTrust().GetSourcePath(); got != moved {
		t.Fatalf("import update source_path = %q, want %s", got, moved)
	}

	other := ".hypershell/other.yaml"
	if _, err := h.UpdateCITrust(context.Background(), &pb.UpdateCITrustRequest{Id: "ct-1", Role: &role, SourcePath: &other}); err != nil {
		t.Fatalf("non-import update: %v", err)
	}
	if got := svc.replaced.SourcePath; got == nil || *got != moved {
		t.Fatalf("non-import update source_path = %v, want the stored %s", got, moved)
	}

	svc.replaced = nil
	if _, err := h.UpdateCITrust(importCommitCtx("repo-1", c1), &pb.UpdateCITrustRequest{Id: "ct-1", Role: &role, SourcePath: &invalid}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("import update with %q = %v, want InvalidArgument", invalid, err)
	}
	if svc.replaced != nil {
		t.Fatal("an import update with an invalid source_path reached the service")
	}
}

// TestCITrustRESTSourcePathIsReadOnly proves the REST conversion ignores a
// source_path in the body and the REST presenter shows the stored value or an
// explicit null.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestCITrustRESTSourcePathIsReadOnly(t *testing.T) {
	body := *openapi.NewCITrust("cp-1", "gw-1", openapi.CITrustAllOfSubject{}, "openshell-user")
	body.SetSourcePath(".hypershell/body.yaml")
	converted := ConvertCITrust(body)
	if converted.SourcePath != nil {
		t.Fatalf("ConvertCITrust copied source_path %s from the body", *converted.SourcePath)
	}
	presented := PresentCITrust(converted)
	if value, set := presented.GetSourcePathOk(); !set || value != nil {
		t.Fatalf("PresentCITrust source_path = %v (set %v), want explicit null", value, set)
	}
	converted.SourcePath = strPtr(".hypershell/stored.yaml")
	presentedStored := PresentCITrust(converted)
	if got := presentedStored.GetSourcePath(); got != ".hypershell/stored.yaml" {
		t.Fatalf("PresentCITrust source_path = %q, want the stored value", got)
	}
}
