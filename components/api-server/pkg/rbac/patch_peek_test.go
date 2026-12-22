package rbac

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A denied PATCH names service_discovery_enabled in any casing the handler's
// JSON decoder accepts, and the peek leaves the body unchanged.
// Verifies: SEC-RBAC-40
func TestPatchSetsServiceDiscoveryMatchesDecoderCasing(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{"service_discovery_enabled":true}`, true},
		{`{"Service_Discovery_Enabled":false}`, true},
		{`{"SERVICE_DISCOVERY_ENABLED":true}`, true},
		{`{"name":"gw"}`, false},
		{`not json`, false},
		{`[]`, false},
	} {
		r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(tc.body))
		if got := patchSetsServiceDiscovery(r); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.body, got, tc.want)
		}
		rest, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(rest) != tc.body {
			t.Errorf("%s: body after peek is %q", tc.body, rest)
		}
	}
}
