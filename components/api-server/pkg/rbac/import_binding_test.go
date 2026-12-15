package rbac

import (
	"context"
	"errors"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// fakeImportResolver reports whether a Repository id is in its known set.
type fakeImportResolver struct {
	known map[string]bool
	// notAllowed lists the known Repositories whose import_allowed is false.
	notAllowed map[string]bool
	// verified maps a known Repository whose import_source is verified_commit
	// to its verified_commit_sha. Any other allowed Repository is legacy.
	verified map[string]string
	err      error
}

func (f fakeImportResolver) RepositoryImport(_ context.Context, id string) (RepositoryImportState, error) {
	if f.err != nil {
		return RepositoryImportState{}, f.err
	}
	if !f.known[id] || f.notAllowed[id] {
		return RepositoryImportState{Source: ImportSourceNone}, nil
	}
	if sha, ok := f.verified[id]; ok {
		return RepositoryImportState{Source: ImportSourceVerifiedCommit, VerifiedCommitSHA: sha}, nil
	}
	return RepositoryImportState{Source: ImportSourceLegacy}, nil
}

func (f fakeImportResolver) RepositoryExists(_ context.Context, id string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	return f.known[id], nil
}

// importCtx returns a context carrying the reconciled-Repository binding metadata.
func importCtx(repositoryID string) context.Context {
	md := metadata.Pairs(ImportRepositoryMetadataKey, repositoryID)
	return metadata.NewIncomingContext(context.Background(), md)
}

// TestAuthorizeControlPlaneGRPC_ImportWriteBinding pins the declarative-import write
// authorization: an owned-kind write by a registered control plane is allowed only
// when the reconciled Repository is named in trusted metadata AND exists, and a
// Repository write stays denied regardless.
func TestAuthorizeControlPlaneGRPC_ImportWriteBinding(t *testing.T) {
	const clusterID = "cluster-1"
	imports := fakeImportResolver{known: map[string]bool{"repo-1": true}}

	t.Run("owned-kind write with a valid repository binding is allowed", func(t *testing.T) {
		err := authorizeControlPlaneGRPC(importCtx("repo-1"), clusterID,
			"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate", nil, nil, imports)
		if err != nil {
			t.Fatalf("want allowed, got %v", err)
		}
	})

	t.Run("owned-kind write without a repository binding is denied", func(t *testing.T) {
		err := authorizeControlPlaneGRPC(context.Background(), clusterID,
			"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate", nil, nil, imports)
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("want PermissionDenied, got %s", status.Code(err))
		}
	})

	t.Run("owned-kind write naming an unknown repository is denied", func(t *testing.T) {
		err := authorizeControlPlaneGRPC(importCtx("ghost"), clusterID,
			"/hypershell.v1.SecretSourceService/DeleteSecretSource", nil, nil, imports)
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("want PermissionDenied, got %s", status.Code(err))
		}
	})

	t.Run("a resolver failure is Unavailable, never a grant", func(t *testing.T) {
		failing := fakeImportResolver{err: context.DeadlineExceeded}
		err := authorizeControlPlaneGRPC(importCtx("repo-1"), clusterID,
			"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate", nil, nil, failing)
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("want Unavailable, got %s", status.Code(err))
		}
	})

	t.Run("nil resolver is Unavailable when a binding is present", func(t *testing.T) {
		err := authorizeControlPlaneGRPC(importCtx("repo-1"), clusterID,
			"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate", nil, nil, nil)
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("want Unavailable, got %s", status.Code(err))
		}
	})

	t.Run("Repository writes stay denied even with a binding", func(t *testing.T) {
		err := authorizeControlPlaneGRPC(importCtx("repo-1"), clusterID,
			"/hypershell.v1.RepositoryService/CreateRepository", nil, nil, imports)
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("want PermissionDenied, got %s", status.Code(err))
		}
	})
}

// TestImportOwnershipMark confirms the ownership mark is taken from trusted metadata
// and never from a client-supplied value, and that cross-Repository writes are
// refused.
func TestImportOwnershipMark(t *testing.T) {
	t.Run("set from reconciled repository metadata", func(t *testing.T) {
		got := ImportOwnershipMark(importCtx("repo-1"))
		if got == nil || *got != "repo-1" {
			t.Fatalf("mark = %v, want repo-1", got)
		}
	})
	t.Run("nil without an import context", func(t *testing.T) {
		if got := ImportOwnershipMark(context.Background()); got != nil {
			t.Fatalf("mark = %v, want nil", got)
		}
	})
}

func TestEnforceImportOwnership(t *testing.T) {
	repo1 := "repo-1"
	repo2 := "repo-2"
	t.Run("same owner passes", func(t *testing.T) {
		if err := EnforceImportOwnership(importCtx("repo-1"), &repo1); err != nil {
			t.Fatalf("want nil, got %v", err)
		}
	})
	// Verifies: SEC-RBAC-09.07
	t.Run("different owner refused", func(t *testing.T) {
		if status.Code(EnforceImportOwnership(importCtx("repo-1"), &repo2)) != codes.PermissionDenied {
			t.Fatalf("want PermissionDenied")
		}
	})
	// Verifies: SEC-RBAC-09.07
	t.Run("unowned resource refused in import context", func(t *testing.T) {
		if status.Code(EnforceImportOwnership(importCtx("repo-1"), nil)) != codes.PermissionDenied {
			t.Fatalf("want PermissionDenied")
		}
	})
	t.Run("no import context is a no-op", func(t *testing.T) {
		if err := EnforceImportOwnership(context.Background(), nil); err != nil {
			t.Fatalf("want nil, got %v", err)
		}
	})
}

// TestIsImportExtKindWrite confirms only owned-kind writes are treated as import
// writes (so the bootstrap allowlist is kept off them), and reads and Repository
// writes are not.
func TestIsImportExtKindWrite(t *testing.T) {
	cases := map[string]bool{
		"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate": true,
		"/hypershell.v1.SecretSourceService/DeleteSecretSource":       true,
		"/hypershell.v1.CITrustService/CreateCITrust":                 true,
		"/hypershell.v1.CITrustService/DeleteCITrust":                 true,
		"/hypershell.v1.CITrustService/ListCITrusts":                  false,
		"/hypershell.v1.CIProviderService/CreateCIProvider":           false,
		"/hypershell.v1.SandboxTemplateService/ListSandboxTemplates":  false,
		"/hypershell.v1.RepositoryService/CreateRepository":           false,
		"/hypershell.v1.GatewayService/CreateGateway":                 false,
	}
	for method, want := range cases {
		if got := IsImportExtKindWrite(method); got != want {
			t.Fatalf("IsImportExtKindWrite(%s) = %v, want %v", method, got, want)
		}
	}
}

// lockingImportResolver is a fakeImportResolver that takes the import write
// lock, failing with lockErr.
type lockingImportResolver struct {
	fakeImportResolver
	lockErr error
	locks   *[]string
}

func (f lockingImportResolver) LockForImportWrite(_ context.Context, id string) error {
	*f.locks = append(*f.locks, id)
	return f.lockErr
}

// An import write takes the import write lock of its Repository, and is
// Unavailable (retryable) while a delete holds it; an import-scoped read takes
// no lock (data-model.spec.md PLAT-DATA-46, "Import writes").
func TestAuthorizeImportWrite_ImportLock(t *testing.T) {
	var locks []string
	imports := lockingImportResolver{fakeImportResolver: fakeImportResolver{known: map[string]bool{"repo-1": true}}, locks: &locks}
	if err := authorizeImportWrite(importCtx("repo-1"), imports); err != nil {
		t.Fatalf("import write with a free lock = %v, want allowed", err)
	}
	if len(locks) != 1 || locks[0] != "repo-1" {
		t.Fatalf("locks = %v, want [repo-1]", locks)
	}

	imports.lockErr = errors.New("a delete of the repository is in progress")
	if err := authorizeImportWrite(importCtx("repo-1"), imports); status.Code(err) != codes.Unavailable {
		t.Fatalf("import write with a busy lock = %v, want Unavailable", err)
	}

	// A PlatformServiceAccount read is import-scoped too: it checks the
	// binding and takes no lock, so a delete in progress does not refuse it.
	locks = nil
	if err := authorizeImportBinding(importCtx("repo-1"), imports); err != nil {
		t.Fatalf("import-scoped binding read with a busy lock = %v, want allowed", err)
	}
	if len(locks) != 0 {
		t.Fatalf("binding read took locks %v, want none", locks)
	}

	locks = nil
	repoID := "repo-1"
	req := &pb.ListGatewaysRequest{RepositoryId: &repoID}
	if _, err := importScopedReadExempt(importCtx("repo-1"), listGatewaysMethod, req, imports); err != nil {
		t.Fatalf("import-scoped read = %v", err)
	}
	if len(locks) != 0 {
		t.Fatalf("an import-scoped read took the import lock: %v", locks)
	}
}
