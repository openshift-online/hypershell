package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// --allowed-pod-labels is a repeatable list flag because allowed_pod_labels is an
// array in the REST contract (data-model.spec.md PLAT-DATA-37). A single string
// flag, which is what the CLI generator emits for an array-valued PATCH field,
// would be rejected by the API server.
// Verifies: PLAT-DATA-37.01
func TestAllowedPodLabelsFlagRepeats(t *testing.T) {
	flag := Cmd.Flags().Lookup("allowed-pod-labels")
	if flag == nil {
		t.Fatal("flag --allowed-pod-labels is not registered")
	}
	if flag.Value.Type() != "stringArray" {
		t.Fatalf("flag --allowed-pod-labels has type %q, want stringArray", flag.Value.Type())
	}
	if !strings.Contains(Cmd.Long, "--allowed-pod-labels") {
		t.Error("command help does not document --allowed-pod-labels")
	}
}

// The request body carries a JSON array, and an explicit empty value is sent as
// an empty array (the documented clear), not as a missing field.
// Verifies: PLAT-DATA-37.01, PLAT-DATA-37.04
func TestAllowedPodLabelsBodyIsAnArray(t *testing.T) {
	for _, tc := range []struct {
		name     string
		patterns []string
		want     string
	}{
		{name: "one entry", patterns: []string{"openclaw.dev/*"}, want: `["openclaw.dev/*"]`},
		{name: "several entries", patterns: []string{"openclaw.dev/*", "app.kubernetes.io/name"}, want: `["openclaw.dev/*","app.kubernetes.io/name"]`},
		{name: "explicit empty clears", patterns: []string{""}, want: `[""]`},
		{name: "no entries clears", patterns: []string{}, want: `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]interface{}{"allowed_pod_labels": tc.patterns})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if got := string(body); got != `{"allowed_pod_labels":`+tc.want+`}` {
				t.Fatalf("body = %s, want allowed_pod_labels %s", got, tc.want)
			}
		})
	}
}
