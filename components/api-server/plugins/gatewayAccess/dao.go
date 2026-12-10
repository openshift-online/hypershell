package gatewayAccess

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// accessRow is one enriched access grant, assembled server-side by joining
// role_bindings to users and roles (GTW-ACC-03: no per-row user lookup).
type accessRow struct {
	RoleBindingID string    `gorm:"column:role_binding_id"`
	UserID        string    `gorm:"column:user_id"`
	Username      string    `gorm:"column:username"`
	Name          *string   `gorm:"column:name"`
	Email         *string   `gorm:"column:email"`
	RoleName      string    `gorm:"column:role_name"`
	GrantedAt     time.Time `gorm:"column:granted_at"`
	// ServiceAccountID is set when the user is the account user of a
	// PlatformServiceAccount (PLAT-PSA-09).
	ServiceAccountID *string `gorm:"column:service_account_id"`
	// ClientID is the stored client ID of that PlatformServiceAccount.
	ClientID *string `gorm:"column:client_id"`
	// CanViewServiceAccount tells whether the caller may read that
	// PlatformServiceAccount under PLAT-PSA-06. It is NULL for people.
	CanViewServiceAccount *bool `gorm:"column:can_view_service_account"`
}

// accessViewer is the caller an access row is computed for. The
// can_view_service_account column depends on it (GTW-ACC-03).
type accessViewer struct {
	userID        string
	platformAdmin bool
}

// serviceAccountRow is a PlatformServiceAccount found by its client ID
// (GTW-ACC-16).
type serviceAccountRow struct {
	ID     string  `gorm:"column:id"`
	Name   string  `gorm:"column:name"`
	Status string  `gorm:"column:status"`
	UserID *string `gorm:"column:user_id"`
}

// shownName is the name an access row shows: the current name of a
// PlatformServiceAccount, read from its record, or the user's display name.
// A rename of an account changes no field of its account user record, so
// display, search, and sort all read the account record (GTW-ACC-03,
// PLAT-PSA-09).
const shownName = "COALESCE(psa.name, u.name)"

// accessColumns selects one enriched access row.
const accessColumns = "rb.id AS role_binding_id, rb.user_id AS user_id, u.username AS username, " + shownName + " AS name, " +
	"u.email AS email, r.name AS role_name, rb.created_at AS granted_at, psa.id AS service_account_id, psa.keycloak_client_id AS client_id"

// canViewServiceAccountColumn computes, in the list query itself, whether the
// viewer may read the row's PlatformServiceAccount: a platform:admin, an owner
// of the account, or the account itself (PLAT-PSA-06). It is NULL for people.
// Its three placeholders take viewerArgs.
const canViewServiceAccountColumn = "CASE WHEN psa.id IS NULL THEN NULL " +
	"WHEN CAST(? AS BOOLEAN) OR psa.user_id = ? OR EXISTS (" +
	"SELECT 1 FROM platform_service_account_owners o WHERE o.service_account_id = psa.id AND o.user_id = ?" +
	") THEN TRUE ELSE FALSE END AS can_view_service_account"

// selectAccessRow selects one enriched access row for the viewer.
func selectAccessRow(q *gorm.DB, viewer accessViewer) *gorm.DB {
	return q.Select(accessColumns+", "+canViewServiceAccountColumn, viewer.platformAdmin, viewer.userID, viewer.userID)
}

type dao struct {
	sessionFactory *db.SessionFactory
}

func newDao(sf *db.SessionFactory) *dao { return &dao{sessionFactory: sf} }

var sortColumns = map[string]string{
	"granted_at": "rb.created_at",
	"username":   "u.username",
	"name":       shownName,
	"role":       "r.name",
}

// filtered builds a fresh query for the gateway's access grants with the role
// and type filters and the literal search applied. A new session is returned on every call so
// the count and page queries do not share mutated statement state.
func (d *dao) filtered(ctx context.Context, gatewayID string, opts ListOptions) *gorm.DB {
	q := (*d.sessionFactory).New(ctx).
		Table("role_bindings AS rb").
		Joins("JOIN roles r ON r.id = rb.role_id AND r.deleted_at IS NULL").
		Joins("JOIN users u ON u.id = rb.user_id AND u.deleted_at IS NULL").
		Joins("LEFT JOIN platform_service_accounts psa ON psa.user_id = rb.user_id AND psa.deleted_at IS NULL").
		Where("rb.gateway_id = ? AND rb.scope = ? AND rb.deleted_at IS NULL", gatewayID, roleBindings.ScopeGateway)

	if roleName := tierToRoleName(opts.Role); roleName != "" {
		q = q.Where("r.name = ?", roleName)
	}
	switch opts.Type {
	case TypeServiceAccount:
		q = q.Where("psa.id IS NOT NULL")
	case TypeUser:
		q = q.Where("psa.id IS NULL")
	}
	if s := strings.TrimSpace(opts.Search); s != "" {
		// Treat the search term as a literal: escape LIKE metacharacters so a
		// user typing "%" or "_" matches those characters, not wildcards.
		pattern := "%" + escapeLike(strings.ToLower(s)) + "%"
		q = q.Where(`(LOWER(u.username) LIKE ? ESCAPE '\' OR LOWER(COALESCE(`+shownName+`, '')) LIKE ? ESCAPE '\' OR LOWER(COALESCE(psa.keycloak_client_id, '')) LIKE ? ESCAPE '\')`, pattern, pattern, pattern)
	}
	return q
}

func (d *dao) list(ctx context.Context, gatewayID string, opts ListOptions, viewer accessViewer) ([]accessRow, int64, error) {
	var total int64
	if err := d.filtered(ctx, gatewayID, opts).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	sortCol := sortColumns[opts.Sort]
	if sortCol == "" {
		sortCol = "rb.created_at"
	}
	order := "DESC"
	if strings.EqualFold(opts.Order, "asc") {
		order = "ASC"
	}

	rows := []accessRow{}
	// Rows with equal sort values are ordered by user ID, so paging is stable
	// (GTW-ACC-03). GTW-ACC-10 gives a user one effective role on a gateway;
	// the binding ID breaks any remaining tie.
	q := selectAccessRow(d.filtered(ctx, gatewayID, opts), viewer).
		Order(sortCol + " " + order).
		Order("rb.user_id ASC").
		Order("rb.id ASC")
	if opts.Size > 0 {
		q = q.Limit(opts.Size).Offset((opts.Page - 1) * opts.Size)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// getForUser returns the enriched grant row for a single user on the gateway
// (used to shape the response after a grant/change write).
func (d *dao) getForUser(ctx context.Context, gatewayID, userID string, viewer accessViewer) (accessRow, bool, error) {
	rows := []accessRow{}
	q := (*d.sessionFactory).New(ctx).
		Table("role_bindings AS rb").
		Joins("JOIN roles r ON r.id = rb.role_id AND r.deleted_at IS NULL").
		Joins("JOIN users u ON u.id = rb.user_id AND u.deleted_at IS NULL").
		Joins("LEFT JOIN platform_service_accounts psa ON psa.user_id = rb.user_id AND psa.deleted_at IS NULL").
		Where("rb.gateway_id = ? AND rb.scope = ? AND rb.user_id = ? AND rb.deleted_at IS NULL", gatewayID, roleBindings.ScopeGateway, userID)
	err := selectAccessRow(q, viewer).
		Order("rb.created_at ASC").
		Order("rb.id ASC").
		Limit(1).
		Find(&rows).Error
	if err != nil {
		return accessRow{}, false, err
	}
	if len(rows) == 0 {
		return accessRow{}, false, nil
	}
	return rows[0], true, nil
}

// ownerUserIDs returns the distinct user_ids holding gateway:owner on the
// gateway. Used for last-owner protection (GTW-ACC-07).
func (d *dao) ownerUserIDs(ctx context.Context, gatewayID string) ([]string, error) {
	var ids []string
	err := (*d.sessionFactory).New(ctx).
		Table("role_bindings AS rb").
		Joins("JOIN roles r ON r.id = rb.role_id AND r.deleted_at IS NULL").
		Where("rb.gateway_id = ? AND rb.scope = ? AND rb.deleted_at IS NULL AND r.name = ?", gatewayID, roleBindings.ScopeGateway, roles.RoleGatewayOwner).
		Distinct("rb.user_id").
		Pluck("rb.user_id", &ids).Error
	return ids, err
}

// serviceAccountByClientID returns the live PlatformServiceAccount whose
// stored client ID equals clientID exactly (case-sensitive). It does no partial
// match (GTW-ACC-16).
func (d *dao) serviceAccountByClientID(ctx context.Context, clientID string) (serviceAccountRow, bool, error) {
	rows := []serviceAccountRow{}
	err := (*d.sessionFactory).New(ctx).
		Table("platform_service_accounts").
		Select("id, name, status, user_id").
		Where("keycloak_client_id = ? AND deleted_at IS NULL", clientID).
		Limit(1).
		Find(&rows).Error
	if err != nil {
		return serviceAccountRow{}, false, err
	}
	if len(rows) == 0 {
		return serviceAccountRow{}, false, nil
	}
	return rows[0], true, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// workspaceCreatorGrant reports whether the user holds the automation workspace
// creator grant on the gateway (GTW-ACC-17).
func (d *dao) workspaceCreatorGrant(ctx context.Context, gatewayID, userID string) (bool, error) {
	var count int64
	err := (*d.sessionFactory).New(ctx).
		Model(&WorkspaceCreatorGrant{}).
		Where("gateway_id = ? AND user_id = ?", gatewayID, userID).
		Count(&count).Error
	return count > 0, err
}

// workspaceCreators returns the user IDs holding the grant on the gateway, so a
// list can flag each row without a per-row query.
func (d *dao) workspaceCreators(ctx context.Context, gatewayID string) (map[string]bool, error) {
	var userIDs []string
	err := (*d.sessionFactory).New(ctx).
		Model(&WorkspaceCreatorGrant{}).
		Where("gateway_id = ?", gatewayID).
		Pluck("user_id", &userIDs).Error
	if err != nil {
		return nil, err
	}
	grants := make(map[string]bool, len(userIDs))
	for _, userID := range userIDs {
		grants[userID] = true
	}
	return grants, nil
}

// setWorkspaceCreator creates the grant if it is absent. It is idempotent, so a
// repeated grant of the same flag writes nothing.
func (d *dao) setWorkspaceCreator(ctx context.Context, gatewayID, userID string) error {
	grant := &WorkspaceCreatorGrant{GatewayID: gatewayID, UserID: userID}
	return (*d.sessionFactory).New(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(grant).Error
}

// clearWorkspaceCreator removes the grant and every ownership record the account
// holds on the gateway. The workspaces themselves stay on the gateway; only
// HyperShell's record of who owns them is released (GTW-ACC-17).
func (d *dao) clearWorkspaceCreator(ctx context.Context, gatewayID, userID string) error {
	if err := (*d.sessionFactory).New(ctx).
		Where("gateway_id = ? AND user_id = ?", gatewayID, userID).
		Delete(&WorkspaceCreatorGrant{}).Error; err != nil {
		return err
	}
	return d.deleteOwnedWorkspaces(ctx, gatewayID, userID)
}

// deleteOwnedWorkspaces releases the account's ownership records on the gateway.
func (d *dao) deleteOwnedWorkspaces(ctx context.Context, gatewayID, userID string) error {
	return (*d.sessionFactory).New(ctx).
		Where("gateway_id = ? AND user_id = ?", gatewayID, userID).
		Delete(&OwnedWorkspace{}).Error
}

// ownedWorkspaceByUser lists one account's owned workspaces on the gateway.
func (d *dao) ownedWorkspaceByUser(ctx context.Context, gatewayID, userID string) ([]OwnedWorkspace, error) {
	rows := []OwnedWorkspace{}
	err := (*d.sessionFactory).New(ctx).
		Where("gateway_id = ? AND user_id = ?", gatewayID, userID).
		Order("created_at ASC").
		Order("workspace ASC").
		Find(&rows).Error
	return rows, err
}

// ownedWorkspaceByName returns the ownership record of a workspace name on the
// gateway, whichever identity owns it.
func (d *dao) ownedWorkspaceByName(ctx context.Context, gatewayID, workspace string) (OwnedWorkspace, bool, error) {
	rows := []OwnedWorkspace{}
	err := (*d.sessionFactory).New(ctx).
		Where("gateway_id = ? AND workspace = ?", gatewayID, workspace).
		Limit(1).
		Find(&rows).Error
	if err != nil {
		return OwnedWorkspace{}, false, err
	}
	if len(rows) == 0 {
		return OwnedWorkspace{}, false, nil
	}
	return rows[0], true, nil
}

// recordOwnedWorkspace stores that the account owns the workspace on the
// gateway (GTW-ACC-17).
func (d *dao) recordOwnedWorkspace(ctx context.Context, gatewayID, userID, workspace string) (OwnedWorkspace, error) {
	owned := &OwnedWorkspace{GatewayID: gatewayID, UserID: userID, Workspace: workspace}
	if err := (*d.sessionFactory).New(ctx).Create(owned).Error; err != nil {
		return OwnedWorkspace{}, err
	}
	return *owned, nil
}
