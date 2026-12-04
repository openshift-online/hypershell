package gatewayBackups

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// LiveGateway is the part of a live gateway a backup request records.
type LiveGateway struct {
	ID        string `gorm:"column:id"`
	Name      string `gorm:"column:name"`
	ClusterID string `gorm:"column:cluster_id"`
}

type GatewayBackupDao interface {
	Get(ctx context.Context, id string) (*GatewayBackup, error)
	GetUnscoped(ctx context.Context, id string) (*GatewayBackup, error)
	Create(ctx context.Context, backup *GatewayBackup) (*GatewayBackup, error)
	Replace(ctx context.Context, backup *GatewayBackup) (*GatewayBackup, error)
	Delete(ctx context.Context, id string) error
	All(ctx context.Context) (GatewayBackupList, error)
	// LiveGateway returns the live (not deleted) gateway with this id; found is
	// false when there is none.
	LiveGateway(ctx context.Context, gatewayID string) (gateway *LiveGateway, found bool, err error)
	// HasActiveRestore reports whether a GatewayRestore of this backup is in a
	// non-terminal phase (GTW-BKP-12).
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

func (d *sqlGatewayBackupDao) LiveGateway(ctx context.Context, gatewayID string) (*LiveGateway, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var row LiveGateway
	if err := g2.Table("gateways").
		Select("id, name, cluster_id").
		Where("id = ? AND deleted_at IS NULL", gatewayID).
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

func (d *sqlGatewayBackupDao) Snapshot(ctx context.Context, gatewayID string) (*Snapshot, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var record []map[string]interface{}
	if err := g2.Table("gateways").Where("id = ? AND deleted_at IS NULL", gatewayID).Find(&record).Error; err != nil {
		return nil, false, err
	}
	if len(record) == 0 {
		return nil, false, nil
	}
	var bindings []map[string]interface{}
	if err := g2.Table("role_bindings").Where("gateway_id = ? AND deleted_at IS NULL", gatewayID).Find(&bindings).Error; err != nil {
		return nil, false, err
	}
	var accounts []map[string]interface{}
	if err := g2.Table("open_shell_gateway_service_accounts").
		Where("gateway_id = ? AND deleted_at IS NULL AND status NOT IN ('revoking', 'revoked', 'deleting')", gatewayID).
		Find(&accounts).Error; err != nil {
		return nil, false, err
	}
	encode := func(v interface{}) (string, error) {
		raw, err := json.Marshal(v)
		return string(raw), err
	}
	recordJSON, err := encode(record[0])
	if err != nil {
		return nil, false, err
	}
	bindingsJSON, err := encode(bindings)
	if err != nil {
		return nil, false, err
	}
	accountsJSON, err := encode(accounts)
	if err != nil {
		return nil, false, err
	}
	return &Snapshot{Record: recordJSON, RoleBindings: bindingsJSON, ServiceAccounts: accountsJSON}, true, nil
}
