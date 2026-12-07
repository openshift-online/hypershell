package gateways

import (
	"reflect"
	"strings"
	"testing"
)

// The PATCH body's list is trimmed, de-duplicated, and validated against the
// shared grammar before it is stored (PLAT-DATA-37.02, PLAT-DATA-37.03), and an
// empty list stores as the absent field so the gateway inherits the
// deployment-wide setting (PLAT-DATA-37.04).
// Verifies: PLAT-DATA-37.02, PLAT-DATA-37.03, PLAT-DATA-37.04
func TestGatewayAllowedPodLabelsPatch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		patterns  []string
		want      []string
		wantError string
	}{
		{name: "empty clears", patterns: nil, want: nil},
		{name: "blank clears", patterns: []string{"  ", ""}, want: nil},
		{
			name:     "keys and patterns",
			patterns: []string{" openclaw.dev/* ", "app.kubernetes.io/name"},
			want:     []string{"openclaw.dev/*", "app.kubernetes.io/name"},
		},
		{
			name:     "first-wins duplicates",
			patterns: []string{"openclaw.dev/*", "openclaw.dev/*", "app"},
			want:     []string{"openclaw.dev/*", "app"},
		},
		{name: "bare wildcard rejected", patterns: []string{"*"}, wantError: `invalid Pod label "*"`},
		{name: "invalid prefix rejected", patterns: []string{"OpenClaw.dev/*"}, wantError: `invalid Pod label prefix "OpenClaw.dev/*"`},
		{name: "invalid key rejected", patterns: []string{"app.kubernetes.io/"}, wantError: `invalid Pod label "app.kubernetes.io/"`},
		{name: "over the cap rejected", patterns: overCapPatterns(), wantError: "at most 32 entries are allowed, got 33"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stored, svcErr := gatewayAllowedPodLabelsPatch(tc.patterns, true)
			if tc.wantError != "" {
				if svcErr == nil || !strings.Contains(svcErr.Error(), tc.wantError) {
					t.Fatalf("gatewayAllowedPodLabelsPatch(%v) error = %v, want %q", tc.patterns, svcErr, tc.wantError)
				}
				return
			}
			if svcErr != nil {
				t.Fatalf("gatewayAllowedPodLabelsPatch(%v) error: %v", tc.patterns, svcErr)
			}
			if got := decodeAllowedPodLabels(stored); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("stored %v, want %v", got, tc.want)
			}
		})
	}
}

// A caller that may not write the field is not validated: its value is carried
// to the write funnel unchanged so the field policy rejects the change with 403
// naming the field (PLAT-DATA-37.05).
// Verifies: PLAT-DATA-37.05
func TestGatewayAllowedPodLabelsPatchSkipsValidationForNonAdmins(t *testing.T) {
	stored, svcErr := gatewayAllowedPodLabelsPatch([]string{"*"}, false)
	if svcErr != nil {
		t.Fatalf("non-admin patch must not be validated, got %v", svcErr)
	}
	if got := decodeAllowedPodLabels(stored); !reflect.DeepEqual(got, []string{"*"}) {
		t.Fatalf("stored %v, want the caller's list carried through for the field policy", got)
	}
}

func overCapPatterns() []string {
	patterns := make([]string, 0, 33)
	for i := 0; i < 33; i++ {
		patterns = append(patterns, "k8s.example.com/l"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	return patterns
}
