package gateways

import "testing"

// The generator would add additional_ca_bundle to the default columns, which
// prints a multi-line PEM in the table and pushes cluster_id out of it.
func TestDefaultColumns(t *testing.T) {
	want := "name, id, active_sandbox_count, can_delete, can_edit, cluster_id, created_at"
	if got := Cmd.Flag("columns").DefValue; got != want {
		t.Errorf("default columns = %q, want %q", got, want)
	}
}
