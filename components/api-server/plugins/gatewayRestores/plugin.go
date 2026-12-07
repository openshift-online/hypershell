package gatewayRestores

import (
	"net/http"

	"google.golang.org/grpc"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayBackups"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	"github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
)

type ServiceLocator func() GatewayRestoreService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewGatewayRestoreDao(&env.Database.SessionFactory)
	services := &env.Services
	deps := Dependencies{
		Backups:         func() gatewayBackups.GatewayBackupService { return gatewayBackups.Service(services) },
		Gateways:        func() gateways.GatewayService { return gateways.Service(services) },
		Placement:       func() gateways.PlacementResolver { return gateways.RestorePlacementResolver(services) },
		Clusters:        func() managedClusters.ManagedClusterService { return managedClusters.Service(services) },
		ServiceAccounts: func() serviceAccounts.Service { return serviceAccounts.ServiceFrom(services) },
	}
	return func() GatewayRestoreService {
		return NewGatewayRestoreService(dao, events.Service(services), db.NewAdvisoryLockFactory(env.Database.SessionFactory), deps)
	}
}

func Service(s *environments.Services) GatewayRestoreService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("GatewayRestores"); obj != nil {
		return obj.(ServiceLocator)()
	}
	return nil
}

func init() {
	registry.RegisterService("GatewayRestores", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterRoutes("gateway_restores", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewGatewayRestoreHandler(Service(envServices), extsearch.Service(envServices))
		router := routes.Resource(apiRouter, "gateway_restores").PathPrefix("/gateway_restores").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
		router.HandleFunc("/{id}/rebuild_sandboxes", h.RebuildSandboxes).Methods(http.MethodPost)
	})

	pkgserver.RegisterGRPCService("gateway_restores", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterGatewayRestoreServiceServer(grpcServer, NewGatewayRestoreGRPCHandler(Service(envServices), extsearch.Service(envServices), brokerFunc))
	}, gatewayRestoreGRPCResources())

	presenters.RegisterPath(GatewayRestore{}, "gateway_restores")
	presenters.RegisterPath(&GatewayRestore{}, "gateway_restores")
	presenters.RegisterKind(GatewayRestore{}, "GatewayRestore")
	presenters.RegisterKind(&GatewayRestore{}, "GatewayRestore")

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationAddProgress())
}

// gatewayRestoreGRPCResources declares every GatewayRestoreService method for
// authorization. The interceptor denies a method with no declared resource
// before HyperShell's authorizer runs, so the control plane's writes must be
// declared here (SEC-RBAC-38).
func gatewayRestoreGRPCResources() authz.GRPCResources {
	service := pb.GatewayRestoreService_ServiceDesc.ServiceName
	resources := authz.CRUDResources(service, "gateway_restores", "GatewayRestore", "GatewayRestores")
	method := func(name string) string { return "/" + service + "/" + name }
	for _, name := range []string{"UpdateGatewayRestoreStatus", "ReactivateGateway", "RestoreServiceAccountClients", "CompleteRestoredServiceAccounts"} {
		resources[method(name)] = authz.GRPCResource{Kind: "gateway_restores", Action: authz.ActionUpdate}
	}
	return resources
}
