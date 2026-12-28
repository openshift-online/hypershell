package ciTrusts

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
)

func migration() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026102600000002",
		Migrate: func(tx *gorm.DB) error {
			// Raw CREATE TABLE via the GORM schema (SDLC-CONF-02): AutoMigrate's
			// column-diff introspection fails closed under PreferSimpleProtocol
			// (production runs the pgx driver, gorm.io/driver/postgres) and aborted
			// every ci_trusts query with SQLSTATE 25P02 on hyp0. The CITrust model carries its own
			// TableName() and column/index tags, so the migration reuses it
			// directly rather than duplicating the field list.
			return dbmigrate.CreateTable(tx, &CITrust{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&CITrust{})
		},
	}
}

// migrationConverge is the new-ID convergence migration for ci_trusts
// (SDLC-CONF-09, SDLC-CONF-11, issue #862). Like ci_providers, the original
// migration above added TableName()+CreateTable under its already-shipped ID
// 2026102600000002, so upgraded hubs skipped the corrected body and kept the
// GORM-default-mangled "c_itrusts" table. A body fix under the shipped ID cannot
// reach those environments; convergence must run under a NEW ID that runs on
// every environment regardless of prior state.
//
// CITrust is an unused Kind and the mis-shipped "c_itrusts" table is empty
// (CI-trust writes could never resolve the mangled schema), so the simplest
// correct convergence is to drop the wrong table and create the clean one - no
// row copying. On a fresh or already-converged database the DROP IF EXISTS is a
// no-op and CreateTable recreates the clean table idempotently.
func migrationConverge() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026103000000002",
		Migrate: func(tx *gorm.DB) error {
			if err := tx.Exec("DROP TABLE IF EXISTS c_itrusts").Error; err != nil {
				return err
			}
			return dbmigrate.CreateTable(tx, &CITrust{})
		},
		// Convergence is not reversible: the stale table is intentionally dropped.
		Rollback: func(tx *gorm.DB) error { return nil },
	}
}

// migrationAddName adds the queryable name column (SDLC-CONF-13) under a NEW
// migration ID, because ci_trusts already shipped its table under ID
// 2026102600000002; editing that body is skipped on upgraded hubs (the #862
// lesson). It never uses AutoMigrate (SDLC-CONF-02).
//
// The name is backfilled from the FULL composite natural key
// (ci_provider_id/gateway_id/role, matching CITrust.DeriveName) so it is unique by
// construction for distinct trusts, and a UNIQUE index makes find-by-name resolve
// exactly one row. Each identity term is COALESCE'd because `a || '/' || b` yields
// NULL if ANY term is NULL, which would leave the name unresolvable. Two rows can
// still share the same composite identity on pre-existing data, so the shared
// helper de-duplicates colliding names collision-safely BEFORE creating the index,
// so the unique index can never fail and brick startup (FINDING 1/3). See
// dbmigrate.AddUniqueNameColumn.
func migrationAddName() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026110213000002",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.AddUniqueNameColumn(tx, "ci_trusts",
				`COALESCE(ci_provider_id,'') || '/' || COALESCE(gateway_id,'') || '/' || COALESCE(role,'')`)
		},
		Rollback: func(tx *gorm.DB) error {
			return dbmigrate.DropUniqueNameColumn(tx, "ci_trusts")
		},
	}
}

// migrationAddRepositoryOwnership adds the nullable repository_id ownership mark so
// the control-plane declarative-import reconciler can own and per-Repository prune
// imported CITrusts (PLAT-DATA-25, SEC-RBAC-26, issue #958). It is NULL for a trust
// created directly over REST or hsctl apply. It runs under a NEW migration ID
// because ci_trusts already shipped its table (ID 2026102600000002) and the
// convergence/name migrations: editing a shipped body is skipped on upgraded hubs
// (the #862 lesson). Raw ALTER TABLE is used instead of AutoMigrate because
// AutoMigrate's add-column path is unreliable under the test session's lib/pq driver
// with PreferSimpleProtocol (SDLC-CONF-02). The index matches the model's
// `column:repository_id;index` tag so a fresh CreateTable and an upgraded ALTER
// converge on the same schema.
func migrationAddRepositoryOwnership() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026110400000002",
		Migrate: func(tx *gorm.DB) error {
			if err := tx.Exec(`
				ALTER TABLE ci_trusts
					ADD COLUMN IF NOT EXISTS repository_id TEXT
			`).Error; err != nil {
				return err
			}
			return tx.Exec(`
				CREATE INDEX IF NOT EXISTS idx_ci_trusts_repository_id
					ON ci_trusts (repository_id)
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			if err := tx.Exec(`DROP INDEX IF EXISTS idx_ci_trusts_repository_id`).Error; err != nil {
				return err
			}
			return tx.Exec(`
				ALTER TABLE ci_trusts
					DROP COLUMN IF EXISTS repository_id
			`).Error
		},
	}
}

// migrationAddSubjectWorkflowRef adds the nullable subject_workflow_ref matcher
// key (PLAT-DATA-25: the GitHub job_workflow_ref claim) under a NEW migration ID,
// because editing a shipped body is skipped on upgraded hubs (the #862 lesson).
// The change is additive: existing rows keep NULL, which does not restrict the
// match. Raw ALTER TABLE is used instead of AutoMigrate (SDLC-CONF-02).
func migrationAddSubjectWorkflowRef() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026120911000002",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					ADD COLUMN IF NOT EXISTS subject_workflow_ref TEXT
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					DROP COLUMN IF EXISTS subject_workflow_ref
			`).Error
		},
	}
}

// migrationAddRegisteredRepository adds registered_repository_id, the Verified
// Repository of a CITrust (PLAT-DATA-42). Existing rows get an empty value and
// are linked when their Repository verifies ("Link on verification").
func migrationAddRegisteredRepository() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121100000002",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					ADD COLUMN IF NOT EXISTS registered_repository_id TEXT NOT NULL DEFAULT ''
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					DROP COLUMN IF EXISTS registered_repository_id
			`).Error
		},
	}
}

// migrationAddSourceCommit adds the nullable source_commit_sha column (PLAT-DATA-11,
// "Source commit"): the 40-hex commit from which the declarative .hypershell import
// last created or changed the resource. It is NULL for a resource created directly
// through the REST API or hsctl apply, and for a legacy import that carried no
// commit. Raw ALTER TABLE is used instead of AutoMigrate, as for repository_id.
func migrationAddSourceCommit() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121112000003",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					ADD COLUMN IF NOT EXISTS source_commit_sha text
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					DROP COLUMN IF EXISTS source_commit_sha
			`).Error
		},
	}
}

// migrationAddSubjectEvents adds the nullable subject_events column: the GitHub
// event allowlist of the subject (PLAT-DATA-25, "Event rule"), stored as a
// sorted JSON array. It is additive: existing rows keep NULL, so the broker
// applies the default list to them. Raw ALTER TABLE is used instead of
// AutoMigrate (SDLC-CONF-02).
func migrationAddSubjectEvents() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121410000002",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					ADD COLUMN IF NOT EXISTS subject_events jsonb
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE ci_trusts
					DROP COLUMN IF EXISTS subject_events
			`).Error
		},
	}
}

// migrationAddSourcePath adds the nullable source_path column (PLAT-DATA-11,
// "Source path"): the repository-relative path of the file that declared the
// trust at source_commit_sha. Only an import write sets it; it is NULL for a
// trust created directly through the REST API or hsctl apply, and for an imported
// trust that no import has written since the column was added. Raw idempotent
// ALTER TABLE is used instead of AutoMigrate, as for source_commit_sha.
func migrationAddSourcePath() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121512000002",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE ci_trusts ADD COLUMN IF NOT EXISTS source_path text").Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE ci_trusts DROP COLUMN IF EXISTS source_path").Error
		},
	}
}

// FinalizeLegacyTombstonesSQL marks every CITrust soft-deleted before durable
// deletion a finalized tombstone (PLAT-CITR-29, "Tombstones from before durable
// deletion"). It is idempotent. migrationAddRevocation runs it; it is exported
// so the integration test can apply it to a row it creates after the migration.
const FinalizeLegacyTombstonesSQL = `UPDATE ci_trusts SET revocation_state = 'finalized'
	WHERE deleted_at IS NOT NULL AND revocation_state IS NULL`

// TombstoneTrustsOfDeletedGatewaysSQL makes every live CITrust whose Gateway
// was soft-deleted before the Gateway delete cascaded to its CITrusts a
// tombstone, with the revocation context read from the deleted Gateway and the
// CIProvider, exactly as Delete records it (PLAT-CITR-29, "Tombstones from
// before durable deletion"). The tombstone is pending when the Gateway had a
// cluster and the trust was reported realized (CITrust.IsRealized), and
// finalized otherwise; the owning control plane finds a pending one through
// ListPendingCITrustRevocations. The client id falls back to the gateway id as
// GatewayKeycloakClientID does: jsonb_typeof guards a value that is not an
// object. It is idempotent.
const TombstoneTrustsOfDeletedGatewaysSQL = `UPDATE ci_trusts AS t SET
		deleted_at = NOW(),
		revocation_state = CASE
			WHEN COALESCE(g.cluster_id, '') = '' THEN 'finalized'
			WHEN COALESCE(t.status_exchange_endpoint, '') = ''
				AND COALESCE(t.status_workspace, '') = ''
				AND COALESCE(t.status_workflow_hint, '') = '' THEN 'finalized'
			ELSE 'pending' END,
		revocation_cluster_id = COALESCE(g.cluster_id, ''),
		revocation_gateway_client_id = COALESCE(NULLIF(CASE WHEN jsonb_typeof(g.oidc) = 'object'
			AND jsonb_typeof(g.oidc -> 'client_id') = 'string'
			THEN g.oidc ->> 'client_id' END, ''), g.id),
		revocation_forge = p.forge,
		revocation_idp_alias = COALESCE(p.status_idp_alias, '')
	FROM gateways AS g, ci_providers AS p
	WHERE t.gateway_id = g.id AND t.ci_provider_id = p.id
		AND t.deleted_at IS NULL AND g.deleted_at IS NOT NULL`

// migrationTombstoneTrustsOfDeletedGateways applies
// TombstoneTrustsOfDeletedGatewaysSQL once. It has no rollback: the
// tombstones stay, as a tombstone written by Delete stays.
func migrationTombstoneTrustsOfDeletedGateways() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026122810000003",
		Migrate: func(tx *gorm.DB) error {
			// The gateways and ci_providers tables belong to other plugins. The
			// server registers every plugin, and migrations run in id order, so
			// both tables exist here. A test binary that links this plugin
			// without one of them has no such table and no CITrust of a
			// deleted Gateway to tombstone: skip the statement there instead
			// of failing every migration of that binary.
			var hasTables bool
			if err := tx.Raw(`SELECT to_regclass('gateways') IS NOT NULL AND to_regclass('ci_providers') IS NOT NULL`).Scan(&hasTables).Error; err != nil {
				return fmt.Errorf("tombstone the CITrusts of deleted gateways: look up the gateways and ci_providers tables: %w", err)
			}
			if !hasTables {
				return nil
			}
			if err := tx.Exec(TombstoneTrustsOfDeletedGatewaysSQL).Error; err != nil {
				return fmt.Errorf("tombstone the CITrusts of deleted gateways: %w", err)
			}
			return nil
		},
		Rollback: func(*gorm.DB) error { return nil },
	}
}

// migrationAddRevocation adds the nullable revocation context columns of a
// CITrust tombstone (ci-trust-ext-api.spec.md PLAT-CITR-29). It is additive:
// live rows keep NULL. A row that was soft-deleted before this change has no
// revocation context, and no later code path can revoke it from a context, so
// the migration marks it finalized: it does not block a CIProvider delete, it
// is not listed as pending, and the orphan sweep removes its artifacts
// (PLAT-CITR-29, "Tombstones from before durable deletion"). The partial index
// serves ListPendingCITrustRevocations and the pending gauge. Raw idempotent
// SQL is used instead of AutoMigrate (SDLC-CONF-02).
func migrationAddRevocation() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026122810000002",
		Migrate: func(tx *gorm.DB) error {
			stmts := []string{
				`ALTER TABLE ci_trusts
					ADD COLUMN IF NOT EXISTS revocation_state text,
					ADD COLUMN IF NOT EXISTS revocation_cluster_id text,
					ADD COLUMN IF NOT EXISTS revocation_gateway_client_id text,
					ADD COLUMN IF NOT EXISTS revocation_forge text,
					ADD COLUMN IF NOT EXISTS revocation_idp_alias text`,
				FinalizeLegacyTombstonesSQL,
				`CREATE INDEX IF NOT EXISTS idx_ci_trusts_revocation_pending
					ON ci_trusts (revocation_cluster_id)
					WHERE revocation_state = 'pending'`,
			}
			for _, stmt := range stmts {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("migrate ci_trusts revocation columns: %w", err)
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				DROP INDEX IF EXISTS idx_ci_trusts_revocation_pending;
				ALTER TABLE ci_trusts
					DROP COLUMN IF EXISTS revocation_state,
					DROP COLUMN IF EXISTS revocation_cluster_id,
					DROP COLUMN IF EXISTS revocation_gateway_client_id,
					DROP COLUMN IF EXISTS revocation_forge,
					DROP COLUMN IF EXISTS revocation_idp_alias
			`).Error
		},
	}
}
