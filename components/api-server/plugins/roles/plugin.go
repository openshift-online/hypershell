package roles

import (
	"net/http"

	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
)

type ServiceLocator func() RoleService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	return func() RoleService {
		return NewRoleService(
			NewRoleDao(&env.Database.SessionFactory),
		)
	}
}

func Service(s *environments.Services) RoleService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("Roles"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

func init() {
	registry.RegisterService("Roles", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterRoutes("roles", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		roleHandler := NewRoleHandler(Service(envServices), extsearch.Service(envServices))

		rolesRouter := routes.Resource(apiRouter, "roles").PathPrefix("/roles").Subrouter()
		rolesRouter.HandleFunc("", roleHandler.List).Methods(http.MethodGet)
		rolesRouter.HandleFunc("/{id}", roleHandler.Get).Methods(http.MethodGet)
	})

	presenters.RegisterPath(Role{}, "roles")
	presenters.RegisterPath(&Role{}, "roles")
	presenters.RegisterKind(Role{}, "Role")
	presenters.RegisterKind(&Role{}, "Role")

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationSeedBuiltInRoles())
	db.RegisterMigration(migrationAddPlatformAdminRole())
	db.RegisterMigration(migrationSeedManagedClusterRegistrarRole())
	db.RegisterMigration(migrationAddGatewayAdminRole())
	db.RegisterMigration(migrationAddGatewayDedicatedRouteCreatorRole())
	db.RegisterMigration(migrationAddGatewayOperatorWorkspaceCreatorRole())
	db.RegisterMigration(migrationAddCIFederationAdminRole())
	db.RegisterMigration(migrationAddCIFederationGrantorRole())
	db.RegisterMigration(migrationAddFleetReaderRole())
	db.RegisterMigration(migrationAddPlatformPolicyAdminRole())
	db.RegisterMigration(migrationAddGatewayClusterTargetingRole())
	db.RegisterMigration(migrationAddDashboardViewerRole())
	db.RegisterMigration(migrationRemoveGatewayOperatorWorkspaceCreatorRole())
}
