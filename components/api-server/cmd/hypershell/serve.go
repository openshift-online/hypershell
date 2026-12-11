package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/apiserver"
	"github.com/openshift-online/hypershell/components/api-server/plugins/ciBroker"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/audit"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
)

// brokerRoute is the only endpoint served without HyperShell
// authentication: exactly POST on the raw path of the CI token broker
// (PLAT-CITR-17, SEC-RBAC-11).
func brokerRoute(handler http.Handler) apiserver.ExactRoute {
	return apiserver.ExactRoute{Method: http.MethodPost, Path: ciBroker.Path, Handler: handler}
}

// runServe mirrors the framework's serve command (rh-trex-ai pkg/cmd
// runServe) with the HyperShell API server, which serves the CI token broker
// outside the JWT handler. The framework offers no hook for that.
func runServe(getSpecData func() ([]byte, error)) {
	env := environments.Environment()
	if err := env.Initialize(); err != nil {
		slog.Error("Unable to initialize environment", "error", err)
		os.Exit(1)
	}
	specData, err := getSpecData()
	if err != nil {
		slog.Error("Unable to load OpenAPI spec", "error", err)
		os.Exit(1)
	}

	ctx, stopBackground := context.WithCancel(context.Background())
	defer stopBackground()
	brokerHandler, err := ciBroker.Setup(ctx, env)
	if err != nil {
		slog.Error("Unable to start the CI token broker", "error", err)
		os.Exit(1)
	}

	var servers []pkgserver.Server

	controllersServer := pkgserver.NewDefaultControllersServer(env)
	go controllersServer.Start()

	apiServer, err := apiserver.New(env, specData, brokerRoute(brokerHandler))
	if err != nil {
		slog.Error("Unable to build the API server", "error", err)
		os.Exit(1)
	}
	servers = append(servers, apiServer)
	go apiServer.Start()

	// Routes are loaded now; flag RecordReads kinds nothing declares (SEC-004).
	audit.WarnUndeclaredReadKinds(pkgserver.DeclaredKinds())

	if env.Config.GRPC.EnableGRPC {
		grpcServer := pkgserver.NewDefaultGRPCServer(env)
		servers = append(servers, grpcServer)
		go grpcServer.Start()
	}

	metricsServer := pkgserver.NewDefaultMetricsServer(env)
	servers = append(servers, metricsServer)
	go metricsServer.Start()

	healthCheckServer := pkgserver.NewDefaultHealthCheckServer(env)
	servers = append(servers, healthCheckServer)
	go healthCheckServer.Start()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	sig := <-sigCh
	slog.Info("Received signal, shutting down", "signal", sig.String())
	stopBackground()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	controllersServer.Stop()
	slog.Info("Controllers server stopped")

	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Add(1)
		go func(srv pkgserver.Server) {
			defer wg.Done()
			if err := srv.Stop(); err != nil {
				slog.Error("Error stopping server", "error", err)
			}
		}(s)
	}
	doneCh := make(chan struct{})
	go func() {
		wg.Wait()
		close(doneCh)
	}()
	select {
	case <-doneCh:
		slog.Info("All servers stopped gracefully")
	case <-shutdownCtx.Done():
		slog.Warn("Shutdown timed out, forcing exit")
	}

	if err := env.Audit.Close(); err != nil {
		slog.Error("Error closing audit recorder", "error", err)
	}
	if err := env.Database.SessionFactory.Close(); err != nil {
		slog.Error("Error closing database connections", "error", err)
	}
	slog.Info("Database connections closed")
}
