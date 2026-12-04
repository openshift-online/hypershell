package gateways

import (
	"context"

	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// GatewayOwnershipLookup answers ownership questions needed by the gateway list:
// which gateways the caller owns (holds gateway:owner on), and whether the
// caller's authorized scope contains any gateway the caller does not own. It
// backs the "Show only my gateways" ownership filter and the conditional
// visibility of its toggle (WEB-UIEX-07, WEB-API-01). Ownership means the caller
// holds gateway:owner (gateway-access-management.spec.md); it never means
// ownership of the hosting cluster.
type GatewayOwnershipLookup interface {
	// OwnedGatewayIDs returns the identifiers of gateways on which the given user
	// holds gateway:owner. It returns an empty slice when the user owns none.
	OwnedGatewayIDs(ctx context.Context, userID string) ([]string, error)
	// OtherOwnerGatewayExists reports whether at least one non-deleted gateway
	// exists that the given user does NOT own (does not hold gateway:owner on).
	// It is evaluated with a single bounded existence query rather than by
	// enumerating pages, and is only meaningful over an unrestricted (platform
	// admin) scope; caller-scoped existence is derived in memory from the
	// authorized set to respect RBAC visibility (SEC-RBAC-10).
	OtherOwnerGatewayExists(ctx context.Context, userID string) (bool, error)
}

type gatewayOwnershipDao struct {
	sessionFactory *db.SessionFactory
}

func newGatewayOwnershipDao(sessionFactory *db.SessionFactory) *gatewayOwnershipDao {
	return &gatewayOwnershipDao{sessionFactory: sessionFactory}
}

func (d *gatewayOwnershipDao) OwnedGatewayIDs(ctx context.Context, userID string) ([]string, error) {
	if userID == "" {
		return nil, nil
	}
	g2 := (*d.sessionFactory).New(ctx)
	var ids []string
	// JOIN gateways to exclude soft-deleted gateways: a live gateway:owner
	// binding on an already-deleted gateway must NOT make it count as owned,
	// or owned would stop being a subset of accessible (the gateway list
	// excludes soft-deleted rows) and the "Show only my gateways" toggle would
	// be computed from a wrong owned set (WEB-API-01, WEB-UIEX-07). This
	// mirrors the g.deleted_at IS NULL filter in OtherOwnerGatewayExists below.
	const query = `
		SELECT DISTINCT rb.gateway_id
		FROM role_bindings rb
		JOIN roles r ON r.id = rb.role_id AND r.deleted_at IS NULL
		JOIN gateways g ON g.id = rb.gateway_id AND g.deleted_at IS NULL
		WHERE rb.user_id = ?
		  AND rb.gateway_id IS NOT NULL
		  AND rb.deleted_at IS NULL
		  AND r.name = ?`
	if err := g2.Raw(query, userID, roles.RoleGatewayOwner).Scan(&ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

func (d *gatewayOwnershipDao) OtherOwnerGatewayExists(ctx context.Context, userID string) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var exists bool
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM gateways g
			WHERE g.deleted_at IS NULL
			  AND NOT EXISTS (
				SELECT 1
				FROM role_bindings rb
				JOIN roles r ON r.id = rb.role_id AND r.deleted_at IS NULL
				WHERE rb.gateway_id = g.id
				  AND rb.user_id = ?
				  AND rb.deleted_at IS NULL
				  AND r.name = ?
			  )
		)`
	if err := g2.Raw(query, userID, roles.RoleGatewayOwner).Scan(&exists).Error; err != nil {
		return false, err
	}
	return exists, nil
}

// GatewayBillingOwner is the one user a gateway's cost is charged to
// (API-OBS-12, cost-dashboard.spec.md "Billing owner").
type GatewayBillingOwner struct {
	GatewayID string `gorm:"column:gateway_id"`
	Namespace string `gorm:"column:namespace"`
	OwnerID   string `gorm:"column:owner_id"`
	// OwnerDisplayName and OwnerUsername feed the owner's name in
	// hypershell_billing_owner_info (API-OBS-13). The owner's email is not read.
	OwnerDisplayName *string `gorm:"column:owner_display_name"`
	OwnerUsername    string  `gorm:"column:owner_username"`
}

// BillingOwners returns the billing owner of every non-deleted gateway: the
// current gateway:owner RoleBinding with the earliest created_at, ties broken
// by the lowest RoleBinding ID. This is the order the gateway access API lists
// grants in, which the web-console BFF uses for the same rule. A role change
// keeps the binding's created_at; a revoked or demoted owner drops out, so the
// next-oldest owner takes over. Bindings of deleted users are ignored, as the
// access API ignores them. A gateway with no current owner is left out.
func (d *gatewayOwnershipDao) BillingOwners(ctx context.Context) ([]GatewayBillingOwner, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var owners []GatewayBillingOwner
	const query = `
		SELECT DISTINCT ON (g.id) g.id AS gateway_id, g.namespace AS namespace, rb.user_id AS owner_id,
			u.name AS owner_display_name, u.username AS owner_username
		FROM gateways g
		JOIN role_bindings rb ON rb.gateway_id = g.id AND rb.scope = ? AND rb.deleted_at IS NULL
		JOIN roles r ON r.id = rb.role_id AND r.deleted_at IS NULL AND r.name = ?
		JOIN users u ON u.id = rb.user_id AND u.deleted_at IS NULL
		WHERE g.deleted_at IS NULL
		ORDER BY g.id, rb.created_at ASC, rb.id ASC`
	if err := g2.Raw(query, roleBindings.ScopeGateway, roles.RoleGatewayOwner).Scan(&owners).Error; err != nil {
		return nil, err
	}
	return owners, nil
}
