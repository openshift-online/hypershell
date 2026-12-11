package workspaceMemberships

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

type ServiceLocator func() WorkspaceMembershipService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewWorkspaceMembershipDao(&env.Database.SessionFactory)
	return func() WorkspaceMembershipService {
		return NewWorkspaceMembershipService(dao, events.Service(&env.Services))
	}
}

func Service(s *environments.Services) WorkspaceMembershipService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("WorkspaceMemberships"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

func init() {
	registry.RegisterService("WorkspaceMemberships", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterPrefixedRoutes("workspaceMemberships", "ext", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewWorkspaceMembershipHandler(Service(envServices), extsearch.Service(envServices))

		router := routes.Resource(apiRouter, "workspace_memberships").PathPrefix("/workspace_memberships").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Patch).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("workspaceMemberships", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterWorkspaceMembershipServiceServer(grpcServer, NewWorkspaceMembershipGRPCHandler(Service(envServices), extsearch.Service(envServices), brokerFunc))
	}, authz.CRUDResources(pb.WorkspaceMembershipService_ServiceDesc.ServiceName, "workspace_memberships", "WorkspaceMembership", "WorkspaceMemberships"))

	presenters.RegisterPath(WorkspaceMembership{}, "workspace_memberships")
	presenters.RegisterPath(&WorkspaceMembership{}, "workspace_memberships")
	presenters.RegisterKind(WorkspaceMembership{}, "WorkspaceMembership")
	presenters.RegisterKind(&WorkspaceMembership{}, "WorkspaceMembership")

	// Search and orderBy accept only the columns that the REST representation
	// returns (STD-API-04).
	if err := extsearch.RegisterKind(func(m *WorkspaceMembership) (interface{}, error) { return PresentWorkspaceMembership(m), nil },
		"id", "created_at", "updated_at", "name", "workspace_id", "subject",
		"role",
	); err != nil {
		slog.Error("Could not register WorkspaceMembership searchable fields; every search and orderBy field will be refused", "error", err)
	}

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationAddName())
}
