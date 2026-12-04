package gatewayRestores

import (
	"net/http"

	"google.golang.org/grpc"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/controllers"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/generic"
)

type ServiceLocator func() GatewayRestoreService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	return func() GatewayRestoreService {
		return NewGatewayRestoreService(
			db.NewAdvisoryLockFactory(env.Database.SessionFactory),
			NewGatewayRestoreDao(&env.Database.SessionFactory),
			events.Service(&env.Services),
			generic.Service(&env.Services),
		)
	}
}

func Service(s *environments.Services) GatewayRestoreService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("GatewayRestores"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

func init() {
	registry.RegisterService("GatewayRestores", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterRoutes("gatewayRestores", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		gatewayRestoreHandler := NewGatewayRestoreHandler(Service(envServices))

		gatewayRestoresRouter := apiRouter.Resource("gateway_restores").PathPrefix("/gateway_restores").Subrouter()
		gatewayRestoresRouter.HandleFunc("", gatewayRestoreHandler.List).Methods(http.MethodGet)
		gatewayRestoresRouter.HandleFunc("/{id}", gatewayRestoreHandler.Get).Methods(http.MethodGet)
		gatewayRestoresRouter.HandleFunc("", gatewayRestoreHandler.Create).Methods(http.MethodPost)
		gatewayRestoresRouter.HandleFunc("/{id}", gatewayRestoreHandler.Patch).Methods(http.MethodPatch)
		gatewayRestoresRouter.HandleFunc("/{id}", gatewayRestoreHandler.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterController("GatewayRestores", func(manager *controllers.KindControllerManager, services pkgserver.ServicesInterface) {
		gatewayRestoreServices := Service(services.(*environments.Services))

		manager.Add(&controllers.ControllerConfig{
			Source: "GatewayRestores",
			Handlers: map[api.EventType][]controllers.ControllerHandlerFunc{
				api.CreateEventType: {gatewayRestoreServices.OnUpsert},
				api.UpdateEventType: {gatewayRestoreServices.OnUpsert},
				api.DeleteEventType: {gatewayRestoreServices.OnDelete},
			},
		})
	})

	pkgserver.RegisterGRPCService("gatewayRestores", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		gatewayRestoreService := Service(envServices)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterGatewayRestoreServiceServer(grpcServer, NewGatewayRestoreGRPCHandler(gatewayRestoreService, brokerFunc))
	}, authz.CRUDResources(pb.GatewayRestoreService_ServiceDesc.ServiceName, "gateway_restores", "GatewayRestore", "GatewayRestores"))

	presenters.RegisterPath(GatewayRestore{}, "gateway_restores")
	presenters.RegisterPath(&GatewayRestore{}, "gateway_restores")
	presenters.RegisterKind(GatewayRestore{}, "GatewayRestore")
	presenters.RegisterKind(&GatewayRestore{}, "GatewayRestore")

	db.RegisterMigration(migration())
}
