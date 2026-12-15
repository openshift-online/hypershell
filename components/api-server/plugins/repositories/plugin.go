package repositories

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"google.golang.org/grpc"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	trexservices "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
)

type ServiceLocator func() RepositoryService

func NewServiceLocator(env *environments.Env) ServiceLocator {
	sessionFactory := &env.Database.SessionFactory
	dao := NewRepositoryDao(sessionFactory)
	var once sync.Once
	var owners ownerChecker
	remover := newEnvRemover(env)
	return func() RepositoryService {
		once.Do(func() {
			resolver := ownerResolverOverride
			if resolver == nil {
				resolver = directory.FromEnvironment()
			}
			owners = directoryOwnerChecker{resolver: resolver, isAccount: accountUsernameLookupFrom(sessionFactory)}
		})
		return newRepositoryService(dao, events.Service(&env.Services), owners, remover)
	}
}

// ownerResolverOverride, when set before the service is first built, is the
// directory that validates registration owners (PLAT-DATA-39). Tests install a
// fake.
var ownerResolverOverride directory.Resolver

// SetOwnerResolverForTest installs the owner directory of the tests.
func SetOwnerResolverForTest(r directory.Resolver) { ownerResolverOverride = r }

// accountUsernameLookupFrom reports whether a username is the account user of
// any PlatformServiceAccount, also a deleted one (PLAT-DATA-39, "Owner
// validation").
func accountUsernameLookupFrom(sessionFactory *db.SessionFactory) accountUsernameLookup {
	return func(ctx context.Context, username string) (bool, error) {
		var count int64
		err := (*sessionFactory).New(ctx).Raw(
			`SELECT count(*) FROM platform_service_accounts psa JOIN users u ON u.id = psa.user_id WHERE lower(u.username) = lower(?)`,
			username).Scan(&count).Error
		if err != nil {
			return false, err
		}
		return count > 0, nil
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
	// A list search or sort by the challenge would reveal it one character at
	// a time to a caller who may not read it (PLAT-DATA-41, "Challenge
	// visibility").
	trexservices.SearchDisallowedFields["Repository"] = map[string]string{"challenge": "challenge"}

	registry.RegisterService("Repositories", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterPrefixedRoutes("repositories", "ext", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		h := NewRepositoryHandler(Service(envServices), extsearch.Service(envServices), newAccessResolver(envServices))

		router := routes.Resource(apiRouter, "repositories").PathPrefix("/repositories").Subrouter()
		router.HandleFunc("", h.List).Methods(http.MethodGet)
		router.HandleFunc("/{id}", h.Get).Methods(http.MethodGet)
		router.HandleFunc("", h.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", h.Patch).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", h.Delete).Methods(http.MethodDelete)
		router.HandleFunc("/{id}/verify", h.Verify).Methods(http.MethodPost)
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
	}, repositoryGRPCResources())

	presenters.RegisterPath(Repository{}, "repositories")
	presenters.RegisterPath(&Repository{}, "repositories")
	presenters.RegisterKind(Repository{}, "Repository")
	presenters.RegisterKind(&Repository{}, "Repository")

	// Search and orderBy accept only the columns that the REST representation
	// returns (STD-API-04). The challenge is never searchable, even for a caller
	// who may read it (PLAT-DATA-41), so the representation used here omits it.
	// owners is returned only as a parsed list, and the pull request columns
	// only in some states, so none of them is searchable.
	if err := extsearch.RegisterKind(func(m *Repository) (interface{}, error) { return PresentRepository(m, view{}, false), nil },
		"id", "created_at", "updated_at", "name", "url", "provider",
		"secret_source_id", "default_branch", "import_path", "status",
		"registrant", "verification_state", "verification_reason",
		"forge_repository_id", "forge_owner_id", "forge_full_name", "forge_default_branch",
		"verified_at", "verified_commit_sha", "verification_requested_at",
		"last_checked_at", "last_check_reason", "last_check_message",
		"verification_request_answered_at",
	); err != nil {
		slog.Error("Could not register Repository searchable fields; every search and orderBy field will be refused", "error", err)
	}

	db.RegisterMigration(migration())
	db.RegisterMigration(verificationMigration())
	db.RegisterMigration(pullRequestDisplayMigration())
	db.RegisterMigration(lastCheckMigration())
}

// repositoryGRPCResources declares every RepositoryService method: the
// interceptor denies a method with no declared resource before the HyperShell
// authorizer runs. ReportRepositoryObservation is the control plane's
// observation report (PLAT-DATA-40).
func repositoryGRPCResources() authz.GRPCResources {
	resources := authz.CRUDResources(pb.RepositoryService_ServiceDesc.ServiceName, "repositories", "Repository", "Repositories")
	resources[pb.RepositoryService_ReportRepositoryObservation_FullMethodName] = authz.GRPCResource{Kind: "repositories", Action: authz.ActionUpdate}
	return resources
}
