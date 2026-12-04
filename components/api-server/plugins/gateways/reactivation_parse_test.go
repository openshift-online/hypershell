package gateways

import (
	"strings"
	"testing"
)

// The reactivation inputs carry backed-up records; a malformed one is refused
// with a fixed message that never echoes the input or the decoder's error.
func TestReactivationParseErrorsDoNotEchoInput(t *testing.T) {
	const marker = "SECRET-MARKER"
	bad := `{"id":"gw-1","name":` + marker
	checks := []struct {
		name string
		run  func() string
		want string
	}{
		{"record", func() string {
			_, err := parseReactivationRecord("gw-1", bad)
			return err.Reason
		}, "record_json is not a gateway record"},
		{"role bindings", func() string {
			_, err := parseReactivatedRoleBindings("gw-1", "["+bad)
			return err.Reason
		}, "role_bindings_json is not a list of role bindings"},
		{"service accounts", func() string {
			_, err := parseReactivatedServiceAccounts("gw-1", "["+bad)
			return err.Reason
		}, "service_accounts_json is not a list of service accounts"},
	}
	for _, c := range checks {
		got := c.run()
		if got != c.want {
			t.Errorf("%s: reason = %q, want %q", c.name, got, c.want)
		}
		if strings.Contains(got, marker) || strings.Contains(got, "invalid character") {
			t.Errorf("%s: reason echoes the input or the decoder error: %q", c.name, got)
		}
	}
}
