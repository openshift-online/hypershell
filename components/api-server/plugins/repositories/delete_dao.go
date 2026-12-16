package repositories

import (
	"context"
	"hash/fnv"
	"time"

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
// transaction of ctx, without waiting. An import write holds the lock only for
// its own short transaction, so the delete retries the try for a bounded time
// (deleteLockWait) while one runs. When the lock is still busy after that,
// another delete holds it, and LockForDelete returns errDeleteInProgress
// rather than queue a request, with its pooled connection, behind a delete
// that can run for deleteRemovalBudget. The lock is held until the
// transaction ends. Outside a transaction it would be released at once, so a
// caller without one gets an error.
func (d *sqlRepositoryDao) LockForDelete(ctx context.Context, id string) error {
	if !db.HasTransaction(ctx) {
		return errNoTransaction
	}
	g2 := (*d.sessionFactory).New(ctx)
	deadline := time.Now().Add(deleteLockWait)
	for {
		var locked bool
		if err := g2.Raw("SELECT pg_try_advisory_xact_lock(?, ?)", lockKey(id), lockKey(importLockType)).
			Scan(&locked).Error; err != nil {
			return err
		}
		if locked {
			return nil
		}
		if time.Now().After(deadline) {
			return errDeleteInProgress
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(deleteLockRetry):
		}
	}
}

// deleteLockWait bounds how long a delete tries the import lock while import
// writes hold it shared, and deleteLockRetry is the pause between tries.
const (
	deleteLockWait  = 2 * time.Second
	deleteLockRetry = 50 * time.Millisecond
)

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

// DeleteImpactSummary reads the delete impact for a GET by ID with bounded
// queries: counts, and at most refusalListLimit names of each list.
func (d *sqlRepositoryDao) DeleteImpactSummary(ctx context.Context, repositoryID string) (*DeleteImpact, error) {
	g2 := (*d.sessionFactory).New(ctx)
	out := &DeleteImpact{Counts: map[string]int64{}}

	var counts []struct {
		Kind string `gorm:"column:kind"`
		N    int64  `gorm:"column:n"`
	}
	if err := g2.Raw(`SELECT kind, COUNT(*) AS n FROM (`+importedResourcesUnionSQL+`) t GROUP BY kind`,
		map[string]any{"repo": repositoryID}).Scan(&counts).Error; err != nil {
		return nil, err
	}
	for _, c := range counts {
		out.Counts[c.Kind] = c.N
		out.Total += c.N
	}
	// The names and their declarations (imported_resources.sources) come from
	// one bounded read per Kind.
	if out.Counts[kindGateway] > 0 {
		if err := g2.Raw(`SELECT name, source_path, source_commit_sha FROM gateways WHERE repository_id = ? AND deleted_at IS NULL ORDER BY name COLLATE "C", id LIMIT ?`,
			repositoryID, refusalListLimit).Scan(&out.GatewaySources).Error; err != nil {
			return nil, err
		}
		out.Gateways = sourceNames(out.GatewaySources)
	}
	if out.Counts[kindPlatformServiceAccount] > 0 {
		if err := g2.Raw(`SELECT name, source_path, source_commit_sha FROM platform_service_accounts WHERE repository_id = ? AND deleted_at IS NULL ORDER BY name COLLATE "C", id LIMIT ?`,
			repositoryID, refusalListLimit).Scan(&out.AccountSources).Error; err != nil {
			return nil, err
		}
		out.PlatformServiceAccounts = sourceNames(out.AccountSources)
	}

	if err := g2.Raw(`SELECT COUNT(*) FROM agent_runtimes WHERE repository_id = ? AND deleted_at IS NULL`, repositoryID).
		Scan(&out.RuntimeTotal).Error; err != nil {
		return nil, err
	}
	if out.RuntimeTotal > 0 {
		if err := g2.Raw(`SELECT id, name FROM agent_runtimes
			WHERE repository_id = ? AND deleted_at IS NULL ORDER BY name COLLATE "C", id LIMIT ?`, repositoryID, refusalListLimit).
			Scan(&out.Runtimes).Error; err != nil {
			return nil, err
		}
	}

	if out.Counts[kindPlatformServiceAccount] > 0 {
		if err := g2.Raw(`SELECT COUNT(*) FROM (`+soleGatewayOwnersSQL+`) t`, repositoryID).
			Scan(&out.SoleOwnerTotal).Error; err != nil {
			return nil, err
		}
		if out.SoleOwnerTotal > 0 {
			if err := g2.Raw(soleGatewayOwnersSQL+` LIMIT ?`, repositoryID, refusalListLimit).
				Scan(&out.SoleOwners).Error; err != nil {
				return nil, err
			}
		}
	}

	registered, err := d.RegisteredCITrustCount(ctx, repositoryID)
	if err != nil {
		return nil, err
	}
	out.RegisteredCITrusts = registered
	return out, nil
}

func (d *sqlRepositoryDao) ReferencingAgentRuntimes(ctx context.Context, repositoryID string) ([]NamedResource, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var refs []NamedResource
	if err := g2.Raw(`SELECT id, name FROM agent_runtimes
		WHERE repository_id = ? AND deleted_at IS NULL ORDER BY name COLLATE "C", id`, repositoryID).
		Scan(&refs).Error; err != nil {
		return nil, err
	}
	return refs, nil
}

// importedResourcesSQL lists every non-deleted resource whose repository_id
// ownership mark names the Repository, for each Kind that a delete removes
// (PLAT-DATA-46). AgentRuntime is not listed: it refuses the delete.
const importedResourcesSQL = importedResourcesUnionSQL + `
ORDER BY kind, name, id`

// importedResourcesUnionSQL is importedResourcesSQL with no order, for the
// counts of DeleteImpactSummary.
const importedResourcesUnionSQL = `
SELECT 'CITrust' AS kind, id, name FROM ci_trusts WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'PlatformServiceAccount', id, name FROM platform_service_accounts WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'Gateway', id, name FROM gateways WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'SandboxTemplate', id, name FROM sandbox_templates WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'ProviderSpec', id, name FROM provider_specs WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'ProviderBinding', id, name FROM provider_bindings WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'InferenceRoute', id, name FROM inference_routes WHERE repository_id = @repo AND deleted_at IS NULL
UNION ALL SELECT 'SecretSource', id, name FROM secret_sources WHERE repository_id = @repo AND deleted_at IS NULL`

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
ORDER BY a.name COLLATE "C"`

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
