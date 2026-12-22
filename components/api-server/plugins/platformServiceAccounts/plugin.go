package platformServiceAccounts

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/audit"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/plugins/events"
	"google.golang.org/grpc"
	"gorm.io/gorm"
)

const (
	serviceName = "PlatformServiceAccounts"
	// ResourceName is the REST collection and the RBAC resource.
	ResourceName = "platform_service_accounts"
)

type ServiceLocator func() Service

func NewServiceLocator(env *environments.Env) ServiceLocator {
	var once sync.Once
	var service Service
	return func() Service {
		once.Do(func() {
			provisioner, err := newControlPlaneProvisionerFromEnvironment()
			if err != nil {
				slog.Warn("platform service-account provisioner is not configured", "error", err)
			}
			issuer := ""
			if env.Config != nil && env.Config.Auth != nil {
				issuer = env.Config.Auth.JWTIssuer
			}
			dao := NewDaoWithEvents(&env.Database.SessionFactory, events.Service(&env.Services))
			RegisterCostCenterMetrics(&env.Database.SessionFactory)
			// A stopped account is refused even while its last token is valid.
			rbac.RegisterPlatformAccountGate(func(ctx context.Context, userID string) (bool, error) {
				account, err := dao.FindByUserID(ctx, userID)
				if err != nil || account == nil {
					return false, err
				}
				return account.DisabledAt == nil && (account.Status == StatusReady || account.Status == StatusDegraded), nil
			})
			rbac.RegisterPlatformAccountDirectory(accountDirectory{dao: dao})
			service = NewService(
				dao,
				roleBindings.Service(&env.Services),
				users.Service(&env.Services),
				provisioner,
				directory.FromEnvironment(),
				db.NewAdvisoryLockFactory(env.Database.SessionFactory),
				issuer,
			)
			if provisioner != nil && provisioner.Configured() {
				go runReconciler(service, reconcileInterval())
			}
		})
		return service
	}
}

func ServiceFrom(s *environments.Services) Service {
	if s == nil {
		return nil
	}
	if object := s.GetService(serviceName); object != nil {
		return object.(ServiceLocator)()
	}
	return nil
}

func init() {
	// Service accounts are sensitive, so record reads as well as writes (SEC-AUD-03).
	audit.RecordReads(ResourceName)

	registry.RegisterService(serviceName, func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterRoutes("platformServiceAccounts", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		handler := NewHandler(ServiceFrom(services.(*environments.Services)))
		router := routes.Resource(apiRouter, ResourceName).PathPrefix("/" + ResourceName).Subrouter()
		router.HandleFunc("", handler.List).Methods(http.MethodGet)
		router.HandleFunc("", handler.Create).Methods(http.MethodPost)
		router.HandleFunc("/{id}", handler.Get).Methods(http.MethodGet)
		router.HandleFunc("/{id}", handler.Update).Methods(http.MethodPatch)
		router.HandleFunc("/{id}", handler.Delete).Methods(http.MethodDelete)
		router.HandleFunc("/{id}/regenerate_secret", handler.RegenerateSecret).Methods(http.MethodPost)
		router.HandleFunc("/{id}/disable", handler.Disable).Methods(http.MethodPost)
		router.HandleFunc("/{id}/enable", handler.Enable).Methods(http.MethodPost)
		router.HandleFunc("/{id}/gateways", handler.ListGateways).Methods(http.MethodGet)
		router.HandleFunc("/{id}/owners", handler.ListOwners).Methods(http.MethodGet)
		router.HandleFunc("/{id}/owners", handler.AddOwnerByUsername).Methods(http.MethodPost)
		// /owners/directory is a fixed path; no GET /owners/{user_id} exists.
		router.HandleFunc("/{id}/owners/directory", handler.SearchOwnerDirectory).Methods(http.MethodGet)
		router.HandleFunc("/{id}/owners/{user_id}", handler.AddOwner).Methods(http.MethodPut)
		router.HandleFunc("/{id}/owners/{user_id}", handler.RemoveOwner).Methods(http.MethodDelete)
	})

	pkgserver.RegisterGRPCService("platform_service_accounts", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		pb.RegisterPlatformServiceAccountServiceServer(grpcServer, newImportGRPCHandler(func() (*importService, error) {
			return newImportService(ServiceFrom(envServices))
		}))
	}, importGRPCResources())

	// The identity reconciler of imported accounts (PLAT-PSA-29): only a
	// registered control-plane identity may call it (SEC-RBAC-09).
	pkgserver.RegisterGRPCService("platform_service_account_identity", func(grpcServer *grpc.Server, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		brokerFunc := func() *pkgserver.EventBroker {
			if obj := envServices.GetService("EventBroker"); obj != nil {
				if broker, ok := obj.(*pkgserver.EventBroker); ok {
					return broker
				}
			}
			return nil
		}
		pb.RegisterPlatformServiceAccountIdentityServiceServer(grpcServer, newIdentityGRPCHandler(func() (*identityService, error) {
			return newIdentityService(ServiceFrom(envServices))
		}, brokerFunc))
	}, identityGRPCResources())

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationImportedAccounts())
	db.RegisterMigration(migrationIdentityLifecycle())
	db.RegisterMigration(migrationAddSourceCommit())
	db.RegisterMigration(migrationAddSourcePath())
	db.RegisterMigration(migrationAddSubjectEvents())
}

// importGRPCResources declares every method of the import write path
// (PLAT-PSA-28). It has no Watch method, and Disable is an update.
func importGRPCResources() authz.GRPCResources {
	service := pb.PlatformServiceAccountService_ServiceDesc.ServiceName
	resources := authz.CRUDResources(service, ResourceName, "PlatformServiceAccount", "PlatformServiceAccounts")
	delete(resources, "/"+service+"/WatchPlatformServiceAccounts")
	resources["/"+service+"/DisablePlatformServiceAccount"] = authz.GRPCResource{Kind: ResourceName, Action: authz.ActionUpdate}
	return resources
}

// identityGRPCResources declares the three methods of the identity reconciler
// service (PLAT-PSA-29).
func identityGRPCResources() authz.GRPCResources {
	service := "/" + pb.PlatformServiceAccountIdentityService_ServiceDesc.ServiceName + "/"
	return authz.GRPCResources{
		service + "ListImportedPlatformServiceAccounts":  {Kind: ResourceName, Action: authz.ActionList},
		service + "WatchImportedPlatformServiceAccounts": {Kind: ResourceName, Action: authz.ActionWatch},
		service + "ReportPlatformServiceAccountIdentity": {Kind: ResourceName, Action: authz.ActionUpdate},
	}
}

func reconcileInterval() time.Duration {
	const fallback = 30 * time.Second
	value := os.Getenv("HYPERSHELL_SERVICE_ACCOUNT_RECONCILE_INTERVAL_SECONDS")
	if value == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 1 || seconds > 60 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func runReconciler(service Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), interval)
		if err := service.ReconcileOnce(ctx); err != nil {
			slog.WarnContext(ctx, "platform service-account reconciliation failed", "error", err)
		}
		cancel()
		<-ticker.C
	}
}

// accountDirectory lets the gateway access plugin resolve an account without
// importing this plugin (PLAT-PSA-09).
type accountDirectory struct{ dao Dao }

func identityOf(account *PlatformServiceAccount) (rbac.PlatformAccountIdentity, bool) {
	if account == nil || account.UserID == nil || *account.UserID == "" {
		return rbac.PlatformAccountIdentity{}, false
	}
	return rbac.PlatformAccountIdentity{
		AccountID: account.ID, UserID: *account.UserID, Subject: account.Subject,
		Active: account.DisabledAt == nil && (account.Status == StatusReady || account.Status == StatusDegraded),
	}, true
}

func (d accountDirectory) ByAccountID(ctx context.Context, accountID string) (rbac.PlatformAccountIdentity, bool, error) {
	account, err := d.dao.Get(ctx, accountID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return rbac.PlatformAccountIdentity{}, false, nil
	}
	if err != nil {
		return rbac.PlatformAccountIdentity{}, false, err
	}
	identity, found := identityOf(account)
	return identity, found, nil
}

func (d accountDirectory) ByUserID(ctx context.Context, userID string) (rbac.PlatformAccountIdentity, bool, error) {
	account, err := d.dao.FindByUserID(ctx, userID)
	if err != nil {
		return rbac.PlatformAccountIdentity{}, false, err
	}
	identity, found := identityOf(account)
	return identity, found, nil
}
