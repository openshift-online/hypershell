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

// serviceExposureRetained are the approved leaf paths, joined with "/", that
// turning exposure off keeps: gateway identity and the gateway's client TLS
// configuration. They are not exposure-only settings, and the reader grant
// Secret they name stays in place, revoked, after withdrawal (OSG-SVCX-03
// step 5, OSG-SVCX-05 step 5).
func serviceExposureRetained() map[string]bool {
	out := ServiceExposurePreservedPaths()
	out["server/tls/enableMtls"] = true
	return out
}

// serviceExposureRemovable returns the approved leaf paths that turning
// exposure off removes: the supervisor application listener, the discovery
// grant file, the hashed service host setting and the application trust
// material.
func serviceExposureRemovable() [][]string {
	retained := serviceExposureRetained()
	var out [][]string
	for _, leaf := range serviceExposureLeaves(ServiceExposure{}) {
		if !retained[strings.Join(leaf.path, "/")] {
			out = append(out, leaf.path)
		}
	}
	return out
}

// ServiceExposureRemovableKeyPaths returns the approved leaf paths, joined
// with "/", that RemoveServiceExposureValues removes.
func ServiceExposureRemovableKeyPaths() []string {
	paths := serviceExposureRemovable()
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, strings.Join(p, "/"))
	}
	return out
}

// RemoveServiceExposureValues removes the exposure-only keys from values:
// each removable approved leaf, a section left empty by that removal, and
// the named discovery volume and mount. Owned lists stay lists, possibly
// empty. Gateway identity, client TLS settings and every other key are kept,
// and applying it to values without the keys changes nothing.
func RemoveServiceExposureValues(values map[string]interface{}) {
	for _, path := range serviceExposureRemovable() {
		deleteNestedValue(values, path...)
	}
	for _, list := range serviceExposureLists {
		existing, ok := lookupNested(values, list.path...)
		if !ok {
			continue
		}
		if _, isList := existing.([]interface{}); !isList {
			continue
		}
		setNestedValue(values, WithoutNamedEntry(existing, serviceDiscoveryEntryName), list.path...)
	}
}

// deleteNestedValue deletes the leaf at path and then every enclosing
// section below the top level that the deletion left empty. A missing path
// changes nothing.
func deleteNestedValue(m map[string]interface{}, path ...string) {
	if len(path) == 0 {
		return
	}
	sections := make([]map[string]interface{}, 0, len(path))
	current := m
	for _, key := range path[:len(path)-1] {
		next, ok := current[key].(map[string]interface{})
		if !ok {
			return
		}
		sections = append(sections, current)
		current = next
	}
	leaf := path[len(path)-1]
	if _, ok := current[leaf]; !ok {
		return
	}
	delete(current, leaf)
	for i := len(sections) - 1; i >= 1; i-- {
		if len(current) != 0 {
			return
		}
		delete(sections[i], path[i])
		current = sections[i]
	}
}
