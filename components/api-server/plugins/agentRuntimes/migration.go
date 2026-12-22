package agentRuntimes

import (
	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

func migration() *gormigrate.Migration {
	type AgentRuntime struct {
		db.Model
		Name                string
		ClusterId           string
		GatewayId           string
		SandboxTemplateId   string
		Description         *string
		Cron                *string
		CoordinatorImage    *string
		ConcurrencyPolicy   *string
		LoginRefreshSeconds *int32
		Parameters          *string `gorm:"type:jsonb"`
		Status              *string
	}

	return &gormigrate.Migration{
		ID: "2026100600000010",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &AgentRuntime{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&AgentRuntime{})
		},
	}
}

// migrationAddRepositorySelector adds the nullable repository_id foreign key and
// the jsonb selector label list. Raw ALTER TABLE is used instead of AutoMigrate
// because AutoMigrate's add-column path is unreliable under the test session's
// lib/pq driver with PreferSimpleProtocol.
func migrationAddRepositorySelector() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026101000000002",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE agent_runtimes
					ADD COLUMN IF NOT EXISTS repository_id TEXT,
					ADD COLUMN IF NOT EXISTS selector JSONB
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE agent_runtimes
					DROP COLUMN IF EXISTS repository_id,
					DROP COLUMN IF EXISTS selector
			`).Error
		},
	}
}

// migrationAddStatusMessage adds the nullable status_message column that the
// control plane writes alongside status to surface the Degraded reason (the
// failing SecretSource name). Raw ALTER TABLE is used instead of AutoMigrate
// because AutoMigrate's add-column path is unreliable under the test session's
// lib/pq driver with PreferSimpleProtocol.
func migrationAddStatusMessage() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026101300000001",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE agent_runtimes
					ADD COLUMN IF NOT EXISTS status_message TEXT
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE agent_runtimes
					DROP COLUMN IF EXISTS status_message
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
		ID: "2026121112000002",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE agent_runtimes
					ADD COLUMN IF NOT EXISTS source_commit_sha text
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE agent_runtimes
					DROP COLUMN IF EXISTS source_commit_sha
			`).Error
		},
	}
}

// migrationAddSourcePath adds the nullable source_path column (PLAT-DATA-11,
// "Source path"): the repository-relative path of the file that declared the
// runtime at source_commit_sha. Only an import write sets it; it is NULL for a
// runtime created directly through the REST API or hsctl apply, and for an imported
// runtime that no import has written since the column was added. Raw idempotent
// ALTER TABLE is used instead of AutoMigrate, as for source_commit_sha.
func migrationAddSourcePath() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121512000001",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE agent_runtimes ADD COLUMN IF NOT EXISTS source_path text").Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE agent_runtimes DROP COLUMN IF EXISTS source_path").Error
		},
	}
}
