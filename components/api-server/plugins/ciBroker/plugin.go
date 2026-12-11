package ciBroker

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/prometheus/client_golang/prometheus"
)

// Path is the full path of the broker endpoint (PLAT-CITR-17). The API
// server serves exactly POST on this raw path outside its authentication
// chain (SEC-RBAC-11); it is not in --auth-bypass-paths.
const Path = "/api/hypershell/v1" + Route

// PurgeInterval is how often the single-use records are purged; the purge
// deletes each row whose exp is more than ExpirySkew in the past
// (PLAT-CITR-24).
const (
	PurgeInterval = 10 * time.Minute
	ExpirySkew    = 60 * time.Second
)

var (
	configMu   sync.Mutex
	configured *Config
)

func init() {
	db.RegisterMigration(migrationUsedTokens())
}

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

// Setup builds the broker handler after the environment is initialized. When
// the broker is enabled it starts the single-use purge and, when the account
// namespace is set, the namespace self-check; both stop when ctx ends. A
// disabled broker answers 503 to every request and makes no Keycloak,
// Kubernetes, or JWKS request (PLAT-CITR-19).
func Setup(ctx context.Context, env *environments.Env) (http.Handler, error) {
	if err := Configure(env); err != nil {
		return nil, err
	}
	configMu.Lock()
	cfg := *configured
	configMu.Unlock()

	probes := FanOut{LogProbe{}}
	metrics, err := NewMetricsProbe(prometheus.DefaultRegisterer)
	if err != nil {
		return nil, fmt.Errorf("registering the CI token broker metrics: %w", err)
	}
	probes = append(probes, metrics)
	if !cfg.Enabled() {
		return &Handler{Probe: probes}, nil
	}
	if env == nil || env.Database.SessionFactory == nil {
		return nil, fmt.Errorf("CI token broker: the database is not initialized")
	}
	used := NewGormUsedTokens(env.Database.SessionFactory)
	broker := &Broker{
		Config:   cfg,
		Store:    NewGormStore(env.Database.SessionFactory),
		Used:     used,
		Verifier: NewVerifier(nil, nil),
		Keycloak: NewKeycloakClient(cfg.TokenEndpoint, nil),
	}
	go RunPurge(ctx, used, PurgeInterval, time.Now)
	if cfg.AccountNamespace != "" {
		k8s, err := NewInClusterTokenRequestClient()
		if err != nil {
			// The self-check cannot run, so the account path stays
			// unavailable (account_rights_drift); the CITrust path works.
			slog.Error("CI token broker cannot reach the Kubernetes API; the PlatformServiceAccount path is unavailable", "error", err)
		} else {
			check := &RightsCheck{Namespace: cfg.AccountNamespace, Reviewer: k8s, Probe: probes}
			broker.ServiceAccounts = k8s
			broker.Rights = check
			go check.Run(ctx, RightsCheckInterval, RightsRetryMin)
		}
	}
	return &Handler{Broker: broker, Probe: probes}, nil
}

// RunPurge deletes expired single-use records every interval until ctx ends
// (PLAT-CITR-24). A failed purge is logged and retried at the next tick.
func RunPurge(ctx context.Context, used UsedTokens, interval time.Duration, now Clock) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if n, err := used.Purge(ctx, now().Add(-ExpirySkew)); err != nil {
			slog.WarnContext(ctx, "CI token broker could not purge expired single-use records", "error", err.Error())
		} else if n > 0 {
			slog.DebugContext(ctx, "CI token broker purged expired single-use records", "rows", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
