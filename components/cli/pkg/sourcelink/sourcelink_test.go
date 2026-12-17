package sourcelink

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

const (
	commit    = "0123456789abcdef0123456789abcdef01234567"
	psaPath   = ".hypershell/base/platform/fullsend-hosted-psa.yaml"
	githubURL = "https://github.com/openshift-online/hypershell"
)

func r1() Repository {
	return Repository{
		Provider:           ProviderGitHub,
		URL:                githubURL,
		ForgeFullName:      "openshift-online/hypershell",
		ForgeDefaultBranch: "main",
		ImportSource:       "verified_commit",
		ImportPath:         ".hypershell",
	}
}

// The github links of a file and of the import root, with the view ref at the
// source commit.
// Verifies: PLAT-DATA-11.10, PLAT-DATA-11
func TestBuildGitHub(t *testing.T) {
	got := Build(r1(), Source{Path: psaPath, CommitSHA: commit})
	want := Links{
		Repo:       "openshift-online/hypershell",
		ImportRoot: ".hypershell",
		View:       githubURL + "/blob/" + commit + "/" + psaPath,
		Edit:       githubURL + "/edit/main/" + psaPath,
	}
	if got != want {
		t.Errorf("Build =\n%+v\nwant\n%+v", got, want)
	}

	got = Build(r1(), Source{CommitSHA: commit})
	want = Links{Repo: "openshift-online/hypershell", ImportRoot: ".hypershell", ImportRootView: githubURL + "/tree/" + commit + "/.hypershell"}
	if got != want {
		t.Errorf("Build without a source path =\n%+v\nwant\n%+v", got, want)
	}
}

// The forgejo forms: src/commit and src/branch, and _edit.
// Verifies: PLAT-DATA-11
func TestBuildForgejo(t *testing.T) {
	repo := Repository{Provider: ProviderForgejo, URL: "https://Forge.Example.com/team/app.git", ForgeDefaultBranch: "release/2.x"}
	got := Build(repo, Source{Path: "deploy/a.yaml", CommitSHA: commit})
	if want := "https://forge.example.com/team/app/src/commit/" + commit + "/deploy/a.yaml"; got.View != want {
		t.Errorf("view = %q, want %q", got.View, want)
	}
	if want := "https://forge.example.com/team/app/_edit/release/2.x/deploy/a.yaml"; got.Edit != want {
		t.Errorf("edit = %q, want %q", got.Edit, want)
	}
	got = Build(repo, Source{Path: "deploy/a.yaml"})
	if want := "https://forge.example.com/team/app/src/branch/release/2.x/deploy/a.yaml"; got.View != want {
		t.Errorf("branch view = %q, want %q", got.View, want)
	}
	got = Build(repo, Source{})
	if want := "https://forge.example.com/team/app/src/branch/release/2.x/.hypershell"; got.ImportRootView != want {
		t.Errorf("import root view = %q, want %q", got.ImportRootView, want)
	}
}

// Path encodes each segment of source_path and of the branch.
// Verifies: PLAT-DATA-11.10
func TestBuildEncodesThePath(t *testing.T) {
	got := Build(r1(), Source{Path: ".hypershell/my file#1.yaml", CommitSHA: commit})
	if want := githubURL + "/blob/" + commit + "/.hypershell/my%20file%231.yaml"; got.View != want {
		t.Errorf("view = %q, want %q", got.View, want)
	}
	if want := githubURL + "/edit/main/.hypershell/my%20file%231.yaml"; got.Edit != want {
		t.Errorf("edit = %q, want %q", got.Edit, want)
	}
	repo := r1()
	repo.ForgeDefaultBranch = "feature/a b?"
	if got, want := Build(repo, Source{Path: "a.yaml"}).Edit, githubURL+"/edit/feature/a%20b%3F/a.yaml"; got != want {
		t.Errorf("edit = %q, want %q", got, want)
	}
}

// A source_commit_sha that is not 40 hexadecimal characters is no view ref:
// the view link falls back to forge_default_branch, and without either there
// is no view link.
// Verifies: PLAT-DATA-11
func TestBuildRefFallback(t *testing.T) {
	got := Build(r1(), Source{Path: psaPath, CommitSHA: "0123456"})
	if want := githubURL + "/blob/main/" + psaPath; got.View != want {
		t.Errorf("view = %q, want %q", got.View, want)
	}
	repo := r1()
	repo.ForgeDefaultBranch = ""
	got = Build(repo, Source{Path: psaPath})
	if got.View != "" || got.Edit != "" || got.Repo == "" {
		t.Errorf("no ref gives %+v", got)
	}
	got = Build(repo, Source{Path: psaPath, CommitSHA: commit})
	if got.View == "" || got.Edit != "" {
		t.Errorf("commit without a default branch gives %+v", got)
	}
}

// The repository falls back to the path of the normalized url, and the import
// root of a legacy import is import_path.
// Verifies: PLAT-DATA-11
func TestBuildURLFallbackAndLegacyRoot(t *testing.T) {
	repo := Repository{Provider: ProviderGitHub, URL: "git@github.com:acme/app.git", ForgeDefaultBranch: "main", ImportSource: "legacy", ImportPath: "/deploy/hs/"}
	got := Build(repo, Source{CommitSHA: commit})
	want := Links{Repo: "acme/app", ImportRoot: "deploy/hs", ImportRootView: "https://github.com/acme/app/tree/" + commit + "/deploy/hs"}
	if got != want {
		t.Errorf("Build =\n%+v\nwant\n%+v", got, want)
	}
}

// The import root of a legacy import with an empty import_path, or one that
// is only '/', is .hypershell, the subtree that the import reads.
// Verifies: PLAT-DATA-11
func TestBuildLegacyEmptyImportPathIsHypershell(t *testing.T) {
	for _, importPath := range []string{"", "/", "//"} {
		repo := r1()
		repo.ImportSource = "legacy"
		repo.ImportPath = importPath
		got := Build(repo, Source{CommitSHA: commit})
		if got.ImportRoot != ".hypershell" || got.ImportRootView != githubURL+"/tree/"+commit+"/.hypershell" {
			t.Errorf("import_path %q gives %+v", importPath, got)
		}
	}
}

// A source path, import root, or branch with an empty, '.', or '..' segment,
// or with '\', gives no link that uses it.
// Verifies: PLAT-DATA-11
func TestBuildRefusesUnsafeSegments(t *testing.T) {
	for _, bad := range []string{"../x.yaml", ".hypershell/../../x.yaml", "./x.yaml", ".hypershell//x.yaml", `a\b.yaml`, ".hypershell/.."} {
		if got := Build(r1(), Source{Path: bad, CommitSHA: commit}); got.View != "" || got.Edit != "" || got.ImportRootView != "" {
			t.Errorf("source_path %q gives %+v", bad, got)
		}
		repo := r1()
		repo.ImportSource = "legacy"
		repo.ImportPath = bad
		if got := Build(repo, Source{CommitSHA: commit}); got.ImportRootView != "" {
			t.Errorf("import_path %q gives %+v", bad, got)
		}
		repo = r1()
		repo.ForgeDefaultBranch = bad
		got := Build(repo, Source{Path: psaPath, CommitSHA: commit})
		if got.Edit != "" || got.View != githubURL+"/blob/"+commit+"/"+psaPath {
			t.Errorf("branch %q gives %+v", bad, got)
		}
		if got := Build(repo, Source{Path: psaPath}); got.View != "" || got.Edit != "" {
			t.Errorf("branch %q without a commit gives %+v", bad, got)
		}
	}
}

// Unsafe inputs give no link: a github url on another host, a url that is not
// https, an unknown provider, and a repository name that is not two valid
// segments, which also names no repository.
// Verifies: PLAT-DATA-11
func TestBuildRefusesUnsafeInputs(t *testing.T) {
	for name, mutate := range map[string]func(*Repository){
		"github host not github.com": func(r *Repository) { r.URL = "https://evil.example.com/openshift-online/hypershell" },
		"http url":                   func(r *Repository) { r.URL = "http://github.com/openshift-online/hypershell" },
		"unknown provider":           func(r *Repository) { r.Provider = "gitlab" },
		"empty provider":             func(r *Repository) { r.Provider = "" },
		"forgejo http":               func(r *Repository) { r.Provider = ProviderForgejo; r.URL = "http://forge.example.com/a/b" },
	} {
		repo := r1()
		mutate(&repo)
		got := Build(repo, Source{Path: psaPath, CommitSHA: commit})
		if got.View != "" || got.Edit != "" || got.ImportRootView != "" {
			t.Errorf("%s: links %+v", name, got)
		}
		if got.Repo != "openshift-online/hypershell" {
			t.Errorf("%s: repo %q", name, got.Repo)
		}
	}
	for _, full := range []string{"../app", "acme/app/pull", "acme", "acme/..", "acme/a b", "acme/" + strings.Repeat("a", 101)} {
		repo := r1()
		repo.ForgeFullName = full
		if got := Build(repo, Source{Path: psaPath, CommitSHA: commit}); got != (Links{}) {
			t.Errorf("forge_full_name %q gives %+v", full, got)
		}
	}
	repo := r1()
	repo.ForgeFullName = ""
	repo.URL = "not a url"
	if got := Build(repo, Source{Path: psaPath, CommitSHA: commit}); got != (Links{}) {
		t.Errorf("no repository gives %+v", got)
	}
}

// The source lines of CLI-EXT-07.01.
// Verifies: CLI-EXT-07.01, CLI-EXT-07
func TestLinesOfAFile(t *testing.T) {
	got := Lines(r1(), Source{Path: psaPath, CommitSHA: commit})
	want := "Source: openshift-online/hypershell/" + psaPath + " @ 0123456\n" +
		"View: " + githubURL + "/blob/" + commit + "/" + psaPath + "\n" +
		"Edit: " + githubURL + "/edit/main/" + psaPath + "\n"
	if got != want {
		t.Errorf("Lines =\n%s\nwant\n%s", got, want)
	}
}

// A resource without a file names the import root and says that no file
// declares it, with the import root link and no Edit line; with no commit the
// ref is the default branch.
// Verifies: CLI-EXT-07.03, CLI-EXT-07
func TestLinesWithoutAFile(t *testing.T) {
	got := Lines(r1(), Source{CommitSHA: commit})
	want := "Source: openshift-online/hypershell/.hypershell/ @ 0123456 " + noFileText + "\n" +
		"View: " + githubURL + "/tree/" + commit + "/.hypershell\n"
	if got != want {
		t.Errorf("Lines =\n%s\nwant\n%s", got, want)
	}
	if got := Lines(r1(), Source{Path: psaPath}); !strings.HasPrefix(got, "Source: openshift-online/hypershell/"+psaPath+" @ main\n") {
		t.Errorf("Lines without a commit =\n%s", got)
	}
}

// Control and bidirectional formatting characters of the path are written as
// U+FFFD; the links percent-encode them.
// Verifies: CLI-EXT-07
func TestLinesSanitizeThePath(t *testing.T) {
	got := Lines(r1(), Source{Path: ".hypershell/a\u001b[2J\u202e\u2066b.yaml", CommitSHA: commit})
	first, _, _ := strings.Cut(got, "\n")
	if want := "Source: openshift-online/hypershell/.hypershell/a\ufffd[2J\ufffd\ufffdb.yaml @ 0123456"; first != want {
		t.Errorf("Source line = %q, want %q", first, want)
	}
	for _, r := range got {
		if r != '\n' && (r < 0x20 || r == 0x7f || r == 0x202e || r == 0x2066) {
			t.Errorf("lines write the character %U:\n%q", r, got)
		}
	}
}

// When the rule gives no link only the Source line is written, and nothing when
// it cannot name the repository.
// Verifies: CLI-EXT-07
func TestLinesWithoutLinks(t *testing.T) {
	repo := r1()
	repo.Provider = "gitlab"
	if got, want := Lines(repo, Source{Path: psaPath, CommitSHA: commit}), "Source: openshift-online/hypershell/"+psaPath+" @ 0123456\n"; got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
	repo.ForgeFullName = "bad"
	if got := Lines(repo, Source{Path: psaPath, CommitSHA: commit}); got != "" {
		t.Errorf("Lines = %q, want none", got)
	}
}

const r1Body = `{"id":"R1","provider":"github","url":"https://github.com/openshift-online/hypershell",` +
	`"forge_full_name":"openshift-online/hypershell","forge_default_branch":"main","import_source":"verified_commit","owners":["secret-owner"]}`

// Write reads the Repository only for a resource with a repository_id, writes
// nothing and no Repository field on 403 and 404, and one line for another
// failure.
// Verifies: CLI-EXT-07.02, CLI-EXT-07.03, CLI-EXT-07
func TestWrite(t *testing.T) {
	imported := []byte(`{"id":"psa-1","repository_id":"R1","source_commit_sha":"` + commit + `","source_path":"` + psaPath + `"}`)
	type reply struct {
		status int
		body   string
		err    error
	}
	for name, tc := range map[string]struct {
		resource []byte
		reply    reply
		want     string
		calls    int
	}{
		"readable":      {imported, reply{http.StatusOK, r1Body, nil}, Lines(r1(), Source{Path: psaPath, CommitSHA: commit}), 1},
		"not found":     {imported, reply{http.StatusNotFound, `{"reason":"R1 secret-owner"}`, nil}, "", 1},
		"forbidden":     {imported, reply{http.StatusForbidden, `{"reason":"R1 secret-owner"}`, nil}, "", 1},
		"server error":  {imported, reply{http.StatusInternalServerError, `{"reason":"boom"}`, nil}, "The source of the resource could not be read: can't read the repository: API returned 500: boom\n", 1},
		"network error": {imported, reply{0, "", errors.New("dial tcp: refused\nnext")}, "The source of the resource could not be read: dial tcp: refused\ufffdnext\n", 1},
		"rest created":  {[]byte(`{"id":"st-local","repository_id":null,"source_path":null}`), reply{}, "", 0},
		"empty id":      {[]byte(`{"id":"st-local","repository_id":""}`), reply{}, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			var b strings.Builder
			Write(&b, func(id string) (int, []byte, error) {
				calls++
				if id != "R1" {
					t.Errorf("read of %q", id)
				}
				return tc.reply.status, []byte(tc.reply.body), tc.reply.err
			}, tc.resource)
			if b.String() != tc.want {
				t.Errorf("wrote %q, want %q", b.String(), tc.want)
			}
			if calls != tc.calls {
				t.Errorf("%d Repository reads, want %d", calls, tc.calls)
			}
			if strings.Contains(b.String(), "secret-owner") {
				t.Errorf("wrote a field of the Repository: %q", b.String())
			}
		})
	}
}
