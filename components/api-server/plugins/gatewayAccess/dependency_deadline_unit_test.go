package gatewayAccess

import (
	"strings"
	"testing"
	"time"
)

// Verifies: GTW-ACC-17.07
func TestConfigureDependencyDeadline(t *testing.T) {
	defer SetDependencyDeadlineForTest(DefaultDependencyDeadline)()
	cases := []struct {
		name    string
		value   string
		want    time.Duration
		wantErr bool
	}{
		{name: "unset keeps the default", value: "", want: DefaultDependencyDeadline},
		{name: "a valid duration replaces the default", value: "10s", want: 10 * time.Second},
		{name: "spaces are ignored", value: " 11s ", want: 11 * time.Second},
		{name: "the lowest value", value: "1s", want: time.Second},
		{name: "the highest value", value: "29s", want: 29 * time.Second},
		{name: "not a duration", value: "twelve", wantErr: true},
		{name: "a number without a unit", value: "12", wantErr: true},
		{name: "zero", value: "0s", wantErr: true},
		{name: "negative", value: "-5s", wantErr: true},
		{name: "below the lowest value", value: "500ms", wantErr: true},
		{name: "above the highest value", value: "30s", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			SetDependencyDeadlineForTest(7 * time.Second)
			err := ConfigureDependencyDeadline(func(name string) string {
				if name != EnvDependencyDeadline {
					t.Fatalf("read %q, want %q", name, EnvDependencyDeadline)
				}
				return tc.value
			})
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ConfigureDependencyDeadline(%q) = nil, want an error", tc.value)
				}
				if !strings.Contains(err.Error(), EnvDependencyDeadline) {
					t.Fatalf("error %q does not name %s", err, EnvDependencyDeadline)
				}
				if DependencyDeadline() != 7*time.Second {
					t.Fatalf("an invalid value changed the deadline to %s", DependencyDeadline())
				}
				return
			}
			if err != nil {
				t.Fatalf("ConfigureDependencyDeadline(%q) = %v", tc.value, err)
			}
			if got := DependencyDeadline(); got != tc.want {
				t.Fatalf("deadline = %s, want %s", got, tc.want)
			}
		})
	}
}
