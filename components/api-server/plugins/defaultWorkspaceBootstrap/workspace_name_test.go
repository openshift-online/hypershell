package defaultWorkspaceBootstrap

import "testing"

// Verifies: GTW-ACC-17.04
func TestValidateWorkspaceNameAcceptsALowercaseDNSLabel(t *testing.T) {
	for _, name := range []string{"a", "oce-team-a", "team1", "1234", "a-b-c"} {
		if err := ValidateWorkspaceName(name); err != nil {
			t.Fatalf("ValidateWorkspaceName(%q) = %v, want nil", name, err)
		}
	}
}

func TestValidateWorkspaceNameRejectsNamesOutsideTheGrammar(t *testing.T) {
	for _, name := range []string{
		"", "Oce-Team", "oce_team", "-leading", "trailing-", "with space",
		"abcdefghijklmnopqrst", // 20 characters
	} {
		if err := ValidateWorkspaceName(name); err == nil {
			t.Fatalf("ValidateWorkspaceName(%q) = nil, want an error", name)
		}
	}
}

// Verifies: GTW-ACC-17.04
func TestValidateWorkspaceNameRejectsTheReservedDefaultWorkspace(t *testing.T) {
	if err := ValidateWorkspaceName(ReservedWorkspaceName); err == nil {
		t.Fatalf("ValidateWorkspaceName(%q) = nil, want the reserved-name error", ReservedWorkspaceName)
	}
}

func TestValidateWorkspaceNameEnforcesTheLengthCap(t *testing.T) {
	if err := ValidateWorkspaceName("abcde12345abcde1234"); err != nil {
		t.Fatalf("19-character name = %v, want nil", err)
	}
	if err := ValidateWorkspaceName("abcde12345abcde12345"); err == nil {
		t.Fatal("20-character name = nil, want the length error")
	}
}
