package repositories

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"

	"github.com/openshift-online/hypershell/components/api-server/plugins/ciTrusts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/inferenceRoutes"
	"github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/hypershell/components/api-server/plugins/providerBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/providerSpecs"
	"github.com/openshift-online/hypershell/components/api-server/plugins/sandboxTemplates"
	"github.com/openshift-online/hypershell/components/api-server/plugins/secretSources"
)

// importedResourceRemover removes one imported resource of a Repository with
// the delete of its Kind, so the cleanup of that Kind runs as for every other
// delete of it (PLAT-DATA-46, "Removal"). It returns errRemovalPending when
// the removal started and is not complete yet, and any other error when the
// removal failed.
type importedResourceRemover interface {
	Remove(ctx context.Context, repositoryID string, r ImportedResource) error
}

// removalTimeout bounds the removal of one imported resource, which can
// include Keycloak and gateway service-account cleanup.
const removalTimeout = 60 * time.Second

// envRemover removes imported resources through the services of the
// environment. Each removal commits in a transaction of its own, so a later
// failure, which rolls the request transaction back, keeps what was removed:
// a removal can have effects outside the database (Keycloak) that a rollback
// cannot undo.
type envRemover struct {
	env            *environments.Services
	sessionFactory db.SessionFactory
}

func newEnvRemover(env *environments.Env) importedResourceRemover {
	return &envRemover{env: &env.Services, sessionFactory: env.Database.SessionFactory}
}

func (e *envRemover) Remove(ctx context.Context, repositoryID string, r ImportedResource) (err error) {
	// A fresh context carries no request transaction and no request TxResult;
	// ctx still bounds the wait.
	detached, cancel := context.WithTimeout(context.Background(), removalTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	if username := auth.GetUsernameFromContext(ctx); username != "" {
		detached = auth.SetUsernameContext(detached, username)
	}
	txCtx, err := db.NewContext(detached, e.sessionFactory)
	if err != nil {
		return fmt.Errorf("open the removal transaction: %w", err)
	}
	defer func() {
		if err != nil && !stderrors.Is(err, errRemovalPending) {
			db.MarkForRollback(txCtx, err)
		}
		if resolveErr := db.ResolveErr(txCtx); resolveErr != nil && (err == nil || stderrors.Is(err, errRemovalPending)) {
			err = fmt.Errorf("commit the removal: %w", resolveErr)
		}
	}()
	return e.remove(txCtx, repositoryID, r)
}

func (e *envRemover) remove(ctx context.Context, repositoryID string, r ImportedResource) error {
	var svcErr *errors.ServiceError
	switch r.Kind {
	case kindPlatformServiceAccount:
		svc := platformServiceAccounts.ServiceFrom(e.env)
		if svc == nil {
			return fmt.Errorf("the platform service-account service is not available")
		}
		pending, err := platformServiceAccounts.DeleteImportedForRepository(ctx, svc, repositoryID, r.ID)
		if err != nil {
			return err
		}
		if pending {
			return errRemovalPending
		}
		return nil
	case kindCITrust:
		svcErr = deleteWith(ctx, ciTrusts.Service(e.env), r.ID)
	case kindGateway:
		svcErr = deleteWith(ctx, gateways.Service(e.env), r.ID)
	case kindSandboxTemplate:
		svcErr = deleteWith(ctx, sandboxTemplates.Service(e.env), r.ID)
	case kindInferenceRoute:
		svcErr = deleteWith(ctx, inferenceRoutes.Service(e.env), r.ID)
	case kindProviderBinding:
		svcErr = deleteWith(ctx, providerBindings.Service(e.env), r.ID)
	case kindProviderSpec:
		svcErr = deleteWith(ctx, providerSpecs.Service(e.env), r.ID)
	case kindSecretSource:
		svcErr = deleteWith(ctx, secretSources.Service(e.env), r.ID)
	default:
		return fmt.Errorf("no removal for the Kind %s", r.Kind)
	}
	if svcErr != nil {
		if svcErr.Is404() {
			// Already gone: nothing to remove.
			return nil
		}
		return svcErr.AsError()
	}
	return nil
}

// kindDeleter is the delete of a Kind service.
type kindDeleter interface {
	Delete(ctx context.Context, id string) *errors.ServiceError
}

// deleteWith runs the delete of svc, or fails when the Kind is not available.
func deleteWith(ctx context.Context, svc kindDeleter, id string) *errors.ServiceError {
	if svc == nil {
		return errors.GeneralError("the service of the Kind is not available")
	}
	return svc.Delete(ctx, id)
}
