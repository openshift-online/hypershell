package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	localapi "github.com/openshift-online/hypershell/components/api-server/pkg/api"
	"github.com/openshift-online/hypershell/components/api-server/pkg/logging"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciBroker"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayAccess"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/repositories"
	pkgcmd "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/cmd"
	pkgenv "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"

	_ "github.com/openshift-online/hypershell/components/api-server/cmd/hypershell/environments"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentRuntimes"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/agentWorkspaces"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/ciProviders"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/inferenceRoutes"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/otel"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/platformGatewayPolicies"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/providerBindings"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/providerSpecs"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/rbac"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/sandboxTemplates"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/secretSources"
	"github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/users"
	_ "github.com/openshift-online/hypershell/components/api-server/plugins/workspaceMemberships"
	_ "github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
	_ "github.com/openshift-online/rh-trex-ai/components/api-server/plugins/generic"
)

// Release-flow probe (2026-10-02, inert): a comment-only touch to mint a new
// release bundle and verify the end-to-end path -- Konflux build -> Snapshot ->
// Release -> Renovate bump in hypershell-gitops -> gated promotion through the
// hyp0 -> hyp1 -> hyp2 DAG. No runtime behavior changes.

func main() {
	rootCmd := pkgcmd.NewRootCommand("hypershell", "My service built with TRex library")
	serveCmd := pkgcmd.NewServeCommand(localapi.GetOpenAPISpec)
	// Install the HyperShell logger once flags are parsed and before the
	// framework initializes the environment, so the framework keeps it. It
	// adds the OTel log sink and strips HTTP headers and bodies (pkg/logging).
	// migrate keeps the framework's own stderr logger.
	serveCmd.PreRunE = func(*cobra.Command, []string) error {
		if err := logging.Install(pkgenv.Environment().Config.Logging); err != nil {
			return fmt.Errorf("configure logging: %w", err)
		}
		if err := registerAdvisoryLockMetrics(); err != nil {
			return err
		}
		// Read the repository verification settings before serving. A set but
		// invalid value stops the start with an error that names the setting
		// (PLAT-DATA-37, PLAT-DATA-44).
		if err := repoverify.Configure(os.Getenv); err != nil {
			return fmt.Errorf("configure repository verification: %w", err)
		}
		// Read the CI token broker settings before serving. An invalid value
		// or an unreadable assertion token file stops the start
		// (PLAT-CITR-19).
		if err := ciBroker.Configure(pkgenv.Environment()); err != nil {
			return err
		}
		// Read the dependency deadline of the gateway access facade. A set but
		// invalid value stops the start with an error that names the setting
		// (GTW-ACC-17).
		if err := gatewayAccess.ConfigureDependencyDeadline(os.Getenv); err != nil {
			return fmt.Errorf("configure gateway access: %w", err)
		}
		// Read the watch stream heartbeat interval. A negative or invalid
		// value stops the start with an error that names the setting
		// (CTRL-WHB-05).
		if err := watchheartbeat.Configure(os.Getenv); err != nil {
			return fmt.Errorf("configure watch stream heartbeats: %w", err)
		}
		repositories.StartVerificationSweeper(context.Background(), pkgenv.Environment())
		// Launch the change-convergence deadline sweep so a stalled change is
		// resolved and counted at its ten-minute deadline even when no status write
		// arrives (OBS-SLI-02). It runs on one replica at a time via an advisory
		// lock and is serve-only (migrate never reaches here).
		gateways.StartConvergenceDeadlineSweeper(context.Background(), pkgenv.Environment())
		// Launch the sweep that tombstones the CITrusts of a deleted Gateway an
		// older API server left live, so their access is revoked (PLAT-CITR-29).
		ciTrusts.StartDeletedGatewaySweeper(context.Background(), pkgenv.Environment())
		// Launch the default-workspace membership worker: a grant commits its
		// RoleBinding and answers at once, and this worker adds the OpenShell
		// member afterwards, with retry and backoff (GTW-ACC-19). Replicas share
		// the work through row leases (serve-only).
		gatewayAccess.StartDefaultWorkspaceReconciler(context.Background(), pkgenv.Environment())
		// The same model covers an openshell-user service account: Create
		// commits the account and answers with its credential, and this worker
		// adds the account's subject to the default workspace (GTW-BOOT-04).
		serviceAccounts.StartDefaultWorkspaceReconciler(context.Background(), pkgenv.Environment())
		return nil
	}
	// Serve with the HyperShell API server, which serves the CI token broker
	// outside the JWT handler (SEC-RBAC-11, see serve.go).
	serveCmd.Run = func(*cobra.Command, []string) { runServe(localapi.GetOpenAPISpec) }
	rootCmd.AddCommand(
		pkgcmd.NewMigrateCommand("hypershell"),
		serveCmd,
	)

	if err := rootCmd.Execute(); err != nil {
		slog.Error("Command failed", "error", err)
		os.Exit(1)
	}
}
