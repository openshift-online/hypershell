package apps

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Application Gateway objects (OSG-SVCX-22 to OSG-SVCX-25). Every builder is
// a pure function of the configuration and the verified service so the
// reconcile order and cleanup can be tested without a cluster.

const (
	clientMount         = "/etc/hypershell/clients"
	upstreamHTTPOptions = "envoy.extensions.upstreams.http.v3.HttpProtocolOptions"
	appManagedBy        = "hypershell-services"
	labelController     = "hypershell.io/app-controller"
	labelManagedBy      = "app.kubernetes.io/managed-by"
	labelAppIngress     = "hypershell.io/app-ingress"
	labelAppGateway     = "hypershell.io/app-gateway"
	labelAppHost        = "hypershell.io/app-host"
	labelGatewayName    = "gateway.networking.k8s.io/gateway-name"
	labelIstioRev       = "istio.io/rev"
	istioRevision       = "openshift-gateway"
	gatewayClass        = "openshift-default"
	supervisorPort      = 9443
	authzPort           = 19001
	authzService        = "hypershell-service-authz"

	appCAConfigMap   = "hsapp-ca"
	appNetworkPolicy = "hsapp-ingress"

	proxyPolicyName = "hsapp-auth"
	hybridGroup     = "X25519MLKEM768"
	tlsVersion13    = "TLSv1_3"
)

var (
	gvrHTTPRoute     = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
	gvrBackendTLS    = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "backendtlspolicies"}
	gvrGateway       = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}
	gvrEnvoyFilter   = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1alpha3", Resource: "envoyfilters"}
	gvrService       = schema.GroupVersionResource{Version: "v1", Resource: "services"}
	gvrConfigMap     = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	gvrSecret        = schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	gvrEndpointSlice = schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}
	gvrNetworkPolicy = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}
	gvrDeployment    = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
)

func decodeBase64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

// appService is one verified service backend (OSG-SVCX-08): the host that
// OpenShell issued and the ready supervisor pod IP that serves it.
type appService struct {
	Host, IP, Workspace string
	Generation          string
}

// hostLabel is the hashed DNS label of a service host; it names every
// per-service object.
func hostLabel(host string) string {
	label, _, _ := strings.Cut(host, ".")
	return label
}

// The hub and a local spoke can share one physical cluster. They have
// separate authorization services, trust roots and listener filters.
func authzCASecret(cfg Config) string     { return "hsapp-" + cfg.SystemNamespace + "-cacert" }
func clusterFilterName(cfg Config) string { return "hsapp-client-tls-authz-" + cfg.SystemNamespace }

// authzClientSecret holds the client certificate that the application
// Gateway presents to the controller's authorization listener.
func authzClientSecret(cfg Config) string { return "hsapp-" + cfg.SystemNamespace + "-client" }

func serviceObjectName(host string) string { return "hsapp-" + hostLabel(host) }

func gatewayFilterName(gatewayNamespace string) string { return "hsapp-upstream-" + gatewayNamespace }

func fqdn(name, ns string) string { return name + "." + ns + ".svc.cluster.local" }

// upstreamCluster is the Istio cluster name the application Gateway generates
// for a Service port.
func upstreamCluster(name, ns string, port int) string {
	return fmt.Sprintf("outbound|%d||%s", port, fqdn(name, ns))
}

func appLabels(gatewayNamespace, host string) map[string]any {
	l := map[string]any{labelManagedBy: appManagedBy, labelAppIngress: "true"}
	if gatewayNamespace != "" {
		l[labelAppGateway] = gatewayNamespace
	}
	if host != "" {
		l[labelAppHost] = hostLabel(host)
	}
	return l
}

func newObject(apiVersion, kind, ns, name string, labels map[string]any, body map[string]any) *unstructured.Unstructured {
	o := map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"name": name, "namespace": ns, "labels": labels}}
	for k, v := range body {
		o[k] = v
	}
	return &unstructured.Unstructured{Object: o}
}

// buildNetworkPolicy admits only the Envoy pods of the application Gateway to
// the supervisor application listeners of one gateway's workspace
// (OSG-SVCX-09).
func buildNetworkPolicy(cfg Config, g Gateway) *unstructured.Unstructured {
	return newObject("networking.k8s.io/v1", "NetworkPolicy", g.Namespace, appNetworkPolicy, appLabels(g.GatewayNamespace, ""), map[string]any{"spec": map[string]any{
		"podSelector": map[string]any{"matchLabels": map[string]any{"openshell.ai/boundary-role": "supervisor"}},
		"policyTypes": []any{"Ingress"},
		"ingress": []any{map[string]any{
			"ports": []any{map[string]any{"port": int64(supervisorPort), "protocol": "TCP"}},
			"from": []any{map[string]any{
				"namespaceSelector": map[string]any{"matchLabels": map[string]any{"kubernetes.io/metadata.name": cfg.GatewayNamespace}},
				"podSelector":       map[string]any{"matchLabels": map[string]any{labelGatewayName: cfg.GatewayName}},
			}},
		}},
	}})
}

// buildCAConfigMap carries the gateway's application trust root, the only
// trust anchor of its backend policies (OSG-SVCX-23).
func buildCAConfigMap(g Gateway, ca string) *unstructured.Unstructured {
	return newObject("v1", "ConfigMap", g.GatewayNamespace, appCAConfigMap, appLabels(g.GatewayNamespace, ""), map[string]any{"data": map[string]any{"ca.crt": ca}})
}

func backendTLSPolicy(g Gateway, name, labelsHost, service, hostname string) *unstructured.Unstructured {
	return newObject("gateway.networking.k8s.io/v1", "BackendTLSPolicy", g.GatewayNamespace, name, appLabels(g.GatewayNamespace, labelsHost), map[string]any{"spec": map[string]any{
		"targetRefs": []any{map[string]any{"group": "", "kind": "Service", "name": service}},
		"validation": map[string]any{
			"caCertificateRefs": []any{map[string]any{"group": "", "kind": "ConfigMap", "name": appCAConfigMap}},
			"hostname":          hostname,
			"subjectAltNames":   []any{map[string]any{"type": "Hostname", "hostname": hostname}},
		},
	}})
}

// buildBackendTLSPolicy verifies the supervisor certificate against the
// gateway's own root, with an explicit hostname subjectAltName; SNI alone is
// not hostname verification (OSG-SVCX-23).
func buildBackendTLSPolicy(g Gateway, s appService) *unstructured.Unstructured {
	name := serviceObjectName(s.Host)
	return backendTLSPolicy(g, name, s.Host, name, s.Host)
}

// buildProxyBackendTLSPolicy verifies the gateway's OAuth2 Proxy, which
// serves the sign-in and callback paths of each host (OSG-SVCX-24).
func buildProxyBackendTLSPolicy(g Gateway) *unstructured.Unstructured {
	return backendTLSPolicy(g, proxyPolicyName, "", proxy, proxy+"."+g.GatewayNamespace+".svc")
}

// buildService is a selectorless Service: the controller owns its endpoints
// (OSG-SVCX-09).
func buildService(g Gateway, s appService) *unstructured.Unstructured {
	return newObject("v1", "Service", g.GatewayNamespace, serviceObjectName(s.Host), appLabels(g.GatewayNamespace, s.Host), map[string]any{"spec": map[string]any{
		"type":  "ClusterIP",
		"ports": []any{map[string]any{"name": "https", "port": int64(supervisorPort), "targetPort": int64(supervisorPort), "protocol": "TCP", "appProtocol": "https"}},
	}})
}

// buildEndpointSlice points the Service at the verified supervisor pod IP.
func buildEndpointSlice(g Gateway, s appService) *unstructured.Unstructured {
	name := serviceObjectName(s.Host)
	labels := appLabels(g.GatewayNamespace, s.Host)
	labels["kubernetes.io/service-name"] = name
	labels["endpointslice.kubernetes.io/managed-by"] = appManagedBy
	family := "IPv4"
	if strings.Contains(s.IP, ":") {
		family = "IPv6"
	}
	return newObject("discovery.k8s.io/v1", "EndpointSlice", g.GatewayNamespace, name, labels, map[string]any{
		"addressType": family,
		"endpoints":   []any{map[string]any{"addresses": []any{s.IP}, "conditions": map[string]any{"ready": true}}},
		"ports":       []any{map[string]any{"name": "https", "port": int64(supervisorPort), "protocol": "TCP", "appProtocol": "https"}},
	})
}

// buildHTTPRoute attaches one exact host to the configured listener. The
// sign-in and callback paths go to the gateway's OAuth2 Proxy; every other
// path goes to the supervisor (OSG-SVCX-08, OSG-SVCX-24).
func buildHTTPRoute(cfg Config, g Gateway, s appService) *unstructured.Unstructured {
	name := serviceObjectName(s.Host)
	return newObject("gateway.networking.k8s.io/v1", "HTTPRoute", g.GatewayNamespace, name, appLabels(g.GatewayNamespace, s.Host), map[string]any{"spec": map[string]any{
		"parentRefs": []any{map[string]any{"group": "gateway.networking.k8s.io", "kind": "Gateway", "name": cfg.GatewayName, "namespace": cfg.GatewayNamespace, "sectionName": cfg.ListenerName}},
		"hostnames":  []any{s.Host},
		"rules": []any{
			map[string]any{
				"matches":     []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/oauth2"}}},
				"backendRefs": []any{map[string]any{"name": proxy, "port": int64(4443)}},
			},
			map[string]any{
				"matches":     []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": "/"}}},
				"backendRefs": []any{map[string]any{"name": name, "port": int64(supervisorPort)}},
			},
		},
	}})
}

func tlsParams() map[string]any {
	return map[string]any{"tls_minimum_protocol_version": tlsVersion13, "tls_maximum_protocol_version": tlsVersion13, "ecdh_curves": []any{hybridGroup}}
}

func filterMetadata(name, ns string, labels map[string]any) map[string]any {
	labels[labelIstioRev] = istioRevision
	return map[string]any{"name": name, "namespace": ns, "labels": labels}
}

func envoyFilter(cfg Config, name string, labels map[string]any, patches []any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "networking.istio.io/v1alpha3",
		"kind":       "EnvoyFilter",
		"metadata":   filterMetadata(name, cfg.GatewayNamespace, labels),
		"spec": map[string]any{
			"workloadSelector": map[string]any{"labels": map[string]any{labelGatewayName: cfg.GatewayName}},
			"configPatches":    patches,
		},
	}}
}

// buildClusterEnvoyFilter enforces TLS 1.3 with X25519MLKEM768 on the port
// 443 filter chain for the exact wildcard SNI, and inserts the fail-closed
// authorization check for every request on that chain (OSG-SVCX-22,
// OSG-SVCX-24). It is pinned to the OpenShift Gateway revision and selects
// only the application Gateway's Envoy workload.
func buildClusterEnvoyFilter(cfg Config) *unstructured.Unstructured {
	sni := "*." + cfg.Domain
	chain := map[string]any{"portNumber": int64(443), "filterChain": map[string]any{"sni": sni}}
	authzCluster := authzService + "." + cfg.SystemNamespace
	peer := fqdn(authzService, cfg.SystemNamespace)
	kind, address, port := "STRICT_DNS", peer, int64(authzPort)
	if cfg.LocalAuthorization {
		peer = appsverifier.LocalAuthorizationDNS
		kind, address, port = "STATIC", "127.0.0.1", appsverifier.LocalAuthorizationPort
	}
	patches := []any{
		map[string]any{
			"applyTo": "FILTER_CHAIN",
			"match":   map[string]any{"context": "GATEWAY", "listener": chain},
			"patch": map[string]any{"operation": "MERGE", "value": map[string]any{"transport_socket": map[string]any{
				"name": "envoy.transport_sockets.tls",
				"typed_config": map[string]any{
					"@type":              "type.googleapis.com/envoy.extensions.transport_sockets.tls.v3.DownstreamTlsContext",
					"common_tls_context": map[string]any{"tls_params": tlsParams()},
				},
			}}},
		},
		map[string]any{
			"applyTo": "CLUSTER",
			"match":   map[string]any{"context": "GATEWAY"},
			"patch": map[string]any{"operation": "ADD", "value": map[string]any{
				"name":            authzCluster,
				"type":            kind,
				"connect_timeout": "1s",
				"typed_extension_protocol_options": map[string]any{"envoy.extensions.upstreams.http.v3.HttpProtocolOptions": map[string]any{
					"@type":                "type.googleapis.com/envoy.extensions.upstreams.http.v3.HttpProtocolOptions",
					"explicit_http_config": object{"http2_protocol_options": object{"connection_keepalive": streamKeepalive(cfg.LocalAuthorization)}},
				}},
				"load_assignment": map[string]any{"cluster_name": authzCluster, "endpoints": []any{map[string]any{"lb_endpoints": []any{map[string]any{"endpoint": map[string]any{"address": map[string]any{"socket_address": map[string]any{"address": address, "port_value": port}}}}}}}},
				"transport_socket": map[string]any{
					"name": "envoy.transport_sockets.tls",
					"typed_config": map[string]any{
						"@type": "type.googleapis.com/envoy.extensions.transport_sockets.tls.v3.UpstreamTlsContext",
						"sni":   peer,
						"common_tls_context": map[string]any{
							"tls_params": tlsParams(),
							// The authorization listener requires this client
							// certificate (mutual TLS).
							"tls_certificate_sds_secret_configs": []any{map[string]any{"name": authzClientSecret(cfg), "sds_config": map[string]any{"path_config_source": map[string]any{"path": clientMount + "/" + cfg.SystemNamespace + ".json", "watched_directory": map[string]any{"path": clientMount}}, "resource_api_version": "V3"}}},
							"combined_validation_context": map[string]any{
								"default_validation_context":           map[string]any{"match_typed_subject_alt_names": []any{map[string]any{"san_type": "DNS", "matcher": map[string]any{"exact": peer}}}},
								"validation_context_sds_secret_config": map[string]any{"name": "kubernetes://" + authzCASecret(cfg), "sds_config": map[string]any{"ads": map[string]any{}, "resource_api_version": "V3"}},
							},
						},
					},
				},
			}},
		},
		map[string]any{
			"applyTo": "HTTP_FILTER",
			"match": map[string]any{"context": "GATEWAY", "listener": map[string]any{
				"portNumber":  int64(443),
				"filterChain": map[string]any{"sni": sni, "filter": map[string]any{"name": "envoy.filters.network.http_connection_manager"}},
			}},
			"patch": map[string]any{"operation": "INSERT_FIRST", "value": map[string]any{
				"name": "envoy.filters.http.ext_authz",
				"typed_config": map[string]any{
					"@type":                 "type.googleapis.com/envoy.extensions.filters.http.ext_authz.v3.ExtAuthz",
					"transport_api_version": "V3",
					"failure_mode_allow":    false,
					"include_tls_session":   true,
					"encode_raw_headers":    true,
					"status_on_error":       map[string]any{"code": "Forbidden"},
					"grpc_service":          map[string]any{"envoy_grpc": map[string]any{"cluster_name": authzCluster}, "timeout": "3s"},
				},
			}},
		},
		streamPatch(sni, authzCluster),
	}
	return envoyFilter(cfg, clusterFilterName(cfg), appLabels("", ""), patches)
}

// buildGatewayEnvoyFilter enforces TLS 1.3 with X25519MLKEM768 on the
// upstream of each service backend of one gateway, and of its OAuth2 Proxy,
// selected by exact Service FQDN and port (OSG-SVCX-22). It merges only TLS
// parameters, so the CA and subjectAltName validation of the
// BackendTLSPolicy stays in effect.
func buildGatewayEnvoyFilter(cfg Config, g Gateway, services []appService) *unstructured.Unstructured {
	type upstream struct {
		name string
		port int
	}
	targets := []upstream{{proxy, 4443}}
	for _, s := range services {
		targets = append(targets, upstream{serviceObjectName(s.Host), supervisorPort})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].name < targets[j].name })
	patches := make([]any, 0, len(targets))
	for _, t := range targets {
		patches = append(patches, map[string]any{
			"applyTo": "CLUSTER",
			"match":   map[string]any{"context": "GATEWAY", "cluster": map[string]any{"service": fqdn(t.name, g.GatewayNamespace), "portNumber": int64(t.port)}},
			"patch": map[string]any{"operation": "MERGE", "value": map[string]any{"transport_socket": map[string]any{
				"name": "envoy.transport_sockets.tls",
				"typed_config": map[string]any{
					"@type":              "type.googleapis.com/envoy.extensions.transport_sockets.tls.v3.UpstreamTlsContext",
					"common_tls_context": map[string]any{"tls_params": tlsParams()},
				},
			}}},
		})
		// Istio merges transport_socket separately and ignores sibling fields
		// in that patch. Preserve HTTP/1.1 upgrades and HTTP/2 independently.
		if t.port == supervisorPort {
			patches = append(patches, map[string]any{
				"applyTo": "CLUSTER",
				"match":   map[string]any{"context": "GATEWAY", "cluster": map[string]any{"service": fqdn(t.name, g.GatewayNamespace), "portNumber": int64(t.port)}},
				"patch": map[string]any{"operation": "MERGE", "value": map[string]any{
					"typed_extension_protocol_options": map[string]any{upstreamHTTPOptions: map[string]any{
						"@type":                          "type.googleapis.com/" + upstreamHTTPOptions,
						"use_downstream_protocol_config": map[string]any{"http_protocol_options": map[string]any{}, "http2_protocol_options": map[string]any{}},
					}},
				}},
			})
		}
	}
	return envoyFilter(cfg, gatewayFilterName(g.GatewayNamespace), appLabels(g.GatewayNamespace, ""), patches)
}

// buildAuthzCASecret gives the application Gateway the trust root of the
// controller's authorization listener through Istio SDS.
func buildAuthzCASecret(cfg Config, ca string) *unstructured.Unstructured {
	return newObject("v1", "Secret", cfg.GatewayNamespace, authzCASecret(cfg), appLabels("", ""), map[string]any{"type": "Opaque", "data": map[string]any{"ca.crt": base64.StdEncoding.EncodeToString([]byte(ca))}})
}

// Publish a single atomic SDS response. A projected update must never
// reference key files that have not reached this replica yet.
func buildAuthzClientSecret(cfg Config, cert, key []byte) (*unstructured.Unstructured, error) {
	payload, err := json.Marshal(map[string]any{"resources": []any{map[string]any{
		"@type": "type.googleapis.com/envoy.extensions.transport_sockets.tls.v3.Secret",
		"name":  authzClientSecret(cfg),
		"tls_certificate": map[string]any{
			"certificate_chain": map[string]any{"inline_bytes": cert},
			"private_key":       map[string]any{"inline_bytes": key},
		},
	}}})
	if err != nil {
		return nil, err
	}
	return newObject("v1", "Secret", cfg.GatewayNamespace, authzClientSecret(cfg), appLabels("", ""), map[string]any{"type": "Opaque", "data": map[string]any{
		"sds.json": base64.StdEncoding.EncodeToString(payload),
	}}), nil
}
