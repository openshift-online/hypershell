package repositories

// Tests of the shared registration guidance golden cases (PLAT-DATA-45): the
// file content that hsctl and the web console show must verify.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// goldenCase is the part of a registration guidance golden case that the API
// server tests read.
type goldenCase struct {
	Name       string `json:"name"`
	Repository struct {
		InstanceURL       string   `json:"instance_url"`
		ForgeRepositoryID string   `json:"forge_repository_id"`
		Challenge         string   `json:"challenge"`
		Registrant        string   `json:"registrant"`
		Owners            []string `json:"owners"`
	} `json:"repository"`
	Username string `json:"username"`
	Expected struct {
		Kind        string `json:"kind"`
		FileContent string `json:"file_content"`
	} `json:"expected"`
}

// goldenCasesPath finds tests/fixtures/registration-guidance/golden.json by
// walking up from the package directory to the repository root.
func goldenCasesPath(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	for {
		p := filepath.Join(dir, "tests", "fixtures", "registration-guidance", "golden.json")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("tests/fixtures/registration-guidance/golden.json not found above the package directory")
		}
		dir = parent
	}
}

// The file content of each golden case with file guidance is a valid
// registration file with an entry that matches the case's Repository, and the
// entry lists the owners of "Owners of the entry".
// Verifies: PLAT-DATA-45.07
func TestRegistrationGuidanceGoldenFileContentVerifies(t *testing.T) {
	raw, err := os.ReadFile(goldenCasesPath(t))
	if err != nil {
		t.Fatalf("read the golden cases: %v", err)
	}
	var golden struct {
		Cases []goldenCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("decode the golden cases: %v", err)
	}
	checked := 0
	for _, c := range golden.Cases {
		if c.Expected.Kind != "add_file" && c.Expected.Kind != "change_file" {
			continue
		}
		checked++
		t.Run(c.Name, func(t *testing.T) {
			file, err := repoverify.ParseRegistrationFile([]byte(c.Expected.FileContent))
			if err != nil {
				t.Fatalf("file content is not a valid registration file: %v", err)
			}
			r := c.Repository
			entry, ok := file.MatchEntry(r.InstanceURL, r.ForgeRepositoryID, r.Challenge)
			if !ok {
				t.Fatal("file content has no entry that matches the case's Repository")
			}
			want := r.Owners
			if len(want) == 0 && r.Registrant != "" {
				want = []string{r.Registrant}
			} else if len(want) == 0 {
				want = []string{c.Username}
			}
			if !slices.Equal(entry.Owners, want) {
				t.Fatalf("entry owners = %q, want %q", entry.Owners, want)
			}
		})
	}
	if checked == 0 {
		t.Fatal("no golden case has file guidance")
	}
}
