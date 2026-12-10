package cisubject

import (
	"encoding/json"
	"testing"
)

// Verifies: PLAT-DATA-25.07, PLAT-CITR-17.06
func TestEvaluateImmutableIDs(t *testing.T) {
	gh := Subject{Repository: str("acme/app")}
	ghIDs := IDs{RepositoryID: "111", RepositoryOwnerID: "222"}
	gl := Subject{ProjectPath: str("grp/app")}
	glIDs := IDs{ProjectID: "10", NamespaceID: "20"}
	tests := []struct {
		name   string
		forge  string
		s      Subject
		ids    IDs
		claims map[string]any
		want   Result
	}{
		{"github match string claims", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "acme/app", "repository_id": "111", "repository_owner_id": "222"}, Match},
		{"github match number claims", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "acme/app", "repository_id": float64(111), "repository_owner_id": json.Number("222")}, Match},
		{"github name mismatch", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "other/app", "repository_id": "111", "repository_owner_id": "222"}, NoMatch},
		{"github reused name, new repository_id", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "acme/app", "repository_id": "999", "repository_owner_id": "222"}, IDMismatch},
		{"github different repository_owner_id", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "acme/app", "repository_id": "111", "repository_owner_id": "333"}, IDMismatch},
		{"github token lacks the ID claim", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "acme/app", "repository_id": "111"}, IDMismatch},
		{"github non-decimal claim", ForgeGitHub, gh, ghIDs,
			map[string]any{"repository": "acme/app", "repository_id": "0x6f", "repository_owner_id": "222"}, IDMismatch},
		{"github no recorded IDs", ForgeGitHub, gh, IDs{},
			map[string]any{"repository": "acme/app", "repository_id": "111", "repository_owner_id": "222"}, IDsMissing},
		{"github one recorded ID", ForgeGitHub, gh, IDs{RepositoryID: "111"},
			map[string]any{"repository": "acme/app", "repository_id": "111", "repository_owner_id": "222"}, IDsMissing},
		{"gitlab match", ForgeGitLab, gl, glIDs,
			map[string]any{"project_path": "grp/app", "project_id": "10", "namespace_id": "20"}, Match},
		{"gitlab project_id differs", ForgeGitLab, gl, glIDs,
			map[string]any{"project_path": "grp/app", "project_id": "11", "namespace_id": "20"}, IDMismatch},
		{"gitlab namespace_id differs", ForgeGitLab, gl, glIDs,
			map[string]any{"project_path": "grp/app", "project_id": "10", "namespace_id": "21"}, IDMismatch},
		{"gitlab no recorded IDs", ForgeGitLab, gl, IDs{},
			map[string]any{"project_path": "grp/app", "project_id": "10", "namespace_id": "20"}, IDsMissing},
		{"forgejo matches by name only", ForgeForgejo, gh, IDs{},
			map[string]any{"repository": "acme/app"}, Match},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Evaluate(tt.forge, tt.s, tt.ids, tt.claims); got != tt.want {
				t.Fatalf("Evaluate() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIDsValueScan(t *testing.T) {
	in := IDs{RepositoryID: "1", RepositoryOwnerID: "2"}
	v, err := in.Value()
	if err != nil {
		t.Fatal(err)
	}
	var out IDs
	if err := out.Scan([]byte(v.(string))); err != nil {
		t.Fatal(err)
	}
	if out != in {
		t.Fatalf("round trip = %+v, want %+v", out, in)
	}
	if err := out.Scan(nil); err != nil || !out.IsZero() {
		t.Fatalf("Scan(nil) = %+v, %v", out, err)
	}
	if got := (IDs{}).Map(); len(got) != 0 {
		t.Fatalf("empty Map() = %v", got)
	}
}
