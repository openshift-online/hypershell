package commands

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Verifies: OSG-SVCX-20
func TestServiceVerbs(t *testing.T) {
	list, get, update := &cobra.Command{Use: "list"}, &cobra.Command{Use: "get"}, &cobra.Command{Use: "update"}
	root := tree(list, get, update)
	wireServices(list, get, update)
	for _, path := range []string{"list services", "list apps", "get service", "update service"} {
		cmd, rest, err := root.Find(strings.Fields(path))
		if err != nil || len(rest) != 0 || !cmd.Runnable() || IsLocalOnlyPath(path) {
			t.Fatalf("missing shared command %s", path)
		}
	}
	root.SetArgs([]string{"update", "service", "example", "--authentication", "public"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "--confirm-public") {
		t.Fatal("public access must require explicit confirmation before requesting data")
	}
	root.SetArgs([]string{"update", "service", "example", "--authentication", "authenticated"})
	if err := root.Execute(); err == nil || !strings.Contains(err.Error(), "required or public") {
		t.Fatal("an unknown --authentication value must be rejected before any API call")
	}
}

// Verifies: OSG-SVCX-20.03
func TestSignInValueMapsToAuthenticatedPolicy(t *testing.T) {
	if accessPolicy("required") != "authenticated" || accessPolicy("public") != "public" {
		t.Fatal("--authentication required must send the authenticated policy")
	}
	if accessLabel("authenticated") != "sign-in required" || accessLabel("public") != "public" {
		t.Fatal("the authenticated policy must display as sign-in required")
	}
}

// hsctl narrows the service collection with the collection search language;
// a value with quotes or LIKE wildcards matches only literally.
// Verifies: OSG-SVCX-16
func TestServiceSearchUsesSearchLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"abcdefghijklmnop.apps.example.test": "host = 'abcdefghijklmnop.apps.example.test'",
		"abcdefghijklmnop":                   "host like 'abcdefghijklmnop.%'",
		"a_b%c'd":                            `host like 'a\_b\%c''d.%'`,
		"o'neil.example":                     "host = 'o''neil.example'",
	} {
		if got := serviceSearch(in); got != want {
			t.Errorf("serviceSearch(%q) = %q, want %q", in, got, want)
		}
	}
}
