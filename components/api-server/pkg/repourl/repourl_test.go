package repourl

import (
	"errors"
	"testing"
)

// Verifies: PLAT-DATA-10.05, PLAT-DATA-10.07, PLAT-DATA-10.08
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
		{"scp form", "git@github.com:openshift-online/hypershell.git", "https://github.com/openshift-online/hypershell"},
		{"scp form uppercase host", "git@GitHub.com:acme/app.git", "https://github.com/acme/app"},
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
		{"https no host", "https:" + "///acme/app", ""},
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

// Verifies: PLAT-DATA-10.05
func TestKeyMatchesVariants(t *testing.T) {
	base, err := Normalize("https://github.com/openshift-online/hypershell")
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"https://GitHub.com/OpenShift-Online/HyperShell.git/",
		"git@github.com:openshift-online/hypershell.git",
	} {
		n, err := Normalize(raw)
		if err != nil {
			t.Fatalf("Normalize(%q): %v", raw, err)
		}
		if Key(n) != Key(base) {
			t.Fatalf("Key(%q) = %q, want %q", n, Key(n), Key(base))
		}
	}
	if Key(base) == Key("https://github.com/openshift-online/other") {
		t.Fatal("different repositories must not share a key")
	}
}

func TestStoredKey(t *testing.T) {
	// A legacy stored value in a non-normalized accepted form still counts.
	if got, want := StoredKey("git@GitHub.com:Acme/App.git/"), Key("https://github.com/acme/app"); got != want {
		t.Fatalf("StoredKey legacy = %q, want %q", got, want)
	}
	// A stored value that is not an accepted form never equals an accepted URL.
	if StoredKey("https://github.com/acme") == Key("https://github.com/acme") {
		t.Fatal("an invalid stored value must not match an accepted key")
	}
}

func TestPath(t *testing.T) {
	cases := map[string]string{
		"https://github.com/acme/app":          "acme/app",
		"https://gitlab.example.com/g/sub/app": "g/sub/app",
		"https://github.com":                   "",
	}
	for in, want := range cases {
		if got := Path(in); got != want {
			t.Fatalf("Path(%q) = %q, want %q", in, got, want)
		}
	}
}

// Verifies: PLAT-DATA-10 -- spellings that would alias another repository are
// refused, and normalization is idempotent.
func TestNormalizeRefusesAliasesAndIsIdempotent(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/%61cme/app",
		"https://github.com/acme/./app",
		"https://github.com/acme/../app",
		"https://github.com./acme/app",
		"git@github.com.:acme/app",
		"git@github.com:acme/%2e%2e/app",
		`https://github.com/acme\app/x`,
	} {
		if got, err := Normalize(raw); err == nil {
			t.Errorf("Normalize(%q) = %q, want ErrInvalid", raw, got)
		}
	}
	for _, raw := range []string{
		"https://GitHub.com/acme/app.git/",
		"git@gitlab.example.com:group/sub/app.git",
		"https://git.example.com:8443/acme/app",
	} {
		once, err := Normalize(raw)
		if err != nil {
			t.Fatalf("Normalize(%q): %v", raw, err)
		}
		twice, err := Normalize(once)
		if err != nil || twice != once {
			t.Errorf("Normalize(%q) = %q, not a fixed point (%q, %v)", raw, once, twice, err)
		}
	}
}
