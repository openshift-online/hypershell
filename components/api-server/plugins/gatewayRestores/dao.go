package gatewayRestores

import (
	"context"

	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type GatewayRestoreDao interface {
	Get(ctx context.Context, id string) (*GatewayRestore, error)
	GetUnscoped(ctx context.Context, id string) (*GatewayRestore, error)
	// GetForUpdate reads a live restore and locks its row until the caller's
	// transaction ends, so concurrent status writes and rebuild requests
	// serialize on the sandboxes field.
	GetForUpdate(ctx context.Context, id string) (*GatewayRestore, error)
	Create(ctx context.Context, restore *GatewayRestore) (*GatewayRestore, error)
	Replace(ctx context.Context, restore *GatewayRestore) (*GatewayRestore, error)
	Delete(ctx context.Context, id string) error
	All(ctx context.Context) (GatewayRestoreList, error)
	// HasActiveRestoreForGateway reports whether a live restore of gatewayID is
	// in a non-terminal phase (GTW-BKP-09).
	HasActiveRestoreForGateway(ctx context.Context, gatewayID string) (bool, error)
	// HasNewerRestore reports whether a live restore of the same gateway was
	// created after restore.
	HasNewerRestore(ctx context.Context, restore *GatewayRestore) (bool, error)
}

var _ GatewayRestoreDao = &sqlGatewayRestoreDao{}

type sqlGatewayRestoreDao struct {
	sessionFactory *db.SessionFactory
}

func NewGatewayRestoreDao(sessionFactory *db.SessionFactory) GatewayRestoreDao {
	return &sqlGatewayRestoreDao{sessionFactory: sessionFactory}
}

func (d *sqlGatewayRestoreDao) Get(ctx context.Context, id string) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item GatewayRestore
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlGatewayRestoreDao) GetUnscoped(ctx context.Context, id string) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item GatewayRestore
	if err := g2.Unscoped().Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlGatewayRestoreDao) GetForUpdate(ctx context.Context, id string) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item GatewayRestore
	if err := g2.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlGatewayRestoreDao) Create(ctx context.Context, restore *GatewayRestore) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(restore).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return restore, nil
}

func (d *sqlGatewayRestoreDao) Replace(ctx context.Context, restore *GatewayRestore) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Save(restore).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return restore, nil
}

func (d *sqlGatewayRestoreDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&GatewayRestore{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlGatewayRestoreDao) All(ctx context.Context) (GatewayRestoreList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := GatewayRestoreList{}
	if err := g2.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlGatewayRestoreDao) HasActiveRestoreForGateway(ctx context.Context, gatewayID string) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	if err := g2.Model(&GatewayRestore{}).
		Where("gateway_id = ? AND phase NOT IN ?", gatewayID, []string{PhaseSucceeded, PhaseFailed}).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (d *sqlGatewayRestoreDao) HasNewerRestore(ctx context.Context, restore *GatewayRestore) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	if err := g2.Model(&GatewayRestore{}).
		Where("gateway_id = ? AND id <> ? AND created_at > ?", restore.GatewayID, restore.ID, restore.CreatedAt).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
