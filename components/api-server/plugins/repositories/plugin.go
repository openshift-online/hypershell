package repositories

import (
	"log/slog"
	"net/http"

	"google.golang.org/grpc"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
)

type ServiceLocator func() RepositoryService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewRepositoryDao(&env.Database.SessionFactory)
	return func() RepositoryService {
		return NewRepositoryService(dao, events.Service(&env.Services))
	}
}

func Service(s *environments.Services) RepositoryService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("Repositories"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

func init() {
	registry.RegisterService("Repositories", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterPrefixedRoutes("repositories", "ext", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewRepositoryHandler(Service(envServices), extsearch.Service(envServices))

		router := routes.Resource(apiRouter, "repositories").PathPrefix("/repositories").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Patch).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("repositories", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterRepositoryServiceServer(grpcServer, NewRepositoryGRPCHandler(Service(envServices), extsearch.Service(envServices), brokerFunc))
	}, authz.CRUDResources(pb.RepositoryService_ServiceDesc.ServiceName, "repositories", "Repository", "Repositories"))

	presenters.RegisterPath(Repository{}, "repositories")
	presenters.RegisterPath(&Repository{}, "repositories")
	presenters.RegisterKind(Repository{}, "Repository")
	presenters.RegisterKind(&Repository{}, "Repository")

	// Search and orderBy accept only the columns that the REST representation
	// returns (STD-API-04).
	if err := extsearch.RegisterKind(func(m *Repository) (interface{}, error) { return PresentRepository(m), nil },
		"id", "created_at", "updated_at", "name", "url", "provider",
		"secret_source_id", "default_branch", "import_path", "status",
	); err != nil {
		slog.Error("Could not register Repository searchable fields; every search and orderBy field will be refused", "error", err)
	}

	db.RegisterMigration(migration())
}
