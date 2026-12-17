package providerBindings

import (
	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

func migration() *gormigrate.Migration {
	type ProviderBinding struct {
		db.Model
		Name            string
		WorkspaceId     string
		ProviderSpecId  string
		SecretSourceId  string
		RefreshStrategy *string `gorm:"type:jsonb"`
		Status          *string
	}

	return &gormigrate.Migration{
		ID: "2026100600000013",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &ProviderBinding{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&ProviderBinding{})
		},
	}
}

// migrationAddRepositoryOwnership adds the nullable repository_id ownership mark.
// It is NULL for resources created directly through the REST API or hsctl apply,
// and is set by the control-plane declarative-import reconciler for resources it
// imports from a Repository's .hypershell directory, scoping prune to the owning
// Repository. Raw ALTER TABLE is used instead of AutoMigrate because AutoMigrate's
// add-column path is unreliable under the test session's lib/pq driver with
// PreferSimpleProtocol.
func migrationAddRepositoryOwnership() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026101500000003",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE provider_bindings
					ADD COLUMN IF NOT EXISTS repository_id TEXT
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE provider_bindings
					DROP COLUMN IF EXISTS repository_id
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
		ID: "2026121112000006",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE provider_bindings
					ADD COLUMN IF NOT EXISTS source_commit_sha text
			`).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`
				ALTER TABLE provider_bindings
					DROP COLUMN IF EXISTS source_commit_sha
			`).Error
		},
	}
}

// migrationAddSourcePath adds the nullable source_path column (PLAT-DATA-11,
// "Source path"): the repository-relative path of the file that declared the
// resource at source_commit_sha. Only an import write sets it; it is NULL for a
// resource created directly through the REST API or hsctl apply, and for an imported
// resource that no import has written since the column was added. Raw idempotent
// ALTER TABLE is used instead of AutoMigrate, as for source_commit_sha.
func migrationAddSourcePath() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121512000005",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE provider_bindings ADD COLUMN IF NOT EXISTS source_path text").Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE provider_bindings DROP COLUMN IF EXISTS source_path").Error
		},
	}
}
