package helm

import (
	"reflect"
	"strings"
	"testing"
)

// Verifies: OSG-CORE-21.03
func TestParseAllowedPodLabels(t *testing.T) {
	for _, tc := range []struct {
		name      string
		raw       string
		want      []string
		wantError string
	}{
		{name: "empty allows nothing"},
		{name: "blank entries allow nothing", raw: " , ,"},
		{
			name: "keys and patterns",
			raw:  "openclaw.dev/*, app.kubernetes.io/name",
			want: []string{"openclaw.dev/*", "app.kubernetes.io/name"},
		},
		{
			name: "first-wins duplicates",
			raw:  "app,app.kubernetes.io/name,app",
			want: []string{"app", "app.kubernetes.io/name"},
		},
		{name: "wildcard alone is not a label", raw: "*", wantError: `invalid Pod label "*"`},
		{name: "empty prefix", raw: "/*", wantError: `invalid Pod label prefix "/*"`},
		{name: "invalid prefix", raw: "OpenClaw.dev/*", wantError: `invalid Pod label prefix "OpenClaw.dev/*"`},
		{name: "invalid key", raw: "app.kubernetes.io/", wantError: `invalid Pod label "app.kubernetes.io/"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseAllowedPodLabels(tc.raw)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("ParseAllowedPodLabels(%q) error = %v, want %q", tc.raw, err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseAllowedPodLabels(%q) error: %v", tc.raw, err)
			}
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseAllowedPodLabels(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}
