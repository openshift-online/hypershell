package gatewayRestores

import (
	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
)

// migration creates gateway_restores with raw SQL rendered from the model
// (SDLC-CONF-02); AutoMigrate is forbidden.
func migration() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026120300000002",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &GatewayRestore{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&GatewayRestore{})
		},
	}
}

// migrationAddProgress adds the structured restore progress: completed_steps,
// checking_started_at, and holds_gateway (GTW-BKP-02, GTW-BKP-11, GTW-BKP-14).
// It runs after the create migration, which renders the current model, so
// each column is added only if missing.
func migrationAddProgress() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026120400000004",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`ALTER TABLE gateway_restores
				ADD COLUMN IF NOT EXISTS completed_steps INTEGER NOT NULL DEFAULT 0,
				ADD COLUMN IF NOT EXISTS checking_started_at TIMESTAMP WITH TIME ZONE,
				ADD COLUMN IF NOT EXISTS holds_gateway BOOLEAN NOT NULL DEFAULT false`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`ALTER TABLE gateway_restores
				DROP COLUMN IF EXISTS completed_steps,
				DROP COLUMN IF EXISTS checking_started_at,
				DROP COLUMN IF EXISTS holds_gateway`).Error
		},
	}
}
