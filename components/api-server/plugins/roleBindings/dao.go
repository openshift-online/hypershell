package roleBindings

import (
	"context"
	"fmt"

	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type RoleBindingDao interface {
	Get(ctx context.Context, id string) (*RoleBinding, error)
	GetUnscoped(ctx context.Context, id string) (*RoleBinding, error)
	Create(ctx context.Context, rb *RoleBinding) (*RoleBinding, error)
	Update(ctx context.Context, rb *RoleBinding) (*RoleBinding, error)
	Delete(ctx context.Context, id string) error
	FindByUserID(ctx context.Context, userID string) (RoleBindingList, error)
	FindByGatewayID(ctx context.Context, gatewayID string) (RoleBindingList, error)
	FindByIDs(ctx context.Context, ids []string) (RoleBindingList, error)
	FindGatewayIDsByUserID(ctx context.Context, userID string) ([]string, error)
	// FindCreatorsByGatewayIDs resolves the created_by fields of each gateway
	// (PLAT-DATA-36). A gateway without a live owner has no entry.
	FindCreatorsByGatewayIDs(ctx context.Context, gatewayIDs []string) (map[string]rbac.GatewayCreator, error)
	All(ctx context.Context) (RoleBindingList, error)
	CountGatewayOwnerUsers(ctx context.Context) (int64, error)
	// CountOwnersByGatewayID returns the number of distinct users holding
	// gateway:owner on the gateway. It is the single query behind last-owner
	// protection (GTW-ACC-07) on the low-level resource, matching the access
	// facade's distinct-owner semantics.
	CountOwnersByGatewayID(ctx context.Context, gatewayID string) (int64, error)
}

var _ RoleBindingDao = &sqlRoleBindingDao{}

type sqlRoleBindingDao struct {
	sessionFactory *db.SessionFactory
}

func NewRoleBindingDao(sessionFactory *db.SessionFactory) RoleBindingDao {
	return &sqlRoleBindingDao{sessionFactory: sessionFactory}
}

func (d *sqlRoleBindingDao) Get(ctx context.Context, id string) (*RoleBinding, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var rb RoleBinding
	if err := g2.Take(&rb, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &rb, nil
}

func (d *sqlRoleBindingDao) Create(ctx context.Context, rb *RoleBinding) (*RoleBinding, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(rb).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return rb, nil
}

// Update persists an in-place change to an existing binding (e.g. a role_id
// swap for a role change). Associations are omitted so only the binding row is
// written.
func (d *sqlRoleBindingDao) Update(ctx context.Context, rb *RoleBinding) (*RoleBinding, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Save(rb).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return rb, nil
}

func (d *sqlRoleBindingDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&RoleBinding{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlRoleBindingDao) GetUnscoped(ctx context.Context, id string) (*RoleBinding, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var rb RoleBinding
	if err := g2.Unscoped().Take(&rb, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &rb, nil
}

func (d *sqlRoleBindingDao) FindByUserID(ctx context.Context, userID string) (RoleBindingList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	bindings := RoleBindingList{}
	if err := g2.Where("user_id = ?", userID).Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (d *sqlRoleBindingDao) FindByGatewayID(ctx context.Context, gatewayID string) (RoleBindingList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	bindings := RoleBindingList{}
	if err := g2.Where("gateway_id = ?", gatewayID).Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (d *sqlRoleBindingDao) FindByIDs(ctx context.Context, ids []string) (RoleBindingList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	bindings := RoleBindingList{}
	if err := g2.Where("id in (?)", ids).Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (d *sqlRoleBindingDao) FindGatewayIDsByUserID(ctx context.Context, userID string) ([]string, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var gatewayIDs []string
	if err := g2.Model(&RoleBinding{}).
		Where("user_id = ? AND gateway_id IS NOT NULL", userID).
		Distinct("gateway_id").
		Pluck("gateway_id", &gatewayIDs).Error; err != nil {
		return nil, err
	}
	return gatewayIDs, nil
}

// GatewayCreatorsSQL selects one row per gateway that has a live gateway:owner
// binding: the oldest such binding, ordered by creation time and then by
// binding ID (PLAT-DATA-36). The username column is the created_by value: the
// current PlatformServiceAccount name when the owner is an account user, else
// the username. It keeps the name username because gateway list searches use
// gateway_creators.username. The name comes from the account record, not from
// the account user's display name, so a rename shows on the next read; a
// deleted account holds no live binding, so it never resolves.
//
// The gateway list joins it as gateway_creators for sort and search, and
// FindCreatorsByGatewayIDs reads it for get, list, create, and update, so both
// use one rule.
const GatewayCreatorsSQL = `SELECT DISTINCT ON (role_bindings.gateway_id)
		role_bindings.gateway_id,
		role_bindings.id,
		COALESCE(platform_service_accounts.name, users.username) AS username,
		platform_service_accounts.id AS service_account_id
	FROM role_bindings
	JOIN roles ON roles.id = role_bindings.role_id AND roles.deleted_at IS NULL
	JOIN users ON users.id = role_bindings.user_id AND users.deleted_at IS NULL
	LEFT JOIN platform_service_accounts ON platform_service_accounts.user_id = role_bindings.user_id
		AND platform_service_accounts.deleted_at IS NULL
	WHERE role_bindings.deleted_at IS NULL AND roles.name = '` + roles.RoleGatewayOwner + `'
	ORDER BY role_bindings.gateway_id, role_bindings.created_at ASC, role_bindings.id ASC`

func (d *sqlRoleBindingDao) FindCreatorsByGatewayIDs(ctx context.Context, gatewayIDs []string) (map[string]rbac.GatewayCreator, error) {
	if len(gatewayIDs) == 0 {
		return map[string]rbac.GatewayCreator{}, nil
	}
	g2 := (*d.sessionFactory).New(ctx)
	type result struct {
		GatewayID        string
		Username         string
		ServiceAccountID *string
	}
	var rows []result
	if err := g2.Raw(`SELECT gateway_creators.gateway_id, gateway_creators.username, gateway_creators.service_account_id
		FROM (`+GatewayCreatorsSQL+`) gateway_creators
		WHERE gateway_creators.gateway_id IN ?`, gatewayIDs).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	creators := make(map[string]rbac.GatewayCreator, len(rows))
	for _, r := range rows {
		creator := rbac.GatewayCreator{Name: r.Username}
		if r.ServiceAccountID != nil {
			creator.ServiceAccountID = *r.ServiceAccountID
		}
		creators[r.GatewayID] = creator
	}
	return creators, nil
}

func (d *sqlRoleBindingDao) All(ctx context.Context) (RoleBindingList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	bindings := RoleBindingList{}
	if err := g2.Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (d *sqlRoleBindingDao) CountGatewayOwnerUsers(ctx context.Context) (int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	err := g2.Raw(`
		SELECT COUNT(DISTINCT bindings.user_id)
		FROM role_bindings bindings
		JOIN roles role ON role.id = bindings.role_id
		JOIN users owner ON owner.id = bindings.user_id
		WHERE role.name = ? AND owner.deleted_at IS NULL
	`, roles.RoleGatewayOwner).Scan(&count).Error
	if err != nil {
		return 0, fmt.Errorf("count gateway owner users: %w", err)
	}
	return count, nil
}

func (d *sqlRoleBindingDao) CountOwnersByGatewayID(ctx context.Context, gatewayID string) (int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	err := g2.Raw(`
		SELECT COUNT(DISTINCT bindings.user_id)
		FROM role_bindings bindings
		JOIN roles role ON role.id = bindings.role_id AND role.deleted_at IS NULL
		WHERE bindings.gateway_id = ? AND bindings.scope = ? AND role.name = ? AND bindings.deleted_at IS NULL
	`, gatewayID, ScopeGateway, roles.RoleGatewayOwner).Scan(&count).Error
	if err != nil {
		return 0, fmt.Errorf("count gateway owners for %s: %w", gatewayID, err)
	}
	return count, nil
}
