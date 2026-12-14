package repourl

import (
	"errors"
	"strings"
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

func TestKeyOfStoredValues(t *testing.T) {
	// A legacy stored value in a non-normalized accepted form still counts.
	if got, want := Key("git@GitHub.com:Acme/App.git/"), Key("https://github.com/acme/app"); got != want {
		t.Fatalf("Key legacy = %q, want %q", got, want)
	}
	// A stored value that is not an accepted form never equals an accepted URL.
	if Key("https://github.com/acme") == Key("https://github.com/acme/app") ||
		!strings.HasPrefix(Key("https://github.com/acme"), "raw:") {
		t.Fatal("an invalid stored value must not match an accepted key")
	}
}

// A request whose path ends in ".git" more than once is stored with one
// ".git" removed, and its key must equal the key of a stored "app" on both
// sides of the uniqueness check: Key(raw) == Key(Normalize(raw)) for every
// accepted input.
// Verifies: PLAT-DATA-10
func TestKeyOfRepeatedGitSuffix(t *testing.T) {
	want := Key("https://github.com/acme/app")
	for raw, stored := range map[string]string{
		"https://github.com/acme/app.git.git":     "https://github.com/acme/app.git",
		"https://github.com/acme/app.git.git.git": "https://github.com/acme/app.git.git",
		"git@github.com:acme/app.git.git.git/":    "https://github.com/acme/app.git.git",
	} {
		n, err := Normalize(raw)
		if err != nil {
			t.Fatalf("Normalize(%q): %v", raw, err)
		}
		if n != stored {
			t.Fatalf("Normalize(%q) = %q, want %q (one .git removed)", raw, n, stored)
		}
		if Key(raw) != want || Key(n) != want {
			t.Fatalf("Key(%q) = %q, Key(%q) = %q, want %q", raw, Key(raw), n, Key(n), want)
		}
	}
	for _, raw := range []string{
		"https://GitHub.com/acme/App.git/",
		"git@gitlab.example.com:group/sub/app.git",
		"https://git.example.com:8443/acme/app",
		"https://github.com/acme/app.git.git.git",
	} {
		k := Key(raw)
		n, err := Normalize(raw)
		if err != nil {
			t.Fatalf("Normalize(%q): %v", raw, err)
		}
		if Key(n) != k {
			t.Errorf("Key differs for %q and its stored form: Key=%q Key(Normalize)=%q", raw, k, Key(n))
		}
	}
}

// Case folding is ASCII only: a non-ASCII letter keeps its case.
// Verifies: PLAT-DATA-10
func TestKeyFoldsASCIIOnly(t *testing.T) {
	if Key("https://GITHUB.com/ACME/App") != Key("https://github.com/acme/app") {
		t.Fatal("ASCII letters must fold")
	}
	if Key("https://github.com/acme/\u00c9cole") == Key("https://github.com/acme/\u00e9cole") {
		t.Fatal("non-ASCII letters must not fold")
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

// Spellings that would alias another repository are refused, and
// normalization is idempotent.
// Verifies: PLAT-DATA-10
func TestNormalizeRefusesAliasesAndIsIdempotent(t *testing.T) {
	for _, raw := range []string{
		"https://github.com/%61cme/app",
		"https://github.com/acme/./app",
		"https://github.com/acme/../app",
		"https://github.com./acme/app",
		"git@github.com.:acme/app",
		"git@github.com:acme/%2e%2e/app",
		`https://github.com/acme\app/x`,
		// The stored form would lose its repository name.
		"https://github.com/acme/.git.git",
		"git@github.com:acme/.git",
		"https://github.com/acme/..git.git",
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

// The stored form of every accepted URL is itself accepted, and it has the
// same Key as the request value, so the two sides of the uniqueness check
// agree.
func FuzzStoredFormIsAcceptedWithSameKey(f *testing.F) {
	for _, seed := range []string{
		"https://github.com/acme/app", "https://github.com/acme/app.git.git.git/",
		"git@github.com:acme/app.git", "https://github.com/acme/.git.git",
		"https://GitHub.com/A/B.git//", "git@h:a/b/c.git.git",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		n, err := Normalize(raw)
		if err != nil {
			return
		}
		if _, err := Normalize(n); err != nil {
			t.Fatalf("stored form %q of %q is not accepted: %v", n, raw, err)
		}
		if Key(raw) != Key(n) {
			t.Fatalf("keys differ for %q: Key=%q Key(stored)=%q", raw, Key(raw), Key(n))
		}
	})
}
