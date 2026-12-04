package gatewayRestores

import (
	"context"
	"log/slog"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

const gatewayRestoresLockType db.LockType = "gateway_restores"

// GatewayRestoreEventSource is the Source of every event about a gatewayRestore.
const GatewayRestoreEventSource = "GatewayRestores"

type GatewayRestoreService interface {
	Get(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError)
	Create(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, *errors.ServiceError)
	Replace(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, *errors.ServiceError)
	Patch(ctx context.Context, id string, patch *GatewayRestorePatchRequest) (*GatewayRestore, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	All(ctx context.Context) (GatewayRestoreList, *errors.ServiceError)
	List(ctx context.Context, args *services.ListArguments) ([]GatewayRestore, *api.PagingMeta, *errors.ServiceError)

	FindByIDs(ctx context.Context, ids []string) (GatewayRestoreList, *errors.ServiceError)

	OnUpsert(ctx context.Context, id string) error
	OnDelete(ctx context.Context, id string) error
}

func NewGatewayRestoreService(lockFactory db.LockFactory, gatewayRestoreDao GatewayRestoreDao, events services.EventService, generic services.GenericService) GatewayRestoreService {
	return &sqlGatewayRestoreService{
		lockFactory:       lockFactory,
		gatewayRestoreDao: gatewayRestoreDao,
		events:            events,
		generic:           generic,
	}
}

var _ GatewayRestoreService = &sqlGatewayRestoreService{}

type sqlGatewayRestoreService struct {
	lockFactory       db.LockFactory
	gatewayRestoreDao GatewayRestoreDao
	events            services.EventService
	generic           services.GenericService
}

// validateGatewayRestore checks the rules every stored gatewayRestore must satisfy.
// Create, Replace and Patch all call it, so REST and gRPC enforce the same rules.
func validateGatewayRestore(gatewayRestore *GatewayRestore) *errors.ServiceError {
	if err := services.ValidateRequiredString("backup_id", gatewayRestore.BackupId); err != nil {
		return err
	}
	if err := services.ValidateOptionalString("target_cluster", gatewayRestore.TargetCluster); err != nil {
		return err
	}
	if err := services.ValidateRequiredString("cluster_id", gatewayRestore.ClusterId); err != nil {
		return err
	}
	if err := services.ValidateRequiredString("gateway_id", gatewayRestore.GatewayId); err != nil {
		return err
	}
	if err := services.ValidateRequiredString("created_by", gatewayRestore.CreatedBy); err != nil {
		return err
	}
	if err := services.ValidateRequiredString("phase", gatewayRestore.Phase); err != nil {
		return err
	}
	if err := services.ValidateRequiredString("message", gatewayRestore.Message); err != nil {
		return err
	}
	if err := services.ValidateRequiredString("checks", gatewayRestore.Checks); err != nil {
		return err
	}
	return nil
}

// applyGatewayRestorePatch copies every field set in patch onto gatewayRestore.
func applyGatewayRestorePatch(gatewayRestore *GatewayRestore, patch *GatewayRestorePatchRequest) {
	if patch.BackupId != nil {
		gatewayRestore.BackupId = *patch.BackupId
	}
	if patch.TargetCluster != nil {
		gatewayRestore.TargetCluster = patch.TargetCluster
	}
	if patch.ClusterId != nil {
		gatewayRestore.ClusterId = *patch.ClusterId
	}
	if patch.GatewayId != nil {
		gatewayRestore.GatewayId = *patch.GatewayId
	}
	if patch.CreatedBy != nil {
		gatewayRestore.CreatedBy = *patch.CreatedBy
	}
	if patch.Phase != nil {
		gatewayRestore.Phase = *patch.Phase
	}
	if patch.Message != nil {
		gatewayRestore.Message = *patch.Message
	}
	if patch.Checks != nil {
		gatewayRestore.Checks = *patch.Checks
	}
	if patch.ProviderSecretsRestored != nil {
		gatewayRestore.ProviderSecretsRestored = *patch.ProviderSecretsRestored
	}
	if patch.StartedAt != nil {
		gatewayRestore.StartedAt = patch.StartedAt
	}
	if patch.CompletedAt != nil {
		gatewayRestore.CompletedAt = patch.CompletedAt
	}
}

func (s *sqlGatewayRestoreService) OnUpsert(ctx context.Context, id string) error {
	gatewayRestore, err := s.gatewayRestoreDao.Get(ctx, id)
	if err != nil {
		return err
	}

	slog.InfoContext(ctx, "Do idempotent somethings with this gatewayRestore", "id", gatewayRestore.ID)

	return nil
}

func (s *sqlGatewayRestoreService) OnDelete(ctx context.Context, id string) error {
	slog.InfoContext(ctx, "This gatewayRestore has been deleted", "id", id)
	return nil
}

func (s *sqlGatewayRestoreService) Get(ctx context.Context, id string) (*GatewayRestore, *errors.ServiceError) {
	gatewayRestore, err := s.gatewayRestoreDao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayRestore", "id", id, err)
	}
	return gatewayRestore, nil
}

func (s *sqlGatewayRestoreService) Create(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, *errors.ServiceError) {
	if svcErr := validateGatewayRestore(gatewayRestore); svcErr != nil {
		return nil, svcErr
	}

	gatewayRestore, err := s.gatewayRestoreDao.Create(ctx, gatewayRestore)
	if err != nil {
		return nil, services.HandleCreateError("GatewayRestore", err)
	}

	_, evErr := s.events.Create(ctx, &api.Event{
		Source:    GatewayRestoreEventSource,
		SourceID:  gatewayRestore.ID,
		EventType: api.CreateEventType,
	})
	if evErr != nil {
		return nil, services.HandleCreateError("GatewayRestore", evErr)
	}

	return gatewayRestore, nil
}

func (s *sqlGatewayRestoreService) Replace(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, *errors.ServiceError) {
	lockOwnerID, err := s.lockFactory.NewAdvisoryLock(ctx, gatewayRestore.ID, gatewayRestoresLockType)
	if err != nil {
		return nil, errors.DatabaseAdvisoryLock(err)
	}
	defer s.lockFactory.Unlock(ctx, lockOwnerID)

	return s.update(ctx, gatewayRestore)
}

// Patch applies a partial update. The read, merge and write all happen under a
// row lock held until the request transaction commits, so concurrent patches to
// the same gatewayRestore cannot overwrite each other.
func (s *sqlGatewayRestoreService) Patch(ctx context.Context, id string, patch *GatewayRestorePatchRequest) (*GatewayRestore, *errors.ServiceError) {
	lockOwnerID, err := s.lockFactory.NewAdvisoryLock(ctx, id, gatewayRestoresLockType)
	if err != nil {
		return nil, errors.DatabaseAdvisoryLock(err)
	}
	defer s.lockFactory.Unlock(ctx, lockOwnerID)

	gatewayRestore, err := s.gatewayRestoreDao.GetForUpdate(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayRestore", "id", id, err)
	}

	applyGatewayRestorePatch(gatewayRestore, patch)
	return s.update(ctx, gatewayRestore)
}

// update validates and saves gatewayRestore, then records an update event.
// Callers must hold the gatewayRestore's lock.
func (s *sqlGatewayRestoreService) update(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, *errors.ServiceError) {
	if svcErr := validateGatewayRestore(gatewayRestore); svcErr != nil {
		return nil, svcErr
	}

	gatewayRestore, err := s.gatewayRestoreDao.Replace(ctx, gatewayRestore)
	if err != nil {
		return nil, services.HandleUpdateError("GatewayRestore", err)
	}

	_, evErr := s.events.Create(ctx, &api.Event{
		Source:    GatewayRestoreEventSource,
		SourceID:  gatewayRestore.ID,
		EventType: api.UpdateEventType,
	})
	if evErr != nil {
		return nil, services.HandleUpdateError("GatewayRestore", evErr)
	}

	return gatewayRestore, nil
}

func (s *sqlGatewayRestoreService) Delete(ctx context.Context, id string) *errors.ServiceError {
	if err := s.gatewayRestoreDao.Delete(ctx, id); err != nil {
		return services.HandleDeleteError("GatewayRestore", errors.GeneralError("Unable to delete gatewayRestore: %s", err))
	}

	_, evErr := s.events.Create(ctx, &api.Event{
		Source:    GatewayRestoreEventSource,
		SourceID:  id,
		EventType: api.DeleteEventType,
	})
	if evErr != nil {
		return services.HandleDeleteError("GatewayRestore", evErr)
	}

	return nil
}

func (s *sqlGatewayRestoreService) FindByIDs(ctx context.Context, ids []string) (GatewayRestoreList, *errors.ServiceError) {
	gatewayRestores, err := s.gatewayRestoreDao.FindByIDs(ctx, ids)
	if err != nil {
		return nil, errors.GeneralError("Unable to get all gatewayRestores: %s", err)
	}
	return gatewayRestores, nil
}

func (s *sqlGatewayRestoreService) All(ctx context.Context) (GatewayRestoreList, *errors.ServiceError) {
	gatewayRestores, err := s.gatewayRestoreDao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to get all gatewayRestores: %s", err)
	}
	return gatewayRestores, nil
}

func (s *sqlGatewayRestoreService) List(ctx context.Context, args *services.ListArguments) ([]GatewayRestore, *api.PagingMeta, *errors.ServiceError) {
	var gatewayRestores []GatewayRestore
	paging, err := s.generic.List(ctx, "id", args, &gatewayRestores)
	if err != nil {
		return nil, nil, err
	}
	return gatewayRestores, paging, nil
}
