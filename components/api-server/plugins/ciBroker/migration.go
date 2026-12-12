package ciBroker

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

// migrationUsedTokens creates the single-use record of accepted CI tokens
// (PLAT-CITR-24). The unique key makes the insert of a replayed pair a no-op,
// so that two concurrent requests with one token cannot both proceed.
func migrationUsedTokens() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121118000001",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				CREATE TABLE IF NOT EXISTS ci_broker_used_tokens (
					ci_provider_id TEXT NOT NULL,
					jti TEXT NOT NULL,
					exp TIMESTAMPTZ NOT NULL,
					created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
					PRIMARY KEY (ci_provider_id, jti)
				);
				CREATE INDEX IF NOT EXISTS idx_ci_broker_used_tokens_exp ON ci_broker_used_tokens (exp);
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE IF EXISTS ci_broker_used_tokens`).Error
		},
	}
}
