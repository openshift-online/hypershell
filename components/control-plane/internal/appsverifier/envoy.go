// Package appsverifier verifies application ingress without control-plane access.
package appsverifier

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ErrInterrupted marks a transient transport failure. Invalid responses,
// authorization failures and expired evidence must never wrap this error.
var ErrInterrupted = errors.New("application verifier transport interrupted")

// EnvoyScope comes from the verifier's installation policy, never a caller's
// choice of destination, resource or domain.
type EnvoyScope struct {
	LocalAuthorization                        bool
	SystemNamespace, GatewayNamespace, Domain string
}

// EnvoyEvidence contains only positive cluster names and attached exact hosts
// in the authenticated installation. Empty lists are explicit. A missing list
// must never constitute evidence of withdrawal.
type EnvoyEvidence struct {
	Client    bool     `json:"client"`
	Routes    []string `json:"routes"`
	Upstreams []string `json:"upstreams"`
}

const (
	clientMount         = "/etc/hypershell/clients"
	upstreamHTTPOptions = "envoy.extensions.upstreams.http.v3.HttpProtocolOptions"
	supervisorPort      = 9443
	authzService        = "hypershell-service-authz"
	appCAConfigMap      = "hsapp-ca"
	proxy               = "hypershell-service-auth"
	hybridGroup         = "X25519MLKEM768"
	tlsVersion13        = "TLSv1_3"
	authzFilter         = "envoy.filters.http.ext_authz"
	streamFilter        = "envoy.filters.http.ext_proc"
	maxRoutes           = 4096
	maxUpstreams        = 2 * maxRoutes
)

type object = map[string]any

// InspectEnvoy opens a fresh direct loopback connection for each fixed
// resource. No HTTP proxy, DNS lookup, redirect or reusable connection.
func InspectEnvoy(ctx context.Context, scope EnvoyScope) (EnvoyEvidence, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	evidence, err := InspectStreams(ctx, scope, func(_ int) (io.ReadWriteCloser, error) {
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, "tcp4", "127.0.0.1:15000")
		if err != nil {
			return nil, fmt.Errorf("connect to local Envoy: %w", err)
		}
		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("limit local Envoy read: %w", err)
		}
		return conn, nil
	})
	if err != nil {
		// Do not echo HTTP status lines, bodies or config values through
		// the verifier protocol, even for malformed admin responses.
		return EnvoyEvidence{}, errors.New("local Envoy inspection failed")
	}
	return evidence, nil
}

// InspectStreams shares the same parser with the existing port-forward
// path during rollout. The stream index is an internal request identifier.
func InspectStreams(ctx context.Context, scope EnvoyScope, open func(int) (io.ReadWriteCloser, error)) (EnvoyEvidence, error) {
	if !scope.valid() {
		return EnvoyEvidence{}, errors.New("invalid application Gateway scope")
	}
	snapshot := newSnapshot(scope)
	for n, resource := range [...]string{"dynamic_listeners", "dynamic_active_clusters", "dynamic_route_configs", activeSecretNames} {
		if err := ctx.Err(); err != nil {
			return EnvoyEvidence{}, err
		}
		stream, err := open(n)
		if err != nil {
			return EnvoyEvidence{}, err
		}
		pieces, err := readActiveResources(ctx, stream, resource)
		_ = stream.Close()
		if err != nil {
			return EnvoyEvidence{}, err
		}
		for _, raw := range pieces {
			var obj map[string]any
			if json.Unmarshal(raw, &obj) != nil || obj == nil {
				return EnvoyEvidence{}, errors.New("invalid active Envoy resource")
			}
			if resource == "dynamic_route_configs" {
				// Protobuf omits virtual_hosts for a named route table with no
				// routes. An unidentified object cannot prove an empty table.
				if name, _ := obj["name"].(string); name == "" {
					return EnvoyEvidence{}, errInvalidEvidence
				}
			}
			if err := snapshot.add(obj); err != nil {
				return EnvoyEvidence{}, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return EnvoyEvidence{}, err
	}
	return snapshot.evidence()
}

// Ask Envoy for names only. Never retrieve SDS payloads or count warming secrets.
const activeSecretNames = "dynamic_active_secrets&mask=name"

func readActiveResources(ctx context.Context, stream io.ReadWriter, resource string) ([]json.RawMessage, error) {
	switch resource {
	case "dynamic_listeners", "dynamic_active_clusters", "dynamic_route_configs", activeSecretNames:
	default:
		return nil, errors.New("unsupported Envoy resource")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:15000/config_dump?resource="+resource, nil)
	if err != nil {
		return nil, err
	}
	req.Close = true
	if err = req.Write(stream); err != nil {
		return nil, err
	}
	r, err := http.ReadResponse(bufio.NewReader(io.LimitReader(stream, (16<<20)+(32<<10))), req)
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
		if resource == "dynamic_route_configs" {
			// Dropping even one unreadable entry can incorrectly confirm a
			// withdrawal and allow removal of its upstream TLS controls.
			if len(entry.Route) == 0 || string(entry.Route) == "null" {
				return nil, errInvalidEvidence
			}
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
func presentsClientCertificate(obj any, cfg EnvoyScope) bool {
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

func guarded(chain any, cfg EnvoyScope, authz string) bool {
	filters := entries(only(chain, "filters"), "typed_config", "http_filters")
	if len(filters) < 4 || nested(filters[1], "name") != streamFilter || nested(filters[1], "disabled") == true || !reflect.DeepEqual(nested(filters[1], "typed_config"), StreamConfig(authz)) {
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

func authzCASecret(cfg EnvoyScope) string     { return "hsapp-" + cfg.SystemNamespace + "-cacert" }
func authzClientSecret(cfg EnvoyScope) string { return "hsapp-" + cfg.SystemNamespace + "-client" }
func fqdn(name, ns string) string             { return name + "." + ns + ".svc.cluster.local" }
func upstreamCluster(name, ns string, port int) string {
	return fmt.Sprintf("outbound|%d||%s", port, fqdn(name, ns))
}

// StreamConfig is shared by the control-plane renderer and the independent verifier.
// Send only the authority, the response Set-Cookie fields for the cookie
// filter and the trusted authorization decision. In particular the processor
// never receives request cookies, access tokens or bodies. Envoy omits
// default values in its active configuration dump.
func StreamConfig(cluster string) object {
	return object{
		"@type":            "type.googleapis.com/envoy.extensions.filters.http.ext_proc.v3.ExternalProcessor",
		"grpc_service":     object{"envoy_grpc": object{"cluster_name": cluster}},
		"message_timeout":  "2s",
		"forward_rules":    object{"allowed_headers": object{"patterns": []any{object{"exact": ":authority"}, object{"exact": "set-cookie"}}}},
		"metadata_options": object{"forwarding_namespaces": object{"untyped": []any{authzFilter}}},
		// Envoy can close the RPC after the final header response, even
		// after a WebSocket upgrade. Keep trailer processing enabled so
		// the monitor can reset open streams without receiving bodies.
		"processing_mode": object{"request_header_mode": "SEND", "response_header_mode": "SEND", "response_trailer_mode": "SEND"},
	}
}

var (
	envoyNamespace     = regexp.MustCompile(`^openshell-[a-f0-9]{16}$`)
	envoyDNSLabel      = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	serviceLabel       = regexp.MustCompile(`^[a-z2-7]{16}$`)
	errInvalidEvidence = errors.New("invalid application Gateway evidence")
)

func (s EnvoyScope) valid() bool {
	if !envoyDNSLabel.MatchString(s.SystemNamespace) || !envoyDNSLabel.MatchString(s.GatewayNamespace) || len(s.Domain) > 236 {
		return false
	}
	for _, label := range strings.Split(s.Domain, ".") {
		if !envoyDNSLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func (s EnvoyScope) host(host string) bool {
	label, domain, ok := strings.Cut(host, ".")
	return ok && domain == s.Domain && serviceLabel.MatchString(label)
}

// upstream identifies an exact generated cluster. Arbitrary names from
// the local admin endpoint must never enter the verifier response.
func upstream(name string) (ns, label string, ok bool) {
	parts := strings.SplitN(name, "|", 4)
	if len(parts) != 4 {
		return "", "", false
	}
	dns := strings.SplitN(parts[3], ".", 3)
	if len(dns) != 3 || !envoyNamespace.MatchString(dns[1]) {
		return "", "", false
	}
	ns = dns[1]
	if name == upstreamCluster(proxy, ns, 4443) {
		return ns, "", true
	}
	label = strings.TrimPrefix(dns[0], "hsapp-")
	return ns, label, serviceLabel.MatchString(label) && name == upstreamCluster("hsapp-"+label, ns, supervisorPort)
}

// ValidateEnvoyEvidence rejects partial, oversized or out-of-scope reports.
// Sorted unique lists make comparisons deterministic in shadow mode.
func ValidateEnvoyEvidence(scope EnvoyScope, e EnvoyEvidence) error {
	if !scope.valid() || e.Routes == nil || e.Upstreams == nil || len(e.Routes) > maxRoutes || len(e.Upstreams) > maxUpstreams {
		return errInvalidEvidence
	}
	for n, h := range e.Routes {
		if !scope.host(h) || n > 0 && h <= e.Routes[n-1] {
			return errInvalidEvidence
		}
	}
	owners := map[string]bool{}
	var proxies []string
	for n, name := range e.Upstreams {
		ns, label, ok := upstream(name)
		if !ok || n > 0 && name <= e.Upstreams[n-1] {
			return errInvalidEvidence
		}
		if label == "" {
			proxies = append(proxies, ns)
		} else {
			owners[ns] = true
		}
	}
	for _, ns := range proxies {
		if !owners[ns] {
			return errInvalidEvidence
		}
	}
	return nil
}

type envoySnapshot struct {
	scope                         EnvoyScope
	routes, services, proxies     map[string]bool
	tls, checked, loaded          bool
	chains, authorizationClusters int
}

func newSnapshot(scope EnvoyScope) *envoySnapshot {
	return &envoySnapshot{scope: scope, routes: map[string]bool{}, services: map[string]bool{}, proxies: map[string]bool{}}
}

// Envoy uses snake case protobuf field names on the admin API.
func (s *envoySnapshot) add(obj map[string]any) error {
	cfg := s.scope
	authz := authzService + "." + cfg.SystemNamespace
	if obj["active_secret"] == authzClientSecret(cfg) {
		s.loaded = true
	}
	hosts, present := obj["virtual_hosts"]
	virtualHosts, ok := hosts.([]any)
	if present && !ok {
		return errInvalidEvidence
	}
	for _, vh := range virtualHosts {
		domains := entries(vh, "domains")
		if len(domains) == 0 {
			return errInvalidEvidence
		}
		for _, domain := range domains {
			host, ok := domain.(string)
			if !ok || host == "" {
				return errInvalidEvidence
			}
			host = strings.TrimSuffix(host, ":443")
			if strings.HasSuffix(host, "."+cfg.Domain) {
				if !cfg.host(host) {
					return errInvalidEvidence
				}
				s.routes[host] = true
				if len(s.routes) > maxRoutes {
					return errInvalidEvidence
				}
			}
		}
	}
	if nested(obj, "address", "socket_address", "port_value") == float64(443) {
		for _, chain := range entries(obj, "filter_chains") {
			names := entries(chain, "filter_chain_match", "server_names")
			for _, name := range names {
				if name == "*."+cfg.Domain {
					s.chains++
					s.tls = len(names) == 1 && hybridSocket(chain) && guarded(chain, cfg, authz)
				}
			}
		}
	}
	name, _ := obj["name"].(string)
	if name == authz {
		s.authorizationClusters++
		ping := nested(obj, "typed_extension_protocol_options", upstreamHTTPOptions, "explicit_http_config", "http2_protocol_options", "connection_keepalive")
		peer := fqdn(authzService, cfg.SystemNamespace)
		interval, timeout := "4s", "3s"
		if cfg.LocalAuthorization {
			interval, timeout = "2s", "1s"
			if !localAuthorizationEndpoint(obj, authz) {
				return nil
			}
			peer = LocalAuthorizationDNS
		}
		s.checked = hybridSocket(obj) && nested(ping, "interval") == interval && nested(ping, "timeout") == timeout && trustedSocket(obj, peer, "kubernetes://"+authzCASecret(cfg), true) && presentsClientCertificate(obj, cfg)
		return nil
	}
	ns, label, ok := upstream(name)
	if !ok || !hybridSocket(obj) {
		return nil
	}
	ca := "configmap://" + ns + "/" + appCAConfigMap + "-cacert"
	if label == "" {
		if trustedSocket(obj, proxy+"."+ns+".svc", ca, false) {
			s.proxies[ns] = true
		}
		return nil
	}
	protocol := nested(obj, "typed_extension_protocol_options", upstreamHTTPOptions, "use_downstream_protocol_config")
	if nested(protocol, "http_protocol_options") != nil && nested(protocol, "http2_protocol_options") != nil && trustedSocket(obj, label+"."+cfg.Domain, ca, false) {
		s.services[name] = true
		if len(s.services) > maxRoutes {
			return errInvalidEvidence
		}
	}
	return nil
}

func (s *envoySnapshot) evidence() (EnvoyEvidence, error) {
	e := EnvoyEvidence{Client: s.tls && s.chains == 1 && s.checked && s.authorizationClusters == 1 && s.loaded, Routes: make([]string, 0, len(s.routes)), Upstreams: make([]string, 0, len(s.services))}
	for h := range s.routes {
		e.Routes = append(e.Routes, h)
	}
	// Proxy SNI alone carries no installation identity. Require a verified
	// service SNI under this tenant's domain in the same managed namespace,
	// including during bootstrap when no HTTPRoute is attached yet.
	for name := range s.services {
		e.Upstreams = append(e.Upstreams, name)
		ns, _, _ := upstream(name)
		if s.proxies[ns] {
			e.Upstreams = append(e.Upstreams, upstreamCluster(proxy, ns, 4443))
			delete(s.proxies, ns)
		}
	}
	slices.Sort(e.Routes)
	slices.Sort(e.Upstreams)
	if err := ValidateEnvoyEvidence(s.scope, e); err != nil {
		return EnvoyEvidence{}, err
	}
	return e, nil
}

const (
	LocalAuthorizationDNS  = verifierDNS
	LocalAuthorizationPort = 9446
)

// STATIC is the protobuf default and can be absent from the admin dump.
// Check the entire assignment so extra localities, fallback addresses and
// endpoint overrides cannot silently route authorization off the replica.
func localAuthorizationEndpoint(obj map[string]any, name string) bool {
	if kind := obj["type"]; kind != nil && kind != "STATIC" {
		return false
	}
	for _, k := range []string{"cluster_type", "eds_cluster_config", "transport_socket_matches", "upstream_config"} {
		if _, ok := obj[k]; ok {
			return false
		}
	}
	socket := map[string]any{"address": "127.0.0.1", "port_value": float64(LocalAuthorizationPort)}
	assignment := obj["load_assignment"]
	endpoint := only(only(assignment, "endpoints"), "lb_endpoints")
	if nested(endpoint, "endpoint", "address", "socket_address", "protocol") == "TCP" {
		socket["protocol"] = "TCP"
	}
	expected := map[string]any{
		"cluster_name": name,
		"endpoints": []any{map[string]any{
			"lb_endpoints": []any{map[string]any{
				"endpoint": map[string]any{"address": map[string]any{"socket_address": socket}},
			}},
		}},
	}
	return reflect.DeepEqual(assignment, expected)
}
