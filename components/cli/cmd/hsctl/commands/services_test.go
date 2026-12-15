package commands

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Verifies: OSG-ROUT-18.02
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
}
