package e2e

import "testing"

func TestSandboxAlreadyExists(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		want         bool
	}{
		{"grpc status", "Error: status: AlreadyExists, message: \"sandbox share-1 already exists\"", true},
		{"ansi colored", "\x1b[31merror:\x1b[0m sandbox Already Exists", true},
		{"route timeout", "Error: upstream request timeout", false},
		{"permission denied", "Error: status: PermissionDenied, message: \"not a member of workspace default\"", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sandboxAlreadyExists(tc.output); got != tc.want {
				t.Fatalf("sandboxAlreadyExists(%q) = %v; want %v", tc.output, got, tc.want)
			}
		})
	}
}

func TestMemberAddAlreadyDone(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		want         bool
	}{
		{"already a member", "subject is already a member of workspace default", true},
		{"exists", "Error: status: AlreadyExists", true},
		{"route timeout", "Error: upstream request timeout", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := memberAddAlreadyDone(tc.output); got != tc.want {
				t.Fatalf("memberAddAlreadyDone(%q) = %v; want %v", tc.output, got, tc.want)
			}
		})
	}
}

func TestSandboxListed(t *testing.T) {
	out := "\x1b[1mdev-000001\x1b[0m\n  share-000002  \nshare-0000021\n"
	if !sandboxListed(out, "share-000002") {
		t.Fatal("sandboxListed missed a listed name")
	}
	if !sandboxListed(out, "dev-000001") {
		t.Fatal("sandboxListed missed an ANSI-colored name")
	}
	if sandboxListed(out, "share-00000") {
		t.Fatal("sandboxListed matched a name prefix")
	}
}
