package repourl

import (
	"errors"
	"strings"
	"testing"
)

// The cases are the cases of components/api-server/pkg/repourl, so that hsctl
// accepts and normalizes a URL exactly as the API server does.
// Verifies: CLI-RVER-06, CLI-RVER-06.02, PLAT-DATA-10.07, PLAT-DATA-10.08
func TestNormalize(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string // empty means the value is rejected
	}{
		{"https canonical", "https://github.com/openshift-online/hypershell", "https://github.com/openshift-online/hypershell"},
		{"https case, .git and trailing slash", "https://GitHub.com/OpenShift-Online/HyperShell.git/", "https://github.com/OpenShift-Online/HyperShell"},
		{"https uppercase scheme", "HTTPS://github.com/acme/app", "https://github.com/acme/app"},
		{"https multiple trailing slashes", "https://github.com/acme/app//", "https://github.com/acme/app"},
		{"https only one .git removed", "https://github.com/acme/app.git.git", "https://github.com/acme/app.git"},
		{"https nested group", "https://gitlab.example.com/group/sub/app", "https://gitlab.example.com/group/sub/app"},
		{"https host with port", "https://git.example.com:8443/acme/app", "https://git.example.com:8443/acme/app"},
		{"surrounding spaces", "  https://github.com/acme/app  ", "https://github.com/acme/app"},
		{"scp form", "git@github.com:openshift-online/hypershell.git", "https://github.com/openshift-online/hypershell"},
		{"scp form uppercase host", "git@GitHub.com:acme/app.git", "https://github.com/acme/app"},
		{"scp form with spaces", " git@GitHub.com:acme/app.git ", "https://github.com/acme/app"},
		{"scp form no .git", "git@github.com:acme/app", "https://github.com/acme/app"},

		{"http scheme", "http://github.com/acme/app", ""},
		{"ssh scheme", "ssh://git@github.com/acme/app.git", ""},
		{"https user info", "https://token@github.com/acme/app", ""},
		{"https user and password", "https://user:pw@github.com/acme/app", ""},
		{"https no path", "https://github.com", ""},
		{"https root path", "https://github.com/", ""},
		{"https one segment", "https://github.com/acme", ""},
		{"https one segment with .git", "https://github.com/acme.git", ""},
		{"https query", "https://github.com/acme/app?ref=main", ""},
		{"https empty query", "https://github.com/acme/app?", ""},
		{"https fragment", "https://github.com/acme/app#readme", ""},
		{"https empty fragment", "https://github.com/acme/app#", ""},
		{"https empty segment", "https://github.com/acme//app", ""},
		{"https dot segment", "https://github.com/acme/../app", ""},
		{"https percent encoding", "https://github.com/acme/%61pp", ""},
		{"https host trailing dot", "https://github.com./acme/app", ""},
		{"https last segment only .git", "https://github.com/acme/.git.git", ""},
		{"https no host", "https:" + "///acme/app", ""},
		{"https opaque", "https:github.com/acme/app", ""},
		{"scp no host", "git@:acme/app", ""},
		{"scp one segment", "git@github.com:acme", ""},
		{"scp absolute path", "git@github.com:/acme/app", ""},
		{"scp query", "git@github.com:acme/app?x=1", ""},
		{"scp no colon", "git@github.com/acme/app", ""},
		{"empty", "", ""},
		{"relative", "acme/app", ""},
		{"too short", "u", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Normalize(tc.raw)
			if tc.want == "" {
				if !errors.Is(err, ErrInvalid) {
					t.Fatalf("Normalize(%q) = %q, %v; want ErrInvalid", tc.raw, got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("Normalize(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
			}
		})
	}
}

// Verifies: CLI-RVER-06
func TestPath(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/acme/app":              "acme/app",
		"https://gitlab.example.com/group/sub/app": "group/sub/app",
		"https://git.example.com:8443/acme/app":    "acme/app",
		"https://github.com":                       "",
	} {
		if got := Path(raw); got != want {
			t.Errorf("Path(%q) = %q, want %q", raw, got, want)
		}
	}
}

// The error names both accepted forms (CLI-RVER-06.02).
// Verifies: CLI-RVER-06.02
func TestErrInvalidNamesTheAcceptedForms(t *testing.T) {
	for _, want := range []string{"https://github.com/acme/app", "git@github.com:acme/app.git"} {
		if !strings.Contains(ErrInvalid.Error(), want) {
			t.Errorf("ErrInvalid does not name %q: %s", want, ErrInvalid)
		}
	}
}
