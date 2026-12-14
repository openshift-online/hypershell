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
