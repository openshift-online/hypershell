package gateway

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/openshift-online/hypershell/components/control-plane/internal/exposure"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	corev1 "k8s.io/api/core/v1"
)

// ImageDefaults resolves the default container images for gateway deployments.
// TODO: Replace StaticImageDefaults with a database-backed implementation that
// reads from a versions table + gatewayVersion join table, so defaults can be
// updated dynamically without downtime and vary by region/group/fleet.
type ImageDefaults interface {
	DefaultGatewayImage() string
	DefaultSupervisorImage() string
	DefaultSandboxRuntimeImage() string
	DefaultConsoleImage() string
	DefaultOAuth2ProxyImage() string
}

// ConsoleImageEnv names the environment variable that sets the OpenShell
// dashboard image (the per-gateway console). There is no built-in default:
// the deploy manifests set it, and `make sync-openshell-version` stamps it from
// OPENSHELL_CONSOLE_IMAGE and OPENSHELL_CONSOLE_DIGEST in OPENSHELL_VERSION.
const ConsoleImageEnv = "HYPERSHELL_CONSOLE_IMAGE"

// ValidateConsoleImage reports an error when the console image is not
// configured. The control plane calls it at startup so a missing value stops
// the process, instead of every console reconcile failing with a warning.
func ValidateConsoleImage() error {
	if (StaticImageDefaults{}).DefaultConsoleImage() == "" {
		return fmt.Errorf("%s is not set; set it to the OpenShell dashboard image pinned by digest", ConsoleImageEnv)
	}
	return nil
}

// defaultOAuth2ProxyImage is the oauth2-proxy sidecar image. Overridable via
// HYPERSHELL_OAUTH2_PROXY_IMAGE.
const defaultOAuth2ProxyImage = "quay.io/oauth2-proxy/oauth2-proxy:v7.7.1"

type StaticImageDefaults struct{}

// DefaultGatewayImage resolves the gateway server (and certgen) image used when
// a Gateway resource does not specify one. Must be set via GATEWAY_IMAGE environment
// variable; reconciliation will fail if not provided.
func (StaticImageDefaults) DefaultGatewayImage() string {
	return os.Getenv("GATEWAY_IMAGE")
}

// DefaultSupervisorImage resolves the supervisor sidecar image used when a
// Gateway resource does not specify one. Must be set via GATEWAY_SUPERVISOR_IMAGE environment
// variable; reconciliation will fail if not provided.
func (StaticImageDefaults) DefaultSupervisorImage() string {
	return os.Getenv("GATEWAY_SUPERVISOR_IMAGE")
}

// DefaultSandboxRuntimeImage resolves the trusted workload-side sandbox runtime
// image. The supervisor and the sandbox runtime speak a versioned boundary
// protocol, so they must come from the same OpenShell build. Set via
// GATEWAY_SANDBOX_RUNTIME_IMAGE; when unset the chart default applies, which
// resolves to a moving upstream tag and can skew from the pinned supervisor.
func (StaticImageDefaults) DefaultSandboxRuntimeImage() string {
	return os.Getenv("GATEWAY_SANDBOX_RUNTIME_IMAGE")
}

// DefaultConsoleImage resolves the OpenShell dashboard image from
// HYPERSHELL_CONSOLE_IMAGE. It returns an empty string when the variable is
// unset; console reconciliation then fails (see ValidateConsoleImage).
func (StaticImageDefaults) DefaultConsoleImage() string {
	return os.Getenv(ConsoleImageEnv)
}

func (StaticImageDefaults) DefaultOAuth2ProxyImage() string {
	if v := os.Getenv("HYPERSHELL_OAUTH2_PROXY_IMAGE"); v != "" {
		return v
	}
	return defaultOAuth2ProxyImage
}

type NamespaceConfig struct {
	Name    string        `yaml:"name"`
	Gateway GatewayConfig `yaml:"gateway"`
}

type GatewayConfig struct {
	AppDomain           string
	DiscoveryName       string
	Image               string                  `yaml:"image"`
	SupervisorImage     string                  `yaml:"supervisorImage"`
	SandboxRuntimeImage string                  `yaml:"sandboxRuntimeImage"`
	ServerDnsNames      []string                `yaml:"serverDnsNames"`
	ExternalDns         string                  `yaml:"externalDns"`
	OIDC                OIDCConfig              `yaml:"oidc"`
	Route               RouteConfig             `yaml:"route"`
	CredentialDriver    *CredentialDriverConfig `yaml:"credentialDriver"`
	// WorkspaceMode selects how the OpenShell Kubernetes driver maps workspaces
	// to namespaces (shared/managed/operator). Empty means unset: the Helm
	// chart default (shared) applies, which is how legacy gateways with a NULL
	// stored mode keep their behavior (openshell-gateway.spec.md, "Gateway
	// Workspace Mode").
	WorkspaceMode string `yaml:"workspaceMode"`
}

// CredentialDriverConfig selects the provider-credential backend. Vault is
// convention-addressed and is a BLACK BOX to users: there are deliberately NO
// per-gateway Vault coordinate overrides (address/role/mount/auth), so a gateway can
// never point itself at a different Vault, assume a different Vault identity, or choose
// another tenant's mount. Non-standard topologies are handled by control-plane
// deployment config (GATEWAY_VAULT_* env), not per-gateway API fields. See
// openshell-gateway-credentials.spec.md (HYPERSHELL-369).
type CredentialDriverConfig struct {
	Type              string                   `yaml:"type" json:"type"`
	KubernetesSecrets *KubernetesSecretsConfig `yaml:"kubernetes_secrets,omitempty" json:"kubernetes_secrets,omitempty"`
}

// Vault credential-driver conventions (HYPERSHELL-369). A gateway resolved to the
// vault driver uses these fixed coordinates unless overridden per-gateway
// (credential_driver.vault.*) or by control-plane deployment config. They match
// the per-cluster Vault stood up by hypershell-gitops
// (specs/openshell-gateway-vault.spec.md) and must stay in sync with it - the role
// name and auth mount are shared literals a mismatch would break authentication on.
const (
	VaultDefaultAddress = "https://openshell-gateway-vault.openshell-vault.svc:8200"
	// VaultTenantMountPrefix is the parent path under which each gateway gets its OWN
	// KV v2 secrets engine, at VaultTenantMountPrefix+<tenant-namespace> (HYPERSHELL-369).
	// The former single shared `secret` mount is replaced by these per-tenant mounts, so a
	// handle leaked from one tenant's namespace is useless against another's mount.
	VaultTenantMountPrefix = "openshell-gw/"
	VaultDefaultKVVersion  = "2"
	VaultDefaultAuthMethod = "kubernetes"
	VaultDefaultRole       = "openshell-gateway"
	// VaultProvisionerRole is the Kubernetes-auth role the control plane logs in as to
	// create and delete per-tenant mounts. Its policy grants sys/mounts/openshell-gw/* and
	// nothing else - no secret read, no policy or role write - so the control plane can
	// neither read a provider secret nor rewrite the isolation boundary. It authenticates
	// with a vault-audience token minted for the controller's OWN ServiceAccount. See
	// openshell-gateway-credentials.spec.md (Provider Credential Isolation).
	VaultProvisionerRole             = "openshell-gateway-provisioner"
	VaultDefaultKubernetesAuthMount  = "kubernetes"
	VaultServiceAccountTokenPath     = "/var/run/secrets/vault/token"
	VaultServiceAccountTokenDir      = "/var/run/secrets/vault"
	VaultServiceAccountTokenAudience = "vault"
	VaultServiceAccountTokenExpiry   = 3600
	VaultDefaultTimeoutSecs          = 30
	// VaultCATargetConfigMapName is the ConfigMap the control plane mirrors the
	// Vault serving CA into, in each gateway's tenant namespace, wired to the
	// chart's credentialDrivers.vault.caConfigMapName.
	VaultCATargetConfigMapName = "openshell-gateway-vault-ca"
	// VaultCADefaultSourceNamespace / VaultCADefaultSourceSecret locate the Vault
	// serving-CA source on the same cluster (overridable via GATEWAY_VAULT_CA_SECRET
	// as "namespace/name").
	VaultCADefaultSourceNamespace = "openshell-vault"
	VaultCADefaultSourceSecret    = "openshell-gateway-vault-tls"
	VaultCAKey                    = "ca.crt"
)

// VaultAddressDefault returns the Vault address convention, overridable by the
// GATEWAY_VAULT_ADDRESS control-plane environment variable.
func VaultAddressDefault() string {
	if v := os.Getenv("GATEWAY_VAULT_ADDRESS"); v != "" {
		return v
	}
	return VaultDefaultAddress
}

// VaultRoleDefault returns the shared Vault role convention, overridable by the
// GATEWAY_VAULT_ROLE control-plane environment variable.
func VaultRoleDefault() string {
	if v := os.Getenv("GATEWAY_VAULT_ROLE"); v != "" {
		return v
	}
	return VaultDefaultRole
}

// VaultMountForNamespace returns the per-tenant KV mount path for a gateway namespace
// (HYPERSHELL-369): openshell-gw/<namespace>. The OpenShell runtime appends its fixed
// data/openshell/provider-credentials/<hash> suffix under this mount.
func VaultMountForNamespace(namespace string) string {
	return VaultTenantMountPrefix + namespace
}

// VaultProvisionerServiceAccountDefault is the control plane's own ServiceAccount, whose
// vault-audience token the control plane mints to log in as the provisioner identity.
const VaultProvisionerServiceAccountDefault = "hypershell-controller"

// VaultProvisionerServiceAccount returns the control plane's own ServiceAccount name
// (used to mint the provisioner login token), overridable by the
// GATEWAY_VAULT_PROVISIONER_SA control-plane environment variable.
func VaultProvisionerServiceAccount() string {
	if v := os.Getenv("GATEWAY_VAULT_PROVISIONER_SA"); v != "" {
		return v
	}
	return VaultProvisionerServiceAccountDefault
}

// VaultCASource returns the namespace and name of the Vault serving-CA source
// Secret, overridable via GATEWAY_VAULT_CA_SECRET ("namespace/name").
func VaultCASource() (namespace, name string) {
	if v := os.Getenv("GATEWAY_VAULT_CA_SECRET"); v != "" {
		if i := strings.IndexByte(v, '/'); i > 0 && i < len(v)-1 {
			return v[:i], v[i+1:]
		}
	}
	return VaultCADefaultSourceNamespace, VaultCADefaultSourceSecret
}

type KubernetesSecretsConfig struct {
	Namespace string `yaml:"namespace,omitempty" json:"namespace,omitempty"`
}

type RouteConfig struct {
	Host string `yaml:"host" json:"host,omitempty"`
	// Certificate opts the gateway in to the dedicated per-gateway certificate
	// provisioning path (route.certificate: {} in the route JSONB): the gateway
	// gets its own wildcard certificate and Gateway API route instead of riding
	// the shared spoke-level wildcard. Provision-time only - the API rejects
	// changes after creation. See
	// docs/investigations/per-gateway-certificates.md.
	Certificate *RouteCertificateConfig `yaml:"certificate" json:"certificate,omitempty"`
}

// RouteCertificateConfig is the opt-in marker for the dedicated per-gateway
// certificate path. It intentionally carries no fields: the issuer is cluster
// infrastructure (GATEWAY_EXTERNAL_ISSUER on the controller), never user
// input, and the hostnames are derived, not chosen.
type RouteCertificateConfig struct{}

type OIDCConfig struct {
	Issuer string `yaml:"issuer" json:"issuer,omitempty"`
	// ClientID is client-facing metadata (the per-gateway Keycloak clientId: the
	// gateway ID, or {name}-{id} on gateways provisioned before that) that the
	// console and CLI need for `openshell gateway add`. It is surfaced on the Gateway resource but not written to gateway.toml,
	// since the gateway server validates issuer and audience, not client id.
	ClientID    string `yaml:"client_id" json:"client_id,omitempty"`
	Audience    string `yaml:"audience" json:"audience,omitempty"`
	JwksTTL     int    `yaml:"jwks_ttl" json:"jwks_ttl,omitempty"`
	RolesClaim  string `yaml:"roles_claim" json:"roles_claim,omitempty"`
	AdminRole   string `yaml:"admin_role" json:"admin_role,omitempty"`
	UserRole    string `yaml:"user_role" json:"user_role,omitempty"`
	ScopesClaim string `yaml:"scopes_claim" json:"scopes_claim,omitempty"`
}

// RouteAddressUpdater is called by the gateway reconciler to update the
// route_address field on the API-server Gateway resource.  The implementation
// is provided by the top-level reconciler which owns the gRPC connection.
type RouteAddressUpdater func(ctx context.Context, routeAddress string) error

// KeycloakConfig holds Keycloak Admin REST API connection parameters read
// from the hypershell-keycloak-admin Secret in the control-plane namespace.
type KeycloakConfig struct {
	ServerURL    string
	Realm        string
	ClientID     string
	ClientSecret string
}

type ReconcileOpts struct {
	// IsOpenShift reports whether the configured host platform is OpenShift
	// (HYPERSHELL_CLUSTER_PLATFORM=openshift, CTRL-CORE-16). It comes from
	// deployment configuration, NOT from API discovery, so it stays stable through
	// discovery failures and selects platform-specific pod security and SCC
	// integration (OSG-CORE-14).
	IsOpenShift bool
	// HasCertManager reports whether cert-manager is present, as determined by the
	// shared dependency discovery during reconcile (OSG-TLS-01, CTRL-CORE-18).
	// ReconcileGateway sets it from a fresh discovery evaluation on the
	// provisioning path, where it selects the Helm certManager.enabled value. The
	// delete path does not set or consume it: DeleteLabeledNamespaceResources always
	// enumerates cert-manager GVRs and skips any whose CRD is absent (IsNotFound),
	// so cleanup no longer depends on a captured capability flag (CTRL-CORE-17).
	HasCertManager bool
	// Dependencies is the shared, refreshable dependency-discovery contract
	// (CTRL-CORE-18) used to evaluate feature prerequisites (cert-manager, Gateway
	// API) per reconcile. When nil, ReconcileGateway builds a per-call instance
	// from the clientset's discovery client, so tests and legacy callers keep
	// working.
	Dependencies *DependencyDiscovery
	// Database locates the mounted PostgreSQL admin credentials every gateway
	// database is provisioned with (see database.go).
	Database DatabaseConfig
	// databaseReconciler, when set, replaces the DatabaseReconciler built from
	// Database. It is a test seam for exercising provisioning and deletion
	// without a PostgreSQL server; production wiring leaves it nil.
	databaseReconciler    DatabaseReconciler
	ControlPlaneNamespace string
	Images                ImageDefaults
	// PolicyInterceptor, when set, renders the policy interceptor native sidecar
	// and its gateway.toml registration (OSG-CORE-19). The reconciler validates
	// the registration before any Helm write (GTW-CFG-05).
	PolicyInterceptor *helm.PolicyInterceptorConfig
	// EnsurePolicyBundle, set with PolicyInterceptor, writes the gateway's
	// current policy bundle ConfigMap into its namespace. It runs after the
	// namespace exists and before any Helm write, so a new or rolled sidecar
	// loads its bundle before the gateway starts (PLAT-PGP-12.03). An error
	// fails the reconcile so it retries.
	EnsurePolicyBundle func(ctx context.Context, namespace string) error
	// GatewayID is the API-server resource ID for the gateway being reconciled.
	// Used when updating fields (e.g. routeAddress) back to the API server.
	GatewayID string
	// UpdateRouteAddress is an optional callback that PATCHes the route_address
	// field on the API-server Gateway.  Nil means no update will be attempted.
	UpdateRouteAddress RouteAddressUpdater
	// Keycloak holds the Keycloak Admin REST API configuration. It is required
	// to provision a gateway; it is nil only on delete paths that do not need it.
	Keycloak *KeycloakConfig
	// GatewayName is the user-visible name of the gateway being reconciled.
	GatewayName string
	// GatewayClientID is the gateway's validated Keycloak client ID: the stored
	// identity, or the gateway ID for a gateway whose client is not provisioned yet.
	GatewayClientID string
	// KeycloakClient is a Keycloak Admin REST API client for cleanup operations.
	// Used during gateway deletion to remove the Keycloak OIDC client.
	KeycloakClient KeycloakClientAPI
	// Exposure is the Gateway Exposure port used to resolve the external route
	// address. Nil when no exposure backend is configured (e.g. clusters without
	// the Gateway API), in which case no route address is published.
	Exposure exposure.Port
	// RouteStillDesired, when set, reports whether the Gateway still exists
	// according to its current API-server record (false once it has been deleted).
	// The provisioning path calls it after the potentially long TLS-secret wait,
	// before creating the remaining route- and console-owned resources, so an
	// in-flight pass does not recreate them behind a concurrent deletion. Nil
	// disables the re-check (the pass proceeds).
	RouteStillDesired func(ctx context.Context) (bool, error)
	// ReportProgress is called at provisioning step boundaries to report
	// condition transitions. Nil means no reporting (progress is silently
	// skipped).
	ReportProgress ProgressReporter
	// RecordOrphan, when set, records a durable, operator-visible signal that a
	// gateway-owned resource was left unreclaimed during deletion with no
	// automatic recovery path (e.g. a Keycloak client that could not be deleted
	// because Keycloak was unavailable). It exists so a best-effort cleanup
	// failure is never a silent orphan. Nil disables recording (the failure is
	// only logged, matching legacy behavior). Implementations must not include
	// secrets in any argument.
	RecordOrphan OrphanRecorder
	// IngressBaseDomain is the base domain for auto-derived ingress hostnames (e.g. apps.example.com).
	IngressBaseDomain string
	// GatewayResources overrides the gateway container requests and limits
	// (GATEWAY_RESOURCES). Nil uses helm.DefaultGatewayResources.
	GatewayResources *corev1.ResourceRequirements
	// SandboxRuntimeClass is the Kubernetes RuntimeClass name applied to every
	// sandbox pod provisioned by this gateway (GATEWAY_SANDBOX_RUNTIME_CLASS).
	// Empty string uses the cluster default (runc). Set to "kata" or "kata-remote"
	// to run sandboxes inside lightweight VMs for hardware-enforced isolation.
	SandboxRuntimeClass string
	// WorkspaceStorageClass is the StorageClass of every new sandbox workspace
	// claim (GATEWAY_WORKSPACE_STORAGE_CLASS, OSG-CORE-22). Empty uses the
	// cluster default StorageClass.
	WorkspaceStorageClass string
	// AllowedPodLabels is the deployment-wide set of Pod label keys, or
	// `<prefix>/*` patterns, a gateway client may set on its sandbox Pods
	// (GATEWAY_ALLOWED_POD_LABELS, OSG-CORE-21). It applies to every workspace mode.
	// Empty allows none, the OpenShell driver default.
	AllowedPodLabels []string
	// OperatorNamespaceLabelKey is the administrator-approved label KEY used to
	// scope an operator-mode gateway to its own tenant namespaces, via the selector
	// <key>=<gateway-namespace> (GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY, OSG-OPWS-02).
	// Empty fails an operator gateway closed at reconcile (OSG-OPWS-04).
	OperatorWorkspace         *helm.OperatorWorkspaceConfig
	OperatorNamespaceLabelKey string
	// OperatorSandboxRuntimeClass is the administrator-approved sandbox RuntimeClass
	// applied to operator-mode gateways ONLY (GATEWAY_OPERATOR_SANDBOX_RUNTIME_CLASS,
	// OSG-OPWS-03). Empty fails an operator gateway closed at reconcile, and a named
	// class absent on the cluster also fails closed (OSG-OPWS-04).
	OperatorSandboxRuntimeClass string
	// MutationAdmissionLimitPerCaller is the fleet-wide durable mutation
	// admission cap (GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER, OSG-CORE-20).
	// Zero leaves OpenShell's default.
	MutationAdmissionLimitPerCaller uint32
	// EnableSandboxUpdates is the fleet-wide OpenShell stopped-sandbox updates
	// switch (GATEWAY_ENABLE_SANDBOX_UPDATES, OSG-CORE-23). Nil leaves
	// OpenShell's default (off).
	EnableSandboxUpdates *bool
	// AppListener enables the supervisor application listener for this gateway
	// (OSG-APPL-01): it carries the chart values, the wildcard base domain the
	// listener advertises and the Secret its certificate is issued into. Nil
	// leaves the listener off (the chart default) and removes any listener
	// resources a previous pass created.
	AppListener *helm.AppListenerConfig
}

// OrphanRecorder records a durable, operator-visible signal that a gateway-owned
// resource was left behind during deletion with no automatic recovery path.
// resourceKind and resourceName identify the leaked resource; reason explains
// why it was not reclaimed. Implementations must be best-effort and must never
// carry secrets.
type OrphanRecorder func(ctx context.Context, resourceKind, resourceName, reason string)

// KeycloakClientAPI is the subset of keycloak.Client needed by the gateway package.
type KeycloakClientAPI interface {
	DeleteGatewayServiceAccountClients(ctx context.Context, gatewayID string) error
	DeleteGatewayClient(ctx context.Context, gatewayName string) error
	DeleteConsoleClient(ctx context.Context, consoleClientID string) error
}
