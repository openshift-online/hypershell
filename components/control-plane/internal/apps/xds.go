package apps

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"time"
)

type object = map[string]any

const typePrefix = "type.googleapis.com/envoy."
const authFilter = "envoy.filters.http.ext_authz"
const httpOptions = "envoy.extensions.upstreams.http.v3.HttpProtocolOptions"

func cluster(name, ip string, port int) object {
	socket := object{"address": ip, "port_value": port}
	endpoint := object{"endpoint": object{"address": object{"socket_address": socket}}}
	return object{"@type": typePrefix + "config.cluster.v3.Cluster", "name": name, "type": "STATIC", "connect_timeout": "3s", "load_assignment": object{"cluster_name": name, "endpoints": []object{{"lb_endpoints": []object{endpoint}}}}}
}

func upstream(r route) object {
	v := cluster(r.Host, r.IP, 9443)
	v["typed_extension_protocol_options"] = object{httpOptions: object{
		"@type":                          "type.googleapis.com/" + httpOptions,
		"use_downstream_protocol_config": object{"http_protocol_options": object{}, "http2_protocol_options": object{}},
	}}
	v["transport_socket"] = tlsSocket(r.Host, r.Gateway)
	return v
}
func tlsSocket(host string, g Gateway) object {
	ca := object{"filename": g.AppCA}
	if g.InlineCA != "" {
		ca = object{"inline_string": g.InlineCA}
	}
	return object{"name": "envoy.transport_sockets.tls", "typed_config": object{
		"@type": typePrefix + "extensions.transport_sockets.tls.v3.UpstreamTlsContext", "sni": host,
		"auto_sni_san_validation": true,
		"common_tls_context": object{
			"tls_params":         object{"tls_minimum_protocol_version": "TLSv1_3", "tls_maximum_protocol_version": "TLSv1_3", "ecdh_curves": []string{"X25519MLKEM768"}},
			"validation_context": object{"trusted_ca": ca},
		},
	}}
}

func virtualHost(r route) object {
	filter := func(options object) object {
		options["@type"] = typePrefix + "extensions.filters.http.ext_authz.v3.ExtAuthzPerRoute"
		return object{authFilter: options}
	}
	return object{"name": r.Host, "domains": []string{r.Host}, "routes": []object{
		{"match": object{"safe_regex": object{"regex": "/oauth2/(start|callback)"}}, "route": object{"cluster": "login-" + r.Gateway.Name},
			"typed_per_filter_config": filter(object{"disabled": true})},
		{"match": object{"prefix": "/oauth2/"}, "direct_response": object{"status": 404}},
		{"match": object{"prefix": "/"}, "route": object{"cluster": r.Host, "timeout": "0s"},
			"response_headers_to_remove": []string{"set-cookie"},
			"typed_per_filter_config":    filter(object{"check_settings": object{"context_extensions": object{"installation": r.Version}}})},
	}}
}

// Envoy REST xDS uses complete replacements. Lease-only renewals don't
// reconfigure transports. Authorization independently enforces expiry.
func (c *controller) xds(w http.ResponseWriter, req *http.Request) {
	if req.Method != "POST" {
		http.NotFound(w, req)
		return
	}
	routes := c.active(time.Now())
	var names []string
	for host := range routes {
		names = append(names, host)
	}
	sort.Strings(names)
	resources := []object{}
	var kind string
	switch req.URL.Path {
	case "/v3/discovery:clusters":
		kind = "config.cluster.v3.Cluster"
		var gateways []string
		for _, host := range names {
			r := routes[host]
			if !slices.Contains(gateways, r.Gateway.Name) {
				gateways = append(gateways, r.Gateway.Name)
				g := r.Gateway
				ip := g.AuthIP
				if ip == "" {
					ip = "127.0.0.1"
				}
				login := cluster("login-"+g.Name, ip, g.AuthPort)
				if g.AuthName != "" {
					login["transport_socket"] = tlsSocket(g.AuthName, g)
				}
				resources = append(resources, login)
			}
			resources = append(resources, upstream(r))
		}
	case "/v3/discovery:routes":
		kind = "config.route.v3.RouteConfiguration"
		var hosts []object
		for _, host := range names {
			hosts = append(hosts, virtualHost(routes[host]))
		}
		resources = append(resources, object{"@type": typePrefix + kind, "name": "apps", "virtual_hosts": hosts, "ignore_port_in_host_matching": true})
	default:
		http.NotFound(w, req)
		return
	}
	data, err := json.Marshal(resources)
	if err != nil {
		http.Error(w, "encoding", 500)
		return
	}
	version := fmt.Sprintf("%x", sha256.Sum256(data))
	var in struct {
		Version string          `json:"version_info"`
		Error   json.RawMessage `json:"error_detail"`
	}
	if err = json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(w, "request", 400)
		return
	}
	if len(in.Error) > 0 {
		slog.Warn("Envoy rejected discovery response", "kind", kind)
	}
	if in.Version == version {
		w.WriteHeader(304)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err = json.NewEncoder(w).Encode(object{"version_info": version, "type_url": typePrefix + kind, "resources": resources}); err != nil {
		slog.Warn("Serving discovery response", "error", err)
	}
}
