package helm

import (
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/distribution/reference"
	corev1 "k8s.io/api/core/v1"
)

// internalServiceRoutingSAN covers OpenShell's internal sandbox-service routing
// domain (DEFAULT_SERVICE_ROUTING_DOMAIN, openshell.localhost) in the gateway
// server certificate.
const internalServiceRoutingSAN = "*.openshell.localhost"

// gatewayNamespacePattern matches API-assigned gateway namespaces
// (openshell-{16-hex}, the hex encoding of the first eight bytes of the
// gateway ksuid payload, assigned at create time).
var gatewayNamespacePattern = regexp.MustCompile(`^openshell-([0-9a-f]{16})$`)

// ManagedGatewayID derives the OpenShell gateway_id for a managed-mode gateway
// provisioned into the given namespace. The chart's default gateway_id is the
// release-pinned fullname, which is identical for every gateway, so managed
// per-workspace namespaces (openshell-{gateway_id}-{workspace}) would collide
// across gateways on one cluster. Using the hexadecimal suffix of the
// API-assigned namespace makes the id unique per gateway, keeps the derived
// namespace within DNS-1123 bounds, and lets the control plane attribute
// managed namespaces back to their gateway (see
// gateway.SandboxGatewayNamespace).
func ManagedGatewayID(namespace string) (string, error) {
	m := gatewayNamespacePattern.FindStringSubmatch(namespace)
	if m == nil {
		return "", fmt.Errorf("managed workspace mode requires an API-assigned gateway namespace of the form openshell-{16-hex}, got %q", namespace)
	}
	return m[1], nil
}

// GatewayConfig represents the configuration for a gateway deployment.
// This is a local copy to avoid import cycles with the gateway package.
type GatewayConfig struct {
	AppDomain           string
	DiscoveryName       string
	Image               string
	SupervisorImage     string
	SandboxRuntimeImage string
	ServerDnsNames      []string
	OIDC                OIDCConfig
	Route               RouteConfig
	CredentialDriver    *CredentialDriverConfig
	// WorkspaceMode selects how the OpenShell Kubernetes driver maps workspaces
	// to namespaces (shared/managed/operator). Empty omits the Helm value so the
	// chart default (shared) applies (legacy gateways). "managed" also derives a
	// per-gateway unique gateway_id from the namespace.
	WorkspaceMode string
	// GatewayServiceRouting is the reconciler's decision for a managed
	// gateway's enable_gateway_service_routing (OSG-SVXT-01). Nil renders
	// false for a managed gateway; other workspace modes always render true.
	GatewayServiceRouting *bool
}

// OIDCConfig represents OIDC configuration.
type OIDCConfig struct {
	Issuer      string
	Audience    string
	RolesClaim  string
	AdminRole   string
	UserRole    string
	ScopesClaim string
}

// RouteConfig represents routing configuration.
type RouteConfig struct {
	Host string
}

// CredentialDriverConfig represents credential driver configuration. Type is the
// resolved driver (`vault`, `kubernetes-secrets`, or `kek-db`); the matching
// sub-struct carries the resolved coordinates when set.
type CredentialDriverConfig struct {
	Type              string
	KubernetesSecrets *KubernetesSecretsValues
	Vault             *VaultValues
}

// KubernetesSecretsValues holds resolved Kubernetes Secrets driver values.
type KubernetesSecretsValues struct {
	Namespace string
}

// VaultValues holds the resolved Vault credential-driver coordinates the control
// plane fills from conventions (HYPERSHELL-369). They map to the chart's
// server.credentialDrivers.vault.* values and the projected vault-audience token.
type VaultValues struct {
	Address                 string
	Mount                   string
	KVVersion               string
	AuthMethod              string
	Role                    string
	KubernetesAuthMount     string
	ServiceAccountTokenPath string
	TokenAudience           string
	TokenDir                string
	TokenExpirySeconds      int
	CAConfigMapName         string
	TimeoutSecs             int
}

// ValuesBuilder builds Helm chart values from a Gateway configuration.
type ValuesBuilder struct {
	// Gateway configuration
	Gateway GatewayConfig
	// Namespace where the gateway is deployed
	Namespace string
	// HasCertManager indicates whether cert-manager is available on the cluster
	HasCertManager bool
	// IsOpenShift indicates whether the cluster is OpenShift
	IsOpenShift bool
	// GatewayAPIGatewayName is the name of the shared Gateway resource
	GatewayAPIGatewayName string
	// GatewayAPIGatewayNamespace is the namespace of the shared Gateway resource
	GatewayAPIGatewayNamespace string
	// IngressBaseDomain is the base domain for ingress routes
	IngressBaseDomain string
	// HasTrustedCA indicates whether the gateway-trusted-ca ConfigMap exists
	HasTrustedCA bool
	// AdditionalCAConfigMapName supplies destination TLS roots to sandbox supervisors.
	AdditionalCAConfigMapName string
	// HasVaultCA indicates whether the per-tenant openshell-gateway-vault-ca
	// ConfigMap (the mirrored Vault serving CA) exists, so the vault driver's
	// caConfigMapName is set only when the gateway can actually mount it.
	HasVaultCA bool
	// Resources overrides the gateway container requests and limits
	// (GATEWAY_RESOURCES). Nil uses DefaultGatewayResources.
	Resources *corev1.ResourceRequirements
	// SandboxRuntimeClass sets server.defaultRuntimeClassName in the Helm chart,
	// applying the named Kubernetes RuntimeClass to all sandbox pods provisioned
	// by this gateway. Empty string omits the field (cluster default, typically runc).
	// Set to "kata" or "kata-remote" to run sandboxes inside lightweight VMs.
	// For an operator-mode gateway it is overridden by OperatorSandboxRuntimeClass.
	SandboxRuntimeClass string
	// WorkspaceStorageClass sets server.workspaceStorageClass, the StorageClass
	// of every new sandbox workspace PersistentVolumeClaim, for every workspace
	// mode (GATEWAY_WORKSPACE_STORAGE_CLASS, OSG-CORE-22). Empty omits the key,
	// so new claims bind through the cluster's default StorageClass.
	WorkspaceStorageClass string
	// AllowedPodLabels is the deployment-wide set of Pod label keys, or
	// `<prefix>/*` patterns, gateway clients may set on their sandbox Pods
	// (GATEWAY_ALLOWED_POD_LABELS). It applies to every workspace mode, so an
	// integration that labels its own sandbox Pods (for example OCE's Harness
	// labels) works on a `managed` gateway, not only on an operator gateway. Empty
	// omits the value entirely, leaving the OpenShell driver default: no
	// client-settable Pod labels (OSG-CORE-21).
	AllowedPodLabels []string
	// OperatorNamespaceLabelKey is the administrator-approved label KEY the external
	// operator stamps on an operator-mode gateway's tenant namespaces. The driver's
	// operatorNamespaceLabel selector is built as <key>=<namespace> so a gateway
	// discovers only its own tenant namespaces (OSG-OPWS-02). Operator mode only.
	OperatorWorkspace         *OperatorWorkspaceConfig
	OperatorNamespaceLabelKey string
	// OperatorSandboxRuntimeClass is the administrator-approved sandbox RuntimeClass
	// applied to server.defaultRuntimeClassName for operator-mode gateways ONLY
	// (OSG-OPWS-03), overriding any cluster-wide SandboxRuntimeClass.
	OperatorSandboxRuntimeClass string

	// PolicyInterceptor, when set, renders the platform gateway policy
	// interceptor native sidecar and its gateway.toml registration
	// (OSG-CORE-19, OSG-HELM-06).
	PolicyInterceptor *PolicyInterceptorConfig

	// AppListener, when set, enables the supervisor application listener for
	// this gateway (OSG-APPL-01): the listener runtime settings
	// ([openshell.supervisor.app_listener]) and the Secret the Kubernetes driver
	// mounts into the supervisor that owns each sandbox
	// ([openshell.drivers.kubernetes.sandbox_runtime.app_listener]). Nil renders
	// neither section, so the chart default (listener off) applies.
	AppListener *AppListenerConfig

	// MutationAdmissionLimitPerCaller sets
	// [openshell.gateway].mutation_admission_limit_per_caller
	// (GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER, OSG-CORE-20). Zero omits
	// the key, so OpenShell's own default applies.
	MutationAdmissionLimitPerCaller uint32

	// EnableSandboxUpdates sets [openshell.gateway].enable_sandbox_updates
	// (GATEWAY_ENABLE_SANDBOX_UPDATES, OSG-CORE-23). Nil omits the key, so
	// OpenShell's own default (off) applies.
	EnableSandboxUpdates *bool
}

// Build computes Helm chart values from the Gateway configuration.
// It returns a map[string]interface{} suitable for passing to Helm install/upgrade.
func (b *ValuesBuilder) Build() (map[string]interface{}, error) {
	values := make(map[string]interface{})

	// Core values
	if err := b.buildCoreValues(values); err != nil {
		return nil, fmt.Errorf("build core values: %w", err)
	}

	// OIDC values (conditional)
	if b.Gateway.OIDC.Issuer != "" {
		b.buildOIDCValues(values)
	}

	// Credential driver values (conditional)
	b.buildCredentialDriverValues(values)

	// Ingress values
	if err := b.buildIngressValues(values); err != nil {
		return nil, fmt.Errorf("build ingress values: %w", err)
	}

	// Supervisor application listener (conditional; OSG-APPL-01)
	if err := b.buildAppListenerValues(values); err != nil {
		return nil, fmt.Errorf("build app listener values: %w", err)
	}

	// OpenShift values (conditional)
	if b.IsOpenShift {
		b.buildOpenShiftValues(values)
	}

	b.buildPolicyInterceptorValues(values)
	if b.Gateway.AppDomain != "" && b.Gateway.WorkspaceMode != "managed" {
		return nil, fmt.Errorf("service discovery requires managed workspaces")
	}
	// Without cert-manager the service listener cannot be issued its
	// certificates, so it is not rendered; exposure stays unavailable and
	// gateway provisioning continues (OSG-SVCX-04.02).
	if b.Gateway.AppDomain != "" && !b.HasCertManager {
		slog.Warn("cert-manager not found; gateway service listener not rendered", "namespace", b.Namespace)
	}
	if b.Gateway.AppDomain != "" && b.HasCertManager {
		// The same keys the configuration-only exposure change applies to an
		// existing gateway (OSG-SVCX-03, OSG-SVCX-04).
		SetServiceExposureValues(values, ServiceExposure{AppDomain: b.Gateway.AppDomain, DiscoveryName: b.Gateway.DiscoveryName})
	}

	return values, nil
}

// buildCoreValues builds the core Helm chart values.
func (b *ValuesBuilder) buildCoreValues(values map[string]interface{}) error {
	// The default fullname combines the release name and the chart name, and
	// the upstream chart name has changed before ("helm-chart" until v0.1.10).
	// Pin fullnameOverride so every chart resource keeps the expected name.
	setNestedValue(values, ReleaseName, "fullnameOverride")

	if b.AdditionalCAConfigMapName != "" {
		setNestedValue(values, b.AdditionalCAConfigMapName, "supervisor", "network", "additionalCaConfigMapName")
	}

	// Image values. The chart uses <image>.image.{registry,repository,tag,digest}
	// and prepends global.image.registry (ghcr.io/nvidia) when the per-image
	// registry is unset. We always pass fully-qualified image references from the
	// gateway's resolved image, so we split registry out and set it explicitly
	// per-image to prevent the global prefix from being applied. A configured
	// digest is preserved so the chart renders the exact pinned content
	// (OSG-HELM-05); a malformed reference is a validation error rather than a
	// silently dropped or replaced reference.
	if b.Gateway.Image != "" {
		if err := setImageValues(values, b.Gateway.Image, "gateway", "image"); err != nil {
			return fmt.Errorf("gateway image: %w", err)
		}
	}

	if b.Gateway.SupervisorImage != "" {
		if err := setImageValues(values, b.Gateway.SupervisorImage, "supervisor", "image"); err != nil {
			return fmt.Errorf("supervisor image: %w", err)
		}
	}

	// The sandbox runtime and supervisor speak a versioned boundary protocol, so
	// the runtime must be pinned to the same OpenShell build as the supervisor.
	// Left unset, the chart defaults to a moving upstream tag.
	if b.Gateway.SandboxRuntimeImage != "" {
		if err := setImageValues(values, b.Gateway.SandboxRuntimeImage, "sandboxRuntime", "image"); err != nil {
			return fmt.Errorf("sandbox runtime image: %w", err)
		}
	}

	// Workload configuration
	setNestedValue(values, "deployment", "workload", "kind")
	setNestedValue(values, 1, "replicaCount")
	// Keep the gateway workload requests and limits explicit.
	setNestedValue(values, map[string]interface{}{
		"requests": map[string]interface{}{"cpu": "100m", "memory": "256Mi"},
		"limits":   map[string]interface{}{"cpu": "500m", "memory": "512Mi"},
	}, "resources")

	// Gateway container resources. Always set: the upstream chart defaults to
	// `resources: {}`, which would run the gateway BestEffort.
	resources := DefaultGatewayResources()
	if b.Resources != nil {
		resources = *b.Resources
	}
	setNestedValue(values, resourcesValue(resources), "resources")

	// Sandbox configuration
	setNestedValue(values, b.Namespace, "server", "sandboxNamespace")
	if b.SandboxRuntimeClass != "" {
		setNestedValue(values, b.SandboxRuntimeClass, "server", "defaultRuntimeClassName")
	}
	// The workspace StorageClass is deployment-wide and mode-independent
	// (OSG-CORE-22). It is set only when configured, so an unset setting keeps
	// the chart's empty default and claims use the cluster default class. The
	// gateway data StorageClass (server.dataStorageClass) is never set: the
	// gateway is a Deployment with no data claim (OSG-DBS-06).
	if b.WorkspaceStorageClass != "" {
		setNestedValue(values, b.WorkspaceStorageClass, "server", "workspaceStorageClass")
	}

	// Workspace mode is always passed: every stored gateway carries one, so the
	// chart default never decides it. Managed mode also pins a per-gateway unique
	// gateway_id so per-workspace namespaces (openshell-{gateway_id}-{workspace})
	// never collide across gateways on one cluster (openshell-gateway.spec.md,
	// "Gateway Workspace Mode").
	if b.Gateway.WorkspaceMode == "" {
		return fmt.Errorf("gateway workspace mode is required")
	}
	setNestedValue(values, b.Gateway.WorkspaceMode, "server", "drivers", "kubernetes", "workspaceMode")
	switch b.Gateway.WorkspaceMode {
	case "managed":
		gatewayID, err := ManagedGatewayID(b.Namespace)
		if err != nil {
			return err
		}
		setNestedValue(values, gatewayID, "server", "sandboxJwt", "gatewayId")
	case "operator":
		// Operator mode: the external operator labels each tenant namespace with the
		// administrator-approved key set to this gateway's own (unique) namespace
		// name, so the driver discovers only this gateway's namespaces and two
		// gateways never resolve to the same selector (OSG-OPWS-02). Both the label
		// key and the runtime class are administrator-owned, never caller input. The
		// operator sandbox RuntimeClass applies to operator gateways ONLY, overriding
		// any cluster-wide SandboxRuntimeClass set above (OSG-OPWS-03). An operator
		// gateway deliberately gets NO managed sandboxJwt.gatewayId block.
		setNestedValue(values, fmt.Sprintf("%s=%s", b.OperatorNamespaceLabelKey, b.Namespace),
			"server", "drivers", "kubernetes", "operatorNamespaceLabel")
		setNestedValue(values, b.OperatorSandboxRuntimeClass, "server", "defaultRuntimeClassName")
	}

	if b.Gateway.WorkspaceMode == "operator" {
		if b.OperatorWorkspace == nil {
			return fmt.Errorf("operator workspace mode requires GATEWAY_OPERATOR_WORKSPACE")
		}
		setNestedValue(values, false, "workspaceResources", "enabled")
		// Wider operator access requires explicit administrator opt-in.
		setNestedValue(values, b.OperatorWorkspace.AllowDriverConfig, "server", "drivers", "kubernetes", "allowDriverConfig")
		setNestedValue(values, !b.OperatorWorkspace.DisableResourceAdmission, "server", "drivers", "kubernetes", "resourceAdmission", "enabled")
		setNestedValue(values, b.OperatorWorkspace.MTLSAuth, "gatewayConfig", "openshell.gateway.mtls_auth", "enabled")
	}

	// Which Pod labels a gateway client may set on its sandbox Pods is a
	// deployment-owned trust decision, never caller input, and it is not specific
	// to one workspace mode: an integration labeling its own sandbox Pods (OCE's
	// Harness labels, for example) needs the same allowance on a `managed` gateway.
	// Unset everywhere renders nothing, leaving the driver default of no
	// client-settable Pod labels.
	if allowedPodLabels := b.allowedPodLabels(); len(allowedPodLabels) > 0 {
		setNestedValue(values, allowedPodLabels, "gatewayConfig", "openshell.drivers.kubernetes", "allowed_pod_labels")
	}

	// Server DNS names for TLS certificate SANs
	dnsNames := b.Gateway.ServerDnsNames
	// Gateway service routing is on in every workspace mode, and in-cluster
	// clients (OCE, for example) reach sandbox services through OpenShell's
	// internal routing domain on the gateway's TLS port, so the server
	// certificate must cover it. OpenShell already appends that domain after
	// the wildcard SANs, so adding it last leaves the advertised service
	// domain unchanged.
	if !slices.Contains(dnsNames, internalServiceRoutingSAN) {
		dnsNames = append(slices.Clone(dnsNames), internalServiceRoutingSAN)
	}
	if len(dnsNames) > 0 {
		setNestedValue(values, dnsNames, "pkiInitJob", "serverDnsNames")
		if b.HasCertManager {
			// When cert-manager is enabled the chart ignores pkiInitJob.serverDnsNames:
			// server_sans in gateway.toml and the internal server Certificate both
			// come from certManager.serverDnsNames instead. Set both keys from the
			// same source.
			setNestedValue(values, dnsNames, "certManager", "serverDnsNames")
		}
	}

	// ServiceAccount configuration
	setNestedValue(values, true, "serviceAccount", "create")
	setNestedValue(values, true, "sandboxServiceAccount", "create")

	// NetworkPolicy disabled; see openshell-gateway-helm-adoption.spec.md.
	setNestedValue(values, false, "networkPolicy", "enabled")
	setNestedValue(values, true, "supervisor", "sandboxRuntime", "networkPolicyEnforced")

	// GRPCRoute defaults -- the chart template accesses
	// grpcRoute.backendTLSPolicy.enabled unconditionally, so we must
	// always provide the key even when grpcRoute itself is disabled.
	setNestedValue(values, false, "grpcRoute", "enabled")
	setNestedValue(values, false, "grpcRoute", "backendTLSPolicy", "enabled")

	// Gateway service routing (OSG-ROUT-13): shared and operator gateways keep
	// gateway-mediated sandbox-service routing; since upstream PR 5672 (chart
	// 0.1.10) the chart turns it off for Kubernetes unless the value is set.
	// A managed gateway renders the value the reconciler decided from its
	// routing record and deployed release (OSG-SVXT-01); without a decision it
	// renders false, the value for a new managed gateway (OSG-ROUT-13.04). The
	// Helm client refuses to apply managed values without a decision in the
	// controller, so this default never replaces an unknown deployed value.
	setNestedValue(values, b.gatewayServiceRouting(), GatewayServiceRoutingPath...)
	// Fleet-wide durable mutation admission cap (OSG-CORE-20). The controller
	// always supplies one (default 50000); zero only reaches here from direct
	// builder callers and leaves OpenShell's default.
	if b.MutationAdmissionLimitPerCaller > 0 {
		setNestedValue(values, b.MutationAdmissionLimitPerCaller, "gatewayConfig", "openshell.gateway", "mutation_admission_limit_per_caller")
	}
	// Stopped-sandbox updates (OSG-CORE-23): OpenShell's
	// SandboxUpdates/UpdateSandbox answers FAILED_PRECONDITION unless the
	// gateway enables it. The controller always supplies a value (default true);
	// nil only reaches here from direct builder callers and leaves OpenShell's
	// default.
	if b.EnableSandboxUpdates != nil {
		setNestedValue(values, *b.EnableSandboxUpdates, "gatewayConfig", "openshell.gateway", "enable_sandbox_updates")
	}

	// cert-manager configuration
	setNestedValue(values, b.HasCertManager, "certManager", "enabled")

	// Database configuration
	setNestedValue(values, DatabaseURISecretName, "server", "externalDbSecret")
	// The tenant uri carries sslrootcert=DatabaseCAPath: mount the CA ConfigMap the
	// database reconciler wrote so the gateway can verify the server (verify-full).
	appendNestedSlice(values, []interface{}{map[string]interface{}{
		"name":      "gateway-db-ca",
		"configMap": map[string]interface{}{"name": DatabaseCAConfigMapName},
	}}, "server", "extraVolumes")
	appendNestedSlice(values, []interface{}{map[string]interface{}{
		"name": "gateway-db-ca", "mountPath": DatabaseCAMountDir, "readOnly": true,
	}}, "server", "extraVolumeMounts")

	// Trusted CA ConfigMap - only set when OIDC is configured and the ConfigMap was actually copied
	if b.HasTrustedCA && b.Gateway.OIDC.Issuer != "" {
		setNestedValue(values, "gateway-trusted-ca", "server", "oidc", "caConfigMapName")
	}

	return nil
}

// allowedPodLabels resolves the sandbox Pod label patterns an administrator
// allows for this gateway: the deployment-wide GATEWAY_ALLOWED_POD_LABELS
// setting (every workspace mode), plus, for an operator gateway, the patterns in
// its GATEWAY_OPERATOR_WORKSPACE trust configuration (OSG-OPWS-08). Both are
// administrator-owned, so the effective set is their union; the operator
// configuration keeps working whether or not the deployment-wide setting is
// also used.
func (b *ValuesBuilder) allowedPodLabels() []string {
	allowed := slices.Clone(b.AllowedPodLabels)
	if b.Gateway.WorkspaceMode != "operator" || b.OperatorWorkspace == nil {
		return allowed
	}
	for _, label := range b.OperatorWorkspace.AllowedPodLabels {
		if !slices.Contains(allowed, label) {
			allowed = append(allowed, label)
		}
	}
	return allowed
}

// buildOIDCValues builds OIDC-related Helm chart values.
func (b *ValuesBuilder) buildOIDCValues(values map[string]interface{}) {
	oidc := b.Gateway.OIDC
	if oidc.Issuer != "" {
		setNestedValue(values, oidc.Issuer, "server", "oidc", "issuer")
	}
	if oidc.Audience != "" {
		setNestedValue(values, oidc.Audience, "server", "oidc", "audience")
	}
	if oidc.RolesClaim != "" {
		setNestedValue(values, oidc.RolesClaim, "server", "oidc", "rolesClaim")
	}
	if oidc.AdminRole != "" {
		setNestedValue(values, oidc.AdminRole, "server", "oidc", "adminRole")
	}
	if oidc.UserRole != "" {
		setNestedValue(values, oidc.UserRole, "server", "oidc", "userRole")
	}
	if oidc.ScopesClaim != "" {
		setNestedValue(values, oidc.ScopesClaim, "server", "oidc", "scopesClaim")
	}
}

// buildCredentialDriverValues builds credential driver Helm chart values. The
// chart reads these under server.credentialDrivers.* (not top-level). When neither
// external driver is enabled the chart provisions the KEK-encrypted database store.
func (b *ValuesBuilder) buildCredentialDriverValues(values map[string]interface{}) {
	driver := b.Gateway.CredentialDriver
	if driver == nil {
		// No driver: the chart provisions the KEK store. The gateway package resolves an
		// omitted credential_driver to vault before it builds values, so only direct
		// callers reach this branch.
		setNestedValue(values, false, "server", "credentialDrivers", "kubernetesSecrets", "enabled")
		setNestedValue(values, false, "server", "credentialDrivers", "vault", "enabled")
		return
	}

	switch driver.Type {
	case "kubernetes-secrets":
		setNestedValue(values, true, "server", "credentialDrivers", "kubernetesSecrets", "enabled")
		if driver.KubernetesSecrets != nil && driver.KubernetesSecrets.Namespace != "" {
			setNestedValue(values, driver.KubernetesSecrets.Namespace, "server", "credentialDrivers", "kubernetesSecrets", "namespace")
		}
	case "kek-db":
		// Explicit KEK-encrypted database store: neither external driver enabled.
		setNestedValue(values, false, "server", "credentialDrivers", "kubernetesSecrets", "enabled")
		setNestedValue(values, false, "server", "credentialDrivers", "vault", "enabled")
	case "vault", "":
		b.buildVaultValues(values, driver.Vault)
	}
}

// buildVaultValues wires the resolved Vault coordinates into the chart and injects
// a projected ServiceAccount token scoped to the `vault` audience (least-privilege;
// the chart's default is the generic SA token) via the extraVolumes hooks.
func (b *ValuesBuilder) buildVaultValues(values map[string]interface{}, v *VaultValues) {
	if v == nil {
		return
	}
	setNestedValue(values, true, "server", "credentialDrivers", "vault", "enabled")
	setNestedValue(values, v.Address, "server", "credentialDrivers", "vault", "address")
	setNestedValue(values, v.Mount, "server", "credentialDrivers", "vault", "mount")
	setNestedValue(values, v.KVVersion, "server", "credentialDrivers", "vault", "kvVersion")
	setNestedValue(values, v.AuthMethod, "server", "credentialDrivers", "vault", "authMethod")
	setNestedValue(values, v.Role, "server", "credentialDrivers", "vault", "role")
	setNestedValue(values, v.KubernetesAuthMount, "server", "credentialDrivers", "vault", "kubernetesAuthMount")
	setNestedValue(values, v.ServiceAccountTokenPath, "server", "credentialDrivers", "vault", "serviceAccountTokenPath")
	if v.TimeoutSecs > 0 {
		setNestedValue(values, v.TimeoutSecs, "server", "credentialDrivers", "vault", "timeoutSecs")
	}
	// Point the chart at the mirrored CA ConfigMap only when the mirror succeeded,
	// mirroring the trusted-CA-bundle pattern. When absent the gateway falls back to
	// platform trust roots (Wave 3 adds a fail-closed reachability check).
	if b.HasVaultCA && v.CAConfigMapName != "" {
		setNestedValue(values, v.CAConfigMapName, "server", "credentialDrivers", "vault", "caConfigMapName")
	}

	tokenVolume := map[string]interface{}{
		"name": "vault-sa-token",
		"projected": map[string]interface{}{
			"sources": []interface{}{
				map[string]interface{}{
					"serviceAccountToken": map[string]interface{}{
						"path":              "token",
						"audience":          v.TokenAudience,
						"expirationSeconds": int64(v.TokenExpirySeconds),
					},
				},
			},
		},
	}
	tokenMount := map[string]interface{}{
		"name":      "vault-sa-token",
		"mountPath": v.TokenDir,
		"readOnly":  true,
	}
	appendNestedSlice(values, []interface{}{tokenVolume}, "server", "extraVolumes")
	appendNestedSlice(values, []interface{}{tokenMount}, "server", "extraVolumeMounts")
}

// appendNestedSlice appends items to the []interface{} at path, creating the path
// if absent and preserving anything already there. server.extraVolumes /
// extraVolumeMounts are a shared extension point (Helm replaces arrays rather than
// merging), so writers must accumulate rather than assign, or the last writer wins
// and silently drops the others.
func appendNestedSlice(m map[string]interface{}, items []interface{}, path ...string) {
	if len(path) == 0 || len(items) == 0 {
		return
	}
	current := m
	for i := 0; i < len(path)-1; i++ {
		next, ok := current[path[i]].(map[string]interface{})
		if !ok {
			next = make(map[string]interface{})
			current[path[i]] = next
		}
		current = next
	}
	key := path[len(path)-1]
	existing, _ := current[key].([]interface{})
	current[key] = append(existing, items...)
}

// AppListenerConfig holds the supervisor application listener settings rendered
// into one gateway's chart values (OSG-APPL-01). The gateway's own CA issues the
// listener certificate into TLSSecretName (OSG-APPL-02), and BaseDomain is the
// public base domain the shared Gateway serves, so every hashed service hostname
// the gateway mints is one label below it.
type AppListenerConfig struct {
	// BaseDomain is the public wildcard base domain the listener advertises, for
	// example apps.example.com. The listener base_url is https://<BaseDomain>; the
	// chart requires it whenever the listener is enabled.
	BaseDomain string
	// Port is the listener port. The platform pins 9443 so the certificate, the
	// ingress NetworkPolicy and the discovery endpoints all agree.
	Port int
	// TLSSecretName is the Secret holding the listener certificate and key. The
	// Kubernetes driver mounts it into the supervisor that owns each sandbox.
	TLSSecretName string
}

// buildAppListenerValues renders the two gatewayConfig sections the supervisor
// application listener needs. They are free-form gatewayConfig keys, so the chart
// needs no change for them; without them the listener stays off, which is the
// chart default and the behaviour every existing gateway keeps.
func (b *ValuesBuilder) buildAppListenerValues(values map[string]interface{}) error {
	app := b.AppListener
	if app == nil {
		return nil
	}
	baseDomain := strings.TrimSpace(app.BaseDomain)
	if baseDomain == "" {
		return fmt.Errorf("app listener requires a base domain")
	}
	if strings.Contains(baseDomain, "://") {
		return fmt.Errorf("app listener base domain %q must be a DNS domain, not a URL", app.BaseDomain)
	}
	if app.Port <= 0 || app.Port > 65535 {
		return fmt.Errorf("app listener port %d is out of range", app.Port)
	}
	if strings.TrimSpace(app.TLSSecretName) == "" {
		return fmt.Errorf("app listener requires a TLS secret name")
	}

	setNestedValue(values, true, "gatewayConfig", "openshell.supervisor.app_listener", "enabled")
	setNestedValue(values, app.Port, "gatewayConfig", "openshell.supervisor.app_listener", "port")
	setNestedValue(values, "https://"+baseDomain, "gatewayConfig", "openshell.supervisor.app_listener", "base_url")
	setNestedValue(values, app.TLSSecretName, "gatewayConfig", "openshell.drivers.kubernetes.sandbox_runtime.app_listener", "tls_secret_name")
	return nil
}

// buildIngressValues builds ingress-related Helm chart values.
func (b *ValuesBuilder) buildIngressValues(values map[string]interface{}) error {
	// Kubernetes Gateway API mode. The reconciler creates the GRPCRoute,
	// BackendTLSPolicy, and backend-ca ConfigMap after the helm release is
	// installed, so the chart's own grpcRoute and backendTLSPolicy templates stay
	// disabled (defaults from buildCoreValues). Operator clients use mTLS directly;
	// OpenShell also accepts bearer-only OIDC through ingress.
	setNestedValue(values, b.Gateway.WorkspaceMode == "operator", "server", "tls", "enableMtls")
	return nil
}

// buildOpenShiftValues builds OpenShift-specific Helm chart values.
func (b *ValuesBuilder) buildOpenShiftValues(values map[string]interface{}) {
	// Let SCC assign fsGroup and runAsUser
	setNestedValue(values, nil, "podSecurityContext", "fsGroup")
	setNestedValue(values, nil, "securityContext", "runAsUser")
}

// parsedImage holds a container image reference split into the parts the chart
// consumes under <image>.image.{registry,repository,tag,digest}.
type parsedImage struct {
	registry   string
	repository string
	tag        string
	digest     string
}

// parseImageRef parses a container image reference into its registry,
// repository, optional tag and optional digest, preserving a configured digest
// (OSG-HELM-05). It uses the canonical distribution/reference parser so registry
// ports (registry.example:5000/repo) and tag-plus-digest references are handled
// correctly. The registry is the reference domain; when the reference carries no
// domain the registry is empty and the chart applies global.image.registry. A
// malformed reference is returned as an error so the caller reports a validation
// error instead of silently dropping or replacing parts of the reference.
func parseImageRef(image string) (parsedImage, error) {
	ref, err := reference.Parse(strings.TrimSpace(image))
	if err != nil {
		return parsedImage{}, fmt.Errorf("invalid image reference %q: %w", image, err)
	}
	named, ok := ref.(reference.Named)
	if !ok {
		return parsedImage{}, fmt.Errorf("invalid image reference %q: missing repository name", image)
	}

	parsed := parsedImage{
		registry:   reference.Domain(named),
		repository: reference.Path(named),
	}
	if tagged, ok := ref.(reference.Tagged); ok {
		parsed.tag = tagged.Tag()
	}
	if digested, ok := ref.(reference.Digested); ok {
		parsed.digest = digested.Digest().String()
	}
	return parsed, nil
}

// setImageValues parses an image reference and writes its parts under the given
// value path prefix (for example "gateway", "image"). A configured digest is
// preserved so the chart renders the exact pinned content; the chart image
// helpers give image.digest priority over image.tag (see the openshell.image
// helper in charts/openshell/templates/_helpers.tpl), so the rendered reference
// uses the digest when both a tag and a digest are present. A digest-only
// reference sets only the digest and never falls back to a tag or "latest"; a
// reference with neither a tag nor a digest defaults to the "latest" tag.
// A malformed reference is returned as an error (OSG-HELM-05).
func setImageValues(values map[string]interface{}, image string, prefix ...string) error {
	parsed, err := parseImageRef(image)
	if err != nil {
		return err
	}

	path := func(leaf string) []string {
		p := make([]string, 0, len(prefix)+1)
		p = append(p, prefix...)
		return append(p, leaf)
	}

	setNestedValue(values, parsed.registry, path("registry")...)
	setNestedValue(values, parsed.repository, path("repository")...)
	if parsed.digest != "" {
		setNestedValue(values, parsed.digest, path("digest")...)
	}
	switch {
	case parsed.tag != "":
		setNestedValue(values, parsed.tag, path("tag")...)
	case parsed.digest == "":
		// Neither tag nor digest: default to "latest" (Docker semantics) rather
		// than letting the chart fall back to its app version.
		setNestedValue(values, "latest", path("tag")...)
	}
	return nil
}

// setNestedValue sets a value in a nested map structure.
// It creates intermediate maps as needed.
func setNestedValue(m map[string]interface{}, value interface{}, path ...string) {
	if len(path) == 0 {
		return
	}

	current := m
	for i := 0; i < len(path)-1; i++ {
		key := path[i]
		next, ok := current[key].(map[string]interface{})
		if !ok {
			next = make(map[string]interface{})
			current[key] = next
		}
		current = next
	}

	current[path[len(path)-1]] = value
}

// gatewayServiceRouting is the rendered enable_gateway_service_routing value.
func (b *ValuesBuilder) gatewayServiceRouting() bool {
	if b.Gateway.WorkspaceMode != managedWorkspaceModeValue {
		return true
	}
	return b.Gateway.GatewayServiceRouting != nil && *b.Gateway.GatewayServiceRouting
}

// The per-gateway database CA: written into the tenant namespace by the database
// reconciler and mounted into the gateway pod, where the tenant uri's
// sslrootcert points at it.
const (
	// DatabaseURISecretName is the Secret holding the verify-full uri. It is
	// separate from the legacy credentials Secret so a pod's URI and CA mount
	// change together in one Deployment update (see gateway.ReconcileGatewayDatabase).
	DatabaseURISecretName   = "openshell-gateway-db-uri"
	DatabaseCAConfigMapName = "openshell-gateway-db-ca"
	DatabaseCAKey           = "ca.pem"
	DatabaseCAMountDir      = "/etc/openshell-db-ca"
	DatabaseCAPath          = DatabaseCAMountDir + "/" + DatabaseCAKey
)
