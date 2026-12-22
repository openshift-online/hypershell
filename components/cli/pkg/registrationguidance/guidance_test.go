package registrationguidance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goldenPath = "tests/fixtures/registration-guidance/golden.json"

type goldenCase struct {
	Name       string          `json:"name"`
	Repository json.RawMessage `json:"repository"`
	Username   string          `json:"username"`
	Expected   struct {
		Kind          string  `json:"kind"`
		FileContent   *string `json:"file_content"`
		Entry         *string `json:"entry"`
		CommitMessage *string `json:"commit_message"`
		NewFileLink   *string `json:"new_file_link"`
		EditLink      *string `json:"edit_link"`
	} `json:"expected"`
}

// loadGolden walks up from the test's working directory to the repository root
// and reads the shared golden cases of PLAT-DATA-45.
func loadGolden(t *testing.T) []goldenCase {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		data, err := os.ReadFile(filepath.Join(dir, goldenPath))
		if err == nil {
			var file struct {
				Cases []goldenCase `json:"cases"`
			}
			if err := json.Unmarshal(data, &file); err != nil {
				t.Fatalf("parse %s: %v", goldenPath, err)
			}
			if len(file.Cases) == 0 {
				t.Fatalf("%s has no cases", goldenPath)
			}
			return file.Cases
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("%s not found above the test directory", goldenPath)
		}
		dir = parent
	}
}

// The guidance builder produces the kind, file content, entry, commit message,
// new-file link, and edit link of every shared golden case, byte for byte.
// Verifies: PLAT-DATA-45, PLAT-DATA-45.01, PLAT-DATA-45.02, PLAT-DATA-45.03, PLAT-DATA-45.04, PLAT-DATA-45.07, PLAT-DATA-45.08, CLI-RVER-05
func TestBuildMatchesGoldenCases(t *testing.T) {
	kinds := map[string]bool{}
	for _, c := range loadGolden(t) {
		t.Run(c.Name, func(t *testing.T) {
			repo, err := Parse(c.Repository)
			if err != nil {
				t.Fatal(err)
			}
			got := Build(repo, c.Username)
			if string(got.Kind) != c.Expected.Kind {
				t.Fatalf("kind = %q, want %q", got.Kind, c.Expected.Kind)
			}
			kinds[c.Expected.Kind] = true
			for _, field := range []struct {
				name string
				got  string
				want *string
			}{
				{"file_content", got.FileContent, c.Expected.FileContent},
				{"entry", got.Entry, c.Expected.Entry},
				{"commit_message", got.CommitMessage, c.Expected.CommitMessage},
				{"new_file_link", got.NewFileLink, c.Expected.NewFileLink},
				{"edit_link", got.EditLink, c.Expected.EditLink},
			} {
				want := ""
				if field.want != nil {
					want = *field.want
				}
				if field.got != want {
					t.Errorf("%s =\n%q\nwant\n%q", field.name, field.got, want)
				}
			}
		})
	}
	for _, kind := range []Kind{KindVerified, KindClosed, KindDisabled, KindRepositoryProblem, KindHidden, KindNotReadYet, KindChangeFile, KindAddFile} {
		if !kinds[string(kind)] {
			t.Errorf("no golden case has the kind %s", kind)
		}
	}
}

// Quote escapes backslash, double quote, the C0 and C1 controls, DEL, U+2028,
// and U+2029, and writes every other character as itself.
// Verifies: PLAT-DATA-45
func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		"123":              `"123"`,
		"true":             `"true"`,
		`a"b\c`:            `"a\"b\\c"`,
		"tab\there":        `"tab\u0009here"`,
		"del\x7f":          `"del\u007F"`,
		"c1\u0085":         `"c1\u0085"`,
		"ls\u2028ps\u2029": `"ls\u2028ps\u2029"`,
		"jos\u00e9":        "\"jos\u00e9\"",
		"rtl\u202e":        "\"rtl\u202e\"",
	} {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %q, want %q", in, got, want)
		}
	}
}

// Encode keeps only the RFC 3986 unreserved characters, and Path keeps the '/'
// between segments.
// Verifies: PLAT-DATA-45
func TestEncodeAndPath(t *testing.T) {
	if got, want := Encode("a-Z.0_~/ \u00e9"), "a-Z.0_~%2F%20%C3%A9"; got != want {
		t.Errorf("Encode = %q, want %q", got, want)
	}
	if got, want := Path("release/2.x y"), "release/2.x%20y"; got != want {
		t.Errorf("Path = %q, want %q", got, want)
	}
}

// Plain replaces each Cc character and each bidirectional formatting character
// with U+FFFD and keeps the rest of the text.
// Verifies: PLAT-DATA-45.06, CLI-RVER-01.06
func TestPlainReplacesControlAndBidiCharacters(t *testing.T) {
	in := "Add <b>file</b>\u001b[2J\u202e\u0085\u061c\u200e\u200f\u202a\u2066\u2069\u00e9"
	want := "Add <b>file</b>\ufffd[2J" + strings.Repeat("\ufffd", 8) + "\u00e9"
	if got := Plain(in); got != want {
		t.Errorf("Plain = %q, want %q", got, want)
	}
}

// A forge ID sent as a JSON number gives its decimal digits.
func TestParseAcceptsANumericForgeID(t *testing.T) {
	repo, err := Parse([]byte(`{"forge_repository_id": 123456789, "pull_request": null}`))
	if err != nil {
		t.Fatal(err)
	}
	if repo.ForgeRepositoryID != "123456789" || repo.PullRequest != nil {
		t.Errorf("repo = %+v", repo)
	}
}

// The text keeps the file content and the entry as exact lines between empty
// lines, writes each link on its own line, and in observe starts no line with
// Error or Warning.
// Verifies: CLI-RVER-01, CLI-RVER-01.05, PLAT-DATA-45.05
func TestTextBlocksAndObserveWording(t *testing.T) {
	for _, c := range loadGolden(t) {
		t.Run(c.Name, func(t *testing.T) {
			repo, err := Parse(c.Repository)
			if err != nil {
				t.Fatal(err)
			}
			repo.VerificationMode = ModeObserve
			g := Build(repo, c.Username)
			out := Text(repo, g)
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "Error") || strings.HasPrefix(line, "Warning") {
					t.Errorf("observe line starts with Error or Warning: %q", line)
				}
			}
			if !strings.Contains(out, "verification is not enforced on this instance") {
				t.Errorf("observe text does not say that verification is not enforced:\n%s", out)
			}
			if g.FileContent != "" && g.Kind == KindAddFile && !strings.Contains(out, "\n\n"+g.FileContent+"\n") {
				t.Errorf("file content is not an exact block:\n%s", out)
			}
			if g.Entry != "" && g.Kind == KindChangeFile && !strings.Contains(out, "\n\n"+g.Entry+"\n") {
				t.Errorf("entry is not an exact block:\n%s", out)
			}
			for _, link := range []string{g.NewFileLink, g.EditLink} {
				if link != "" && strings.Contains(out, link) && !strings.Contains(out, "\n"+link+"\n") {
					t.Errorf("link %q is not on its own line", link)
				}
			}
		})
	}
}

// goldenRepository returns the repository of the shared golden case name.
func goldenRepository(t *testing.T, name string) Repository {
	t.Helper()
	for _, c := range loadGolden(t) {
		if c.Name == name {
			repo, err := Parse(c.Repository)
			if err != nil {
				t.Fatal(err)
			}
			return repo
		}
	}
	t.Fatalf("no golden case %s", name)
	return Repository{}
}

// The view link of Change the file shows the file on the default branch, and
// the text shows it with the edit link.
// Verifies: PLAT-DATA-45.02, CLI-RVER-01
func TestChangeFileShowsViewLinkWithEditLink(t *testing.T) {
	repo := goldenRepository(t, "change-file-two-owners-branch-with-slash")
	g := Build(repo, "maint-1")
	if want := "https://github.com/acme/app/blob/release/2.x/.hypershell/registration.yaml"; g.ViewLink != want {
		t.Errorf("view link = %q, want %q", g.ViewLink, want)
	}
	out := Text(repo, g)
	if !strings.Contains(out, "\n"+g.ViewLink+"\n") || !strings.Contains(out, "\n"+g.EditLink+"\n") {
		t.Errorf("text has no view link and edit link on their own lines:\n%s", out)
	}
}

// AwaitingProof shows the view link with the edit link; RegistrationFileMissing
// shows only the new-file link.
// Verifies: PLAT-DATA-45.10, PLAT-DATA-45
func TestAddFileShowsViewLinkOnlyForAwaitingProof(t *testing.T) {
	repo := goldenRepository(t, "add-file-one-owner-from-registrant")
	for reason, wantView := range map[string]bool{ReasonAwaitingProof: true, "RegistrationFileMissing": false} {
		repo.VerificationReason = reason
		g := Build(repo, "")
		if g.Kind != KindAddFile {
			t.Fatalf("%s: kind = %s", reason, g.Kind)
		}
		out := Text(repo, g)
		if got := strings.Contains(out, "/blob/"); got != wantView {
			t.Errorf("%s: view link shown = %t, want %t:\n%s", reason, got, wantView, out)
		}
		if !strings.Contains(out, "\n"+g.NewFileLink+"\n") {
			t.Errorf("%s: no new-file link:\n%s", reason, out)
		}
	}
}

// A Verified registration links to the file at verified_commit_sha and to the
// edit page on the default branch, where the owners change; without a 40-hex
// commit it shows no link, and without a default branch only the view link.
// Verifies: PLAT-DATA-45.10, CLI-RVER-01
func TestVerifiedLinksToTheFileThatVerifiedIt(t *testing.T) {
	repo := goldenRepository(t, "verified")
	g := Build(repo, "user-a")
	wantView := "https://github.com/acme/app/blob/0123456789abcdef0123456789abcdef01234567/.hypershell/registration.yaml"
	wantEdit := "https://github.com/acme/app/edit/main/.hypershell/registration.yaml"
	if g.ViewLink != wantView || g.OwnersEditLink != wantEdit || g.EditLink != "" {
		t.Errorf("verified links = view %q, owners edit %q, edit %q", g.ViewLink, g.OwnersEditLink, g.EditLink)
	}
	out := Text(repo, g)
	for _, want := range []string{"\n" + wantView + "\n", "\n" + wantEdit + "\n", "The owners change in the file .hypershell/registration.yaml"} {
		if !strings.Contains(out, want) {
			t.Errorf("verified text has no %q:\n%s", want, out)
		}
	}

	short := repo
	short.VerifiedCommitSHA = "0123456"
	if g := Build(short, "user-a"); g.ViewLink != "" || g.OwnersEditLink != "" {
		t.Errorf("a short verified commit gives links: %+v", g)
	}
	noBranch := repo
	noBranch.ForgeDefaultBranch = ""
	if g := Build(noBranch, "user-a"); g.ViewLink != wantView || g.OwnersEditLink != "" {
		t.Errorf("no default branch: view %q, owners edit %q", g.ViewLink, g.OwnersEditLink)
	}
	noName := repo
	noName.ForgeFullName = ""
	if g := Build(noName, "user-a"); g.ViewLink != "" || g.OwnersEditLink != "" {
		t.Errorf("no forge_full_name gives links: %+v", g)
	}
}
