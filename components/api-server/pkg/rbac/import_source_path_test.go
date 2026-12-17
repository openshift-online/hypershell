package rbac

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The source_path of an import write is a normalized path relative to the
// repository root, or empty; any other value is InvalidArgument.
// Verifies: PLAT-DATA-11.09, SEC-RBAC-09.13
func TestValidateImportSourcePath(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		valid bool
	}{
		{"empty", "", true},
		{"file at the root", "kustomization.yaml", true},
		{"nested file", ".hypershell/base/platform/fullsend-hosted-psa.yaml", true},
		{"dot in a name", ".hypershell/a..b/x.yaml", true},
		{"unicode name", ".hypershell/café.yaml", true},
		{"exactly the limit", strings.Repeat("a", MaxImportSourcePathBytes), true},
		{"over the limit", strings.Repeat("a", MaxImportSourcePathBytes+1), false},
		{"leading slash", "/.hypershell/gateway.yaml", false},
		{"backslash", ".hypershell\\gateway.yaml", false},
		{"NUL", ".hypershell/a\x00.yaml", false},
		{"newline", ".hypershell/a\n.yaml", false},
		{"unit separator", ".hypershell/a\x1f.yaml", false},
		{"DEL", ".hypershell/a\x7f.yaml", false},
		{"empty segment", ".hypershell//gateway.yaml", false},
		{"trailing slash", ".hypershell/", false},
		{"dot segment", ".hypershell/./gateway.yaml", false},
		{"dot-dot segment", "../outside.yaml", false},
		{"inner dot-dot segment", ".hypershell/../outside.yaml", false},
		{"only dot", ".", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateImportSourcePath(tc.path)
			if tc.valid {
				if err != nil {
					t.Fatalf("ValidateImportSourcePath(%q) = %v, want valid", tc.path, err)
				}
				return
			}
			if st, _ := status.FromError(err); err == nil || st.Code() != codes.InvalidArgument {
				t.Fatalf("ValidateImportSourcePath(%q) = %v, want InvalidArgument", tc.path, err)
			}
		})
	}
}

// Only an import write sets source_path: outside an import context the stored
// value is kept and the request value is ignored; an import write stores the
// requested path (empty when absent, also for a legacy import with no commit
// metadata) and refuses an invalid one.
// Verifies: SEC-RBAC-09.13
func TestImportSourcePath(t *testing.T) {
	stored := ".hypershell/old.yaml"
	requested := ".hypershell/templates/st-1.yaml"
	invalid := "../outside.yaml"
	empty := ""

	got, err := ImportSourcePath(context.Background(), &requested, nil)
	if err != nil || got != nil {
		t.Fatalf("non-import create = %v, %v; want nil, nil", got, err)
	}
	got, err = ImportSourcePath(context.Background(), &requested, &stored)
	if err != nil || got == nil || *got != stored {
		t.Fatalf("non-import update = %v, %v; want the stored value", got, err)
	}
	// A non-import write never validates the ignored request value.
	if got, err = ImportSourcePath(context.Background(), &invalid, &stored); err != nil || got == nil || *got != stored {
		t.Fatalf("non-import update with an invalid value = %v, %v; want the stored value", got, err)
	}

	for _, ctx := range []context.Context{importCommitCtx("R1", verifiedCommitC1), importCommitCtx("L1", "")} {
		got, err = ImportSourcePath(ctx, &requested, &stored)
		if err != nil || got == nil || *got != requested {
			t.Fatalf("import update = %v, %v; want %q", got, err, requested)
		}
		got, err = ImportSourcePath(ctx, &empty, &stored)
		if err != nil || got == nil || *got != "" {
			t.Fatalf("import update with an empty path = %v, %v; want the empty path", got, err)
		}
		got, err = ImportSourcePath(ctx, nil, &stored)
		if err != nil || got == nil || *got != "" {
			t.Fatalf("import update with no path = %v, %v; want the empty path", got, err)
		}
		got, err = ImportSourcePath(ctx, &invalid, &stored)
		if st, _ := status.FromError(err); err == nil || st.Code() != codes.InvalidArgument || got != nil {
			t.Fatalf("import update with %q = %v, %v; want InvalidArgument", invalid, got, err)
		}
	}
}
