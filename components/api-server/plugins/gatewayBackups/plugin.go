package gatewayBackups

import (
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

type ServiceLocator func() GatewayBackupService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewGatewayBackupDao(&env.Database.SessionFactory)
	return func() GatewayBackupService {
		return NewGatewayBackupService(dao, events.Service(&env.Services))
	}
}

func Service(s *environments.Services) GatewayBackupService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("GatewayBackups"); obj != nil {
		return obj.(ServiceLocator)()
	}
	return nil
}

func init() {
	registry.RegisterService("GatewayBackups", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterRoutes("gateway_backups", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewGatewayBackupHandler(Service(envServices), extsearch.Service(envServices))
		router := routes.Resource(apiRouter, "gateway_backups").PathPrefix("/gateway_backups").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("gateway_backups", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterGatewayBackupServiceServer(grpcServer, NewGatewayBackupGRPCHandler(Service(envServices), extsearch.Service(envServices), brokerFunc))
	}, gatewayBackupGRPCResources())

	presenters.RegisterPath(GatewayBackup{}, "gateway_backups")
	presenters.RegisterPath(&GatewayBackup{}, "gateway_backups")
	presenters.RegisterKind(GatewayBackup{}, "GatewayBackup")
	presenters.RegisterKind(&GatewayBackup{}, "GatewayBackup")

	db.RegisterMigration(migration())
}

// gatewayBackupGRPCResources declares every GatewayBackupService method for
// authorization. The interceptor denies a method with no declared resource
// before HyperShell's authorizer runs, so the control plane's status write-back
// and snapshot read must be declared here (SEC-RBAC-38).
func gatewayBackupGRPCResources() authz.GRPCResources {
	service := pb.GatewayBackupService_ServiceDesc.ServiceName
	resources := authz.CRUDResources(service, "gateway_backups", "GatewayBackup", "GatewayBackups")
	method := func(name string) string { return "/" + service + "/" + name }
	resources[method("UpdateGatewayBackupStatus")] = authz.GRPCResource{Kind: "gateway_backups", Action: authz.ActionUpdate}
	resources[method("GetGatewayBackupSnapshot")] = authz.GRPCResource{Kind: "gateway_backups", Action: authz.ActionGet}
	return resources
}
