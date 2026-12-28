package ciTrusts

import (
	"context"
	"log/slog"
	"net/http"

	"google.golang.org/grpc"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/hypershell/components/api-server/plugins/managedClusters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
)

type ServiceLocator func() CITrustService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	dao := NewCITrustDao(&env.Database.SessionFactory)
	RegisterRevocationMetrics(dao)
	return func() CITrustService {
		return NewCITrustService(dao, events.Service(&env.Services))
	}
}

func Service(s *environments.Services) CITrustService {
	if s == nil {
		return nil
	}
	if obj := s.GetService("CITrusts"); obj != nil {
		locator := obj.(ServiceLocator)
		return locator()
	}
	return nil
}

// clusterSubjectResolver adapts the managedClusters service to the
// rbac.RegisteredClusterResolver that classifies a watch caller as a control
// plane. It looks the service up per call; a nil service means no caller is a
// control plane.
type clusterSubjectResolver struct {
	services *environments.Services
}

func (r clusterSubjectResolver) RegisteredClusterIDForSubject(ctx context.Context, subject string) (string, bool, error) {
	svc := managedClusters.Service(r.services)
	if svc == nil {
		return "", false, nil
	}
	cluster, svcErr := svc.FindRegisteredBySubject(ctx, subject)
	if svcErr != nil {
		return "", false, svcErr
	}
	if cluster == nil {
		return "", false, nil
	}
	return cluster.ID, true, nil
}

func init() {
	registry.RegisterService("CITrusts", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterPrefixedRoutes("ci_trusts", "ext", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewCITrustHandler(Service(envServices), extsearch.Service(envServices), newTenancyAuthorizer(envServices))

		router := routes.Resource(apiRouter, "ci_trusts").PathPrefix("/ci_trusts").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		// Registered before /{id} so that "options" is not read as an id
		// (PLAT-CITR-27).
		router.HandleFunc("/options", h.Options).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Patch).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("ci_trusts", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				return obj.(*pkgserver.EventBroker)
			}
			return nil
		}
		handler := &ciTrustGRPCHandler{service: Service(envServices), generic: extsearch.Service(envServices), brokerFunc: brokerFunc}
		if rbac.Enforced() {
			resolver := clusterSubjectResolver{services: envServices}
			handler.controlPlaneCaller = func(ctx context.Context) (bool, error) {
				return rbac.IsRegisteredClusterCallerGRPC(ctx, resolver)
			}
		}
		pb.RegisterCITrustServiceServer(grpcServer, handler)
	}, ciTrustGRPCResources())

	presenters.RegisterPath(CITrust{}, "ci_trusts")
	presenters.RegisterPath(&CITrust{}, "ci_trusts")
	presenters.RegisterKind(CITrust{}, "CITrust")
	presenters.RegisterKind(&CITrust{}, "CITrust")

	// Search and orderBy accept only the columns that the REST representation
	// returns (STD-API-04).
	if err := extsearch.RegisterKind(func(m *CITrust) (interface{}, error) { return PresentCITrust(m), nil },
		"id", "created_at", "updated_at", "name", "ci_provider_id", "gateway_id",
		"subject_repository", "subject_project_path", "subject_ref",
		"subject_environment", "subject_ref_protected", "subject_workflow_ref", "subject_events",
		"role", "repository_id", "status_exchange_endpoint", "status_workspace",
		"status_workflow_hint", "registered_repository_id", "source_commit_sha", "source_path",
	); err != nil {
		slog.Error("Could not register CITrust searchable fields; every search and orderBy field will be refused", "error", err)
	}

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationConverge())
	db.RegisterMigration(migrationAddName())
	db.RegisterMigration(migrationAddRepositoryOwnership())
	db.RegisterMigration(migrationAddSubjectWorkflowRef())
	db.RegisterMigration(migrationAddRegisteredRepository())
	db.RegisterMigration(migrationAddSourceCommit())
	db.RegisterMigration(migrationAddSourcePath())
	db.RegisterMigration(migrationAddSubjectEvents())
	db.RegisterMigration(migrationAddRevocation())
	db.RegisterMigration(migrationTombstoneTrustsOfDeletedGateways())
}

// ciTrustGRPCResources declares every CITrustService method for authorization.
// The interceptor denies a method with no declared resource before HyperShell's
// authorizer runs, so the control-plane-only revocation calls of PLAT-CITR-29
// are declared here; SEC-RBAC-27 then limits them to the control plane.
func ciTrustGRPCResources() authz.GRPCResources {
	resources := authz.CRUDResources(pb.CITrustService_ServiceDesc.ServiceName, "ci_trusts", "CITrust", "CITrusts")
	method := func(name string) string { return "/" + pb.CITrustService_ServiceDesc.ServiceName + "/" + name }
	resources[method("ListPendingCITrustRevocations")] = authz.GRPCResource{Kind: "ci_trusts", Action: authz.ActionList}
	resources[method("FinalizeCITrustDeletion")] = authz.GRPCResource{Kind: "ci_trusts", Action: authz.ActionUpdate}
	return resources
}
