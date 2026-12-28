package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"

	provisionerpb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/secretstore"
	"github.com/openshift-online/hypershell/components/control-plane/internal/apps"
	"github.com/openshift-online/hypershell/components/control-plane/internal/auth"
	"github.com/openshift-online/hypershell/components/control-plane/internal/config"
	"github.com/openshift-online/hypershell/components/control-plane/internal/defaultworkspace"
	"github.com/openshift-online/hypershell/components/control-plane/internal/directory"
	"github.com/openshift-online/hypershell/components/control-plane/internal/exposure"
	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
	"github.com/openshift-online/hypershell/components/control-plane/internal/grpctransport"
	"github.com/openshift-online/hypershell/components/control-plane/internal/helm"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/logging"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"github.com/openshift-online/hypershell/components/control-plane/internal/policyevents"
	"github.com/openshift-online/hypershell/components/control-plane/internal/prober"
	"github.com/openshift-online/hypershell/components/control-plane/internal/psaidentity"
	"github.com/openshift-online/hypershell/components/control-plane/internal/reconciler"
	"github.com/openshift-online/hypershell/components/control-plane/internal/registration"
	"github.com/openshift-online/hypershell/components/control-plane/internal/selfcheck"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountprovisioner"
	"github.com/openshift-online/hypershell/components/control-plane/internal/supervisor"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"github.com/openshift-online/hypershell/components/control-plane/pkg/version"

	gatewayclient "sigs.k8s.io/gateway-api/pkg/client/clientset/versioned"
)

// registerWithBackoff calls regClient.Register with exponential backoff until it
// succeeds. 403 and 409 responses are non-retryable: a 403 means the control
// plane lacks the managed-cluster-registrar Keycloak role, and a 409 means its
// name is held by a record it does not own (or its subject is registered under
// another name) and an operator must resolve it. Both return a fatal error
// immediately. See specs/platform/managed-cluster-registration.spec.md
// ("Fail-Closed Startup").
func registerWithBackoff(ctx context.Context, regClient registrar, initialBackoff time.Duration) (string, error) {
	backoff := initialBackoff
	const maxBackoff = 60 * time.Second
	for {
		clusterID, err := regClient.Register(ctx)
		if err == nil {
			return clusterID, nil
		}

		if errors.Is(err, registration.ErrForbidden) {
			return "", fmt.Errorf("managed-cluster-registrar role not assigned in Keycloak; assign the role and restart: %w", err)
		}
		if errors.Is(err, registration.ErrConflict) {
			return "", fmt.Errorf("managed cluster name cannot be registered by this control plane; an operator must remove the conflicting ManagedCluster record (and re-point its gateways) or change HYPERSHELL_MANAGED_CLUSTER_NAME: %w", err)
		}

		slog.WarnContext(ctx, "Managed-cluster registration failed, retrying", "backoff", backoff, "error", err)
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("registration cancelled: %w", ctx.Err())
		case <-time.After(backoff):
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

// registrar is the registration call registerWithBackoff drives; a seam for tests.
type registrar interface {
	Register(ctx context.Context) (string, error)
}

func helmBinaryPath() string {
	if v := os.Getenv("HELM_BINARY"); v != "" {
		return v
	}
	return "/usr/local/bin/helm"
}

// buildInfo returns the binary's provenance as slog attributes for the
// startup log: the ldflags-stamped version and build time (OBS-SLI-09), the Go
// toolchain, target platform, and the VCS revision and build time recorded by the
// Go linker. The stamped version/build_time are authoritative in hermetic Konflux
// builds where debug.ReadBuildInfo VCS settings are stripped; the ReadBuildInfo
// fields are kept for local `go build` provenance. It helps correlate a running
// controller with the exact commit and image it was built from. Values are
// best-effort; when metadata is absent they report "unknown".
func buildInfo() []any {
	revision, vcsTime := "unknown", "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.time":
				vcsTime = setting.Value
			}
		}
	}
	return []any{
		"version", version.Version,
		"build_time", version.BuildTime,
		"revision", revision,
		"vcs_time", vcsTime,
		"go_version", runtime.Version(),
		"platform", runtime.GOOS + "/" + runtime.GOARCH,
	}
}

// installLogging makes the control-plane logger the slog default before
// anything else logs (OBS-CPL-11). An unknown level or format falls back to
// info and text, with a warning, so a typo never stops the controller.
func installLogging() {
	level, levelErr := logging.ParseLevel(os.Getenv("HYPERSHELL_LOG_LEVEL"))
	format, formatErr := logging.ParseFormat(os.Getenv("HYPERSHELL_LOG_FORMAT"))
	logging.Install(os.Stderr, level, format)
	if levelErr != nil {
		slog.Warn("Ignoring HYPERSHELL_LOG_LEVEL", "error", levelErr)
	}
	if formatErr != nil {
		slog.Warn("Ignoring HYPERSHELL_LOG_FORMAT", "error", formatErr)
	}
}

// fatal logs msg at error level and exits, replacing log.Fatalf.
func fatal(msg string, args ...any) {
	slog.Error(msg, args...)
	os.Exit(1)
}

// runProbe runs the control-plane image in its probe mode (OBS-PRB-10): it starts
// only the outside prober (OBS-PRB-03 to OBS-PRB-05) and its metrics endpoint
// (OBS-PRB-07). It authenticates with the keyless prober identity (OBS-PRB-06)
// and never starts the reconciler, the gRPC watch streams, gateway database
// provisioning, or Helm-based gateway management.
func runProbe() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	slog.InfoContext(ctx, "hypershell-controller starting in probe mode", buildInfo()...)
	if err := prober.Run(ctx); err != nil {
		fatal("Prober failed", "error", err)
	}
	slog.InfoContext(ctx, "hypershell-controller probe mode stopped")
}

func main() {
	if runAppsVerifier() {
		return
	}
	if runAppsInventory() {
		return
	}
	installLogging()

	// Subcommand dispatch (OBS-PRB-10): `hypershell-controller probe` runs ONLY
	// the outside prober - the probe loops and the metrics endpoint - and returns
	// without loading or validating any reconciler-only configuration. A
	// misconfiguration of the reconciler's preconditions (for example the gateway
	// database admin credentials) therefore cannot block the probe mode from
	// starting (OBS-PRB-10.02). With no subcommand the process runs the controller
	// (the reconciler) exactly as before.
	if len(os.Args) > 1 && os.Args[1] == "probe" {
		runProbe()
		return
	}

	if len(os.Args) == 2 && os.Args[1] == "apps-list" {
		if err := apps.ListLocalServices(os.Stdout); err != nil {
			fatal("Listing services", "error", err)
		}
		return
	}
	if len(os.Args) == 5 && os.Args[1] == "apps-access" {
		if err := apps.SetLocalAccess(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fatal("Changing local application access", "error", err)
		}
		return
	}
	// Run just the ingress loop for isolated integration testing.
	if len(os.Args) == 3 && os.Args[1] == "apps" {
		ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer cancel()
		rc, err := rest.InClusterConfig()
		if err != nil {
			fatal("Loading cluster configuration", "error", err)
		}
		kube, err := kubernetes.NewForConfig(rc)
		if err != nil {
			fatal("Creating Kubernetes client", "error", err)
		}
		if err := apps.Run(ctx, kube, os.Args[2], nil, nil, "", nil); err != nil {
			fatal("Running apps reconciler", "error", err)
		}
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fatal("Failed to load config", "error", err)
	}

	// Gateway database provisioning is a hard startup precondition: the admin
	// credentials Secret must be mounted and well-formed (verify-full, PEM CA)
	// before any reconcile loop starts, so a misconfigured controller fails here
	// with a clear message instead of failing every gateway later. The server is
	// not contacted at startup; reachability is checked per reconcile with retries.
	if err := gateway.ValidateAdminCredentialsDir(cfg.GatewayDatabaseAdminDir); err != nil {
		fatal("Invalid gateway database admin credentials", "path", cfg.GatewayDatabaseAdminDir, "error", err)
	}
	databaseConfig := gateway.DatabaseConfig{AdminCredentialsDir: cfg.GatewayDatabaseAdminDir}

	// The console image has no built-in default. Fail here with a clear message
	// instead of logging a console warning for every gateway later.
	if err := gateway.ValidateConsoleImage(); err != nil {
		fatal("Invalid console image", "error", err)
	}

	grpcTransport := grpctransport.Classify(cfg.GRPCServerAddr)
	slog.Info("hypershell-controller starting", buildInfo()...)
	slog.Info("Controller settings",
		"grpc_addr", cfg.GRPCServerAddr,
		"grpc_transport", grpcTransport,
		"api_url", cfg.APIServerURL,
		"namespace", cfg.Namespace,
		"managed_cluster", cfg.ManagedClusterName,
	)

	// Verify helm binary is available
	helmBin := helmBinaryPath()
	if err := helm.VerifyHelmAvailable(context.Background(), helmBin); err != nil {
		fatal("Helm binary verification failed", "error", err)
	}

	// Verify Helm chart is available
	if err := helm.VerifyChartPath(cfg.HelmChartPath); err != nil {
		fatal("Helm chart verification failed", "error", err)
	}
	slog.Info("Helm chart verified", "chart", cfg.HelmChartPath)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	otelShutdown, otelErr := cpotel.Init(ctx, cfg.Namespace)
	if otelErr != nil {
		slog.WarnContext(ctx, "OpenTelemetry initialization failed, continuing without telemetry", "error", otelErr)
	}
	defer cpotel.Shutdown(otelShutdown)
	unregisterIdentityInfo, identityErr := cpotel.RegisterClusterIdentityInfo(
		cfg.ManagedClusterName,
		cfg.ManagedClusterCapabilities,
		gateway.StaticImageDefaults{}.DefaultGatewayImage(),
	)
	if identityErr != nil {
		slog.WarnContext(ctx, "Cluster identity info metrics unavailable", "error", identityErr)
	} else {
		defer func() { _ = unregisterIdentityInfo() }()
	}

	// Every RPC, including the long-lived watch streams, carries the control
	// plane's OIDC bearer token; the API server does not exempt watch streams
	// from authentication. The transport (plaintext in-cluster, TLS otherwise) is
	// selected from the dial address; a TLS handshake failure surfaces as an
	// ordinary connection error that the watchers retry with backoff.
	tokenProvider := auth.NewTokenProvider(cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret)
	if cfg.OIDCTokenEndpoint != "" {
		tokenProvider.SetTokenEndpoint(cfg.OIDCTokenEndpoint)
		slog.InfoContext(ctx, "Using explicit OIDC token endpoint", "url", cfg.OIDCTokenEndpoint)
	}
	sharedOpts := []grpc.DialOption{
		grpc.WithPerRPCCredentials(auth.NewGRPCCredentials(tokenProvider)),
		// HTTP/2 keepalive on the one shared client connection all watch streams
		// multiplex over. Without it a wedged or half-open connection carrying only
		// idle watch streams never surfaces an error, so a blocked Recv waits
		// forever and the owner Keycloak grant is never reassigned. PermitWithoutStream
		// keeps the probe running even when no RPC is active. See
		// specs/platform/control-plane.spec.md ("Watch Stream Liveness").
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                cfg.GRPCKeepaliveTime,
			Timeout:             cfg.GRPCKeepaliveTimeout,
			PermitWithoutStream: true,
		}),
	}
	sharedOpts = append(sharedOpts, cpotel.GRPCDialOptions()...)
	dialOpts := append([]grpc.DialOption{grpc.WithTransportCredentials(grpctransport.Credentials(cfg.GRPCServerAddr))}, sharedOpts...)

	conn, err := grpc.NewClient(cfg.GRPCServerAddr, dialOpts...)
	if err != nil {
		fatal("Failed to connect to gRPC server", "error", err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			slog.ErrorContext(ctx, "Failed to close gRPC connection", "error", err)
		}
	}()

	k8sConfig, err := rest.InClusterConfig()
	if err != nil {
		slog.WarnContext(ctx, "Not running in-cluster, gateway reconciliation will be limited", "error", err)
	}

	if k8sConfig != nil {
		k8sConfig = cpotel.InstrumentK8sConfig(k8sConfig)
	}

	var clientset *kubernetes.Clientset
	var dynamicClient dynamic.Interface
	var metadataClient metadata.Interface

	if k8sConfig != nil {
		clientset, err = kubernetes.NewForConfig(k8sConfig)
		if err != nil {
			fatal("Failed to create kubernetes clientset", "error", err)
		}

		dynamicClient, err = dynamic.NewForConfig(k8sConfig)
		if err != nil {
			fatal("Failed to create dynamic client", "error", err)
		}

		// The metadata client requests PartialObjectMetadataList, so the
		// registry pull secret check of an account ServiceAccount reads no
		// Secret data (PLAT-PSA-29, Metadata-only Secret check).
		metadataClient, err = metadata.NewForConfig(k8sConfig)
		if err != nil {
			fatal("Failed to create metadata client", "error", err)
		}
	}

	// Label this control-plane namespace so the per-cluster provider Vault's
	// provisioner-role namespace selector admits it (HYPERSHELL-369). Best-effort: if it
	// fails, per-tenant mount provisioning fails closed later with a clear error.
	if clientset != nil {
		if err := gateway.EnsureControlPlaneNamespaceLabel(ctx, clientset, cfg.Namespace); err != nil {
			slog.WarnContext(ctx, "Could not label control-plane namespace, provider-Vault provisioner login may be denied until resolved", "namespace", cfg.Namespace, "error", err)
		}
	}

	// The Gateway Exposure port resolves route addresses and observes route
	// readiness through the Gateway API, the only way a gateway is exposed.
	// Creating the client needs no Gateway API on the cluster: a gateway
	// reconcile on a cluster without it fails with a clear condition instead.
	// See specs/platform/openshell-gateway-routing.spec.md.
	var exposurePort exposure.Port
	if k8sConfig != nil {
		gwClient, gwErr := gatewayclient.NewForConfig(k8sConfig)
		if gwErr != nil {
			fatal("Failed to create gateway-api client", "error", gwErr)
		}
		exposurePort = exposure.NewGatewayAPIExposure(gwClient)
	}

	clusterReconciler := reconciler.NewManagedClusterReconciler()

	// Initialize Helm client for gateway deployments
	helmClient := &helm.ShellClient{
		ChartPath:  cfg.HelmChartPath,
		HelmBinary: helmBin,
	}
	if clientset != nil {
		helmClient.ReleaseSecrets = func(ctx context.Context, namespace, name string) (map[string][]byte, error) {
			secret, err := clientset.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				return nil, fmt.Errorf("get secret %s/%s: %w", namespace, name, err)
			}
			if secret.Labels["owner"] != "helm" || secret.Type != "helm.sh/release.v1" {
				return nil, fmt.Errorf("secret %s/%s is not a Helm release record", namespace, name)
			}
			return secret.Data, nil
		}
	}

	// Keycloak is mandatory wherever this process deploys gateways: wait for a
	// complete admin Secret before anything Keycloak-backed starts. Without a
	// kubernetes client (out-of-cluster) the gateway reconciler is a stub that
	// deploys nothing, so there is no Secret to read and no Keycloak work to do.
	var keycloakConfig *gateway.KeycloakConfig
	if clientset != nil {
		kcCfg, kcErr := loadKeycloakConfig(ctx, clientset.CoreV1().Secrets(cfg.Namespace), cfg.Namespace, time.Second)
		if kcErr != nil {
			slog.InfoContext(ctx, "Shutdown signal received before Keycloak was configured, stopping", "error", kcErr)
			return
		}
		keycloakConfig = kcCfg
		slog.InfoContext(ctx, "Keycloak admin secret loaded", "url", keycloakConfig.ServerURL, "realm", keycloakConfig.Realm)
	}

	// The RoleBinding reconciler needs the registered cluster id, which is only
	// known after registration below; the Keycloak client is built here and the
	// reconciler once the id is in hand. kcClient is nil only out-of-cluster.
	var kcClient *keycloak.Client
	var roleBindingReconciler watcher.Handler[*pb.RoleBinding]
	var serviceAccountProvider *serviceaccountkeycloak.Client
	// workspaceKeycloak serves the default-workspace calls of the access
	// facade and identityKeycloak serves imported PlatformServiceAccounts.
	// Each has its own administrator token and scope locks, so neither the
	// identity reconciler nor provisioning makes an access facade call wait
	// (GTW-ACC-18).
	var workspaceKeycloak, identityKeycloak *serviceaccountkeycloak.Client
	if keycloakConfig != nil {
		kcClient = keycloak.NewClient(
			keycloakConfig.ServerURL,
			keycloakConfig.Realm,
			keycloakConfig.ClientID,
			keycloakConfig.ClientSecret,
		)
		newServiceAccountKeycloak := func() *serviceaccountkeycloak.Client {
			return serviceaccountkeycloak.NewClient(
				keycloakConfig.ServerURL,
				keycloakConfig.Realm,
				keycloakConfig.ClientID,
				keycloakConfig.ClientSecret,
			)
		}
		serviceAccountProvider = newServiceAccountKeycloak()
		workspaceKeycloak = newServiceAccountKeycloak()
		identityKeycloak = newServiceAccountKeycloak()
		slog.InfoContext(ctx, "Role binding reconciler enabled with keycloak integration")
	}

	var gatewayReconciler watcher.Handler[*pb.Gateway]
	// Each background component below runs under supervisor.Run on its own
	// goroutine: a failure in one (a dropped watch stream, a reconciler's Run
	// loop returning, the service-account provisioner's listener dying) is
	// logged and retried in place, and never takes the others down with it.
	// wg lets main block until every component has actually observed ctx
	// cancellation and returned, instead of exiting out from under them.
	var wg sync.WaitGroup
	supervise := func(name string, fn func(context.Context) error) {
		wg.Go(func() {
			supervisor.Run(ctx, name, fn)
		})
	}

	var defaultWorkspaceBootstrapper *defaultworkspace.Manager
	// A spoke with service exposure needs the local workspace identity for
	// same-image restarts even if it has no inbound provisioner server.
	if workspaceKeycloak != nil && clientset != nil && (cfg.ServiceAccountProvisionerAddress != "" || os.Getenv("HYPERSHELL_APPS_CONFIG") != "") {
		defaultWorkspaceBootstrapper = defaultworkspace.NewManager(
			workspaceKeycloak, clientset, defaultworkspace.NewGRPCOpenShellClient(clientset),
		)
	}
	if cfg.ServiceAccountProvisionerAddress != "" {
		provisionerServer := serviceaccountprovisioner.NewServerWithDefaultWorkspace(serviceAccountProvider, defaultWorkspaceBootstrapper)
		// PlatformServiceAccounts share the provisioner Keycloak client and the
		// channel (specs/platform/platform-service-accounts.spec.md).
		// Imported accounts (PLAT-PSA-29) share the per-account steps and the
		// identity Keycloak client with the identity reconciler. The reconciler runs only on the Lease holder; the
		// provisioner serves on every replica.
		// Without HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE the imported
		// path makes no Keycloak admin call: the provisioner gets no imported
		// port and refuses imported creates, and every imported account reports
		// IdentityReady=False/NotConfigured (#1294 Decision 25).
		var platformOptions []serviceaccountprovisioner.PlatformOption
		identityAPI := pb.NewPlatformServiceAccountIdentityServiceClient(conn)
		if serviceAccountProvider != nil && cfg.PlatformServiceAccountNamespace != "" && clientset != nil {
			identity := &psaidentity.Identity{
				ServiceAccounts: &psaidentity.ServiceAccounts{
					Kube: clientset, Metadata: metadataClient, Namespace: cfg.PlatformServiceAccountNamespace,
				},
				Keycloak:                   identityKeycloak,
				ExpectedIssuer:             cfg.OIDCIssuer,
				AccessTokenLifespanSeconds: cfg.PlatformServiceAccountAccessTokenLifespanSeconds,
			}
			platformOptions = append(platformOptions, serviceaccountprovisioner.WithImportedIdentity(identity))
			// The namespace self-check (#1294 Decision 24) runs at the start of
			// every full pass of the leader.
			namespaceChecker := &psaidentity.NamespaceChecker{
				Kube: clientset, Namespace: cfg.PlatformServiceAccountNamespace,
				APIServerUser: cfg.PlatformServiceAccountAPIServerUser,
				Observer:      psaidentity.ProbeObserver{Logger: slog.Default(), Record: cpotel.RecordPSANamespaceDrift},
			}
			identityReconciler := psaidentity.NewReconciler(identity, identityAPI, clientset,
				cfg.PlatformServiceAccountResyncInterval, psaidentity.WithNamespaceCheck(namespaceChecker))
			leaseHolder := os.Getenv("HYPERSHELL_POD_NAME")
			if leaseHolder == "" {
				hostname, err := os.Hostname()
				if err != nil {
					fatal("Failed to determine the leader-election identity", "error", err)
				}
				leaseHolder = hostname
			}
			supervise("platform service-account identity reconciler", func(ctx context.Context) error {
				return psaidentity.RunWithLeaderElection(ctx, psaidentity.LeaderConfig{
					Kube: clientset, Namespace: cfg.Namespace, Identity: leaseHolder,
				}, func(leaderCtx context.Context) {
					if err := identityReconciler.Run(leaderCtx); err != nil {
						slog.ErrorContext(leaderCtx, "Platform service-account identity reconciler stopped", "error", err)
					}
				})
			})
			slog.InfoContext(ctx, "Platform service-account identity reconciler enabled (leader only)",
				"namespace", cfg.PlatformServiceAccountNamespace, "lease", psaidentity.LeaseName,
				"resync_interval", cfg.PlatformServiceAccountResyncInterval,
				"access_token_lifespan_seconds", cfg.PlatformServiceAccountAccessTokenLifespanSeconds)
		} else if serviceAccountProvider != nil && cfg.PlatformServiceAccountNamespace == "" {
			// Only a control plane that holds the Keycloak administrator
			// credential reports NotConfigured; the reporter never replaces a
			// condition that the hub reconciler wrote.
			reporter := &psaidentity.NotConfiguredReporter{API: identityAPI, Resync: cfg.PlatformServiceAccountResyncInterval}
			supervise("platform service-account identity NotConfigured reporter", func(ctx context.Context) error {
				reporter.Run(ctx)
				return nil
			})
			slog.InfoContext(ctx, "Platform service-account identity reconciler disabled; imported accounts report NotConfigured")
		} else {
			slog.InfoContext(ctx, "Platform service-account identity reconciler disabled: no Keycloak administrator client or no in-cluster Kubernetes client",
				"namespace_set", cfg.PlatformServiceAccountNamespace != "")
		}
		platformProvisionerServer := serviceaccountprovisioner.NewPlatformServer(serviceAccountProvider, platformOptions...)
		transportConfig := serviceaccountprovisioner.TransportConfig{
			Address: cfg.ServiceAccountProvisionerAddress,
		}
		// The Keycloak realm directory projection (GTW-ACC-09) rides the same private
		// in-cluster channel. It needs Keycloak, so it is served only when a
		// Keycloak client is configured; the API server dials this one address for
		// both the provisioner and the directory.
		var directorySvc provisionerpb.DirectoryServiceServer
		if kcClient != nil {
			projection := directory.NewProjection(kcClient, cfg.DirectoryRefreshInterval)
			directorySvc = directory.NewServer(projection)
			supervise("keycloak directory projection", projection.Run)
		}
		supervise("service-account provisioner", func(ctx context.Context) error {
			return serviceaccountprovisioner.ListenAndServe(ctx, transportConfig, provisionerServer, platformProvisionerServer, directorySvc)
		})
		slog.InfoContext(ctx, "Service-account provisioner launched (in-cluster, NetworkPolicy-restricted)", "addr", cfg.ServiceAccountProvisionerAddress)
	} else {
		slog.InfoContext(ctx, "Service-account provisioner disabled")
	}

	// Mandatory cluster identity: resolve cluster_id by registration before any
	// gRPC watch or gateway-scoped reconciler starts. There is no unregistered
	// mode; a failure here either retries (transient) or exits (403/409). The
	// service-account provisioner above is not cluster-scoped and is already
	// serving, so the pod's probes stay green while registration retries (for
	// example while the hub API server is still starting).
	regClient := registration.NewClient(cfg.APIServerURL, cfg.ManagedClusterName, cfg.ManagedClusterCapabilities, tokenProvider)
	clusterID, regErr := registerWithBackoff(ctx, regClient, time.Second)
	if regErr != nil {
		if ctx.Err() != nil {
			slog.InfoContext(ctx, "Shutdown signal received before registration completed, stopping")
			wg.Wait()
			return
		}
		fatal("Managed-cluster registration failed", "error", regErr)
	}
	if defaultWorkspaceBootstrapper != nil {
		// Workspace calls for gateways on other clusters go through their public
		// route; this tells the bootstrapper which gateways are local.
		defaultWorkspaceBootstrapper.SetLocalClusterID(clusterID)
	}
	slog.InfoContext(ctx, "Registered managed cluster, scoping gateway watch, seed, health, sandbox counts, and namespace GC to it",
		"cluster_id", clusterID,
		"managed_cluster", cfg.ManagedClusterName,
	)

	// Fleet defaults (PLAT-PGP-08) are configured once, on the api-server, and
	// arrive through PlatformPolicySettings; the bundle reconciler and the
	// sidecar provider share the last received value.
	policyDefaults := reconciler.NewFleetDefaultsSource(conn)
	// The bundle reconciler is built up front so the gateway reconciler can
	// write a gateway's bundle before its Helm apply (PLAT-PGP-12.03); it is
	// started below with the policy event endpoint.
	var appliedRevisions *reconciler.AppliedRevisions
	var policyReconciler *reconciler.PolicyBundleReconciler
	if cfg.PolicyEnabled && clientset != nil {
		appliedRevisions = reconciler.NewAppliedRevisions()
		policyReconciler = reconciler.NewPolicyBundleReconciler(clientset, conn, clusterID, policyDefaults,
			cfg.PolicyCanaryEnabled, cfg.PolicyResyncInterval, appliedRevisions)
	}

	// The exposure controller publishes its application ingress evaluation;
	// the gateway reconciler checks it immediately before each cutover
	// mutation (OSG-SVXT-02 precondition 3).
	appReadiness := apps.NewReadiness()

	if clientset != nil && dynamicClient != nil {
		gr, grErr := reconciler.NewGatewayReconciler(
			dynamicClient,
			clientset,
			conn,
			helmClient,
			cfg.Namespace,
			keycloakConfig,
			exposurePort,
			databaseConfig,
			clusterID,
			cfg.GatewayResources,
			cfg.SandboxRuntimeClass,
			cfg.AllowedPodLabels,
			cfg.ClusterPlatform,
			cfg.OperatorWorkspace,
			cfg.OperatorNamespaceLabelKey,
			cfg.OperatorSandboxRuntimeClass,
			defaultWorkspaceBootstrapper,
		)
		if grErr != nil {
			slog.WarnContext(ctx, "Gateway reconciler disabled", "error", grErr)
			gatewayReconciler = reconciler.NewStubGatewayReconciler()
		} else {
			// The controller's own image: the policy interceptor sidecar runs it
			// (PLAT-PGP-09), and it is the deployed_bundle fallback (PLAT-DATA-34).
			podName := os.Getenv("HYPERSHELL_POD_NAME")
			if podName == "" {
				// A pod's hostname is its name unless the spec overrides it.
				podName, _ = os.Hostname()
			}
			ownImage, imgErr := reconciler.OwnImage(ctx, clientset, cfg.Namespace, podName, "controller")
			if imgErr != nil && cfg.ReleaseBundle == "" && !cfg.PolicyEnabled {
				slog.WarnContext(ctx, "Cannot read the controller's own image; deployed_bundle is not recorded", "error", imgErr)
			}
			deployedBundle := reconciler.DeployedBundle(cfg.ReleaseBundle, ownImage)
			gr.SetDeployedBundle(deployedBundle)
			gr.SetMutationAdmissionLimitPerCaller(cfg.MutationAdmissionLimitPerCaller)
			gr.SetWorkspaceStorageClass(cfg.WorkspaceStorageClass)
			gr.SetCutoverReadiness(appReadiness.Unmet)
			// A restarted controller reads each gateway's exposure activation
			// back from its deployed release (OSG-SVCX-04).
			apps.SetActivationResolver(gr.DeployedServiceExposureActivation)
			slog.InfoContext(ctx, "Gateway deployed_bundle identity", "deployed_bundle", deployedBundle)
			if cfg.PolicyEnabled {
				if imgErr != nil {
					fatal("Platform gateway policy is enabled but the controller cannot read its own image", "error", imgErr)
				}
				gr.SetPolicyInterceptor(reconciler.NewPolicyInterceptorProvider(ownImage, cfg.PolicyEventsAddress, cfg.PolicyConsoleURL, policyDefaults), policyDefaults)
				gr.SetPolicyBundleWriter(policyReconciler.EnsureGatewayBundle)
				slog.InfoContext(ctx, "Policy interceptor sidecar enabled", "image", ownImage)
			}
			gatewayReconciler = gr
		}
	} else {
		slog.WarnContext(ctx, "No kubernetes client available, using stub gateway reconciler")
		gatewayReconciler = reconciler.NewStubGatewayReconciler()
	}

	// The gateway reconcile queue is driven by the gateway watch stream. It is
	// created after registration so the reconciler and all queued work use the
	// registered cluster identity.
	gatewayQueue := watcher.NewGatewayReconcileQueue(ctx, gatewayReconciler, cfg.GatewayReconcileWorkers)
	defer gatewayQueue.Stop()
	// A fleet-defaults change rolls gateway pods (PLAT-PGP-08.04): re-drive
	// every known gateway through the queue; the reconciler's defaults-hash
	// drift check re-renders the converged ones, bounded by the worker count.
	policyDefaults.OnChange(func(previousHash, newHash string) {
		n := gatewayQueue.RequeueAll()
		slog.InfoContext(ctx, "Fleet policy defaults changed; re-enqueued gateways for re-render",
			"previous_hash", previousHash, "hash", newHash, "gateways", n)
	})

	watchCount := 3 // managed clusters, gateways, agent runtimes
	if kcClient != nil {
		watchCount++ // role bindings
	}

	// On-cluster self-healthcheck: a continuous reconciler runs the bounded check
	// catalog with the control plane's in-cluster credentials, computes a rich
	// per-check verdict, publishes it for the heartbeat to carry to the hub
	// (PLAT-HLTH-05), and exports the low-cardinality health gauges (OBS-CPL-12).
	// It runs independently of the primary reconcilers and never aborts the run on
	// a single failing check (PLAT-HLTH-01). The holder is wired as the
	// registration client's health provider before the heartbeat loop starts, so
	// every heartbeat carries the latest verdict; a health-less heartbeat (before
	// the first verdict) preserves the stored verdict on the hub (PLAT-CLUS-16.02).
	var selfCheckKube kubernetes.Interface
	if clientset != nil {
		selfCheckKube = clientset
	}
	selfCheckHolder := selfcheck.NewHolder()
	selfCheckImages := gateway.StaticImageDefaults{}
	selfCheckReconciler := selfcheck.NewReconciler(
		selfcheck.BuildCatalog(selfcheck.Deps{
			Clientset:        selfCheckKube,
			Namespace:        cfg.Namespace,
			OIDCIssuer:       cfg.OIDCIssuer,
			DatabaseAdminDir: cfg.GatewayDatabaseAdminDir,
			GatewayImage:     selfCheckImages.DefaultGatewayImage(),
			SupervisorImage:  selfCheckImages.DefaultSupervisorImage(),
			SandboxImage:     selfCheckImages.DefaultSandboxRuntimeImage(),
		}),
		cfg.SelfCheckInterval,
		cfg.ManagedClusterName,
		selfCheckHolder,
	)
	regClient.WithHealthProvider(selfCheckHolder)
	supervise("managed-cluster self-check reconciler", selfCheckReconciler.Run)
	slog.InfoContext(ctx, "Managed-cluster self-check reconciler launched", "interval", cfg.SelfCheckInterval.String())

	// Heartbeat: re-register every 60s to update last_seen_at on the hub.
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		var consecutiveFailures int
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				heartbeatID, err := regClient.Register(ctx)
				if err != nil {
					consecutiveFailures++
					if consecutiveFailures >= 5 {
						slog.ErrorContext(ctx, "Heartbeat has failed repeatedly, hub may be unreachable", "count", consecutiveFailures, "error", err)
					} else {
						slog.WarnContext(ctx, "Heartbeat registration failed", "error", err)
					}
					continue
				}
				consecutiveFailures = 0
				// The record this process filters by is gone (deleted, or the
				// hub database was reset) and registration created a new one.
				// Every watch and reconciler is scoped to the old id, so restart
				// to pick up the new identity rather than serve a stale filter.
				if heartbeatID != clusterID {
					fatal("Registered cluster_id changed (ManagedCluster record was recreated), exiting so the control plane restarts with the new identity",
						"previous_cluster_id", clusterID,
						"cluster_id", heartbeatID,
					)
				}
			}
		}
	}()

	if kcClient != nil {
		roleBindingReconciler = reconciler.NewRoleBindingReconciler(kcClient, conn, clusterID)
	}

	supervise("ManagedCluster watch", func(ctx context.Context) error {
		return watcher.WatchManagedClusters(ctx, conn, clusterReconciler, cfg.WatchIdleTimeout)
	})
	supervise("Gateway watch", func(ctx context.Context) error {
		return watcher.WatchGateways(ctx, conn, gatewayQueue, clusterID, cfg.WatchIdleTimeout)
	})
	if roleBindingReconciler != nil {
		supervise("RoleBinding watch", func(ctx context.Context) error {
			return watcher.WatchRoleBindings(ctx, conn, roleBindingReconciler, clusterID, cfg.WatchIdleTimeout, cfg.RoleBindingResyncInterval)
		})
	}

	// AgentRuntime watch (issue #521): cluster-scoped, seed-on-reconnect transport
	// feeding the Wave B reconciler. It applies cluster-side scheduling resources
	// (Namespace, ServiceAccount, NetworkPolicy, one Kubernetes Secret per
	// SecretSource placed directly from the read-only secret store, coordinator
	// CronJob) and drives the status lifecycle. clientset may be nil on a control
	// plane without cluster access, in which case the reconciler skips cluster-side
	// provisioning.
	//
	// Gateway-side workspace provisioning (HYPERSHELL-412): the control plane realizes each
	// HyperShell ext kind as its OpenShell native kind by consuming OpenShell's EXISTING
	// provisioning API (the operations the `openshell` CLI drives), through the
	// reconciler.NewOpenShellProviderRealizer adapter over the gateway.OpenShellProvisioner.
	// The AgentRuntime watch payload embeds the workspace name, ProviderBindings, memberships, and inference
	// route (data-model.spec.md "AgentRuntime Reconcile Payload Completeness"), so the
	// realizer can provision from a single event. It is activated through SetProviderRealizer
	// once a live OpenShell API session factory is wired; until then it stays nil and the
	// reconciler keeps the transitional raw-Secret placement so the live fleet does not
	// regress.
	// Pass a typed-nil *kubernetes.Clientset as a genuinely nil interface so the
	// reconciler's nil check works (a nil pointer in an interface is not == nil).
	var agentRuntimeKube kubernetes.Interface
	if clientset != nil {
		agentRuntimeKube = clientset
	}
	// Read-only secret-store client: the control plane reads each SecretSource value
	// and places a Kubernetes Secret directly (no ExternalSecret/ESO). Configuration,
	// not code, selects the backend (HYPERSHELL_SECRET_STORE_*); the default is a
	// disabled reader that rejects reads, so a runtime declaring a SecretSource is
	// degraded until a store is configured.
	secretReader, secretReaderErr := secretstore.NewReaderFromEnv()
	if secretReaderErr != nil {
		slog.WarnContext(ctx, "Secret store reader misconfigured, SecretSource placement will fail", "error", secretReaderErr)
		secretReader = secretstore.NewErrorReader(secretReaderErr)
	}
	agentRuntimeReconciler := reconciler.NewAgentRuntimeReconciler(agentRuntimeKube, secretReader, conn, clusterID)

	// Gateway-side provider realization over OpenShell's EXISTING API is wired through the
	// gateway.OpenShellProvisioner + reconciler.NewOpenShellProviderRealizer seam (with the
	// bounded control-plane GitHub rotator for app-installation-token credentials). Live
	// activation needs a gateway.OpenShellSessionFactory that opens a session to OpenShell's
	// provisioning API as the gateway admin identity. That live adapter depends on the
	// OpenShell upstream client surface, which is NOT reachable from this repository (only
	// the pinned ref and the `openshell` CLI are present); it is tracked as a follow-up. Until
	// that adapter is wired the realizer stays nil and the reconciler keeps the transitional
	// raw-Secret placement so the live fleet does not regress (realize-before-prune applies
	// once the realizer is set).
	slog.InfoContext(ctx, "Gateway-side provider realization over OpenShell's existing API is not yet active (live OpenShell API session factory pending upstream), using transitional raw-Secret placement")

	supervise("AgentRuntime watch", func(ctx context.Context) error {
		return watcher.WatchAgentRuntimes(ctx, conn, agentRuntimeReconciler, clusterID, cfg.WatchIdleTimeout)
	})

	if cfg.CITrustEnabled && kcClient == nil {
		slog.WarnContext(ctx, "CI trust reconciler enabled but not started: running out-of-cluster, without Keycloak")
	} else if cfg.CITrustEnabled {
		ciProviderReconciler := reconciler.NewCIProviderReconciler(kcClient, conn, keycloak.TokenExchangeMode(cfg.CITokenExchangeMode))
		ciProviderReconciler.SetBrokerOnlyExchangeProbe(reconciler.BrokerOnlyExchangeObserver{
			Logger: slog.Default(),
			Record: cpotel.RecordCIBrokerOnlyExchange,
			Remove: cpotel.RemoveCIBrokerOnlyExchange,
		})
		supervise("CIProvider watch", func(ctx context.Context) error {
			return watcher.WatchCIProviders(ctx, conn, ciProviderReconciler, cfg.WatchIdleTimeout, cfg.CIProviderResyncInterval)
		})
		ciTrustReconciler := reconciler.NewCITrustReconciler(kcClient, conn, clusterID, keycloak.TokenExchangeMode(cfg.CITokenExchangeMode),
			cfg.CIWorkspaceProvisioningEnabled, cfg.GatewayInsecureTLS, os.Getenv("GATEWAY_API_BASE_DOMAIN"), cfg.PublicAPIURL)
		if clientset != nil {
			// The orphan sweep records a CITrustOrphanRevoked Event in the
			// control-plane namespace for each artifact it removes (PLAT-CITR-30).
			ciTrustReconciler.SetEventRecorder(clientset, cfg.Namespace)
		}
		supervise("CITrust watch", func(ctx context.Context) error {
			return watcher.WatchCITrusts(ctx, conn, ciTrustReconciler, cfg.WatchIdleTimeout, cfg.CITrustResyncInterval)
		})
		slog.InfoContext(ctx, "CI trust reconciler launched (CIProvider + CITrust watches)", "token_exchange_mode", cfg.CITokenExchangeMode, "workspace_provisioning", cfg.CIWorkspaceProvisioningEnabled)
	} else {
		slog.InfoContext(ctx, "CI trust reconciler disabled", "setting", "HYPERSHELL_CI_TRUST_ENABLED=false")
	}

	// Platform gateway policy distribution and event ingest (CTRL-CORE-22): the
	// per-gateway bundle reconcile and the in-cluster ReportPolicyEvents
	// endpoint the interceptor sidecars report to.
	if policyReconciler != nil {
		supervise("policy bundle reconciler", policyReconciler.Run)
		eventsServer := policyevents.NewServer(
			policyevents.KubeTokenReviewer{Kube: clientset},
			policyevents.GRPCGatewayResolver(pb.NewGatewayServiceClient(conn), clusterID),
			pb.NewPolicyAuditFindingServiceClient(conn),
			func(gatewayID, revision string) {
				if appliedRevisions.Set(gatewayID, revision) {
					policyReconciler.Nudge()
				}
			},
		)
		supervise("policy events endpoint", func(ctx context.Context) error {
			return policyevents.ListenAndServe(ctx, cfg.PolicyEventsBindAddress, eventsServer)
		})
		slog.InfoContext(ctx, "Platform gateway policy reconciler launched", "events_bind_address", cfg.PolicyEventsBindAddress, "canary_enabled", cfg.PolicyCanaryEnabled)
	} else {
		slog.InfoContext(ctx, "Platform gateway policy reconciler disabled", "enabled_setting", cfg.PolicyEnabled, "in_cluster", clientset != nil)
	}

	slog.InfoContext(ctx, "All watch streams launched", "count", watchCount)

	// The declarative `.hypershell` import reconciler (RepositoryReconciler) is the
	// single git-to-API sync component: for each registered Repository it reads only
	// the import_path subtree over the GitHub API, renders it in memory through the
	// shared pkg/kustomize library, and reconciles (create/update/prune) the
	// Repository-owned ext resources into the API over the gRPC write path. It does
	// NOT provision cluster-side; each imported Kind is reconciled into the cluster
	// by its own per-Kind reconciler. It is OFF unless explicitly enabled and a
	// platform GitHub App credential is provisioned, so an unconfigured control
	// plane stays inert. See specs/platform/control-plane.spec.md.
	if cfg.RepositoryImportEnabled {
		cfg.LogUnsetForgeSettings(ctx)
		if cfg.GitHubTokenFile == "" {
			slog.InfoContext(ctx, "Repository import: no HYPERSHELL_GITHUB_TOKEN_FILE set, only repositories with a per-Repository secret_source_id credential (or public repositories) can be read")
		}
		// The token file is read at each pass, so a rotated platform token takes
		// effect with no restart (CTRL-CORE-06, "Forge settings").
		importResolver := reconciler.NewSecretStoreCredentialResolverWithGitHubApp(secretReader, pb.NewSecretSourceServiceClient(conn), "", nil, cfg.GitHubAPIBase).
			WithPlatformTokenFile(cfg.GitHubTokenFile)
		// One rate-limit backoff per forge class, shared by the import reads, the
		// verification reads, and the pull request search (CTRL-CORE-06, "Forge
		// rate limits").
		// Each failed forge read is a domain-probe fact and increments
		// hypershell_forge_read_failures_total{reason} (CTRL-CORE-06, "Forge
		// read health").
		forgeLimits := reconciler.NewForgeRateLimits(nil).WithReadObserver(
			reconciler.ForgeReadProbeObserver{Logger: slog.Default(), Record: cpotel.RecordForgeReadFailure})
		importFetcher := reconciler.NewGitHubSubtreeFetcher(nil, cfg.GitHubAPIBase).WithRateLimits(forgeLimits)
		importWriter := reconciler.NewGRPCImportWriter(conn)
		repositoryReconciler := reconciler.NewRepositoryReconciler(
			pb.NewRepositoryServiceClient(conn),
			importResolver,
			importFetcher,
			importWriter,
			cfg.RepositoryImportInterval,
		).WithVerification(reconciler.NewGitHubForge(nil, cfg.GitHubAPIBase, forgeLimits), forgeLimits)
		supervise("repository import reconciler", repositoryReconciler.Run)
		// Event-driven import: the Repository watch stream reconciles a created or
		// changed Repository in real time, so the reconciler above only has to run a
		// slow periodic drift re-check for upstream changes that emit no Repository
		// event. See specs/platform/control-plane.spec.md.
		supervise("Repository watch", func(ctx context.Context) error {
			return watcher.WatchRepositories(ctx, conn, repositoryReconciler, cfg.WatchIdleTimeout)
		})
		slog.InfoContext(ctx, "Repository import reconciler launched (event-driven via Repository watch)", "interval", cfg.RepositoryImportInterval)
	} else {
		slog.InfoContext(ctx, "Repository import reconciler disabled", "setting", "HYPERSHELL_REPOSITORY_IMPORT_ENABLED=false")
	}

	if path := os.Getenv("HYPERSHELL_APPS_CONFIG"); path != "" && clientset != nil {
		if grpcTransport == grpctransport.Plaintext {
			// The service connection always uses hybrid TLS 1.3 and the system
			// trust store; a plaintext hub address never connects (OSG-SVCX-15).
			slog.WarnContext(ctx, "Service sync needs a hub gRPC endpoint with hybrid TLS 1.3 trusted by the system trust store; this address is plaintext, so service inventory and policy sync cannot connect", "address", cfg.GRPCServerAddr)
		}
		supervise("application discovery", func(ctx context.Context) error {
			// Keep discovery reads off the provisioning and health clients' rate limiter.
			appConfig := rest.CopyConfig(k8sConfig)
			appConfig.QPS, appConfig.Burst = 15, 30
			appClient, err := kubernetes.NewForConfig(appConfig)
			if err != nil {
				return fmt.Errorf("create application discovery client: %w", err)
			}
			var restart apps.RestartSandbox
			if defaultWorkspaceBootstrapper.Configured() {
				restart = defaultWorkspaceBootstrapper.RestartForListener
			}
			// Inventory and access policy must never use the development plaintext
			// transport or fall back to classical TLS (OSG-SVCX-15).
			opts := append([]grpc.DialOption{
				grpc.WithTransportCredentials(grpctransport.ServiceCredentials()),
				grpc.WithConnectParams(grpctransport.ServiceConnectParams()),
			}, sharedOpts...)
			serviceConn, err := grpc.NewClient(cfg.GRPCServerAddr, opts...)
			if err != nil {
				return fmt.Errorf("create service sync connection to %s: %w", cfg.GRPCServerAddr, err)
			}
			defer func() { _ = serviceConn.Close() }()
			// The dynamic client performs route and proxy writes. Give it its
			// own budget, separate from fleet provisioning and gateway health.
			appDynamic, err := dynamic.NewForConfig(appConfig)
			if err != nil {
				return fmt.Errorf("create application ingress client: %w", err)
			}
			return apps.RunWithReadiness(ctx, appClient, path, serviceConn, appDynamic, clusterID, restart, appReadiness)
		})
	}

	// The continuous gateway health reconciler keeps each Gateway's phase and
	// status synchronized with observed workload health (Running <-> Degraded).
	// It requires an in-cluster Kubernetes client to observe Deployments.
	if clientset != nil {
		healthReconciler := reconciler.NewGatewayHealthReconciler(clientset, dynamicClient, conn, exposurePort, keycloakConfig, clusterID, cfg.Namespace, cfg.ClusterPlatform)
		supervise("gateway health reconciler", healthReconciler.Run)
		slog.InfoContext(ctx, "Gateway health reconciler launched")
	} else {
		slog.WarnContext(ctx, "No kubernetes client available, gateway health reconciliation disabled")
	}

	// The sandbox-count reconciler maintains each Gateway's active_sandbox_count
	// from an event-driven watch on sandbox pods (with a periodic self-heal from
	// its cache), instead of a repeated full-namespace pod LIST. It requires an
	// in-cluster Kubernetes client to watch pods.
	if clientset != nil {
		sandboxCountReconciler := reconciler.NewSandboxCountReconciler(clientset, conn, 0, clusterID)
		supervise("sandbox count reconciler", sandboxCountReconciler.Run)
		slog.InfoContext(ctx, "Sandbox count reconciler launched")

		if dynamicClient != nil {
			sandboxAttentionReconciler := reconciler.NewSandboxAttentionReconciler(
				clientset, dynamicClient, conn, 0, clusterID, cfg.Namespace, kcClient,
			)
			supervise("sandbox attention reconciler", sandboxAttentionReconciler.Run)
			slog.InfoContext(ctx, "Sandbox attention reconciler launched")

			sandboxEventsReconciler := reconciler.NewSandboxEventsReconciler(clientset, dynamicClient, conn, 0, clusterID, 0)
			supervise("sandbox events reconciler", sandboxEventsReconciler.Run)
			slog.InfoContext(ctx, "Sandbox events reconciler launched")
		} else {
			slog.WarnContext(ctx, "No dynamic client available, sandbox attention and events reconciliation disabled")
		}
	} else {
		slog.WarnContext(ctx, "No kubernetes client available, sandbox count reconciliation disabled")
	}

	// The namespace GC reconciler reaps gateway namespaces the control plane
	// created but that no longer have a live Gateway (e.g. a delete event missed
	// while the control plane was down, or a gateway that failed to bootstrap).
	// It requires an in-cluster Kubernetes client.
	if clientset != nil && cfg.NamespaceGCEnabled {
		gcReconciler := reconciler.NewNamespaceGCReconciler(
			clientset, conn, cfg.NamespaceGCInterval, cfg.NamespaceGCGracePeriod, cfg.Namespace, clusterID,
		)
		supervise("namespace GC reconciler", gcReconciler.Run)
		slog.InfoContext(ctx, "Namespace GC reconciler launched",
			"interval", cfg.NamespaceGCInterval,
			"grace_period", cfg.NamespaceGCGracePeriod,
		)
	} else if clientset != nil {
		slog.InfoContext(ctx, "Namespace GC reconciler disabled", "setting", "GATEWAY_NAMESPACE_GC_ENABLED=false")
	}

	<-ctx.Done()
	// Drain before exiting: the queue takes no new work, and helm
	// operations already started run on their own deadline rather than ctx, so
	// they finish (or time out with SIGTERM) instead of leaving the release
	// pending-*. terminationGracePeriodSeconds covers the helm budget.
	inFlight := helmClient.InFlight()
	slog.InfoContext(ctx, fmt.Sprintf("Shutdown signal received, draining %d helm operations", inFlight),
		"helm_operations", inFlight)
	gatewayQueue.Stop()
	slog.InfoContext(ctx, "Reconcile queue drained, waiting for background components to stop")
	wg.Wait()

	slog.InfoContext(ctx, "hypershell-controller stopped")
}
