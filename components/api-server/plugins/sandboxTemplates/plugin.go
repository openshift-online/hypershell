package sandboxTemplates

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

type ServiceLocator func() SandboxTemplateService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewSandboxTemplateDao(&env.Database.SessionFactory)
	return func() SandboxTemplateService {
		return NewSandboxTemplateService(dao, events.Service(&env.Services))
	}
}

func Service(s *environments.Services) SandboxTemplateService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("SandboxTemplates"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

func init() {
	registry.RegisterService("SandboxTemplates", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterPrefixedRoutes("sandboxTemplates", "ext", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewSandboxTemplateHandler(Service(envServices), extsearch.Service(envServices))

		router := routes.Resource(apiRouter, "sandbox_templates").PathPrefix("/sandbox_templates").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Patch).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("sandboxTemplates", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		pb.RegisterSandboxTemplateServiceServer(grpcServer, NewSandboxTemplateGRPCHandler(Service(envServices), extsearch.Service(envServices), brokerFunc))
	}, authz.CRUDResources(pb.SandboxTemplateService_ServiceDesc.ServiceName, "sandbox_templates", "SandboxTemplate", "SandboxTemplates"))

	presenters.RegisterPath(SandboxTemplate{}, "sandbox_templates")
	presenters.RegisterPath(&SandboxTemplate{}, "sandbox_templates")
	presenters.RegisterKind(SandboxTemplate{}, "SandboxTemplate")
	presenters.RegisterKind(&SandboxTemplate{}, "SandboxTemplate")

	// Search and orderBy accept only the columns that the REST representation
	// returns (STD-API-04).
	if err := extsearch.RegisterKind(func(m *SandboxTemplate) (interface{}, error) { return PresentSandboxTemplate(m), nil },
		"id", "created_at", "updated_at", "name", "image", "name_prefix", "policy",
		"repository_id", "status", "source_commit_sha", "source_path",
	); err != nil {
		slog.Error("Could not register SandboxTemplate searchable fields; every search and orderBy field will be refused", "error", err)
	}

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationAddRepositoryOwnership())
	db.RegisterMigration(migrationAddSourceCommit())
	db.RegisterMigration(migrationAddSourcePath())
}
