package apps

import (
	"strings"
	"testing"
)

// Verifies: OSG-SVCX-07
// A route whose names the API would reject is dropped at discovery, so one
// malformed service never makes the API refuse the gateway's whole inventory.
func TestReportableNamesMatchTheAPIBounds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		names []string
		want  bool
	}{
		{"plain names", []string{"default", "example", "web-demo"}, true},
		{"empty service name", []string{"default", "example", ""}, true},
		{"longest accepted name", []string{strings.Repeat("a", 253)}, true},
		{"name over the bound", []string{"default", strings.Repeat("a", 254), "web"}, false},
		{"control character", []string{"default", "example", "web\ndemo"}, false},
		{"invalid UTF-8", []string{"default", "\xff", "web"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reportableNames(tc.names...); got != tc.want {
				t.Fatalf("reportableNames(%q) = %v, want %v", tc.names, got, tc.want)
			}
		})
	}
}
