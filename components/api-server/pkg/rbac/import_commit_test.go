package rbac

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	verifiedCommitC1 = "1111111111111111111111111111111111111111"
	otherCommitC2    = "2222222222222222222222222222222222222222"
)

// importCommitCtx returns a context carrying the reconciled-Repository binding
// metadata and, when sha is not empty, the import commit metadata.
func importCommitCtx(repositoryID, sha string) context.Context {
	md := metadata.Pairs(ImportRepositoryMetadataKey, repositoryID)
	if sha != "" {
		md.Append(ImportCommitMetadataKey, sha)
	}
	return metadata.NewIncomingContext(context.Background(), md)
}

func wantCommitNotVerified(t *testing.T, err error) {
	t.Helper()
	st, _ := status.FromError(err)
	if st.Code() != codes.FailedPrecondition {
		t.Fatalf("code = %s (%v), want FailedPrecondition", st.Code(), err)
	}
	if !strings.HasPrefix(st.Message(), ImportCommitNotVerifiedReason) {
		t.Fatalf("message = %q, want prefix %s", st.Message(), ImportCommitNotVerifiedReason)
	}
}

// R1 imports at its verified commit C1: a create or update of an importable
// Kind with the commit metadata C2 or with no commit metadata is refused with
// FailedPrecondition "repository_commit_not_verified..."; C1 is authorized; a
// delete is authorized without commit metadata; a legacy Repository needs no
// commit metadata; a value that is not 40 hexadecimal characters is
// InvalidArgument.
// Verifies: SEC-RBAC-09.12
func TestAuthorizeControlPlaneGRPC_ImportCommitGate(t *testing.T) {
	imports := fakeImportResolver{
		known:    map[string]bool{"R1": true, "L1": true},
		verified: map[string]string{"R1": verifiedCommitC1},
	}
	writes := []string{
		"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate",
		"/hypershell.v1.SandboxTemplateService/UpdateSandboxTemplate",
		"/hypershell.v1.GatewayService/CreateGateway",
		"/hypershell.v1.GatewayService/UpdateGateway",
		"/hypershell.v1.AgentRuntimeService/CreateAgentRuntime",
		"/hypershell.v1.ProviderSpecService/UpdateProviderSpec",
		"/hypershell.v1.ProviderBindingService/CreateProviderBinding",
		"/hypershell.v1.InferenceRouteService/UpdateInferenceRoute",
		"/hypershell.v1.SecretSourceService/CreateSecretSource",
		"/hypershell.v1.CITrustService/CreateCITrust",
	}
	for _, method := range writes {
		t.Run(method, func(t *testing.T) {
			wantCommitNotVerified(t, authorizeControlPlaneGRPC(importCommitCtx("R1", otherCommitC2), "cluster-1", method, nil, nil, imports))
			wantCommitNotVerified(t, authorizeControlPlaneGRPC(importCommitCtx("R1", ""), "cluster-1", method, nil, nil, imports))
			if err := authorizeControlPlaneGRPC(importCommitCtx("R1", verifiedCommitC1), "cluster-1", method, nil, nil, imports); err != nil {
				t.Fatalf("with C1 = %v, want authorized", err)
			}
			if err := authorizeControlPlaneGRPC(importCommitCtx("R1", strings.ToUpper(verifiedCommitC1)), "cluster-1", method, nil, nil, imports); err != nil {
				t.Fatalf("with upper-case C1 = %v, want authorized", err)
			}
			if err := authorizeControlPlaneGRPC(importCommitCtx("L1", ""), "cluster-1", method, nil, nil, imports); err != nil {
				t.Fatalf("legacy without commit metadata = %v, want authorized", err)
			}
			if got := status.Code(authorizeControlPlaneGRPC(importCommitCtx("R1", "not-a-commit"), "cluster-1", method, nil, nil, imports)); got != codes.InvalidArgument {
				t.Fatalf("non-hex commit = %s, want InvalidArgument", got)
			}
			if got := status.Code(authorizeControlPlaneGRPC(importCommitCtx("L1", "abc"), "cluster-1", method, nil, nil, imports)); got != codes.InvalidArgument {
				t.Fatalf("legacy with a short commit = %s, want InvalidArgument", got)
			}
		})
	}

	for _, method := range []string{
		"/hypershell.v1.SandboxTemplateService/DeleteSandboxTemplate",
		"/hypershell.v1.GatewayService/DeleteGateway",
	} {
		t.Run(method+" is not gated", func(t *testing.T) {
			if err := authorizeControlPlaneGRPC(importCommitCtx("R1", ""), "cluster-1", method, nil, nil, imports); err != nil {
				t.Fatalf("delete without commit metadata = %v, want authorized", err)
			}
		})
	}

	t.Run("a verified_commit Repository with no recorded commit refuses", func(t *testing.T) {
		empty := fakeImportResolver{known: map[string]bool{"R1": true}, verified: map[string]string{"R1": ""}}
		wantCommitNotVerified(t, authorizeControlPlaneGRPC(importCommitCtx("R1", verifiedCommitC1), "cluster-1",
			"/hypershell.v1.SandboxTemplateService/CreateSandboxTemplate", nil, nil, empty))
	})
}

// PlatformServiceAccount create and update are held to the commit gate in the
// interceptor; delete and disable (the prune path) are not.
// Verifies: SEC-RBAC-09.12
func TestAuthorizeControlPlaneGRPC_PlatformServiceAccountImportCommitGate(t *testing.T) {
	imports := fakeImportResolver{
		known:    map[string]bool{"R1": true},
		verified: map[string]string{"R1": verifiedCommitC1},
	}
	for _, m := range psaImportMethods() {
		gated := strings.HasSuffix(m.method, "/CreatePlatformServiceAccount") || strings.HasSuffix(m.method, "/UpdatePlatformServiceAccount")
		err := authorizeControlPlaneGRPC(importCommitCtx("R1", otherCommitC2), "cluster-1", m.method, m.req, nil, imports)
		if gated {
			wantCommitNotVerified(t, err)
			if got := status.Code(authorizeControlPlaneGRPC(importCommitCtx("R1", "xyz"), "cluster-1", m.method, m.req, nil, imports)); got != codes.InvalidArgument {
				t.Fatalf("%s with a non-hex commit = %s, want InvalidArgument", m.method, got)
			}
			if err := authorizeControlPlaneGRPC(importCommitCtx("R1", verifiedCommitC1), "cluster-1", m.method, m.req, nil, imports); err != nil {
				t.Fatalf("%s with C1 = %v, want authorized", m.method, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s with C2 = %v, want authorized (not gated)", m.method, err)
		}
	}
}

// The source_commit_sha a handler stores: the commit metadata of an import
// write, lowercased; nil for a legacy import with no metadata; the stored value
// outside an import context.
// Verifies: PLAT-DATA-11.08
func TestImportSourceCommit(t *testing.T) {
	stored := otherCommitC2
	cases := []struct {
		name string
		ctx  context.Context
		want *string
	}{
		{"import with commit", importCommitCtx("R1", strings.ToUpper(verifiedCommitC1)), strPtr(verifiedCommitC1)},
		{"legacy import without commit", importCommitCtx("L1", ""), nil},
		{"import with malformed commit", importCommitCtx("R1", "zz"), nil},
		{"not an import write keeps the stored value", context.Background(), &stored},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ImportSourceCommit(tc.ctx, &stored)
			switch {
			case tc.want == nil && got != nil:
				t.Fatalf("got %q, want nil", *got)
			case tc.want != nil && (got == nil || *got != *tc.want):
				t.Fatalf("got %v, want %q", got, *tc.want)
			}
		})
	}
	if got := ImportCommitSHAFromContext(importCommitCtx("R1", " "+strings.ToUpper(verifiedCommitC1)+" ")); got != verifiedCommitC1 {
		t.Fatalf("ImportCommitSHAFromContext = %q, want trimmed lower-case", got)
	}
}
