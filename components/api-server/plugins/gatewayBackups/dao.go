package gatewayBackups

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// BackupGateway is the part of a gateway a backup request records. Deleted is
// true when the gateway row is soft-deleted.
type BackupGateway struct {
	ID        string `gorm:"column:id"`
	Name      string `gorm:"column:name"`
	ClusterID string `gorm:"column:cluster_id"`
	Deleted   bool   `gorm:"column:deleted"`
}

type GatewayBackupDao interface {
	Get(ctx context.Context, id string) (*GatewayBackup, error)
	GetUnscoped(ctx context.Context, id string) (*GatewayBackup, error)
	// GetForUpdate reads a live backup and locks its row until the caller's
	// transaction ends. Status write-backs, deletes, and restore creates take
	// this lock, so they serialize per backup.
	GetForUpdate(ctx context.Context, id string) (*GatewayBackup, error)
	Create(ctx context.Context, backup *GatewayBackup) (*GatewayBackup, error)
	Replace(ctx context.Context, backup *GatewayBackup) (*GatewayBackup, error)
	Delete(ctx context.Context, id string) error
	All(ctx context.Context) (GatewayBackupList, error)
	// ListDeleted returns one page (1-based) of the soft-deleted backups, of one
	// cluster when clusterID is set, ordered by ID, and their total count.
	ListDeleted(ctx context.Context, clusterID string, page, size int) (GatewayBackupList, int64, error)
	// BackupGateway returns the gateway with this id, deleted or not; found is
	// false when no such gateway was ever stored.
	BackupGateway(ctx context.Context, gatewayID string) (gateway *BackupGateway, found bool, err error)
	// HasActiveRestore reports whether a GatewayRestore of this backup is in a
	// non-terminal phase or has a sandbox rebuild open (GTW-BKP-15).
	HasActiveRestore(ctx context.Context, backupID string) (bool, error)
	// Snapshot reads the API-owned items of a live gateway (GTW-BKP-05); found is
	// false when the gateway is no longer live.
	Snapshot(ctx context.Context, gatewayID string) (snapshot *Snapshot, found bool, err error)
}

var _ GatewayBackupDao = &sqlGatewayBackupDao{}

type sqlGatewayBackupDao struct {
	sessionFactory *db.SessionFactory
}

func NewGatewayBackupDao(sessionFactory *db.SessionFactory) GatewayBackupDao {
	return &sqlGatewayBackupDao{sessionFactory: sessionFactory}
}

func (d *sqlGatewayBackupDao) Get(ctx context.Context, id string) (*GatewayBackup, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item GatewayBackup
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlGatewayBackupDao) GetUnscoped(ctx context.Context, id string) (*GatewayBackup, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item GatewayBackup
	if err := g2.Unscoped().Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlGatewayBackupDao) GetForUpdate(ctx context.Context, id string) (*GatewayBackup, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item GatewayBackup
	if err := g2.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlGatewayBackupDao) Create(ctx context.Context, backup *GatewayBackup) (*GatewayBackup, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(backup).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return backup, nil
}

func (d *sqlGatewayBackupDao) Replace(ctx context.Context, backup *GatewayBackup) (*GatewayBackup, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Save(backup).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return backup, nil
}

func (d *sqlGatewayBackupDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&GatewayBackup{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlGatewayBackupDao) All(ctx context.Context) (GatewayBackupList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := GatewayBackupList{}
	if err := g2.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlGatewayBackupDao) ListDeleted(ctx context.Context, clusterID string, page, size int) (GatewayBackupList, int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	query := g2.Unscoped().Model(&GatewayBackup{}).Where("deleted_at IS NOT NULL")
	if clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	items := GatewayBackupList{}
	if err := query.Order("id").Offset((page - 1) * size).Limit(size).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (d *sqlGatewayBackupDao) BackupGateway(ctx context.Context, gatewayID string) (*BackupGateway, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var row BackupGateway
	if err := g2.Table("gateways").
		Select("id, name, cluster_id, deleted_at IS NOT NULL AS deleted").
		Where("id = ?", gatewayID).
		Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &row, true, nil
}

func (d *sqlGatewayBackupDao) HasActiveRestore(ctx context.Context, backupID string) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	if err := g2.Table("gateway_restores").
		Where(`backup_id = ? AND deleted_at IS NULL AND (phase NOT IN ('Succeeded', 'Failed') OR EXISTS (
			SELECT 1 FROM jsonb_array_elements(COALESCE(sandboxes, '[]'::jsonb)) AS e
			WHERE e->>'rebuild_state' IN ('requested', 'rebuilding')))`, backupID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// Snapshot reads the gateway row, its live RoleBindings, and its service-account
// rows that are not revoked or being deleted, each rendered by PostgreSQL as
// JSON keyed by column. jsonb columns appear as nested JSON, so the documents
// are the same under every database driver.
func (d *sqlGatewayBackupDao) Snapshot(ctx context.Context, gatewayID string) (*Snapshot, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var record []string
	if err := g2.Raw(`SELECT row_to_json(g)::text FROM gateways AS g WHERE g.id = ? AND g.deleted_at IS NULL`, gatewayID).
		Scan(&record).Error; err != nil {
		return nil, false, err
	}
	if len(record) == 0 {
		return nil, false, nil
	}
	var bindings string
	if err := g2.Raw(`SELECT COALESCE(json_agg(r ORDER BY r.id), '[]'::json)::text FROM role_bindings AS r
		WHERE r.gateway_id = ? AND r.deleted_at IS NULL`, gatewayID).Scan(&bindings).Error; err != nil {
		return nil, false, err
	}
	var accounts string
	if err := g2.Raw(`SELECT COALESCE(json_agg(a ORDER BY a.id), '[]'::json)::text FROM open_shell_gateway_service_accounts AS a
		WHERE a.gateway_id = ? AND a.deleted_at IS NULL AND a.status NOT IN ('revoking', 'revoked', 'deleting')`, gatewayID).
		Scan(&accounts).Error; err != nil {
		return nil, false, err
	}
	return &Snapshot{Record: record[0], RoleBindings: bindings, ServiceAccounts: accounts}, true, nil
}
