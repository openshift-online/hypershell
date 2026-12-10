package environments

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	pkgenv "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

type DevOidcEnvImpl struct {
	Env *pkgenv.Env
}

var _ pkgenv.EnvironmentImpl = &DevOidcEnvImpl{}

func (e *DevOidcEnvImpl) OverrideDatabase(c *pkgenv.Database) error {
	factory, err := newPooledSessionFactory(e.Env.Config.Database)
	if err != nil {
		return err
	}
	c.SessionFactory = factory
	return nil
}

func (e *DevOidcEnvImpl) OverrideConfig(c *config.ApplicationConfig) error {
	c.Server.EnableHTTPS = false
	return nil
}

func (e *DevOidcEnvImpl) OverrideServices(s *pkgenv.Services) error {
	return nil
}

func (e *DevOidcEnvImpl) OverrideHandlers(h *pkgenv.Handlers) error {
	return nil
}

func (e *DevOidcEnvImpl) OverrideClients(c *pkgenv.Clients) error {
	return nil
}

func (e *DevOidcEnvImpl) Flags() map[string]string {
	return map[string]string{
		"log-level":            "debug",
		"enable-jwt":           "true",
		"enable-authz":         "false",
		"enable-https":         "false",
		"enable-metrics-https": "false",
		"api-server-hostname":  "localhost",
		"auth-bypass-paths":    "/healthcheck,/metrics,/api/hypershell/v1/openapi,/openapi,/api/hypershell/v1/ci/token",
		"auth-bypass-methods":  "/grpc.health.v1.Health/,/grpc.reflection.v1alpha.ServerReflection/",
	}
}

// OverrideAuthorizer returns HyperShell's RBAC policy (pkg/rbac).
func (e *DevOidcEnvImpl) OverrideAuthorizer(env *pkgenv.Env) (authz.Authorizer, error) {
	return rbac.ForEnvironment(env)
}
