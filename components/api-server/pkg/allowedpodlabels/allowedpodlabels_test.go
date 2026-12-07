package allowedpodlabels

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Verifies: OSG-CORE-21.03, PLAT-DATA-37.02
func TestParse(t *testing.T) {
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
			got, err := Parse(tc.raw)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("Parse(%q) error = %v, want %q", tc.raw, err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tc.raw, err)
			}
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Parse(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

// Verifies: PLAT-DATA-37.02, PLAT-DATA-37.03
func TestNormalizeAndValidateList(t *testing.T) {
	got, err := Normalize([]string{" openclaw.dev/* ", "", "app.kubernetes.io/name", "openclaw.dev/*"})
	if err != nil {
		t.Fatalf("Normalize() error: %v", err)
	}
	want := []string{"openclaw.dev/*", "app.kubernetes.io/name"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Normalize() = %v, want %v", got, want)
	}
	if err := ValidateList(got); err != nil {
		t.Fatalf("ValidateList() error: %v", err)
	}

	// A bare wildcard cannot be expressed, on the list path either.
	if _, err := Normalize([]string{"*"}); err == nil {
		t.Fatal("Normalize([\"*\"]) accepted a bare wildcard")
	}

	// One over the cap is rejected; exactly the cap is accepted.
	full := make([]string, MaxEntries)
	over := make([]string, MaxEntries+1)
	for i := range full {
		full[i] = "k8s.example.com/l" + strconv.Itoa(i)
	}
	copy(over, full)
	over[MaxEntries] = "k8s.example.com/extra"
	if err := ValidateList(full); err != nil {
		t.Fatalf("ValidateList(%d entries) error: %v", MaxEntries, err)
	}
	if err := ValidateList(over); err == nil || !strings.Contains(err.Error(), "at most 32 entries") {
		t.Fatalf("ValidateList(%d entries) error = %v, want the cap", MaxEntries+1, err)
	}
}
