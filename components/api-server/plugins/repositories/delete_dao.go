package repositories

import (
	"context"
	"hash/fnv"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
)

// importLockType is the type key of the per-Repository advisory lock that
// serializes a Repository delete with the import writes for that Repository
// (PLAT-DATA-46, "Import writes"). The lock uses the two-key form, whose key
// space does not overlap the single-key url lock (repositoryURLLockKey).
const importLockType = "repository-import"

// lockKey hashes s to a key of the two-key advisory lock form.
func lockKey(s string) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int32(h.Sum32())
}

// LockForDelete takes the import lock of Repository id exclusive in the
// transaction of ctx, waiting for the import writes that hold it. The lock is
// held until that transaction ends. Outside a transaction it would be released
// at once, so a caller without one gets an error.
func (d *sqlRepositoryDao) LockForDelete(ctx context.Context, id string) error {
	if !db.HasTransaction(ctx) {
		return errNoTransaction
	}
	g2 := (*d.sessionFactory).New(ctx)
	return g2.Exec("SELECT pg_advisory_xact_lock(?, ?)", lockKey(id), lockKey(importLockType)).Error
}

// LockForImportWrite takes the import lock of Repository id shared, without
// waiting: while a delete of the Repository holds it, the import write fails
// at once with errImportLockBusy instead of holding a connection for the whole
// delete (the caller answers Unavailable, which the control plane retries).
func (d *sqlRepositoryDao) LockForImportWrite(ctx context.Context, id string) error {
	if !db.HasTransaction(ctx) {
		return errNoTransaction
	}
	g2 := (*d.sessionFactory).New(ctx)
	var locked bool
	if err := g2.Raw("SELECT pg_try_advisory_xact_lock_shared(?, ?)", lockKey(id), lockKey(importLockType)).
		Scan(&locked).Error; err != nil {
		return err
	}
	if !locked {
		return errImportLockBusy
	}
	return nil
}

// GetForUpdate re-reads the Repository row locked FOR NO KEY UPDATE in the
// caller's transaction, so the delete decides on the row as it is under the
// lock. NO KEY UPDATE (not UPDATE) keeps a removal in its own detached
// transaction from waiting on this row if it ever writes a foreign key to it.
func (d *sqlRepositoryDao) GetForUpdate(ctx context.Context, id string) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item Repository
	if err := g2.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlRepositoryDao) ReferencingAgentRuntimes(ctx context.Context, repositoryID string) ([]NamedResource, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var refs []NamedResource
	if err := g2.Raw(`SELECT id, name FROM agent_runtimes
		WHERE repository_id = ? AND deleted_at IS NULL ORDER BY name, id`, repositoryID).
		Scan(&refs).Error; err != nil {
		return nil, err
	}
	return refs, nil
}

// importedResourcesSQL lists every non-deleted resource whose repository_id
// ownership mark names the Repository, for each Kind that a delete removes
// (PLAT-DATA-46). AgentRuntime is not listed: it refuses the delete.
const importedResourcesSQL = `
SELECT 'CITrust' AS kind, id, name FROM ci_trusts WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'PlatformServiceAccount', id, name FROM platform_service_accounts WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'Gateway', id, name FROM gateways WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'SandboxTemplate', id, name FROM sandbox_templates WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'ProviderSpec', id, name FROM provider_specs WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'ProviderBinding', id, name FROM provider_bindings WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'InferenceRoute', id, name FROM inference_routes WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'SecretSource', id, name FROM secret_sources WHERE repository_id = @repo AND deleted_at IS NULL
ORDER BY kind, name, id`

func (d *sqlRepositoryDao) ImportedResources(ctx context.Context, repositoryID string) ([]ImportedResource, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var out []ImportedResource
	if err := g2.Raw(importedResourcesSQL, map[string]any{"repo": repositoryID}).Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// soleGatewayOwnersSQL counts, for each imported PlatformServiceAccount of the
// Repository, the live gateways on which its account user holds gateway:owner
// and no other live user does, as the import delete of PLAT-PSA-13 checks
// (platformServiceAccounts accountGatewaysSQL), with the same sole-owner
// condition. An account whose delete is pending (status deleting) is not
// checked, as in that delete.
var soleGatewayOwnersSQL = `
SELECT a.name AS name, COUNT(DISTINCT g.id) AS gateways
FROM platform_service_accounts a
JOIN role_bindings rb ON rb.user_id = a.user_id AND rb.deleted_at IS NULL
JOIN roles r ON r.id = rb.role_id AND r.name = 'gateway:owner'
JOIN gateways g ON g.id = rb.gateway_id AND g.deleted_at IS NULL
WHERE a.repository_id = ? AND a.deleted_at IS NULL AND a.user_id IS NOT NULL AND a.status <> 'deleting'
  AND ` + platformServiceAccounts.SoleGatewayOwnerCondition("g.id", "a.user_id") + `
GROUP BY a.name
ORDER BY a.name`

func (d *sqlRepositoryDao) SoleGatewayOwners(ctx context.Context, repositoryID string) ([]SoleOwnerAccount, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var out []SoleOwnerAccount
	if err := g2.Raw(soleGatewayOwnersSQL, repositoryID).Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (d *sqlRepositoryDao) RegisteredCITrustCount(ctx context.Context, repositoryID string) (int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	if err := g2.Table("ci_trusts").
		Where("registered_repository_id = ? AND (repository_id IS NULL OR repository_id <> ?) AND deleted_at IS NULL",
			repositoryID, repositoryID).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
