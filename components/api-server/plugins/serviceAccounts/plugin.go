package serviceAccounts

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/routes"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/audit"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/registry"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
)

type ServiceLocator func() Service

func NewServiceLocator(env *environments.Env) ServiceLocator {
	var once sync.Once
	var service Service
	locator := ServiceLocator(func() Service {
		once.Do(func() {
			provisioner, err := newControlPlaneProvisionerFromEnvironment()
			if err != nil {
				slog.Warn("OpenShell gateway service-account provisioner is not configured", "error", err)
			}
			service = NewService(
				NewServiceAccountDao(&env.Database.SessionFactory),
				gateways.Service(&env.Services),
				roleBindings.Service(&env.Services),
				provisioner,
				defaultWorkspaceBootstrap.ServiceFrom(&env.Services),
				db.NewAdvisoryLockFactory(env.Database.SessionFactory),
			)
			if provisioner != nil && provisioner.Configured() {
				go runReconciler(service, reconcileInterval())
			}
		})
		return service
	})
	gateways.RegisterDeletionCleaner(func(ctx context.Context, gatewayID string, finalize func(context.Context) error) error {
		return locator().CleanupGateway(ctx, gatewayID, finalize)
	})
	return locator
}

func ServiceFrom(s *environments.Services) Service {
	if s == nil {
		return nil
	}
	if object := s.GetService("OpenShellGatewayServiceAccounts"); object != nil {
		return object.(ServiceLocator)()
	}
	return nil
}

func init() {
	// Service accounts are sensitive, so record reads as well as writes (SEC-AUD-03).
	audit.RecordReads("service_accounts")

	registry.RegisterService("OpenShellGatewayServiceAccounts", func(env interface{}) interface{} {
		return NewServiceLocator(env.(*environments.Env))
	})

	pkgserver.RegisterRoutes("openShellGatewayServiceAccounts", func(apiRouter *pkgserver.APIRouter, services pkgserver.ServicesInterface) {
		envServices := services.(*environments.Services)
		handler := NewHandler(ServiceFrom(envServices))
		router := routes.Resource(apiRouter, "service_accounts").PathPrefix("/gateways/{gateway_id}/service_accounts").Subrouter()
		router.HandleFunc("", handler.List).Methods(http.MethodGet)
		router.HandleFunc("", handler.Create).Methods(http.MethodPost)
		router.HandleFunc("/{service_account_id}", handler.Get).Methods(http.MethodGet)
		router.HandleFunc("/{service_account_id}", handler.Delete).Methods(http.MethodDelete)
		router.HandleFunc("/{service_account_id}/revoke", handler.Revoke).Methods(http.MethodPost)
		router.HandleFunc("/{service_account_id}/role", handler.UpdateRole).Methods(http.MethodPost)
	})

	db.RegisterMigration(migration())
	db.RegisterMigration(migrationAddAuditPreviousRole())
	db.RegisterMigration(migrationAddRestoreOldSubject())
}

func reconcileInterval() time.Duration {
	value := os.Getenv("HYPERSHELL_SERVICE_ACCOUNT_RECONCILE_INTERVAL_SECONDS")
	if value == "" {
		return 30 * time.Second
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 1 || seconds > 60 {
		return 30 * time.Second
	}
	return time.Duration(seconds) * time.Second
}

func runReconciler(service Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), interval)
		if err := service.ReconcileOnce(ctx); err != nil {
			slog.WarnContext(ctx, "OpenShell gateway service-account reconciliation failed", "error", err)
		}
		cancel()
		<-ticker.C
	}
}
