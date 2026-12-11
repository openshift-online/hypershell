package repoverify

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const (
	hyp1       = "https://api.hyp1.infra.hypershell.app"
	challengeA = "hsrc_challengeOfR1onHyp0xxxxxxxxxxxxxxxxxxxxx"
	challengeB = "hsrc_challengeOfR1onHyp1yyyyyyyyyyyyyyyyyyyyy"
)

// registrationYAML renders a registration file with the given entries body.
func registrationYAML(entries string) string {
	return "apiVersion: hypershell.redhat.io/v1\nkind: RepositoryRegistration\nspec:\n  registrations:\n" + entries
}

func entryYAML(instance, repositoryID, challenge, owners string) string {
	return fmt.Sprintf("    - instance: %s\n      repository_id: %s\n      challenge: %s\n      owners: %s\n",
		instance, repositoryID, challenge, owners)
}

func mustParse(t *testing.T, raw string) *RegistrationFile {
	t.Helper()
	f, err := ParseRegistrationFile([]byte(raw))
	if err != nil {
		t.Fatalf("ParseRegistrationFile: %v", err)
	}
	return f
}

func TestParseRegistrationFileValid(t *testing.T) {
	raw := registrationYAML(
		entryYAML("https://API.Hyp0.infra.hypershell.app/", "123", challengeA, `[maint-1, "maint-2"]`) +
			entryYAML(hyp1, `"00123"`, `"`+challengeB+`"`, "['maint-3']"))
	f := mustParse(t, raw)
	want := []RegistrationEntry{
		{Instance: hyp0, RepositoryID: 123, Challenge: challengeA, Owners: []string{"maint-1", "maint-2"}},
		{Instance: hyp1, RepositoryID: 123, Challenge: challengeB, Owners: []string{"maint-3"}},
	}
	if !reflect.DeepEqual(f.Entries, want) {
		t.Fatalf("entries mismatch: got %d entries", len(f.Entries))
	}
}

// Verifies: PLAT-DATA-39.03
func TestParseRegistrationFileInvalid(t *testing.T) {
	matching := entryYAML(hyp0, "123", challengeA, "[maint-1]")
	owners := func(n int) string {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("u%d", i)
		}
		return "[" + strings.Join(names, ", ") + "]"
	}
	manyEntries := ""
	for i := 0; i < 51; i++ {
		manyEntries += entryYAML(hyp0, "123", challengeA, "[maint-1]")
	}
	cases := []struct {
		name string
		raw  string
	}{
		{name: "39.03 unknown field spec.note", raw: registrationYAML(matching) + "  note: hello\n"},
		{name: "39.03 entry with 21 owners", raw: registrationYAML(matching + entryYAML(hyp0, "123", challengeA, owners(21)))},
		{name: "unknown top-level field", raw: registrationYAML(matching) + "metadata: {}\n"},
		{name: "unknown entry field", raw: registrationYAML(matching + "      note: x\n")},
		{name: "wrong apiVersion", raw: strings.Replace(registrationYAML(matching), "hypershell.redhat.io/v1", "hypershell.redhat.io/v2", 1)},
		{name: "wrong kind", raw: strings.Replace(registrationYAML(matching), "RepositoryRegistration", "Repository", 1)},
		{name: "missing apiVersion", raw: strings.Replace(registrationYAML(matching), "apiVersion: hypershell.redhat.io/v1\n", "", 1)},
		{name: "missing spec", raw: "apiVersion: hypershell.redhat.io/v1\nkind: RepositoryRegistration\n"},
		{name: "no entries", raw: registrationYAML("    []\n")},
		{name: "51 entries", raw: registrationYAML(manyEntries)},
		{name: "two YAML documents", raw: registrationYAML(matching) + "---\n" + registrationYAML(matching)},
		{name: "empty file", raw: ""},
		{name: "not YAML", raw: "{{{"},
		{name: "a YAML list", raw: "- a\n- b\n"},
		{name: "larger than 64 KiB", raw: registrationYAML(matching) + "#" + strings.Repeat("x", MaxRegistrationFileBytes) + "\n"},
		{name: "instance http", raw: registrationYAML(entryYAML("http://api.hyp0.infra.hypershell.app", "123", challengeA, "[maint-1]"))},
		{name: "instance with query", raw: registrationYAML(entryYAML(hyp0+"/?a=b", "123", challengeA, "[maint-1]"))},
		{name: "instance with user information", raw: registrationYAML(entryYAML("https://u@api.hyp0.infra.hypershell.app", "123", challengeA, "[maint-1]"))},
		{name: "instance missing", raw: registrationYAML(entryYAML(`""`, "123", challengeA, "[maint-1]"))},
		{name: "repository_id negative", raw: registrationYAML(entryYAML(hyp0, "-123", challengeA, "[maint-1]"))},
		{name: "repository_id hex", raw: registrationYAML(entryYAML(hyp0, "0x7b", challengeA, "[maint-1]"))},
		{name: "repository_id float", raw: registrationYAML(entryYAML(hyp0, "123.0", challengeA, "[maint-1]"))},
		{name: "repository_id signed", raw: registrationYAML(entryYAML(hyp0, "+123", challengeA, "[maint-1]"))},
		{name: "repository_id non-digit string", raw: registrationYAML(entryYAML(hyp0, `"12a"`, challengeA, "[maint-1]"))},
		{name: "repository_id empty string", raw: registrationYAML(entryYAML(hyp0, `""`, challengeA, "[maint-1]"))},
		{name: "repository_id list", raw: registrationYAML(entryYAML(hyp0, "[123]", challengeA, "[maint-1]"))},
		{name: "repository_id boolean", raw: registrationYAML(entryYAML(hyp0, "true", challengeA, "[maint-1]"))},
		{name: "repository_id out of range", raw: registrationYAML(entryYAML(hyp0, "99999999999999999999999", challengeA, "[maint-1]"))},
		{name: "challenge empty", raw: registrationYAML(entryYAML(hyp0, "123", `""`, "[maint-1]"))},
		{name: "challenge 129 characters", raw: registrationYAML(entryYAML(hyp0, "123", "hsrc_"+strings.Repeat("c", 124), "[maint-1]"))},
		{name: "owners empty", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, "[]"))},
		{name: "owners duplicate", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, "[maint-1, maint-1]"))},
		{name: "owner empty string", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, `[maint-1, ""]`))},
		{name: "owner 256 characters", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, "["+strings.Repeat("o", 256)+"]"))},
		{name: "challenge a number", raw: registrationYAML(entryYAML(hyp0, "123", "12345", "[maint-1]"))},
		{name: "challenge a boolean", raw: registrationYAML(entryYAML(hyp0, "123", "true", "[maint-1]"))},
		{name: "challenge null", raw: registrationYAML(entryYAML(hyp0, "123", "null", "[maint-1]"))},
		{name: "owner a number", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, "[maint-1, 42]"))},
		{name: "owner a boolean", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, "[true]"))},
		{name: "owner a map", raw: registrationYAML(entryYAML(hyp0, "123", challengeA, "[{a: b}]"))},
		{name: "instance a number", raw: registrationYAML(entryYAML("42", "123", challengeA, "[maint-1]"))},
		{name: "kind a number", raw: strings.Replace(registrationYAML(matching), "RepositoryRegistration", "1", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := ParseRegistrationFile([]byte(tc.raw))
			if err == nil {
				t.Fatalf("ParseRegistrationFile accepted an invalid file")
			}
			if f != nil {
				t.Fatalf("ParseRegistrationFile returned a file with its error")
			}
			// The error never quotes a challenge.
			if strings.Contains(err.Error(), challengeA) || strings.Contains(err.Error(), "hsrc_") {
				t.Fatalf("the error quotes a challenge")
			}
			// An invalid file verifies nothing, also when an entry would match.
			if _, ok := f.MatchEntry(hyp0, "123", challengeA); ok {
				t.Fatalf("an invalid file matched an entry")
			}
		})
	}
}

func TestParseRegistrationFileLimits(t *testing.T) {
	owners := make([]string, 20)
	for i := range owners {
		owners[i] = fmt.Sprintf("u%d", i)
	}
	entries := ""
	for i := 0; i < 50; i++ {
		entries += entryYAML(hyp0, fmt.Sprint(i+1), "hsrc_"+strings.Repeat("c", 123), "["+strings.Join(owners, ", ")+"]")
	}
	f := mustParse(t, registrationYAML(entries))
	if len(f.Entries) != 50 || len(f.Entries[0].Owners) != 20 || len(f.Entries[0].Challenge) != 128 {
		t.Fatalf("the largest valid file was not parsed in full")
	}
	long := strings.Repeat("o", 255)
	f = mustParse(t, registrationYAML(entryYAML(hyp0, "18446744073709551615", challengeA, "["+long+"]")))
	if f.Entries[0].RepositoryID != 18446744073709551615 || f.Entries[0].Owners[0] != long {
		t.Fatalf("the boundary values were not kept")
	}
}

// Verifies: PLAT-DATA-39.01
// Verifies: PLAT-DATA-39.02
// Verifies: PLAT-DATA-39.04
func TestMatchEntry(t *testing.T) {
	twoInstances := registrationYAML(
		entryYAML("https://API.HYP0.infra.hypershell.app/", "123", challengeA, "[maint-1, maint-2]") +
			entryYAML(hyp1, "123", challengeB, "[maint-3]"))
	cases := []struct {
		name       string
		file       string
		instance   string
		forgeID    string
		challenge  string
		wantMatch  bool
		wantOwners []string
	}{
		{
			name:      "39.01 only entry names another instance",
			file:      registrationYAML(entryYAML(hyp1, "123", challengeA, "[maint-1]")),
			instance:  hyp0,
			forgeID:   "123",
			challenge: challengeA,
		},
		{
			name:      "39.02 copy of the file in another repository",
			file:      registrationYAML(entryYAML(hyp0, "777", challengeA, "[maint-1]")),
			instance:  hyp0,
			forgeID:   "123",
			challenge: challengeA,
		},
		{
			name:      "entry with another challenge",
			file:      registrationYAML(entryYAML(hyp0, "123", challengeB, "[maint-1]")),
			instance:  hyp0,
			forgeID:   "123",
			challenge: challengeA,
		},
		{
			name:      "challenge that is a prefix",
			file:      registrationYAML(entryYAML(hyp0, "123", challengeA[:10], "[maint-1]")),
			instance:  hyp0,
			forgeID:   "123",
			challenge: challengeA,
		},
		{
			name:      "no forge identity recorded yet",
			file:      registrationYAML(entryYAML(hyp0, "123", challengeA, "[maint-1]")),
			instance:  hyp0,
			forgeID:   "",
			challenge: challengeA,
		},
		{
			name:      "verification disabled: no instance URL",
			file:      registrationYAML(entryYAML(hyp0, "123", challengeA, "[maint-1]")),
			instance:  "",
			forgeID:   "123",
			challenge: challengeA,
		},
		{
			name:      "empty challenge",
			file:      registrationYAML(entryYAML(hyp0, "123", challengeA, "[maint-1]")),
			instance:  hyp0,
			forgeID:   "123",
			challenge: "",
		},
		{
			name:       "39.04 entry for hyp0 with the owners of that entry",
			file:       twoInstances,
			instance:   hyp0,
			forgeID:    "123",
			challenge:  challengeA,
			wantMatch:  true,
			wantOwners: []string{"maint-1", "maint-2"},
		},
		{
			name:       "39.04 entry for hyp1 with the owners of that entry",
			file:       twoInstances,
			instance:   hyp1,
			forgeID:    "123",
			challenge:  challengeB,
			wantMatch:  true,
			wantOwners: []string{"maint-3"},
		},
		{
			name:      "39.04 challenge of hyp1 does not match on hyp0",
			file:      twoInstances,
			instance:  hyp0,
			forgeID:   "123",
			challenge: challengeB,
		},
		{
			name:       "repository_id string with leading zeros equals as a decimal value",
			file:       registrationYAML(entryYAML(hyp0, `"000123"`, challengeA, "[maint-1]")),
			instance:   hyp0,
			forgeID:    "123",
			challenge:  challengeA,
			wantMatch:  true,
			wantOwners: []string{"maint-1"},
		},
		{
			name: "first matching entry is used",
			file: registrationYAML(entryYAML(hyp0, "123", challengeA, "[first]") +
				entryYAML(hyp0, "123", challengeA, "[second]")),
			instance:   hyp0,
			forgeID:    "123",
			challenge:  challengeA,
			wantMatch:  true,
			wantOwners: []string{"first"},
		},
		{
			name: "another registration's entry is skipped",
			file: registrationYAML(entryYAML(hyp0, "123", challengeB, "[other]") +
				entryYAML(hyp0, "123", challengeA, "[mine]")),
			instance:   hyp0,
			forgeID:    "123",
			challenge:  challengeA,
			wantMatch:  true,
			wantOwners: []string{"mine"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := mustParse(t, tc.file)
			e, ok := f.MatchEntry(tc.instance, tc.forgeID, tc.challenge)
			if ok != tc.wantMatch {
				t.Fatalf("MatchEntry matched=%t, want %t", ok, tc.wantMatch)
			}
			if !ok {
				if e != nil {
					t.Fatalf("MatchEntry returned an entry with no match")
				}
				return
			}
			if !reflect.DeepEqual(e.Owners, tc.wantOwners) {
				t.Fatalf("owners = %q, want %q", e.Owners, tc.wantOwners)
			}
		})
	}
}

func TestChallengeIDAndNewChallenge(t *testing.T) {
	if got := ChallengeID("2f1a"); got != "hsreg-2f1a" {
		t.Fatalf("ChallengeID = %q", got)
	}
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		c, err := NewChallenge()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(c, "hsrc_") {
			t.Fatalf("challenge does not start with hsrc_")
		}
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(c, "hsrc_"))
		if err != nil || len(b) != 32 {
			t.Fatalf("challenge is not 256 bits of base64url with no padding")
		}
		if len(c) > maxRegistrationChallenge {
			t.Fatalf("challenge is longer than a registration file accepts")
		}
		if seen[c] {
			t.Fatalf("NewChallenge repeated a value")
		}
		seen[c] = true
	}
}
