package ciBroker

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	configMu   sync.Mutex
	configured *Config
)

// Configure reads the broker settings at start (PLAT-CITR-19). It returns an
// error that names the setting at fault, and the caller fails the start. It
// logs once when the broker or the account path is disabled.
func Configure(env *environments.Env) error {
	configMu.Lock()
	defer configMu.Unlock()
	if configured != nil {
		return nil
	}
	issuer := ""
	if env != nil && env.Config != nil && env.Config.Auth != nil {
		issuer = env.Config.Auth.JWTIssuer
	}
	cfg, err := ParseConfig(os.Getenv, issuer, os.ReadFile)
	if err != nil {
		return fmt.Errorf("CI token broker configuration: %w", err)
	}
	switch {
	case !cfg.Enabled():
		slog.Info("CI token broker is disabled: " + EnvAssertionTokenFile + " is not set")
	case cfg.AccountNamespace == "":
		slog.Info("CI token broker PlatformServiceAccount path is disabled: " + EnvAccountNamespace + " is not set")
	}
	if cfg.PublicClient {
		slog.Info("CI token broker uses the public federation client (" + EnvPublicClient + ")")
	}
	configured = &cfg
	return nil
}

func currentConfig(env *environments.Env) (Config, bool) {
	if err := Configure(env); err != nil {
		slog.Error("CI token broker is disabled", "error", err)
		return Config{}, false
	}
	configMu.Lock()
	defer configMu.Unlock()
	return *configured, true
}

// newHandler wires the broker core to its adapters.
func newHandler(env *environments.Env) http.Handler {
	probes := FanOut{LogProbe{}}
	if metrics, err := NewMetricsProbe(prometheus.DefaultRegisterer); err != nil {
		slog.Error("CI token broker metrics are not registered", "error", err)
	} else {
		probes = append(probes, metrics)
	}
	cfg, ok := currentConfig(env)
	if !ok || !cfg.Enabled() || env == nil {
		return &Handler{Probe: probes}
	}
	broker := &Broker{
		Config:   cfg,
		Store:    NewGormStore(env.Database.SessionFactory),
		Verifier: NewVerifier(nil, nil),
		Keycloak: NewKeycloakClient(cfg.TokenEndpoint, nil),
	}
	if cfg.AccountNamespace != "" {
		sa, err := NewInClusterTokenRequestClient()
		if err != nil {
			// Every account request then answers 502 ci_exchange_failed.
			slog.Error("CI token broker cannot reach the Kubernetes TokenRequest API", "error", err)
		} else {
			broker.ServiceAccounts = sa
		}
	}
	return &Handler{Broker: broker, Probe: probes}
}

func init() {
	// The endpoint has no HyperShell identity: the CI token in the body is
	// the only credential (PLAT-CITR-17, SEC-RBAC-11). It is declared Public
	// (no resource authorization) and its path is in --auth-bypass-paths, so
	// it is not authenticated either.
	pkgserver.RegisterRoutes("ciBroker", func(apiRouter *pkgserver.APIRouter, _ pkgserver.ServicesInterface) {
		var env *environments.Env
		if e := environments.Environment(); e != nil && e.Database.SessionFactory != nil {
			env = e
		}
		apiRouter.Public().Handle(Route, newHandler(env)).Methods(http.MethodPost)
	})
}
