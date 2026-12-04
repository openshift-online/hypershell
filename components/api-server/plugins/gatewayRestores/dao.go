package gatewayRestores

import (
	"context"

	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type GatewayRestoreDao interface {
	Get(ctx context.Context, id string) (*GatewayRestore, error)
	GetForUpdate(ctx context.Context, id string) (*GatewayRestore, error)
	Create(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, error)
	Replace(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, error)
	Delete(ctx context.Context, id string) error
	FindByIDs(ctx context.Context, ids []string) (GatewayRestoreList, error)
	All(ctx context.Context) (GatewayRestoreList, error)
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
	var gatewayRestore GatewayRestore
	if err := g2.Take(&gatewayRestore, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &gatewayRestore, nil
}

// GetForUpdate reads a gatewayRestore and row-locks it (SELECT ... FOR UPDATE) until the
// request transaction ends, so a read-modify-write cannot lose a concurrent update.
func (d *sqlGatewayRestoreDao) GetForUpdate(ctx context.Context, id string) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var gatewayRestore GatewayRestore
	if err := g2.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&gatewayRestore, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &gatewayRestore, nil
}

func (d *sqlGatewayRestoreDao) Create(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(gatewayRestore).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return gatewayRestore, nil
}

func (d *sqlGatewayRestoreDao) Replace(ctx context.Context, gatewayRestore *GatewayRestore) (*GatewayRestore, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Save(gatewayRestore).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return gatewayRestore, nil
}

func (d *sqlGatewayRestoreDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&GatewayRestore{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlGatewayRestoreDao) FindByIDs(ctx context.Context, ids []string) (GatewayRestoreList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	gatewayRestores := GatewayRestoreList{}
	if err := g2.Where("id in (?)", ids).Find(&gatewayRestores).Error; err != nil {
		return nil, err
	}
	return gatewayRestores, nil
}

func (d *sqlGatewayRestoreDao) All(ctx context.Context) (GatewayRestoreList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	gatewayRestores := GatewayRestoreList{}
	if err := g2.Find(&gatewayRestores).Error; err != nil {
		return nil, err
	}
	return gatewayRestores, nil
}
