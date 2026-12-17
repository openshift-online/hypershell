package apps

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"k8s.io/client-go/rest"
)

// activeEnvoyConfig reads active listeners, clusters, routes and SDS names.
// The Kubernetes API authenticates the stream. No listening socket is
// opened on the controller and Envoy's admin port stays on pod loopback.
// pods/portforward is granted by deploy/components/sandbox-services.
func activeEnvoyConfig(ctx context.Context, config *rest.Config, endpoint *url.URL) ([]byte, error) {
	conn, done, err := dialPortForward(ctx, config, endpoint)
	if err != nil {
		return nil, err
	}
	defer done()
	configs := []json.RawMessage{}
	for n, resource := range []string{"dynamic_listeners", "dynamic_active_clusters", "dynamic_route_configs", activeSecretNames} {
		stream, err := forwardStream(conn, 15000, n)
		if err != nil {
			return nil, err
		}
		pieces, err := readActiveResources(ctx, stream, resource)
		_ = stream.Close()
		if err != nil {
			return nil, err
		}
		configs = append(configs, pieces...)
	}
	return json.Marshal(map[string]any{"configs": configs})
}

// Ask Envoy for names only. Never retrieve SDS payloads or count warming secrets.
const activeSecretNames = "dynamic_active_secrets&mask=name"

func readActiveResources(ctx context.Context, stream io.ReadWriter, resource string) ([]json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:15000/config_dump?resource="+resource, nil)
	if err != nil {
		return nil, err
	}
	req.Close = true
	if err = req.Write(stream); err != nil {
		return nil, err
	}
	r, err := http.ReadResponse(bufio.NewReader(stream), req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Body.Close() }()
	if r.StatusCode != http.StatusOK {
		return nil, errors.New("active Envoy configuration unavailable")
	}
	const limit = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read active Envoy configuration: %w", err)
	}
	if len(raw) > limit {
		return nil, errors.New("incomplete Envoy configuration")
	}
	var response struct {
		Configs []struct {
			Name        string `json:"name"`
			ActiveState *struct {
				Listener json.RawMessage `json:"listener"`
			} `json:"active_state"`
			Route   json.RawMessage `json:"route_config"`
			Cluster json.RawMessage `json:"cluster"`
		} `json:"configs"`
	}
	if json.Unmarshal(raw, &response) != nil {
		return nil, errors.New("invalid Envoy configuration")
	}
	var result []json.RawMessage
	for _, entry := range response.Configs {
		if resource == activeSecretNames && entry.Name != "" {
			name, err := json.Marshal(map[string]string{"active_secret": entry.Name})
			if err != nil {
				return nil, err
			}
			result = append(result, name)
		}
		if resource == "dynamic_listeners" && entry.ActiveState != nil && len(entry.ActiveState.Listener) > 0 {
			result = append(result, entry.ActiveState.Listener)
		}
		if resource == "dynamic_route_configs" && len(entry.Route) > 0 {
			result = append(result, entry.Route)
		}
		if resource == "dynamic_active_clusters" && len(entry.Cluster) > 0 {
			result = append(result, entry.Cluster)
		}
	}
	if len(result) == 0 {
		return nil, errors.New("no active Envoy resources")
	}
	return result, nil
}

// The admin API renders protobuf field names in snake case. Inspect only
// the active listener and cluster roots extracted by readActiveResources.
func parseEnvoyDump(raw []byte, cfg Config) (EnvoyState, error) {
	var dump struct {
		Configs []map[string]any `json:"configs"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil {
		return EnvoyState{}, err
	}
	state := EnvoyState{Routes: map[string]bool{}, Upstreams: map[string]bool{}}
	authz := authzService + "." + cfg.SystemNamespace
	checked, loaded, chains := false, false, 0
	for _, obj := range dump.Configs {
		if obj["active_secret"] == authzClientSecret(cfg) {
			loaded = true
		}
		for _, vh := range entries(obj, "virtual_hosts") {
			for _, domain := range entries(vh, "domains") {
				host, _ := domain.(string)
				if strings.HasSuffix(host, "."+cfg.Domain) {
					state.Routes[host] = true
				}
			}
		}
		if nested(obj, "address", "socket_address", "port_value") == float64(443) {
			for _, chain := range entries(obj, "filter_chains") {
				names := entries(chain, "filter_chain_match", "server_names")
				for _, name := range names {
					if name == "*."+cfg.Domain {
						chains++
						state.Client = len(names) == 1 && hybridSocket(chain) && guarded(chain, cfg, authz)
					}
				}
			}
		}
		name, _ := obj["name"].(string)
		if !hybridSocket(obj) {
			continue
		}
		if name == authz {
			ping := nested(obj, "typed_extension_protocol_options", upstreamHTTPOptions, "explicit_http_config", "http2_protocol_options", "connection_keepalive")
			checked = nested(ping, "interval") == "4s" && nested(ping, "timeout") == "3s" && trustedSocket(obj, fqdn(authzService, cfg.SystemNamespace), "kubernetes://"+authzCASecret(cfg), true) && presentsClientCertificate(obj, cfg)
			continue
		}
		sni, _ := nested(obj, "transport_socket", "typed_config", "sni").(string)
		parts := strings.Split(name, "|")
		if len(parts) != 4 {
			continue
		}
		dns := strings.Split(parts[3], ".")
		if len(dns) != 5 {
			continue
		}
		ns := dns[1]
		if name == upstreamCluster(proxy, ns, 4443) {
			if sni != proxy+"."+ns+".svc" {
				continue
			}
		} else if sni != hostLabel(sni)+"."+cfg.Domain || name != upstreamCluster(serviceObjectName(sni), ns, supervisorPort) {
			continue
		}
		if name != upstreamCluster(proxy, ns, 4443) {
			protocol := nested(obj, "typed_extension_protocol_options", upstreamHTTPOptions, "use_downstream_protocol_config")
			if nested(protocol, "http_protocol_options") == nil || nested(protocol, "http2_protocol_options") == nil {
				continue
			}
		}
		state.Upstreams[name] = trustedSocket(obj, sni, "configmap://"+ns+"/"+appCAConfigMap+"-cacert", false)
	}
	state.Client = state.Client && chains == 1 && checked && loaded
	return state, nil
}

func nested(obj any, keys ...string) any {
	for _, key := range keys {
		m, _ := obj.(map[string]any)
		obj = m[key]
	}
	return obj
}
func entries(obj any, keys ...string) []any {
	list, _ := nested(obj, keys...).([]any)
	return list
}
func only(obj any, keys ...string) any {
	list := entries(obj, keys...)
	if len(list) != 1 {
		return nil
	}
	return list[0]
}

func hybridSocket(obj any) bool {
	p := nested(obj, "transport_socket", "typed_config", "common_tls_context", "tls_params")
	return nested(p, "tls_minimum_protocol_version") == tlsVersion13 && nested(p, "tls_maximum_protocol_version") == tlsVersion13 && only(p, "ecdh_curves") == hybridGroup
}

// presentsClientCertificate reports whether the upstream presents exactly
// the client certificate of the SDS secret, which the authorization listener
// requires (OSG-SVCX-24).
func presentsClientCertificate(obj any, cfg Config) bool {
	tc := nested(obj, "transport_socket", "typed_config", "common_tls_context")
	sds := only(tc, "tls_certificate_sds_secret_configs")
	path := nested(sds, "sds_config", "path_config_source")
	return nested(sds, "name") == authzClientSecret(cfg) && nested(path, "path") == clientMount+"/"+cfg.SystemNamespace+".json" && nested(path, "watched_directory", "path") == clientMount && len(entries(tc, "tls_certificates")) == 0
}

func trustedSocket(obj any, sni, ca string, typed bool) bool {
	t := nested(obj, "transport_socket", "typed_config")
	v := nested(t, "common_tls_context", "combined_validation_context")
	if nested(t, "sni") != sni || nested(v, "validation_context_sds_secret_config", "name") != ca {
		return false
	}
	d := nested(v, "default_validation_context")
	if mode := nested(d, "trust_chain_verification"); mode != nil && mode != "VERIFY_TRUST_CHAIN" {
		return false
	}
	if typed {
		san := only(d, "match_typed_subject_alt_names")
		return nested(san, "san_type") == "DNS" && nested(san, "matcher", "exact") == sni && len(entries(d, "match_subject_alt_names")) == 0
	}
	return nested(only(d, "match_subject_alt_names"), "exact") == sni && len(entries(d, "match_typed_subject_alt_names")) == 0
}

func guarded(chain any, cfg Config, authz string) bool {
	filters := entries(only(chain, "filters"), "typed_config", "http_filters")
	if len(filters) < 4 || nested(filters[1], "name") != streamFilter || nested(filters[1], "disabled") == true || !reflect.DeepEqual(nested(filters[1], "typed_config"), streamConfig(authz)) {
		return false
	}
	filters = append([]any{filters[0]}, filters[2:]...)
	if nested(filters[1], "name") == "istio.metadata_exchange" {
		filters = append([]any{filters[0]}, filters[2:]...)
	}
	if len(filters) < 3 || nested(filters[0], "name") != "envoy.filters.http.ext_authz" || nested(filters[1], "name") != "envoy.filters.http.rbac" || nested(filters[len(filters)-1], "name") != "envoy.filters.http.router" {
		return false
	}
	for _, filter := range filters[:2] {
		if nested(filter, "disabled") == true {
			return false
		}
	}
	a := nested(filters[0], "typed_config")
	// The controller must see all original fields and be able to remove
	// untrusted credentials before dispatch to either backend.
	if nested(a, "encode_raw_headers") != true || nested(a, "allowed_headers") != nil || nested(a, "disallowed_headers") != nil || nested(a, "decoder_header_mutation_rules") != nil || nested(a, "with_request_body") != nil || nested(a, "clear_route_cache") == true || nested(a, "enable_dynamic_metadata_ingestion") == false {
		return false
	}
	if nested(a, "failure_mode_allow") == true || nested(a, "include_tls_session") != true || nested(a, "grpc_service", "envoy_grpc", "cluster_name") != authz || nested(a, "filter_enabled") != nil || nested(a, "filter_enabled_metadata") != nil {
		return false
	}
	rules := nested(filters[1], "typed_config", "rules")
	if action := nested(rules, "action"); action != nil && action != "ALLOW" {
		return false
	}
	policies, _ := nested(rules, "policies").(map[string]any)
	policy := policies["ns["+cfg.GatewayNamespace+"]-policy[require-app-authorization]-rule[0]"]
	metadata := nested(only(only(policy, "permissions"), "and_rules", "rules"), "metadata")
	return len(policies) == 1 && nested(metadata, "filter") == "envoy.filters.http.ext_authz" && nested(only(metadata, "path"), "key") == "authorized" && nested(metadata, "value", "string_match", "exact") == "yes"
}
