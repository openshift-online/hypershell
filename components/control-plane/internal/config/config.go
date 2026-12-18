package config

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	corev1 "k8s.io/api/core/v1"
)

// DefaultGatewayDatabaseAdminDir is where the controller Deployment mounts the
// PostgreSQL admin credentials Secret used to provision gateway databases. One
// file per Secret key: host, port, user, password, sslrootcert, and optionally
// dbname and sslmode. See specs/platform/openshell-gateway-database.spec.md.
const DefaultGatewayDatabaseAdminDir = "/etc/hypershell/gateway-database"

// DefaultGatewayReconcileWorkers is the fallback size of the gateway reconcile
// worker pool when GATEWAY_RECONCILE_WORKERS is unset or invalid. It matches the
// control plane's historical hardcoded pool size, so an unset variable preserves
// today's cross-gateway provisioning concurrency. See
// specs/platform/gateway-reconcile-concurrency.spec.md.
const DefaultGatewayReconcileWorkers = 4

// Cluster platform values (CTRL-CORE-16). The host platform is explicit
// deployment configuration, not something inferred from Kubernetes API
// discovery: a discovery failure in an unrelated API must never change how the
// control plane treats its host cluster. The configured platform selects
// platform-specific pod security and SCC integration (OSG-CORE-14); feature
// dependency availability (cert-manager, Gateway API) is handled separately by
// the shared, refreshable dependency discovery (CTRL-CORE-18, CTRL-CORE-19).
const (
	// ClusterPlatformOpenShift selects OpenShift pod security and SCC integration.
	ClusterPlatformOpenShift = "openshift"
	// ClusterPlatformKubernetes selects the gateway chart's configured Kubernetes
	// pod security context (Kind/local and other vanilla Kubernetes clusters).
	ClusterPlatformKubernetes = "kubernetes"
)

// CI token-exchange authorization modes (PLAT-CITR-08). These string values match
// keycloak.TokenExchangeMode; the string is converted at the reconciler boundary so
// the config package stays free of a keycloak dependency.
const (
	// CITokenExchangeModeFGAPv1 is fine-grained authorization v1 (the live fleet
	// mode and the default).
	CITokenExchangeModeFGAPv1 = "fgap-v1"
	// CITokenExchangeModeV2Attribute is external-to-internal token-exchange v2.
	CITokenExchangeModeV2Attribute = "v2-attribute"
)

// DefaultSelfCheckInterval is the documented fallback cadence of the on-cluster
// managed-cluster self-healthcheck loop when HYPERSHELL_SELF_CHECK_INTERVAL is
// unset, zero, or invalid (PLAT-HLTH-04).
const DefaultSelfCheckInterval = 2 * time.Minute

type Config struct {
	GRPCServerAddr string
	APIServerURL   string
	Namespace      string

	// ManagedClusterName is the human-readable name this control plane
	// registers under (e.g. hyp0-mc1, or local-kind in the Kind overlay), unique
	// per control plane. It is REQUIRED: every control plane is a registered
	// spoke, and its cluster_id is resolved at startup by calling
	// POST /managed_clusters/registration with this name. There is no
	// unregistered (unfiltered) mode, and a cluster id is never read from
	// configuration. Sourced from HYPERSHELL_MANAGED_CLUSTER_NAME.
	// See specs/platform/control-plane.spec.md ("Mandatory Cluster Identity").
	ManagedClusterName         string
	ManagedClusterCapabilities []string

	// ClusterPlatform is the host platform type this control plane runs on,
	// sourced from the REQUIRED HYPERSHELL_CLUSTER_PLATFORM deployment setting.
	// Accepted values are ClusterPlatformOpenShift and ClusterPlatformKubernetes;
	// there is no default and no auto-detection fallback. The platform selects
	// platform-specific gateway pod security and SCC integration (OSG-CORE-14);
	// feature dependency availability is determined separately by discovery
	// (CTRL-CORE-18, CTRL-CORE-19). An unset or invalid value fails startup.
	// See specs/platform/control-plane.spec.md (CTRL-CORE-16).
	ClusterPlatform string

	// SelfCheckInterval is the cadence of the on-cluster managed-cluster
	// self-healthcheck loop (specs/platform/managed-cluster-self-healthcheck.spec.md,
	// PLAT-HLTH-04). It is deployment configuration, not a hard-coded constant:
	// changing the cadence is a configuration change, not a code change. Sourced
	// from HYPERSHELL_SELF_CHECK_INTERVAL; a zero, unset, or invalid value falls
	// back to DefaultSelfCheckInterval.
	SelfCheckInterval time.Duration

	// OIDC client credentials used both for registration and as per-RPC bearer
	// credentials on every gRPC call (including the watch streams). All three
	// are REQUIRED. OIDCTokenEndpoint optionally overrides the token endpoint
	// discovered from the issuer.
	OIDCIssuer        string
	OIDCClientID      string
	OIDCClientSecret  string
	OIDCTokenEndpoint string

	// ServiceAccountProvisionerAddress is the in-cluster bind address for the
	// internal service-account provisioner gRPC server. A NetworkPolicy restricts
	// the port to the API server pod, so the channel is plaintext (no mTLS).
	ServiceAccountProvisionerAddress string

	// NamespaceGCEnabled toggles the periodic garbage collection of orphaned
	// gateway namespaces (HYPERSHELL-78).
	NamespaceGCEnabled bool
	// NamespaceGCInterval is the cadence of the orphan sweep.
	NamespaceGCInterval time.Duration
	// NamespaceGCGracePeriod is how long a namespace must remain orphaned before
	// it is reaped.
	NamespaceGCGracePeriod time.Duration

	// DirectoryRefreshInterval is the cadence of the Keycloak realm directory
	// projection refresh (GTW-ACC-09). Bounded staleness equals this interval.
	DirectoryRefreshInterval time.Duration

	// GatewayReconcileWorkers bounds how many distinct gateways the control
	// plane provisions concurrently: the size of the gateway reconcile queue
	// worker pool. Work for a single gateway is always serialized; this only
	// caps cross-gateway parallelism, so raising it lets a larger create burst
	// provision at once instead of queueing, while the pool stays a bounded
	// throttle. Resolved from GATEWAY_RECONCILE_WORKERS by Load, always >= 1.
	// See specs/platform/gateway-reconcile-concurrency.spec.md.
	GatewayReconcileWorkers int

	// GRPCKeepaliveTime is how long the gRPC client connection may stay idle
	// before it sends an HTTP/2 keepalive ping to the API server, so a wedged or
	// half-open connection surfaces as a transport error the watchers retry rather
	// than an indefinite silent block. Sourced from HYPERSHELL_GRPC_KEEPALIVE_TIME.
	//
	// The default is 5m to match the API server's keepalive enforcement policy.
	// The server (the rh-trex-ai framework gRPC server) sets no explicit
	// EnforcementPolicy, so it uses the gRPC default MinTime of 5m: a client that
	// pings more often than that on an idle connection is struck and, after a few
	// strikes, the server sends GOAWAY (ENHANCE_YOUR_CALM, too_many_pings) and
	// closes the shared connection -- dropping every watch stream. The ping
	// interval therefore SHALL NOT be shorter than the server's MinTime. The idle
	// watchdog (WatchIdleTimeout), not this keepalive, is the backstop for a stream
	// that stays open but goes silent, so a coarse keepalive is sufficient here.
	// See specs/platform/control-plane.spec.md ("Watch Stream Liveness").
	GRPCKeepaliveTime time.Duration
	// GRPCKeepaliveTimeout is how long the client waits for a keepalive ping ack
	// before it treats the connection as dead. Sourced from
	// HYPERSHELL_GRPC_KEEPALIVE_TIMEOUT.
	GRPCKeepaliveTimeout time.Duration

	// WatchIdleTimeout bounds how long a watch stream may deliver neither an event
	// nor an error before the watcher cancels the attempt and reconnects (re-running
	// its seed/resync). It is the stream-layer backstop for a stream that stays open
	// but goes silent, which gRPC keepalive alone cannot detect because the shared
	// connection is still live. It must be long enough that an ordinarily quiet
	// stream (e.g. a RoleBinding stream with no membership changes) is not torn down
	// needlessly. Sourced from HYPERSHELL_WATCH_IDLE_TIMEOUT; a non-positive value
	// disables the watchdog. See specs/platform/control-plane.spec.md
	// ("Watch Stream Liveness").
	WatchIdleTimeout time.Duration

	// RoleBindingResyncInterval is how often, while the RoleBinding watch stream is
	// connected, the control plane re-lists its cluster's role bindings and
	// reconciles them, so an owner grant is recovered even when a create event is
	// missed or the stream goes silent. The reconciler also seeds on every
	// (re)connect. Sourced from HYPERSHELL_ROLE_BINDING_RESYNC_INTERVAL; a
	// non-positive value disables the periodic resync (the per-connect seed still
	// runs). See specs/platform/control-plane.spec.md ("Role Binding Resync").
	RoleBindingResyncInterval time.Duration

	// CITrustResyncInterval is how often, while the CITrust watch stream is
	// connected, the control plane re-lists every CITrust and reconciles each, so a
	// trust that predates the reconciler (or whose create event was missed) has its
	// Keycloak artifacts realized even when no live event ever arrives. The
	// reconciler also seeds on every (re)connect. CITrust is a platform-scoped
	// resource, so the list is unfiltered; the per-trust reconcile still skips a
	// trust whose gateway belongs to another cluster. Sourced from
	// HYPERSHELL_CI_TRUST_RESYNC_INTERVAL; a non-positive value disables the
	// periodic resync (the per-connect seed still runs). See
	// specs/platform/control-plane.spec.md ("CI Trust Resync").
	CITrustResyncInterval time.Duration

	// CIProviderResyncInterval is how often, while the CIProvider watch stream is
	// connected, the control plane re-lists every CIProvider and reconciles each, so a
	// provider that predates the reconciler (or whose create event was missed on the
	// almost-always-idle stream) has its Keycloak IdP adopted and its status.idp_alias
	// written back even when no live event ever arrives. The reconciler also seeds on
	// every (re)connect. CIProvider is a platform-scoped resource, so the list is
	// unfiltered. Sourced from HYPERSHELL_CI_PROVIDER_RESYNC_INTERVAL; a non-positive
	// value disables the periodic resync (the per-connect seed still runs). See
	// specs/platform/control-plane.spec.md ("CI Provider Resync", CTRL-CORE-21).
	CIProviderResyncInterval time.Duration

	// Platform gateway policy (PLAT-PGP-08, PLAT-PGP-20, CTRL-CORE-22).
	//
	// The fleet-wide sandbox resource defaults are not controller
	// configuration: the api-server owns them and distributes them through
	// PlatformPolicySettings (PLAT-PGP-08).
	//
	// PolicyEnabled turns the policy interceptor sidecar and bundle reconcile on
	// (HYPERSHELL_POLICY_ENABLED, default true).
	PolicyEnabled bool
	// PolicyCanaryEnabled publishes the built-in e2e-enforcement-canary policy
	// (HYPERSHELL_POLICY_CANARY_ENABLED, default true). When false the short-mode
	// e2e policy check reports skipped (PLAT-PGP-20.02).
	PolicyCanaryEnabled bool
	// PolicyResyncInterval is the periodic full policy bundle reconcile
	// (HYPERSHELL_POLICY_RESYNC_INTERVAL, default 30s).
	PolicyResyncInterval time.Duration
	// PolicyEventsBindAddress is where the in-cluster ReportPolicyEvents gRPC
	// endpoint listens (HYPERSHELL_POLICY_EVENTS_BIND_ADDRESS, default 0.0.0.0:9444).
	PolicyEventsBindAddress string
	// PolicyEventsAddress is the address sidecars dial
	// (HYPERSHELL_POLICY_EVENTS_ADDRESS, default
	// hypershell-controller.<namespace>.svc.cluster.local:9444).
	PolicyEventsAddress string
	// PolicyConsoleURL is the web console base URL used to build the gateway
	// Policies tab link in denial text (HYPERSHELL_POLICY_CONSOLE_URL, optional).
	PolicyConsoleURL string

	// ReleaseBundle is the release bundle identity this controller build belongs
	// to (HYPERSHELL_BUNDLE, optional). It is written to each gateway's
	// deployed_bundle after a successful provisioning pass; when empty the
	// controller's own image reference is written instead (PLAT-DATA-34).
	ReleaseBundle string

	// Helm chart configuration
	HelmChartPath string

	// GatewayDatabaseAdminDir is the directory holding the mounted PostgreSQL
	// admin credentials for gateway database provisioning. Sourced from
	// GATEWAY_DATABASE_ADMIN_DIR; the controller refuses to start unless it holds
	// a complete, verify-full credential set (see gateway.ValidateAdminCredentialsDir).
	GatewayDatabaseAdminDir string

	// GatewayResources overrides the gateway container requests and limits
	// passed to the Helm chart. Parsed from GATEWAY_RESOURCES (JSON
	// ResourceRequirements); nil when unset, so the chart values use
	// helm.DefaultGatewayResources. See specs/platform/openshell-gateway.spec.md.
	GatewayResources *corev1.ResourceRequirements

	// SandboxRuntimeClass is the Kubernetes RuntimeClass applied to every sandbox
	// pod created by any gateway on this cluster. Sourced from
	// GATEWAY_SANDBOX_RUNTIME_CLASS; empty string uses the cluster default (runc).
	// Set to "kata" or "kata-remote" for hardware-enforced VM isolation.
	SandboxRuntimeClass string
	// WorkspaceStorageClass is the Kubernetes StorageClass of every new sandbox
	// workspace PersistentVolumeClaim, in every workspace mode (OSG-CORE-22).
	// Sourced from GATEWAY_WORKSPACE_STORAGE_CLASS; empty omits
	// server.workspaceStorageClass so new claims bind through the cluster's
	// default StorageClass. A set value must be a DNS-1123 subdomain, or the
	// controller fails to start.
	WorkspaceStorageClass string
	// AllowedPodLabels is the deployment-wide set of Pod label keys, or
	// `<prefix>/*` patterns, gateway clients may set on their sandbox Pods.
	// Sourced from GATEWAY_ALLOWED_POD_LABELS; empty allows none, which is the
	// OpenShell driver default. It applies to every workspace mode, so an
	// integration that labels its own sandbox Pods works on a `managed` gateway
	// too (OSG-CORE-21). An invalid pattern fails controller startup.
	AllowedPodLabels  []string
	OperatorWorkspace *helm.OperatorWorkspaceConfig

	// OperatorNamespaceLabelKey is the administrator-approved label KEY the
	// external operator sets on an operator-mode gateway's tenant namespaces. The
	// control plane scopes each operator gateway to its own tenant namespaces with
	// the selector <key>=<gateway-namespace> (OSG-OPWS-02); it is control-plane
	// configuration, never caller input. Sourced from
	// GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY; empty disables operator provisioning
	// (an operator gateway then fails closed, OSG-OPWS-04).
	OperatorNamespaceLabelKey string

	// OperatorSandboxRuntimeClass is the administrator-approved sandbox
	// RuntimeClass applied ONLY to operator-mode gateways (OSG-OPWS-03); ordinary
	// gateways keep SandboxRuntimeClass. Sourced from
	// GATEWAY_OPERATOR_SANDBOX_RUNTIME_CLASS; empty disables operator provisioning
	// (an operator gateway then fails closed, OSG-OPWS-04).
	OperatorSandboxRuntimeClass string

	// MutationAdmissionLimitPerCaller is the durable mutation admission cap
	// rendered into every gateway's [openshell.gateway] config. Sourced from
	// GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER; unset uses
	// helm.DefaultMutationAdmissionLimitPerCaller (50000, OSG-CORE-20).
	MutationAdmissionLimitPerCaller uint32

	// EnableSandboxUpdates turns on OpenShell's stopped-sandbox updates
	// (SandboxUpdates/UpdateSandbox) in every gateway's [openshell.gateway]
	// config. Sourced from GATEWAY_ENABLE_SANDBOX_UPDATES; unset uses
	// helm.DefaultEnableSandboxUpdates (true, OSG-CORE-23).
	EnableSandboxUpdates bool

	// CITrustEnabled toggles the CI trust reconciler that realizes CIProvider
	// and CITrust resources as Keycloak IdPs, claim mappers, and token-exchange
	// permissions. OFF by default: the reconciler requires a Keycloak admin
	// client provisioned and accessible. Sourced from
	// HYPERSHELL_CI_TRUST_ENABLED.
	CITrustEnabled bool

	// CITokenExchangeMode selects how the CI trust reconciler authorizes the
	// token-exchange grant (PLAT-CITR-08): "fgap-v1" attaches two fine-grained
	// authorization v1 grants scoped to the federation requester client
	// (PLAT-CITR-11), while "v2-attribute" sets the external-to-internal v2
	// attribute on the gateway client. The choice is deployment configuration, not
	// code, so moving the fleet between modes needs no code change. Sourced from
	// HYPERSHELL_CI_TOKEN_EXCHANGE_MODE; defaults to fgap-v1, the live fleet mode.
	CITokenExchangeMode string

	// PublicAPIURL is the public base URL of the HyperShell API server (for
	// example https://api.hyp0.infra.hypershell.app). The CI trust reconciler
	// writes the CI token broker URL on it into a CITrust's
	// status.exchange_endpoint and workflow_hint (PLAT-CITR-06). Optional: when
	// unset, the reconciler writes the broker path /api/hypershell/v1/ci/token
	// without a host. Sourced from HYPERSHELL_PUBLIC_API_URL; an http or https URL
	// without a query or fragment.
	PublicAPIURL string

	// CIWorkspaceProvisioningEnabled toggles gateway-side realization of a CITrust
	// (PLAT-CITR-15): ensuring the derived workspace exists on the gateway and
	// admitting the trust's matched identities as members over the gateway's
	// OpenShell provisioning API. OFF by default so it rolls out by configuration;
	// requires CITrustEnabled. Sourced from HYPERSHELL_CI_WORKSPACE_PROVISIONING_ENABLED.
	CIWorkspaceProvisioningEnabled bool

	// GatewayInsecureTLS skips TLS verification when the control plane dials a
	// gateway's OpenShell gRPC endpoint, which is served under the self-signed
	// openshell CA. Defaults to true (the gateway endpoint is not publicly trusted).
	// Sourced from HYPERSHELL_GATEWAY_INSECURE.
	GatewayInsecureTLS bool

	// DiscoveryEnabled gates the OpenShell service-discovery sync loop that reads
	// the routes supervisors advertise and reconciles them into ingress objects
	// (specs/platform/openshell-service-discovery-client.spec.md). OFF by default:
	// no gateway is dialed for discovery and existing gateway behaviour is
	// unchanged until an operator enables it. Discovery authenticates with a
	// per-gateway client certificate (openshellclient.DialWithClientCertificate),
	// provisioned by the gateway reconciler rather than by controller-level
	// configuration, so there is no credential path to set here. Sourced from
	// HYPERSHELL_DISCOVERY_ENABLED.
	DiscoveryEnabled bool

	// RepositoryImportEnabled toggles the declarative `.hypershell` import
	// reconciler (the RepositoryReconciler). It is OFF by default: the reconciler
	// reads repository subtrees over the GitHub API with the platform GitHub App
	// credential, which must be provisioned (GitHubTokenFile) before the loop can
	// do anything useful, so an unconfigured control plane stays inert rather than
	// erroring every tick. Sourced from HYPERSHELL_REPOSITORY_IMPORT_ENABLED. See
	// specs/platform/control-plane.spec.md ("Declarative `.hypershell` Import
	// Reconciliation").
	RepositoryImportEnabled bool
	// RepositoryImportInterval is the cadence of the SLOW periodic drift re-check
	// that catches upstream changes producing no Repository event. Real-time import
	// is driven by the Repository watch stream, so this is deliberately slow
	// (hourly by default) and, with the conditional head-revision fetch, costs one
	// lightweight GitHub request per Repository per tick when nothing changed.
	// Sourced from HYPERSHELL_REPOSITORY_IMPORT_INTERVAL. See
	// specs/platform/control-plane.spec.md ("Declarative `.hypershell` Import
	// Reconciliation").
	RepositoryImportInterval time.Duration
	// GitHubAPIBase overrides the GitHub REST API base URL (for GitHub Enterprise
	// or a test server). Sourced from HYPERSHELL_GITHUB_API_BASE; empty uses the
	// public https://api.github.com.
	GitHubAPIBase string
	// GitHubTokenFile is the path to the mounted platform GitHub App credential
	// (an installation access token delivered as a file, for example by External
	// Secrets). It is the DEFAULT transport the import uses to read a repository
	// subtree; a per-Repository secret_source_id credential takes precedence when
	// set. Sourced from HYPERSHELL_GITHUB_TOKEN_FILE.
	GitHubTokenFile string

	// PlatformServiceAccountNamespace is the hub namespace of the account
	// ServiceAccounts of imported PlatformServiceAccounts. Empty disables the
	// per-account identity reconciler and its leader election. Sourced from
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE
	// (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-29).
	PlatformServiceAccountNamespace string
	// PlatformServiceAccountResyncInterval is the full-pass interval of the
	// per-account identity reconciler, from 1m to 1h inclusive. Sourced from
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL.
	PlatformServiceAccountResyncInterval time.Duration
	// PlatformServiceAccountAPIServerUser is the Kubernetes user of the API
	// server, the token minter whose rights in the account namespace the
	// namespace self-check verifies (#1294 Decision 24 amendment). Sourced from
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER; the default is
	// system:serviceaccount:<HYPERSHELL_NAMESPACE>:hypershell-api-server.
	PlatformServiceAccountAPIServerUser string
	// PlatformServiceAccountAccessTokenLifespanSeconds is the
	// access.token.lifespan of the Keycloak client of every imported account,
	// from 1 to 180 seconds inclusive. Sourced from
	// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS; the
	// default is 175, which keeps a token whose iat and exp cross a second
	// boundary within the 180-second CI token broker cap (PLAT-CITR-24).
	PlatformServiceAccountAccessTokenLifespanSeconds int
}

// DefaultAPIServerServiceAccountName is the API server ServiceAccount of the
// base manifests (deploy/base/applications/api-server.yaml).
const DefaultAPIServerServiceAccountName = "hypershell-api-server"

// DefaultPlatformServiceAccountResyncInterval is the default full-pass interval
// of the per-account identity reconciler (PLAT-PSA-29).
const DefaultPlatformServiceAccountResyncInterval = 10 * time.Minute

// PlatformServiceAccountAccessTokenLifespanSetting names the access token
// lifespan of the client of every imported account (PLAT-PSA-29).
const PlatformServiceAccountAccessTokenLifespanSetting = "HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS"

// DefaultPlatformServiceAccountAccessTokenLifespanSeconds and
// MaxPlatformServiceAccountAccessTokenLifespanSeconds are the default and the
// largest accepted value of PlatformServiceAccountAccessTokenLifespanSetting.
// The maximum is the CI token broker cap (PLAT-CITR-24).
const (
	DefaultPlatformServiceAccountAccessTokenLifespanSeconds = serviceaccountkeycloak.DefaultImportedAccessTokenLifespanSeconds
	MaxPlatformServiceAccountAccessTokenLifespanSeconds     = serviceaccountkeycloak.MaxImportedAccessTokenLifespanSeconds
)

func Load() (*Config, error) {
	cfg := &Config{
		GRPCServerAddr:                   getEnv("HYPERSHELL_GRPC_SERVER_ADDR", "localhost:9000"),
		APIServerURL:                     getEnv("HYPERSHELL_API_SERVER_URL", "http://localhost:8000"),
		Namespace:                        getEnv("HYPERSHELL_NAMESPACE", "hypershell"),
		ManagedClusterName:               getEnv("HYPERSHELL_MANAGED_CLUSTER_NAME", ""),
		ManagedClusterCapabilities:       parseCapabilities(getEnv("HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES", "")),
		ClusterPlatform:                  strings.ToLower(strings.TrimSpace(getEnv("HYPERSHELL_CLUSTER_PLATFORM", ""))),
		SelfCheckInterval:                getEnvDuration("HYPERSHELL_SELF_CHECK_INTERVAL", DefaultSelfCheckInterval),
		OIDCIssuer:                       getEnv("OIDC_ISSUER", ""),
		OIDCClientID:                     getEnv("OIDC_CLIENT_ID", ""),
		OIDCClientSecret:                 getEnv("OIDC_CLIENT_SECRET", ""),
		OIDCTokenEndpoint:                getEnv("OIDC_TOKEN_ENDPOINT", ""),
		ServiceAccountProvisionerAddress: getEnv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS", ""),

		NamespaceGCEnabled:     getEnvBool("GATEWAY_NAMESPACE_GC_ENABLED", true),
		NamespaceGCInterval:    getEnvDuration("GATEWAY_NAMESPACE_GC_INTERVAL", 5*time.Minute),
		NamespaceGCGracePeriod: getEnvDuration("GATEWAY_NAMESPACE_GC_GRACE_PERIOD", 10*time.Minute),

		DirectoryRefreshInterval: getEnvDuration("GATEWAY_DIRECTORY_REFRESH_INTERVAL", 5*time.Minute),

		GatewayReconcileWorkers: getEnvInt("GATEWAY_RECONCILE_WORKERS", DefaultGatewayReconcileWorkers, 1),

		GRPCKeepaliveTime:    getEnvDuration("HYPERSHELL_GRPC_KEEPALIVE_TIME", 5*time.Minute),
		GRPCKeepaliveTimeout: getEnvDuration("HYPERSHELL_GRPC_KEEPALIVE_TIMEOUT", 10*time.Second),

		WatchIdleTimeout:          getEnvDuration("HYPERSHELL_WATCH_IDLE_TIMEOUT", 10*time.Minute),
		RoleBindingResyncInterval: getEnvDuration("HYPERSHELL_ROLE_BINDING_RESYNC_INTERVAL", 5*time.Minute),
		CITrustResyncInterval:     getEnvDuration("HYPERSHELL_CI_TRUST_RESYNC_INTERVAL", 5*time.Minute),
		CIProviderResyncInterval:  getEnvDuration("HYPERSHELL_CI_PROVIDER_RESYNC_INTERVAL", 5*time.Minute),

		HelmChartPath: getEnv("HELM_CHART_PATH", "/charts/openshell.tgz"),

		PolicyEnabled:           getEnvBool("HYPERSHELL_POLICY_ENABLED", true),
		PolicyCanaryEnabled:     getEnvBool("HYPERSHELL_POLICY_CANARY_ENABLED", true),
		PolicyResyncInterval:    getEnvDuration("HYPERSHELL_POLICY_RESYNC_INTERVAL", 30*time.Second),
		PolicyEventsBindAddress: getEnv("HYPERSHELL_POLICY_EVENTS_BIND_ADDRESS", "0.0.0.0:9444"),
		PolicyEventsAddress:     getEnv("HYPERSHELL_POLICY_EVENTS_ADDRESS", ""),
		PolicyConsoleURL:        strings.TrimRight(getEnv("HYPERSHELL_POLICY_CONSOLE_URL", ""), "/"),
		ReleaseBundle:           strings.TrimSpace(getEnv("HYPERSHELL_BUNDLE", "")),

		GatewayDatabaseAdminDir: getEnv("GATEWAY_DATABASE_ADMIN_DIR", DefaultGatewayDatabaseAdminDir),
		SandboxRuntimeClass:     getEnv("GATEWAY_SANDBOX_RUNTIME_CLASS", ""),

		OperatorNamespaceLabelKey:   getEnv("GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY", ""),
		OperatorSandboxRuntimeClass: getEnv("GATEWAY_OPERATOR_SANDBOX_RUNTIME_CLASS", ""),

		CITrustEnabled:                 getEnvBool("HYPERSHELL_CI_TRUST_ENABLED", false),
		CITokenExchangeMode:            getEnv("HYPERSHELL_CI_TOKEN_EXCHANGE_MODE", CITokenExchangeModeFGAPv1),
		PublicAPIURL:                   strings.TrimRight(strings.TrimSpace(os.Getenv(PublicAPIURLSetting)), "/"),
		CIWorkspaceProvisioningEnabled: getEnvBool("HYPERSHELL_CI_WORKSPACE_PROVISIONING_ENABLED", false),
		GatewayInsecureTLS:             getEnvBool("HYPERSHELL_GATEWAY_INSECURE", true),
		DiscoveryEnabled:               getEnvBool("HYPERSHELL_DISCOVERY_ENABLED", false),
		RepositoryImportEnabled:        getEnvBool("HYPERSHELL_REPOSITORY_IMPORT_ENABLED", false),
		RepositoryImportInterval:       getEnvDuration("HYPERSHELL_REPOSITORY_IMPORT_INTERVAL", time.Hour),
		GitHubAPIBase:                  strings.TrimSpace(os.Getenv(GitHubAPIBaseSetting)),
		GitHubTokenFile:                strings.TrimSpace(os.Getenv(GitHubTokenFileSetting)),
	}

	if cfg.GRPCServerAddr == "" {
		return nil, fmt.Errorf("HYPERSHELL_GRPC_SERVER_ADDR is required")
	}

	if cfg.PolicyEventsAddress == "" {
		cfg.PolicyEventsAddress = fmt.Sprintf("hypershell-controller.%s.svc.cluster.local:9444", cfg.Namespace)
	}

	// Every control plane is a registered spoke: without a cluster name and OIDC
	// client credentials it cannot register, so it cannot scope its watches, and
	// it must not start at all. Check in a fixed order so the error always names
	// the first missing variable.
	required := []struct{ name, value string }{
		{"HYPERSHELL_MANAGED_CLUSTER_NAME", cfg.ManagedClusterName},
		{"HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES", strings.Join(cfg.ManagedClusterCapabilities, ",")},
		{"OIDC_ISSUER", cfg.OIDCIssuer},
		{"OIDC_CLIENT_ID", cfg.OIDCClientID},
		{"OIDC_CLIENT_SECRET", cfg.OIDCClientSecret},
	}
	for _, r := range required {
		if strings.TrimSpace(r.value) == "" {
			return nil, fmt.Errorf("%s is required: every control plane registers with the hub as a managed cluster (specs/platform/control-plane.spec.md, Mandatory Cluster Identity)", r.name)
		}
	}
	// A zero or negative self-check cadence falls back to the documented default
	// (PLAT-HLTH-04). getEnvDuration already handles unset and unparseable values;
	// this additionally rejects an explicit non-positive duration.
	if cfg.SelfCheckInterval <= 0 {
		cfg.SelfCheckInterval = DefaultSelfCheckInterval
	}

	// An invalid GATEWAY_RESOURCES fails startup rather than falling back to the
	// defaults like the other tunables: silently ignoring an operator's sizing
	// could leave gateways under-provisioned and OOMKilled with no signal.
	if v := os.Getenv("GATEWAY_RESOURCES"); v != "" {
		rr, err := helm.ParseGatewayResources(v)
		if err != nil {
			return nil, fmt.Errorf("invalid GATEWAY_RESOURCES: %w", err)
		}
		cfg.GatewayResources = &rr
	}

	// An invalid GATEWAY_ALLOWED_POD_LABELS fails startup rather than silently
	// dropping a label an integration depends on: an unrendered label surfaces
	// later as SANDBOX_POD_LABELS_NOT_PERMITTED on every sandbox create. Unset (or
	// blank) allows no client-settable Pod labels, the driver default.
	if v := os.Getenv("GATEWAY_ALLOWED_POD_LABELS"); v != "" {
		allowedPodLabels, err := helm.ParseAllowedPodLabels(v)
		if err != nil {
			return nil, fmt.Errorf("invalid GATEWAY_ALLOWED_POD_LABELS: %w", err)
		}
		cfg.AllowedPodLabels = allowedPodLabels
	}

	// An invalid GATEWAY_WORKSPACE_STORAGE_CLASS fails startup rather than
	// falling back to the cluster default: a silently ignored class would leave
	// sandboxes on the binding mode the administrator chose to replace
	// (OSG-CORE-22.03). Unset (or blank) keeps the cluster default StorageClass.
	workspaceStorageClass, err := ParseWorkspaceStorageClass(os.Getenv(WorkspaceStorageClassSetting))
	if err != nil {
		return nil, err
	}
	cfg.WorkspaceStorageClass = workspaceStorageClass

	// An invalid admission limit fails startup like GATEWAY_RESOURCES: a value
	// the gateway rejects, or one silently dropped, leaves callers blocked with
	// RESOURCE_EXHAUSTED and no signal (OSG-CORE-20.03).
	limit, err := helm.ParseMutationAdmissionLimitPerCaller(os.Getenv("GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER"))
	if err != nil {
		return nil, fmt.Errorf("invalid GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER: %w", err)
	}
	cfg.MutationAdmissionLimitPerCaller = limit

	// A value that is not a boolean fails startup rather than silently turning
	// sandbox updates off (OSG-CORE-23.03).
	sandboxUpdates, err := helm.ParseEnableSandboxUpdates(os.Getenv("GATEWAY_ENABLE_SANDBOX_UPDATES"))
	if err != nil {
		return nil, fmt.Errorf("invalid GATEWAY_ENABLE_SANDBOX_UPDATES: %w", err)
	}
	cfg.EnableSandboxUpdates = sandboxUpdates

	if v := os.Getenv("GATEWAY_OPERATOR_WORKSPACE"); v != "" {
		workspace, err := helm.ParseOperatorWorkspace(v)
		if err != nil {
			return nil, fmt.Errorf("invalid GATEWAY_OPERATOR_WORKSPACE: %w", err)
		}
		if cfg.OperatorNamespaceLabelKey != "" && cfg.OperatorNamespaceLabelKey != workspace.NamespaceLabelKey {
			return nil, fmt.Errorf("GATEWAY_OPERATOR_NAMESPACE_LABEL_KEY must match GATEWAY_OPERATOR_WORKSPACE.namespaceLabelKey")
		}
		cfg.OperatorNamespaceLabelKey = workspace.NamespaceLabelKey
		cfg.OperatorWorkspace = workspace
	}

	// The CI token-exchange authorization mode is config-driven (PLAT-CITR-08); an
	// unknown value is a deployment error, not something to silently fall back on,
	// because it decides which Keycloak authorization artifacts the reconciler
	// realizes.
	switch cfg.CITokenExchangeMode {
	case CITokenExchangeModeFGAPv1, CITokenExchangeModeV2Attribute:
	default:
		return nil, fmt.Errorf("invalid HYPERSHELL_CI_TOKEN_EXCHANGE_MODE %q: want %q or %q",
			cfg.CITokenExchangeMode, CITokenExchangeModeFGAPv1, CITokenExchangeModeV2Attribute)
	}

	// The public API URL names the CI token broker in CITrust status
	// (PLAT-CITR-06). A malformed value is a deployment error: the reconciler
	// would publish an endpoint no CI run can reach.
	if cfg.PublicAPIURL != "" {
		u, err := url.Parse(cfg.PublicAPIURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("invalid %s %q: want an http or https URL without a query or fragment", PublicAPIURLSetting, cfg.PublicAPIURL)
		}
	}

	// The host platform is REQUIRED deployment configuration with no default and
	// no auto-detection fallback (CTRL-CORE-16). It is validated here, separately
	// from API dependency availability, so a cluster is never guessed from
	// discovery and a discovery failure cannot change the platform type. An unset
	// or invalid value fails startup non-zero, naming the setting and its accepted
	// values (CTRL-CORE-16.03, CTRL-CORE-16.04).
	switch cfg.ClusterPlatform {
	case ClusterPlatformOpenShift, ClusterPlatformKubernetes:
	case "":
		return nil, fmt.Errorf("HYPERSHELL_CLUSTER_PLATFORM is required: set it to %q or %q (specs/platform/control-plane.spec.md, CTRL-CORE-16)",
			ClusterPlatformOpenShift, ClusterPlatformKubernetes)
	default:
		return nil, fmt.Errorf("invalid HYPERSHELL_CLUSTER_PLATFORM %q: accepted values are %q and %q (specs/platform/control-plane.spec.md, CTRL-CORE-16)",
			cfg.ClusterPlatform, ClusterPlatformOpenShift, ClusterPlatformKubernetes)
	}

	if err := loadPlatformServiceAccountIdentity(cfg); err != nil {
		return nil, err
	}

	if err := validateGitHubAPIBase(cfg.GitHubAPIBase); err != nil {
		return nil, err
	}

	return cfg, nil
}

// WorkspaceStorageClassSetting names the optional sandbox workspace
// StorageClass setting (OSG-CORE-22).
const WorkspaceStorageClassSetting = "GATEWAY_WORKSPACE_STORAGE_CLASS"

// ParseWorkspaceStorageClass validates a GATEWAY_WORKSPACE_STORAGE_CLASS value.
// A blank value is unset and returns "". A set value SHALL be a Kubernetes
// StorageClass name, a DNS-1123 subdomain; otherwise the error names the
// setting so the controller fails to start (OSG-CORE-22.03). Whether the class
// exists on the cluster is not checked here.
func ParseWorkspaceStorageClass(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if problems := validation.IsDNS1123Subdomain(value); len(problems) > 0 {
		return "", fmt.Errorf("invalid %s %q: want a Kubernetes StorageClass name (a DNS-1123 subdomain): %s",
			WorkspaceStorageClassSetting, value, strings.Join(problems, "; "))
	}
	return value, nil
}

// PublicAPIURLSetting names the optional public API server URL that the CI
// trust reconciler uses for the CI token broker URL (PLAT-CITR-06).
const PublicAPIURLSetting = "HYPERSHELL_PUBLIC_API_URL"

// The forge settings of control-plane.spec.md CTRL-CORE-06 ("Forge settings").
// Each one is optional, and an empty value counts as unset.
const (
	GitHubAPIBaseSetting   = "HYPERSHELL_GITHUB_API_BASE"
	GitHubTokenFileSetting = "HYPERSHELL_GITHUB_TOKEN_FILE"
	// DefaultGitHubAPIBase is the forge API base used when GitHubAPIBaseSetting
	// is unset.
	DefaultGitHubAPIBase = "https://api.github.com"
)

// validateGitHubAPIBase checks a set HYPERSHELL_GITHUB_API_BASE: it SHALL be an
// absolute https or http URL, or the control plane stops at start with an error
// that names the setting (CTRL-CORE-06.23). An empty value is unset and valid.
func validateGitHubAPIBase(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("invalid %s %q: want an absolute https or http URL, for example %q",
			GitHubAPIBaseSetting, raw, DefaultGitHubAPIBase)
	}
	return nil
}

// LogUnsetForgeSettings logs one line for each unset forge setting, naming the
// setting and the behavior the control plane uses instead (CTRL-CORE-06,
// "Forge settings"; CTRL-CORE-06.23).
func (c *Config) LogUnsetForgeSettings(ctx context.Context) {
	if c.GitHubAPIBase == "" {
		slog.InfoContext(ctx, "Forge setting unset, reading the forge at the default API base",
			"setting", GitHubAPIBaseSetting,
			"default", DefaultGitHubAPIBase)
	}
	if c.GitHubTokenFile == "" {
		slog.InfoContext(ctx, "Forge setting unset, reading the forge anonymously or with the secret_source_id credential of a Repository",
			"setting", GitHubTokenFileSetting)
	}
}

// loadPlatformServiceAccountIdentity reads and validates the settings of the
// per-account identity reconciler (PLAT-PSA-29). A value that breaks its rule
// fails startup and names the setting.
func loadPlatformServiceAccountIdentity(cfg *Config) error {
	cfg.PlatformServiceAccountNamespace = strings.TrimSpace(os.Getenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE"))
	if ns := cfg.PlatformServiceAccountNamespace; ns != "" {
		if problems := validation.IsDNS1123Label(ns); len(problems) > 0 {
			return fmt.Errorf("invalid HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE %q: must be a DNS-1123 label: %s",
				ns, strings.Join(problems, "; "))
		}
		if strings.TrimSpace(cfg.ServiceAccountProvisionerAddress) == "" {
			return fmt.Errorf("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE is set but HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_BIND_ADDRESS is not: only the control plane that serves the provisioner holds the Keycloak administrator credential (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-29)")
		}
	}
	cfg.PlatformServiceAccountResyncInterval = DefaultPlatformServiceAccountResyncInterval
	if raw := strings.TrimSpace(os.Getenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL")); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return fmt.Errorf("invalid HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL %q: %w", raw, err)
		}
		if parsed < time.Minute || parsed > time.Hour {
			return fmt.Errorf("invalid HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_RESYNC_INTERVAL %q: must be from 1m to 1h inclusive", raw)
		}
		cfg.PlatformServiceAccountResyncInterval = parsed
	}
	cfg.PlatformServiceAccountAPIServerUser = "system:serviceaccount:" + cfg.Namespace + ":" + DefaultAPIServerServiceAccountName
	if raw := strings.TrimSpace(os.Getenv("HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER")); raw != "" {
		if err := validateServiceAccountUser(raw); err != nil {
			return fmt.Errorf("invalid HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_API_SERVER_USER %q: %w", raw, err)
		}
		cfg.PlatformServiceAccountAPIServerUser = raw
	}
	lifespan, err := parseAccessTokenLifespan(os.Getenv(PlatformServiceAccountAccessTokenLifespanSetting))
	if err != nil {
		return err
	}
	cfg.PlatformServiceAccountAccessTokenLifespanSeconds = lifespan
	return nil
}

// parseAccessTokenLifespan reads
// HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_ACCESS_TOKEN_LIFESPAN_SECONDS: an empty
// value is the default, any other value is a decimal integer number of seconds
// from 1 to 180 inclusive, with no sign and no unit.
func parseAccessTokenLifespan(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultPlatformServiceAccountAccessTokenLifespanSeconds, nil
	}
	invalid := fmt.Errorf("invalid %s %q: must be a whole number of seconds from 1 to %d inclusive, with no unit",
		PlatformServiceAccountAccessTokenLifespanSetting, raw, MaxPlatformServiceAccountAccessTokenLifespanSeconds)
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, invalid
		}
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 1 || seconds > MaxPlatformServiceAccountAccessTokenLifespanSeconds {
		return 0, invalid
	}
	return seconds, nil
}

// validateServiceAccountUser requires system:serviceaccount:<namespace>:<name>,
// with a DNS-1123 label namespace and a DNS-1123 subdomain name.
func validateServiceAccountUser(user string) error {
	parts := strings.Split(user, ":")
	if len(parts) != 4 || parts[0] != "system" || parts[1] != "serviceaccount" {
		return fmt.Errorf("must be system:serviceaccount:<namespace>:<name>")
	}
	if problems := validation.IsDNS1123Label(parts[2]); len(problems) > 0 {
		return fmt.Errorf("namespace must be a DNS-1123 label: %s", strings.Join(problems, "; "))
	}
	if problems := validation.IsDNS1123Subdomain(parts[3]); len(problems) > 0 {
		return fmt.Errorf("name must be a DNS-1123 subdomain: %s", strings.Join(problems, "; "))
	}
	return nil
}

// parseCapabilities converts the comma-separated deployment setting into the
// complete ordered set sent on every registration call. Empty entries and
// duplicates are ignored so harmless whitespace or repetition in a manifest
// cannot produce invalid placement metadata.
func parseCapabilities(value string) []string {
	seen := make(map[string]struct{})
	capabilities := make([]string, 0)
	for _, raw := range strings.Split(value, ",") {
		capability := strings.TrimSpace(raw)
		if capability == "" {
			continue
		}
		if _, exists := seen[capability]; exists {
			continue
		}
		seen[capability] = struct{}{}
		capabilities = append(capabilities, capability)
	}
	return capabilities
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		slog.Warn("Invalid bool environment variable, using default", "name", key, "value", v, "default", fallback, "error", err)
		return fallback
	}
	return parsed
}

// getEnvInt reads an integer environment variable. It falls back to fallback
// when the variable is unset, is not a valid integer, or is below min. min is
// the smallest accepted value (for a worker pool, 1, so the resolved count never
// disables reconciliation). Invalid or out-of-range input logs a warning and
// uses the default rather than failing startup, matching getEnvBool and
// getEnvDuration; a mistuned throttle should not take the control plane down.
func getEnvInt(key string, fallback, min int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		slog.Warn("Invalid int environment variable, using default", "name", key, "value", v, "default", fallback, "error", err)
		return fallback
	}
	if parsed < min {
		slog.Warn("Environment variable is below the minimum, using default", "name", key, "value", parsed, "minimum", min, "default", fallback)
		return fallback
	}
	return parsed
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(v)
	if err != nil {
		slog.Warn("Invalid duration environment variable, using default", "name", key, "value", v, "default", fallback, "error", err)
		return fallback
	}
	return parsed
}
