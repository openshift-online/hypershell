package platformServiceAccounts

import (
	"fmt"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"gorm.io/gorm"
)

func migration() *gormigrate.Migration {
	const accounts = "platform_service_accounts"
	const owners = "platform_service_account_owners"
	return &gormigrate.Migration{
		ID: "2026120210000001",
		Migrate: func(tx *gorm.DB) error {
			if err := dbmigrate.CreateTable(tx, &PlatformServiceAccount{}, &PlatformServiceAccountOwner{}); err != nil {
				return err
			}
			if err := db.CreateFK(tx,
				db.FKMigration{Model: accounts, Dest: "account_user", Field: "user_id", Reference: "users(id)"},
				db.FKMigration{Model: accounts, Dest: "creator_user", Field: "created_by_user_id", Reference: "users(id)"},
				db.FKMigration{Model: owners, Dest: "service_account", Field: "service_account_id", Reference: accounts + "(id)"},
				db.FKMigration{Model: owners, Dest: "owner_user", Field: "user_id", Reference: "users(id)"},
			); err != nil {
				return err
			}
			return tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_platform_service_accounts_active_name ON " + accounts + " (lower(name)) WHERE deleted_at IS NULL").Error
		},
		Rollback: func(tx *gorm.DB) error {
			if err := tx.Migrator().DropTable(&PlatformServiceAccountOwner{}); err != nil {
				return err
			}
			return tx.Migrator().DropTable(&PlatformServiceAccount{})
		},
	}
}

// migrationImportedAccounts adds the origin of an account and its federated
// credentials (PLAT-PSA-23, PLAT-PSA-24). It is additive: created_by_user_id
// becomes nullable for imported accounts, and REST-created rows keep their
// values. repository_id and ci_provider_id have no database foreign key so
// that this plugin's migrations do not depend on the order of the
// repositories and ciProviders plugin migrations. The import write path
// resolves both references before it writes, and the CIProvider delete is
// refused while a federated credential references the provider.
func migrationImportedAccounts() *gormigrate.Migration {
	const accounts = "platform_service_accounts"
	const creds = "platform_service_account_federated_credentials"
	return &gormigrate.Migration{
		ID: "2026120910000001",
		Migrate: func(tx *gorm.DB) error {
			for _, stmt := range []string{
				"ALTER TABLE " + accounts + " ALTER COLUMN created_by_user_id DROP NOT NULL",
				"ALTER TABLE " + accounts + " ADD COLUMN IF NOT EXISTS repository_id TEXT",
				"CREATE INDEX IF NOT EXISTS idx_platform_service_accounts_repository_id ON " + accounts + " (repository_id)",
			} {
				if err := tx.Exec(stmt).Error; err != nil {
					return err
				}
			}
			if err := dbmigrate.CreateTable(tx, &FederatedCredential{}); err != nil {
				return err
			}
			if err := tx.Exec("ALTER TABLE " + creds + " ADD CONSTRAINT fk_" + creds + "_service_account FOREIGN KEY (service_account_id) REFERENCES " + accounts + "(id) ON DELETE CASCADE").Error; err != nil {
				return err
			}
			return tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_" + creds + "_account_name ON " + creds + " (service_account_id, name)").Error
		},
		Rollback: func(tx *gorm.DB) error {
			if err := tx.Migrator().DropTable(&FederatedCredential{}); err != nil {
				return err
			}
			if err := tx.Exec("DROP INDEX IF EXISTS idx_platform_service_accounts_repository_id").Error; err != nil {
				return err
			}
			return tx.Exec("ALTER TABLE " + accounts + " DROP COLUMN IF EXISTS repository_id").Error
		},
	}
}

// migrationIdentityLifecycle adds the generation and the conditions of an
// account (PLAT-PSA-29). It is additive: existing rows start at generation 1
// with no condition.
func migrationIdentityLifecycle() *gormigrate.Migration {
	const accounts = "platform_service_accounts"
	return &gormigrate.Migration{
		ID: "2026121010000001",
		Migrate: func(tx *gorm.DB) error {
			for _, stmt := range []string{
				"ALTER TABLE " + accounts + " ADD COLUMN IF NOT EXISTS generation bigint NOT NULL DEFAULT 1",
				"ALTER TABLE " + accounts + " ADD COLUMN IF NOT EXISTS conditions jsonb NOT NULL DEFAULT '[]'",
			} {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("add platform service account identity columns: %w", err)
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			for _, stmt := range []string{
				"ALTER TABLE " + accounts + " DROP COLUMN IF EXISTS conditions",
				"ALTER TABLE " + accounts + " DROP COLUMN IF EXISTS generation",
			} {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("drop platform service account identity columns: %w", err)
				}
			}
			return nil
		},
	}
}

// migrationAddSourceCommit adds the nullable source_commit_sha column (PLAT-DATA-11,
// "Source commit"): the 40-hex commit from which the declarative .hypershell import
// last created or changed the account. It is additive: existing rows have no source
// commit. Raw ALTER TABLE is used instead of AutoMigrate, as for repository_id.
func migrationAddSourceCommit() *gormigrate.Migration {
	const accounts = "platform_service_accounts"
	return &gormigrate.Migration{
		ID: "2026121112000008",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE " + accounts + " ADD COLUMN IF NOT EXISTS source_commit_sha text").Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE " + accounts + " DROP COLUMN IF EXISTS source_commit_sha").Error
		},
	}
}

// migrationAddSubjectEvents adds the nullable subject_events column of a
// federated credential: the GitHub event allowlist (PLAT-DATA-25, PLAT-PSA-24),
// stored as a sorted JSON array. It is additive: existing rows keep NULL, so
// the broker applies the default list to them.
func migrationAddSubjectEvents() *gormigrate.Migration {
	const creds = "platform_service_account_federated_credentials"
	return &gormigrate.Migration{
		ID: "2026121410000001",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE " + creds + " ADD COLUMN IF NOT EXISTS subject_events jsonb").Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE " + creds + " DROP COLUMN IF EXISTS subject_events").Error
		},
	}
}

// migrationAddSourcePath adds the nullable source_path column (PLAT-DATA-11,
// "Source path"): the repository-relative path of the file that declared the
// account at source_commit_sha. Only an import write sets it; it is NULL for a
// account created directly through the REST API or hsctl apply, and for an imported
// account that no import has written since the column was added.
// A change of it alone never advances generation. Raw idempotent
// ALTER TABLE is used instead of AutoMigrate, as for source_commit_sha.
func migrationAddSourcePath() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121512000009",
		Migrate: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE platform_service_accounts ADD COLUMN IF NOT EXISTS source_path text").Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec("ALTER TABLE platform_service_accounts DROP COLUMN IF EXISTS source_path").Error
		},
	}
}
