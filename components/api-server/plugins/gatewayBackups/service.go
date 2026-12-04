package gatewayBackups

import (
	"context"
	"encoding/json"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// GatewayBackupEventSource is the Source of every event about a GatewayBackup.
const GatewayBackupEventSource = "GatewayBackups"

// StatusUpdate is the control plane's status write-back (GTW-BKP-08). Only
// status fields change; nil keeps the stored value.
type StatusUpdate struct {
	Phase       string
	Message     string
	Manifest    *string
	StartedAt   *time.Time
	CompletedAt *time.Time
}

// Snapshot is the API-owned content of a backup (GTW-BKP-05): the gateway
// record, its RoleBindings, and its OpenShellGatewayServiceAccount records,
// each JSON encoded.
type Snapshot struct {
	Record          string
	RoleBindings    string
	ServiceAccounts string
}

type GatewayBackupService interface {
	Get(ctx context.Context, id string) (*GatewayBackup, *errors.ServiceError)
	GetUnscoped(ctx context.Context, id string) (*GatewayBackup, *errors.ServiceError)
	// GetForUpdate reads a live backup and locks its row for the rest of the
	// caller's transaction (see GatewayBackupDao.GetForUpdate).
	GetForUpdate(ctx context.Context, id string) (*GatewayBackup, *errors.ServiceError)
	Create(ctx context.Context, gatewayID string) (*GatewayBackup, *errors.ServiceError)
	UpdateStatus(ctx context.Context, id string, update StatusUpdate) (*GatewayBackup, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	All(ctx context.Context) (GatewayBackupList, *errors.ServiceError)
	// ListDeleted pages through the soft-deleted backups, of one cluster when
	// clusterID is set, oldest ID first (GTW-BKP-15).
	ListDeleted(ctx context.Context, clusterID string, page, size int) (GatewayBackupList, int64, *errors.ServiceError)
	Snapshot(ctx context.Context, id string) (*Snapshot, *errors.ServiceError)
}

func NewGatewayBackupService(dao GatewayBackupDao, events services.EventService) GatewayBackupService {
	return &sqlGatewayBackupService{dao: dao, events: events}
}

var _ GatewayBackupService = &sqlGatewayBackupService{}

type sqlGatewayBackupService struct {
	dao    GatewayBackupDao
	events services.EventService
}

func (s *sqlGatewayBackupService) Get(ctx context.Context, id string) (*GatewayBackup, *errors.ServiceError) {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayBackup", "id", id, err)
	}
	return item, nil
}

func (s *sqlGatewayBackupService) GetUnscoped(ctx context.Context, id string) (*GatewayBackup, *errors.ServiceError) {
	item, err := s.dao.GetUnscoped(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayBackup", "id", id, err)
	}
	return item, nil
}

func (s *sqlGatewayBackupService) ListDeleted(ctx context.Context, clusterID string, page, size int) (GatewayBackupList, int64, *errors.ServiceError) {
	items, total, err := s.dao.ListDeleted(ctx, clusterID, page, size)
	if err != nil {
		return nil, 0, errors.GeneralError("unable to list deleted gateway backups: %s", err)
	}
	return items, total, nil
}

func (s *sqlGatewayBackupService) GetForUpdate(ctx context.Context, id string) (*GatewayBackup, *errors.ServiceError) {
	item, err := s.dao.GetForUpdate(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("GatewayBackup", "id", id, err)
	}
	return item, nil
}

// Create records a backup request for a live, placed gateway (GTW-BKP-01). An
// unknown, deleted, or unplaced gateway is a validation error naming which.
func (s *sqlGatewayBackupService) Create(ctx context.Context, gatewayID string) (*GatewayBackup, *errors.ServiceError) {
	if gatewayID == "" {
		return nil, errors.Validation("gateway_id is required")
	}
	gateway, found, err := s.dao.BackupGateway(ctx, gatewayID)
	if err != nil {
		return nil, errors.GeneralError("unable to look up gateway %s: %s", gatewayID, err)
	}
	if !found {
		return nil, errors.Validation("gateway %q does not exist", gatewayID)
	}
	if gateway.Deleted {
		return nil, errors.Validation("gateway %q is deleted", gatewayID)
	}
	if gateway.ClusterID == "" {
		return nil, errors.Validation("gateway %q is not placed on a managed cluster", gatewayID)
	}
	backup := &GatewayBackup{
		GatewayID:   gateway.ID,
		GatewayName: gateway.Name,
		ClusterID:   gateway.ClusterID,
		CreatedBy:   rbac.CallerSubject(ctx),
		Phase:       PhasePending,
	}
	created, err := s.dao.Create(ctx, backup)
	if err != nil {
		return nil, services.HandleCreateError("GatewayBackup", err)
	}
	if svcErr := s.emit(ctx, created.ID, api.CreateEventType); svcErr != nil {
		return nil, svcErr
	}
	return created, nil
}

// UpdateStatus applies the control plane's status write-back (GTW-BKP-08).
// Under the row lock it accepts only the allowed phase transitions
// (BackupTransitionAllowed); a finished backup does not change.
func (s *sqlGatewayBackupService) UpdateStatus(ctx context.Context, id string, update StatusUpdate) (*GatewayBackup, *errors.ServiceError) {
	if !IsBackupPhase(update.Phase) {
		return nil, errors.Validation("phase %q is not a backup phase", update.Phase)
	}
	found, svcErr := s.GetForUpdate(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	if !BackupTransitionAllowed(found.Phase, update.Phase) {
		return nil, errors.Conflict("backup %s cannot move from phase %s to phase %s", id, found.Phase, update.Phase)
	}
	if update.Manifest != nil && *update.Manifest != "" && !json.Valid([]byte(*update.Manifest)) {
		return nil, errors.Validation("manifest is not valid JSON")
	}
	found.Phase = update.Phase
	found.Message = update.Message
	if update.Manifest != nil {
		found.Manifest = update.Manifest
	}
	if update.StartedAt != nil {
		found.StartedAt = update.StartedAt
	}
	if update.CompletedAt != nil {
		found.CompletedAt = update.CompletedAt
	}
	updated, err := s.dao.Replace(ctx, found)
	if err != nil {
		return nil, services.HandleUpdateError("GatewayBackup", err)
	}
	if svcErr := s.emit(ctx, id, api.UpdateEventType); svcErr != nil {
		return nil, svcErr
	}
	return updated, nil
}

// Delete soft-deletes the record; the backup's controller then removes the
// stored objects (GTW-BKP-15). It is refused while a restore of the backup is
// running or has sandbox rebuilds open. It holds the backup's row lock, which
// a restore create also takes, so a restore created concurrently is either
// seen here or finds the backup deleted.
func (s *sqlGatewayBackupService) Delete(ctx context.Context, id string) *errors.ServiceError {
	if _, svcErr := s.GetForUpdate(ctx, id); svcErr != nil {
		return svcErr
	}
	busy, err := s.dao.HasActiveRestore(ctx, id)
	if err != nil {
		return errors.GeneralError("unable to check restores of backup %s: %s", id, err)
	}
	if busy {
		return errors.Conflict("backup %s is in use by a running restore or an open sandbox rebuild", id)
	}
	if err := s.dao.Delete(ctx, id); err != nil {
		return services.HandleDeleteError("GatewayBackup", errors.GeneralError("%s", err))
	}
	return s.emit(ctx, id, api.DeleteEventType)
}

func (s *sqlGatewayBackupService) All(ctx context.Context) (GatewayBackupList, *errors.ServiceError) {
	items, err := s.dao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("unable to list gateway backups: %s", err)
	}
	return items, nil
}

// Snapshot returns the API-owned items of a Running backup (GTW-BKP-05).
func (s *sqlGatewayBackupService) Snapshot(ctx context.Context, id string) (*Snapshot, *errors.ServiceError) {
	backup, svcErr := s.Get(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	if backup.Phase != PhaseRunning {
		return nil, errors.Conflict("backup %s is %s, not %s", id, backup.Phase, PhaseRunning)
	}
	snapshot, found, err := s.dao.Snapshot(ctx, backup.GatewayID)
	if err != nil {
		return nil, errors.GeneralError("unable to read gateway %s for backup: %s", backup.GatewayID, err)
	}
	if !found {
		return nil, errors.Conflict("gateway deleted during backup")
	}
	return snapshot, nil
}

func (s *sqlGatewayBackupService) emit(ctx context.Context, id string, eventType api.EventType) *errors.ServiceError {
	if _, err := s.events.Create(ctx, &api.Event{Source: GatewayBackupEventSource, SourceID: id, EventType: eventType}); err != nil {
		return services.HandleCreateError("GatewayBackup event", err)
	}
	return nil
}
