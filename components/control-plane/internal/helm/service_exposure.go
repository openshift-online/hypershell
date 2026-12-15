package helm

import "strings"

// ServiceExposure is the per-cluster application ingress setting a managed
// gateway's service listener is rendered for (OSG-SVCX-08, OSG-SVCX-21).
type ServiceExposure struct {
	// AppDomain is the application domain service hosts are issued under.
	AppDomain string
	// DiscoveryName is the gateway name OpenShell hashes into service hosts.
	DiscoveryName string
}

const (
	serviceDiscoveryEntryName = "service-discovery"
	serviceReaderSecretName   = "hypershell-service-reader"
)

// serviceExposureLeaves are the approved keys of the configuration-only
// exposure change (OSG-SVCX-03 step 4): the supervisor application listener,
// the discovery reader grant, the hashed service host setting under the
// application domain, and the application trust material. Each entry is a
// leaf path and its value for an exposure setting.
func serviceExposureLeaves(s ServiceExposure) []struct {
	path  []string
	value interface{}
} {
	return []struct {
		path  []string
		value interface{}
	}{
		{[]string{gatewayConfigKey, openshellGatewaySectionKey, "name"}, s.DiscoveryName},
		{[]string{gatewayConfigKey, openshellGatewaySectionKey, "service_hostname_format"}, "hashed"},
		{[]string{"server", "tls", "enableMtls"}, true},
		{[]string{"certManager", "clientCaFromServerTlsSecret"}, false},
		{[]string{"server", "tls", "clientCaSecretName"}, serviceReaderSecretName},
		{[]string{gatewayConfigKey, "openshell.gateway.mtls_auth", "enabled"}, false},
		{[]string{gatewayConfigKey, "openshell.gateway.auth", "discovery_grants_file"}, "/run/discovery/grants.json"},
		{[]string{gatewayConfigKey, "openshell.supervisor.app_listener", "enabled"}, true},
		{[]string{gatewayConfigKey, "openshell.supervisor.app_listener", "port"}, 9443},
		{[]string{gatewayConfigKey, "openshell.supervisor.app_listener", "base_url"}, "https://" + s.AppDomain},
		{[]string{gatewayConfigKey, "openshell.drivers.kubernetes.sandbox_runtime.app_listener", "tls_secret_name"}, "openshell-app-tls"},
	}
}

// serviceExposureLists are the list values the exposure change owns one
// named entry of: the discovery reader grant volume and its mount.
var serviceExposureLists = []struct {
	path  []string
	entry map[string]interface{}
}{
	{[]string{"server", "extraVolumes"}, map[string]interface{}{"name": serviceDiscoveryEntryName, "secret": map[string]interface{}{"secretName": serviceReaderSecretName}}},
	{[]string{"server", "extraVolumeMounts"}, map[string]interface{}{"name": serviceDiscoveryEntryName, "mountPath": "/run/discovery", "readOnly": true}},
}

// SetServiceExposureValues writes the service listener keys of s into
// values. It sets each approved leaf and upserts the named discovery volume
// and mount, so applying it to values that already carry the keys, or carry
// drifted keys, changes only the approved keys and is idempotent.
func SetServiceExposureValues(values map[string]interface{}, s ServiceExposure) {
	for _, leaf := range serviceExposureLeaves(s) {
		setNestedValue(values, leaf.value, leaf.path...)
	}
	for _, list := range serviceExposureLists {
		upsertNamedEntry(values, list.entry, list.path...)
	}
}

// ServiceExposureKeyPaths returns the approved leaf paths of the exposure
// change, joined with "/".
func ServiceExposureKeyPaths() []string {
	leaves := serviceExposureLeaves(ServiceExposure{})
	out := make([]string, 0, len(leaves))
	for _, leaf := range leaves {
		out = append(out, strings.Join(leaf.path, "/"))
	}
	return out
}

// ServiceExposurePreservedPaths returns the approved leaf paths, joined with
// "/", that carry gateway identity or client access configuration. The
// exposure change may add them but never changes a value already deployed
// there (OSG-SVCX-03 step 5).
func ServiceExposurePreservedPaths() map[string]bool {
	return map[string]bool{
		strings.Join([]string{gatewayConfigKey, openshellGatewaySectionKey, "name"}, "/"): true,
		"server/tls/clientCaSecretName":                                                         true,
		"certManager/clientCaFromServerTlsSecret":                                               true,
		strings.Join([]string{gatewayConfigKey, "openshell.gateway.mtls_auth", "enabled"}, "/"): true,
	}
}

// ServiceExposureListPaths returns the list paths, joined with "/", whose
// only approved difference is the named discovery entry, and that name.
func ServiceExposureListPaths() (map[string]bool, string) {
	out := make(map[string]bool, len(serviceExposureLists))
	for _, list := range serviceExposureLists {
		out[strings.Join(list.path, "/")] = true
	}
	return out, serviceDiscoveryEntryName
}

// WithoutNamedEntry returns the entries of a list value except the map
// entries whose "name" is name. A non-list value is returned unchanged.
func WithoutNamedEntry(v interface{}, name string) interface{} {
	list, ok := v.([]interface{})
	if !ok {
		return v
	}
	out := make([]interface{}, 0, len(list))
	for _, e := range list {
		if m, ok := e.(map[string]interface{}); ok && m["name"] == name {
			continue
		}
		out = append(out, e)
	}
	return out
}

// upsertNamedEntry replaces the map entry with entry's name in the list at
// path, or appends entry when the list has none.
func upsertNamedEntry(values map[string]interface{}, entry map[string]interface{}, path ...string) {
	existing, _ := lookupNested(values, path...)
	list, _ := existing.([]interface{})
	out := make([]interface{}, 0, len(list)+1)
	replaced := false
	for _, e := range list {
		if m, ok := e.(map[string]interface{}); ok && m["name"] == entry["name"] {
			if !replaced {
				out = append(out, entry)
				replaced = true
			}
			continue
		}
		out = append(out, e)
	}
	if !replaced {
		out = append(out, entry)
	}
	setNestedValue(values, out, path...)
}
