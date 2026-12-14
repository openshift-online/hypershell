// Package apiserver composes the HyperShell REST API server. It mirrors the
// framework's default API server (rh-trex-ai pkg/server NewDefaultAPIServer)
// with one addition: exact routes that are served outside the JWT handler.
// The framework has no hook outside its JWT handler, and its public paths are
// fixed, so HyperShell owns the outermost handler (SEC-RBAC-11).
//
// Drift: the copy follows the rh-trex-ai commit pinned in go.mod. When that
// pin changes, compare it with the framework's NewDefaultAPIServer (and
// cmd/hypershell/serve.go with the framework's serve command) and port any
// change.
//
// Two registries: the framework's pkg/server RegisterPreAuthMiddleware feeds
// only NewDefaultAPIServer, which HyperShell does not run, so a middleware
// registered there is silently ignored. Register with this package's
// RegisterPreAuthMiddleware. TestNoProductionCodeUsesTheFrameworkPreAuthRegistry
// fails when code in this module uses the framework's registry; on a pin
// change, also check that the framework itself registers nothing there.
package apiserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	gorillahandlers "github.com/gorilla/handlers"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/trex"
)

var (
	preAuthMu          sync.Mutex
	preAuthMiddlewares []func(http.Handler) http.Handler
)

// RegisterPreAuthMiddleware adds a middleware that runs after the JWT
// handler and before routing, as the framework's RegisterPreAuthMiddleware
// does. It also wraps each exempt route.
func RegisterPreAuthMiddleware(mw func(http.Handler) http.Handler) {
	preAuthMu.Lock()
	defer preAuthMu.Unlock()
	preAuthMiddlewares = append(preAuthMiddlewares, mw)
}

func registeredPreAuth() []func(http.Handler) http.Handler {
	preAuthMu.Lock()
	defer preAuthMu.Unlock()
	return append([]func(http.Handler) http.Handler(nil), preAuthMiddlewares...)
}

// ExactRoute is one endpoint served without HyperShell authentication. A
// request matches only when its method equals Method and its raw path, as
// received and before any path cleaning or query, equals Path. Any other
// request, including a longer path, a path with a dot segment, and another
// method, goes through the normal chain (SEC-RBAC-11).
type ExactRoute struct {
	Method  string
	Path    string
	Handler http.Handler
}

// rawPath is the request path as received, without the query.
func rawPath(r *http.Request) string {
	p := r.RequestURI
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	return p
}

// Matches reports whether r is exactly this route.
func (e ExactRoute) Matches(r *http.Request) bool {
	return r.Method == e.Method && r.RequestURI != "" && rawPath(r) == e.Path
}

// withExactRoutes sends an exact match to its route handler and every other
// request to next.
func withExactRoutes(routes []ExactRoute, next http.Handler) http.Handler {
	if len(routes) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, route := range routes {
			if route.Matches(r) {
				route.Handler.ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// NewHandler builds the HTTP handler of the API server: the framework's
// chain (routes, pre-auth middlewares, JWT handler with its audit hook,
// CORS, trailing-slash removal), with the exact routes in front of it.
func NewHandler(env *environments.Env, specData []byte, routes ...ExactRoute) (http.Handler, error) {
	mainRouter := pkgserver.BuildDefaultRoutes(env, specData)
	preAuth := registeredPreAuth()

	var mainHandler http.Handler = mainRouter
	for _, mw := range preAuth {
		mainHandler = mw(mainHandler)
	}

	authConfig := env.Config.GetAuthConfig()
	if authConfig.EnableJWT {
		slog.Info("Enabling JWT authentication middleware")
		basePath := trex.GetConfig().BasePath
		jwtHandler, err := auth.NewJWTHandler().
			WithKeysFile(authConfig.JwkCertFile).
			WithKeysURLs(authConfig.JwkCertURLs).
			WithIssuer(authConfig.JWTIssuer).
			WithAudience(authConfig.JWTAudience).
			WithACLFile(env.Config.Server.ACLFile).
			WithPublicPath(strings.TrimSuffix(basePath, "/v1")).
			WithPublicPath(basePath).
			WithPublicPath(basePath + "/openapi").
			WithPublicPath(basePath + "/auth/config").
			WithPublicPath(basePath + "/openapi.html").
			WithPublicPath(basePath + "/errors").
			Build()
		if err != nil {
			return nil, fmt.Errorf("creating the JWT authentication handler: %w", err)
		}
		mainHandler = jwtHandler(mainHandler)
		// Record requests the JWT handler refuses before routing (SEC-004).
		mainHandler = env.Audit.HTTPAuthentication(strings.TrimSuffix(basePath, "/v1") + "/")(mainHandler)
	}

	corsOrigins := trex.GetCORSOrigins()
	if len(env.Config.Server.CORSAllowedOrigins) > 0 {
		corsOrigins = env.Config.Server.CORSAllowedOrigins
	}
	corsHeaders := []string{"Authorization", "Content-Type", "X-Forwarded-Access-Token"}
	if len(env.Config.Server.CORSAllowedHeaders) > 0 {
		corsHeaders = append(corsHeaders, env.Config.Server.CORSAllowedHeaders...)
	}
	mainHandler = gorillahandlers.CORS(
		gorillahandlers.AllowedOrigins(corsOrigins),
		gorillahandlers.AllowedMethods([]string{http.MethodDelete, http.MethodGet, http.MethodPatch, http.MethodPost}),
		gorillahandlers.AllowedHeaders(corsHeaders),
		gorillahandlers.MaxAge(int((10 * time.Minute).Seconds())),
	)(mainHandler)
	mainHandler = pkgserver.RemoveTrailingSlash(mainHandler)

	// Each exact route gets the operation ID, the pre-auth middlewares
	// (tracing) and the framework audit hook, in the order the framework
	// applies them to its routers (SEC-AUD-01, SEC-RBAC-11). The audit hook
	// records only the method, path, status, source and trace ID, never the
	// body, so a request that fails with 400 or more is recorded as a failure
	// with no credential in it. The exact routes get no request logging: the
	// request logger can record the response, which carries a token.
	wrapped := make([]ExactRoute, 0, len(routes))
	for _, route := range routes {
		h := env.Audit.HTTPBegin(route.Handler)
		for _, mw := range preAuth {
			h = mw(h)
		}
		route.Handler = logger.OperationIDMiddleware(h)
		wrapped = append(wrapped, route)
	}
	return withExactRoutes(wrapped, mainHandler), nil
}

// Server is the HyperShell API server. It implements the framework's
// pkgserver.Server.
type Server struct {
	httpServer *http.Server
	env        *environments.Env
}

var _ pkgserver.Server = &Server{}

// New builds the API server.
func New(env *environments.Env, specData []byte, routes ...ExactRoute) (*Server, error) {
	handler, err := NewHandler(env, specData, routes...)
	if err != nil {
		return nil, err
	}
	return &Server{
		env: env,
		httpServer: &http.Server{
			Addr:              env.Config.Server.BindAddress,
			Handler:           handler,
			ReadHeaderTimeout: 30 * time.Second,
			IdleTimeout:       120 * time.Second,
		},
	}, nil
}

// Listen opens the API listener.
func (s *Server) Listen() (net.Listener, error) {
	return net.Listen("tcp", s.env.Config.Server.BindAddress)
}

// Serve serves on listener with the framework's TLS rules: the TLS
// framework configuration, else the legacy HTTPS files, else plain HTTP.
func (s *Server) Serve(listener net.Listener) {
	err := s.serve(listener)
	pkgserver.Check(err, "Web server terminated with errors")
	slog.Info("Web server terminated")
}

func (s *Server) serve(listener net.Listener) error {
	cfg := s.env.Config
	if !cfg.TLS.EnableTLS && !cfg.Server.EnableHTTPS {
		slog.Info("Serving without TLS", "address", cfg.Server.BindAddress)
		return s.httpServer.Serve(listener)
	}
	tlsConfig, tlsErr := cfg.TLS.BuildServerTLSConfig()
	switch {
	case tlsErr != nil && cfg.Server.EnableHTTPS:
		if cfg.Server.HTTPSCertFile == "" || cfg.Server.HTTPSKeyFile == "" {
			return errors.New("can't start HTTPS server: unspecified required --https-cert-file, --https-key-file")
		}
		slog.Info("Serving with TLS (legacy)", "address", cfg.Server.BindAddress)
		return s.httpServer.ServeTLS(listener, cfg.Server.HTTPSCertFile, cfg.Server.HTTPSKeyFile)
	case tlsErr != nil:
		slog.Info("TLS configuration failed", "error", tlsErr)
		slog.Info("Serving without TLS", "address", cfg.Server.BindAddress)
		return s.httpServer.Serve(listener)
	case tlsConfig != nil:
		s.httpServer.TLSConfig = tlsConfig
		slog.Info("Serving with enhanced TLS", "address", cfg.Server.BindAddress, "min_version", tlsVersionName(tlsConfig.MinVersion))
		return s.httpServer.ServeTLS(listener, "", "")
	default:
		slog.Info("Serving without TLS", "address", cfg.Server.BindAddress)
		return s.httpServer.Serve(listener)
	}
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS13:
		return "TLS 1.3"
	}
	return "unknown"
}

// Start listens and serves until Stop.
func (s *Server) Start() {
	listener, err := s.Listen()
	if err != nil {
		pkgserver.Check(err, "Unable to start API server")
		return
	}
	s.Serve(listener)
	if s.env.Database.SessionFactory != nil {
		_ = s.env.Database.SessionFactory.Close()
	}
}

// Stop shuts the server down gracefully.
func (s *Server) Stop() error {
	return s.httpServer.Shutdown(context.Background())
}
