package gatewayAccess

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// defaultWorkspaceMigration creates the membership table. Raw SQL is used, as
// for the other new tables, so the unique and partial indexes are explicit.
func defaultWorkspaceMigration() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121122000001",
		Migrate: func(tx *gorm.DB) error {
			for _, statement := range []string{
				`CREATE TABLE IF NOT EXISTS default_workspace_memberships (
					id text PRIMARY KEY,
					gateway_id text NOT NULL,
					user_id text NOT NULL,
					status text NOT NULL,
					reason_code text,
					reason_message text,
					attempts integer NOT NULL DEFAULT 0,
					next_attempt_at timestamptz NOT NULL,
					last_attempt_at timestamptz,
					lease_token text,
					correlation_id text NOT NULL DEFAULT '',
					created_at timestamptz NOT NULL,
					updated_at timestamptz NOT NULL
				)`,
				`CREATE UNIQUE INDEX IF NOT EXISTS idx_default_workspace_memberships_grant
					ON default_workspace_memberships (gateway_id, user_id)`,
				`CREATE INDEX IF NOT EXISTS idx_default_workspace_memberships_due
					ON default_workspace_memberships (next_attempt_at) WHERE status <> 'ready'`,
			} {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE IF EXISTS default_workspace_memberships`).Error
		},
	}
}
