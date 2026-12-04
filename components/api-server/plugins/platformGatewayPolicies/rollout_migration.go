package platformGatewayPolicies

import (
	"fmt"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// rolloutTable is the per-gateway rollout entries table (PLAT-DATA-35).
const rolloutTable = "platform_gateway_policy_gateway_status"

// migrationRolloutTable creates platform_gateway_policy_gateway_status
// (PLAT-DATA-35), moves each per-gateway entry of the policy status column into
// it when both the policy and the gateway are live and the policy targets the
// gateway, drops every other entry,
// and removes the per-gateway map from the status column. Raw SQL
// (SDLC-CONF-02) and idempotent: the table and index use IF NOT EXISTS, the copy
// skips existing rows, and a second run finds no map to move.
func migrationRolloutTable() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID:      "2026120310000001",
		Migrate: MigrateRolloutTable,
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE IF EXISTS ` + rolloutTable).Error
		},
	}
}

// copyStmt moves each per-gateway entry of a live policy's status document
// into the rollout table when the gateway is live and the policy still targets
// it (PLAT-PGP-22): an entry for a gateway the policy no longer targets would
// otherwise stay until the next policy update.
const copyStmt = `INSERT INTO platform_gateway_policy_gateway_status
			(policy_id, gateway_id, condition, revision, applied_revision, effective_mode, message,
			 non_compliant_sandbox_count, non_compliant_sandboxes, observed_at, updated_at)
		SELECT p.id, g.id, e.value->>'condition',
			COALESCE(e.value->>'revision', ''),
			COALESCE(e.value->>'applied_revision', ''),
			COALESCE(e.value->>'effective_mode', ''),
			COALESCE(e.value->>'message', ''),
			CASE WHEN jsonb_typeof(e.value->'non_compliant_sandboxes') = 'array'
				THEN jsonb_array_length(e.value->'non_compliant_sandboxes') ELSE 0 END,
			CASE WHEN jsonb_typeof(e.value->'non_compliant_sandboxes') = 'array'
				THEN ARRAY(SELECT n.name FROM jsonb_array_elements_text(e.value->'non_compliant_sandboxes')
					WITH ORDINALITY AS n(name, ord) ORDER BY n.ord LIMIT 20)
				ELSE '{}'::text[] END,
			CASE WHEN e.value->>'observed_at' ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-][0-9]{2}:[0-9]{2})$'
				THEN (e.value->>'observed_at')::timestamptz END,
			now()
		FROM platform_gateway_policies p
		CROSS JOIN LATERAL jsonb_each(
			CASE WHEN jsonb_typeof(p.status::jsonb->'gateways') = 'object'
				THEN p.status::jsonb->'gateways' ELSE '{}'::jsonb END) AS e
		JOIN gateways g ON g.id = e.key AND g.deleted_at IS NULL
		WHERE p.deleted_at IS NULL
			AND e.value->>'condition' IN ('Applied', 'Pending', 'Unsupported')
			AND ` + targetedExpr + `
		ON CONFLICT (policy_id, gateway_id) DO NOTHING`

// MigrateRolloutTable is the body of migrationRolloutTable. It is exported so
// the integration tests can re-run it against seeded legacy status documents.
func MigrateRolloutTable(tx *gorm.DB) error {
	// The gateways table belongs to the gateways plugin. The server registers
	// every plugin, and migrations run in id order, so the table exists here.
	// A test binary that links this plugin without the gateways plugin has no
	// gateways table: there the rollout table is created without the gateway
	// foreign key and there is nothing to copy, instead of failing every
	// migration of that binary.
	var hasGateways bool
	if err := tx.Raw(`SELECT to_regclass('gateways') IS NOT NULL`).Scan(&hasGateways).Error; err != nil {
		return fmt.Errorf("migrate policy rollout entries: look up the gateways table: %w", err)
	}
	gatewayFK := ""
	if hasGateways {
		gatewayFK = " REFERENCES gateways (id) ON DELETE CASCADE"
	}
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS platform_gateway_policy_gateway_status (
			policy_id TEXT NOT NULL REFERENCES platform_gateway_policies (id) ON DELETE CASCADE,
			gateway_id TEXT NOT NULL` + gatewayFK + `,
			condition TEXT NOT NULL,
			revision TEXT NOT NULL DEFAULT '',
			applied_revision TEXT NOT NULL DEFAULT '',
			effective_mode TEXT NOT NULL DEFAULT '',
			message TEXT NOT NULL DEFAULT '',
			non_compliant_sandbox_count INTEGER NOT NULL DEFAULT 0,
			non_compliant_sandboxes TEXT[] NOT NULL DEFAULT '{}',
			observed_at TIMESTAMPTZ NULL,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			PRIMARY KEY (policy_id, gateway_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_platform_gateway_policy_gateway_status_gateway_id
			ON platform_gateway_policy_gateway_status (gateway_id)`,
	}
	if hasGateways {
		stmts = append(stmts, copyStmt)
	}
	stmts = append(stmts, `UPDATE platform_gateway_policies
			SET status = status::jsonb - 'gateways'
			WHERE status::jsonb->'gateways' IS NOT NULL`)
	for _, s := range stmts {
		if err := tx.Exec(s).Error; err != nil {
			return fmt.Errorf("migrate policy rollout entries: %w", err)
		}
	}
	return nil
}
