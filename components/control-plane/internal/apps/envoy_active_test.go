package apps

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

// Verifies: OSG-SVCX-25.02, OSG-SVCX-25.03
func TestReadActiveResources(t *testing.T) {
	for _, tc := range []struct{ name, resource, status, body, want string }{
		{"listener", "dynamic_listeners", "200 OK", `{"configs":[{"warming_state":{"listener":{"name":"pending"}},"active_state":{"listener":{"name":"live"}}},{"draining_state":{"listener":{"name":"old"}}}]}`, `{"name":"live"}`},
		{"cluster", "dynamic_active_clusters", "200 OK", `{"configs":[{"cluster":{"name":"active"}}]}`, `{"name":"active"}`},
		{"SDS names", "dynamic_active_secrets&mask=name", "200 OK", `{"configs":[{"name":"cert"}]}`, `{"active_secret":"cert"}`},
		{"warming", "dynamic_listeners", "200 OK", `{"configs":[{"warming_state":{"listener":{"name":"pending"}}}]}`, ""},
		{"unauthorized", "dynamic_active_clusters", "401 Unauthorized", "sensitive error", ""},
		{"invalid", "dynamic_listeners", "200 OK", "sensitive error", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var request bytes.Buffer
			response := fmt.Sprintf("HTTP/1.1 %s\r\nContent-Length: %d\r\n\r\n%s", tc.status, len(tc.body), tc.body)
			stream := struct {
				io.Reader
				io.Writer
			}{strings.NewReader(response), &request}
			got, err := readActiveResources(t.Context(), stream, tc.resource)
			if !strings.HasPrefix(request.String(), "GET /config_dump?resource="+tc.resource+" HTTP/1.1\r\n") {
				t.Fatal("unexpected resource request")
			}
			if tc.want == "" {
				if err == nil || strings.Contains(err.Error(), "sensitive") || len(got) != 0 {
					t.Fatal("invalid response accepted or disclosed")
				}
				return
			}
			if err != nil || len(got) != 1 || string(got[0]) != tc.want {
				t.Fatalf("got %s, %v", got, err)
			}
		})
	}
}

// Verifies: OSG-SVCX-22.05, OSG-SVCX-24.02, OSG-SVCX-25.06, OSG-SVCX-25.07
func TestParseEnvoyDump(t *testing.T) {
	cfg := testConfig()
	cfg.SystemNamespace = "hyp0"
	cfg.Domain = "apps.invalid"
	cluster := upstreamCluster("hsapp-test", "openshift-ingress", 9443)
	// Reduced active resources from an OpenShift Gateway proxy running in Kind.
	dump, err := os.ReadFile("testdata/active.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		from, to        string
		client, backend bool
	}{
		{"", "", true, true},
		{"X25519MLKEM768", "X25519", false, true},
		{"hypershell-service-authz.hyp0", "hypershell-service-authz.hyp0-spoke1", false, true},
		{"hsapp-hyp0-cacert", "other", false, true},
		{"hsapp-hyp0-client", "other", false, true},
		{"active_secret", "warming_secret", false, true},
		{"hyp0.json", "other.json", false, true},
		{"connection_keepalive", "missing", false, true},
		{"authorized", "other", false, true},
		{"envoy.filters.http.ext_proc", "missing", false, true},
		{"response_trailer_mode", "missing", false, true},
		{"encode_raw_headers", "old_listener", false, true},
		{`"encode_raw_headers": true`, `"encode_raw_headers": true, "allowed_headers": {}`, false, true},
		{`"encode_raw_headers": true`, `"encode_raw_headers": true, "decoder_header_mutation_rules": {}`, false, true},
		{"set-cookie", "x-other", false, true},
		{`"response_header_mode": "SEND"`, `"response_header_mode": "SKIP"`, false, true},
		{":authority", "cookie", false, true},
		{"envoy.filters.http.rbac", "missing", false, true},
		{"false", "true", false, true},
		{`"http2_protocol_options": {}`, `"other": {}`, true, false},
		{"configmap://openshift-ingress", "configmap://other", true, false},
		{`"sni": "test.apps.invalid"`, `"sni": "other.apps.invalid"`, true, false},
		{`"exact": "test.apps.invalid"`, `"exact": "other.apps.invalid"`, true, false},
	} {
		state, err := parseEnvoyDump([]byte(strings.Replace(string(dump), tc.from, tc.to, 1)), cfg)
		if err != nil || state.Client != tc.client || state.Upstreams[cluster] != tc.backend {
			t.Errorf("change %q: %+v err %v", tc.from, state, err)
		}
	}
}
