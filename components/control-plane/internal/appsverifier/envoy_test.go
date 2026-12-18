package appsverifier

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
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
	cfg := EnvoyScope{GatewayNamespace: "openshift-ingress"}
	cfg.SystemNamespace = "hyp0"
	cfg.Domain = "apps.invalid"
	cluster := upstreamCluster("hsapp-abcdefghijklmnop", "openshell-0123456789abcdef", 9443)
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
		{"configmap://openshell-0123456789abcdef", "configmap://other", true, false},
		{`"sni": "abcdefghijklmnop.apps.invalid"`, `"sni": "other.apps.invalid"`, true, false},
		{`"exact": "abcdefghijklmnop.apps.invalid"`, `"exact": "other.apps.invalid"`, true, false},
	} {
		state, err := parseEnvoyDump([]byte(strings.Replace(string(dump), tc.from, tc.to, 1)), cfg)
		if err != nil || state.Client != tc.client || slices.Contains(state.Upstreams, cluster) != tc.backend {
			t.Errorf("change %q: %+v err %v", tc.from, state, err)
		}
	}
}

func parseEnvoyDump(raw []byte, scope EnvoyScope) (EnvoyEvidence, error) {
	var dump struct {
		Configs []map[string]any `json:"configs"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil {
		return EnvoyEvidence{}, err
	}
	s := newSnapshot(scope)
	for _, cfg := range dump.Configs {
		if err := s.add(cfg); err != nil {
			return EnvoyEvidence{}, err
		}
	}
	return s.evidence()
}

// Verifies: OSG-SVCX-31.01
func TestEnvoyProjectionRequiresMatchingServiceSNI(t *testing.T) {
	scope := EnvoyScope{SystemNamespace: "hyp0", GatewayNamespace: "openshift-ingress", Domain: "apps.invalid"}
	dump, err := os.ReadFile("testdata/active.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Configs []json.RawMessage `json:"configs"`
	}
	if err = json.Unmarshal(dump, &fixture); err != nil {
		t.Fatal(err)
	}
	ownNS, peerNS := "openshell-0123456789abcdef", "openshell-0000000000000000"
	host := "abcdefghijklmnop.apps.invalid"
	service := string(fixture.Configs[3])
	peer := strings.NewReplacer(ownNS, peerNS, "apps.invalid", "apps.peer.invalid").Replace(service)
	proxyConfig := func(ns string) string {
		return strings.NewReplacer(ownNS, ns, "9443", "4443", "hsapp-abcdefghijklmnop", proxy, host, proxy+"."+ns+".svc").Replace(service)
	}
	for _, attached := range []bool{false, true} {
		routes := []string{"abcdefghijklmnop.apps.peer.invalid"}
		if attached {
			routes = append(routes, host)
		}
		hosts, err := json.Marshal(routes)
		if err != nil {
			t.Fatal(err)
		}
		responses := []string{
			fmt.Sprintf(`{"configs":[{"active_state":{"listener":%s}}]}`, fixture.Configs[1]),
			fmt.Sprintf(`{"configs":[{"cluster":%s},{"cluster":%s},{"cluster":%s},{"cluster":%s},{"cluster":%s}]}`, fixture.Configs[2], service, peer, proxyConfig(peerNS), proxyConfig(ownNS)),
			fmt.Sprintf(`{"configs":[{"route_config":{"name":"https.443","virtual_hosts":[{"domains":%s}]}}]}`, hosts),
			`{"configs":[{"name":"hsapp-hyp0-client"},{"name":"peer-private-secret"}]}`,
		}
		resources := []string{"dynamic_listeners", "dynamic_active_clusters", "dynamic_route_configs", "dynamic_active_secrets&mask=name"}
		requests := make([]bytes.Buffer, len(resources))
		got, err := InspectStreams(t.Context(), scope, func(n int) (io.ReadWriteCloser, error) {
			r := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(responses[n]), responses[n])
			return struct {
				io.ReadCloser
				io.Writer
			}{io.NopCloser(strings.NewReader(r)), &requests[n]}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !got.Client || len(got.Upstreams) != 2 || slices.Contains(got.Routes, host) != attached {
			t.Fatalf("unexpected projection %+v", got)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"peer", peerNS, "hsapp-hyp0-client", "transport_socket"} {
			if strings.Contains(string(encoded), forbidden) {
				t.Fatalf("leaked %s", forbidden)
			}
		}
		for n, resource := range resources {
			if !strings.HasPrefix(requests[n].String(), "GET /config_dump?resource="+resource+" HTTP/1.1\r\nHost: 127.0.0.1:15000\r\n") {
				t.Fatal("request escaped fixed local admin allowlist")
			}
		}
	}
}

// Verifies: OSG-SVCX-31.01
func TestEnvoyRejectsUntrustedInputs(t *testing.T) {
	scope := EnvoyScope{SystemNamespace: "hyp0", GatewayNamespace: "openshift-ingress", Domain: "apps.invalid"}
	for _, e := range []EnvoyEvidence{
		{Routes: nil, Upstreams: []string{}},
		{Routes: []string{}, Upstreams: nil},
		{Routes: []string{"abcdefghijklmnop.apps.peer.invalid"}, Upstreams: []string{}},
		{Routes: []string{}, Upstreams: []string{upstreamCluster(proxy, "openshell-0123456789abcdef", 4443)}},
		{Routes: []string{}, Upstreams: []string{upstreamCluster("other", "openshell-0123456789abcdef", 9443)}},
		{Routes: make([]string, maxRoutes+1), Upstreams: []string{}},
	} {
		if ValidateEnvoyEvidence(scope, e) == nil {
			t.Fatal("invalid evidence accepted")
		}
	}
	var raw bytes.Buffer
	if _, err := readActiveResources(t.Context(), &raw, "dynamic_active_secrets"); err == nil || raw.Len() != 0 {
		t.Fatal("requested unmasked secrets")
	}
	calls := 0
	_, err := InspectStreams(t.Context(), scope, func(int) (io.ReadWriteCloser, error) {
		calls++
		raw.WriteString("HTTP/1.1 302 Found\r\nLocation: http://example.invalid/\r\nContent-Length: 0\r\n\r\n")
		return struct {
			io.ReadCloser
			io.Writer
		}{io.NopCloser(&raw), io.Discard}, nil
	})
	if err == nil || calls != 1 {
		t.Fatal("accepted or followed an admin redirect")
	}
}

// Verifies: OSG-SVCX-31.01, OSG-SVCX-28.05
func TestIncompleteRouteConfigurationCannotProveWithdrawal(t *testing.T) {
	scope := EnvoyScope{SystemNamespace: "hyp0", GatewayNamespace: "hypershell-apps", Domain: "apps.invalid"}
	for _, tc := range []struct {
		name, entry string
		valid       bool
	}{
		{"omitted empty list", `{"route_config":{"name":"empty"}}`, true},
		{"explicit empty list", `{"route_config":{"name":"empty","virtual_hosts":[]}}`, true},
		{"missing route", `{}`, false},
		{"null route", `{"route_config":null}`, false},
		{"unidentified route", `{"route_config":{}}`, false},
		{"virtual hosts object", `{"route_config":{"name":"bad","virtual_hosts":{}}}`, false},
		{"null virtual hosts", `{"route_config":{"name":"bad","virtual_hosts":null}}`, false},
		{"missing domains", `{"route_config":{"name":"bad","virtual_hosts":[{}]}}`, false},
		{"empty domains", `{"route_config":{"name":"bad","virtual_hosts":[{"domains":[]}]}}`, false},
		{"domains string", `{"route_config":{"name":"bad","virtual_hosts":[{"domains":"unknown"}]}}`, false},
		{"non-string domain", `{"route_config":{"name":"bad","virtual_hosts":[{"domains":[null]}]}}`, false},
		{"empty domain", `{"route_config":{"name":"bad","virtual_hosts":[{"domains":[""]}]}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A valid sibling must not mask a partial observation.
			responses := []string{
				`{"configs":[{"active_state":{"listener":{"name":"https"}}}]}`,
				`{"configs":[{"cluster":{"name":"local"}}]}`,
				`{"configs":[{"route_config":{"name":"active","virtual_hosts":[{"domains":["abcdefghijklmnop.apps.invalid"]}]}},` + tc.entry + `]}`,
				`{"configs":[{"name":"secret"}]}`,
			}
			e, err := InspectStreams(t.Context(), scope, func(n int) (io.ReadWriteCloser, error) {
				body := responses[n]
				raw := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
				return struct {
					io.ReadCloser
					io.Writer
				}{io.NopCloser(strings.NewReader(raw)), io.Discard}, nil
			})
			if tc.valid {
				if err != nil || !slices.Equal(e.Routes, []string{"abcdefghijklmnop.apps.invalid"}) {
					t.Fatalf("lost valid observation: %v", err)
				}
			} else if err == nil || e.Routes != nil || e.Upstreams != nil || e.Client {
				t.Fatal("returned evidence from a partial route table")
			}
		})
	}
}

// Verifies: OSG-SVCX-24.02, OSG-SVCX-25.06
func TestLocalAuthorizationActiveConfig(t *testing.T) {
	scope := EnvoyScope{LocalAuthorization: true, SystemNamespace: "hyp0", GatewayNamespace: "openshift-ingress", Domain: "apps.invalid"}
	dump, err := os.ReadFile("testdata/active.json")
	if err != nil {
		t.Fatal(err)
	}
	if e, err := parseEnvoyDump(dump, scope); err != nil || e.Client {
		t.Fatal("legacy cluster must not prove local authorization")
	}
	local := strings.ReplaceAll(string(dump), "hypershell-service-authz.hyp0.svc.cluster.local", LocalAuthorizationDNS)
	local = strings.Replace(local, `"interval": "4s",`+"\n"+`                "timeout": "3s"`, `"interval": "2s", "timeout": "1s"`, 1)
	const cluster = `"name": "hypershell-service-authz.hyp0",`
	const endpoint = `{"endpoint":{"address":{"socket_address":{"address":"127.0.0.1","port_value":9446}}}}`
	local = strings.Replace(local, cluster, cluster+`
 "type":"STATIC",
 "load_assignment":{"cluster_name":"hypershell-service-authz.hyp0","endpoints":[{"lb_endpoints":[`+endpoint+`]}]},`, 1)
	for _, tc := range []struct {
		from, to string
		valid    bool
	}{
		{"", "", true},
		{`"type":"STATIC",`, "", true},
		{`"port_value":9446`, `"protocol":"TCP","port_value":9446`, true},
		{`"interval": "2s"`, `"interval": "4s"`, false},
		{`"timeout": "1s"`, `"timeout": "3s"`, false},
		{"STATIC", "STRICT_DNS", false},
		{"127.0.0.1", "10.2.3.4", false},
		{"9446", "19001", false},
		{endpoint, endpoint + "," + endpoint, false},
		{`"endpoint":{`, `"endpoint":{"additional_addresses":[{}],`, false},
		{cluster, cluster + `"transport_socket_matches":[{}],`, false},
		{LocalAuthorizationDNS, "elsewhere.invalid", false},
		{"envoy.filters.http.ext_authz", "missing", false},
		{"envoy.filters.http.ext_proc", "missing", false},
		{"X25519MLKEM768", "X25519", false},
		{"hsapp-hyp0-client", "other", false},
		{"hsapp-hyp0-cacert", "other", false},
	} {
		e, err := parseEnvoyDump([]byte(strings.Replace(local, tc.from, tc.to, 1)), scope)
		if err != nil || e.Client != tc.valid {
			t.Errorf("change %q to %q client=%t err=%v", tc.from, tc.to, e.Client, err)
		}
	}
}
