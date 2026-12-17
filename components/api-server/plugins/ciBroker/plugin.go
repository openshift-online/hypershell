package ciBroker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/apiserver"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cibrokerstatus"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/prometheus/client_golang/prometheus"
)

// Path is the full path of the broker endpoint (PLAT-CITR-17). The API
// server serves exactly POST on this raw path outside its authentication
// chain (SEC-RBAC-11); it is not in --auth-bypass-paths.
const Path = "/api/hypershell/v1" + Route

// ExactRoute mounts handler as the only endpoint served without HyperShell
// authentication: exactly POST on the raw path of the CI token broker
// (PLAT-CITR-17, SEC-RBAC-11). The serve command and the integration test
// server both use it, so tests run the production chain.
//
// The route reads the request body within BodyReadTimeout, so an
// unauthenticated client cannot hold a connection open by sending its body
// slowly.
func ExactRoute(handler http.Handler) apiserver.ExactRoute {
	return apiserver.ExactRoute{Method: http.MethodPost, Path: Path, Handler: withBodyDeadline(handler, BodyReadTimeout)}
}

// BodyReadTimeout bounds the time to read a broker request body (at most
// 64 KiB).
const BodyReadTimeout = 10 * time.Second

func withBodyDeadline(next http.Handler, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A writer without deadline support (a test recorder) keeps the
		// server-wide limits; the body is still size-capped.
		if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(timeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			slog.WarnContext(r.Context(), "CI token broker could not set the body read deadline", "error", err.Error())
		}
		next.ServeHTTP(w, r)
	})
}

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
	// The CI trust options report broker_available from this (PLAT-CITR-27).
	cibrokerstatus.SetAvailable(cfg.Enabled())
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
	go RunPurge(ctx, used, PurgeInterval)
	if cfg.AccountNamespace != "" {
		startRightsCheck(ctx, cfg.AccountNamespace, broker, probes, metrics, NewInClusterTokenRequestClient)
	}
	return &Handler{Broker: broker, Probe: probes}, nil
}

// startRightsCheck wires the account path and starts the namespace
// self-check (PLAT-CITR-25). The drift gauge is 1 until a check reports a
// match, because the account path is unavailable until then. When the
// Kubernetes client cannot be built, the self-check cannot run: the account
// path stays unavailable (account_rights_drift), an unknown fact is
// published, and the gauge stays 1. The CITrust path does not depend on it.
func startRightsCheck(ctx context.Context, namespace string, broker *Broker, probes RightsProbe, metrics *MetricsProbe, newClient func() (KubernetesAPI, error)) {
	metrics.RightsUnverified()
	k8s, err := newClient()
	if err != nil {
		slog.ErrorContext(ctx, "CI token broker cannot reach the Kubernetes API; the PlatformServiceAccount path is unavailable", "error", err)
		probes.NamespaceRights(ctx, RightsFact{Namespace: namespace, Result: RightsUnknown})
		return
	}
	check := &RightsCheck{Namespace: namespace, Reviewer: k8s, Probe: probes}
	broker.ServiceAccounts = k8s
	broker.Rights = check
	go check.Run(ctx, RightsCheckInterval, RightsRetryMin)
}

// RunPurge deletes expired single-use records every interval until ctx ends
// (PLAT-CITR-24). The store compares exp with its own clock. A failed purge
// is logged and retried at the next tick.
func RunPurge(ctx context.Context, used UsedTokens, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if n, err := used.Purge(ctx, ExpirySkew); err != nil {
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
