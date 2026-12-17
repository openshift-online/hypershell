package ciProviders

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

type ServiceLocator func() CIProviderService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewCIProviderDao(&env.Database.SessionFactory)
	return func() CIProviderService {
		return NewCIProviderService(dao, events.Service(&env.Services))
	}
}

func Service(s *environments.Services) CIProviderService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("CIProviders"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

func init() {
	registry.RegisterService("CIProviders", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterPrefixedRoutes("ci_providers", "ext", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewCIProviderHandler(Service(envServices), extsearch.Service(envServices))

		router := routes.Resource(apiRouter, "ci_providers").PathPrefix("/ci_providers").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Patch).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("ci_providers", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterCIProviderServiceServer(grpcServer, NewCIProviderGRPCHandler(Service(envServices), extsearch.Service(envServices), brokerFunc))
	}, authz.CRUDResources(pb.CIProviderService_ServiceDesc.ServiceName, "ci_providers", "CIProvider", "CIProviders"))

	presenters.RegisterPath(CIProvider{}, "ci_providers")
	presenters.RegisterPath(&CIProvider{}, "ci_providers")
	presenters.RegisterKind(CIProvider{}, "CIProvider")
	presenters.RegisterKind(&CIProvider{}, "CIProvider")

	// Search and orderBy accept only the columns that the REST representation
	// returns (STD-API-04).
	// conditions is returned as status.conditions (PLAT-DATA-24).
	presentSearchable := func(m *CIProvider) (interface{}, error) {
		p, serr := PresentCIProvider(m)
		if serr != nil {
			return nil, serr
		}
		return p, nil
	}
	if err := extsearch.RegisterKind(presentSearchable,
		"id", "created_at", "updated_at", "name", "forge", "issuer", "jwks_url",
		"audience", "idp_alias", "status_idp_alias", "conditions",
	); err != nil {
		slog.Error("Could not register CIProvider searchable fields; every search and orderBy field will be refused", "error", err)
	}

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationConverge())
	db.RegisterMigration(migrationAddName())
	db.RegisterMigration(migrationPartialIssuerIndex())
	db.RegisterMigration(migrationAddIdpAlias())
	db.RegisterMigration(migrationAddConditions())
}
