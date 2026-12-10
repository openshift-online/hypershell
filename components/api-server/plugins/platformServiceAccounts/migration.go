package platformServiceAccounts

import (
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

// migrationSubjectIDsAndConditions adds the read-only subject_ids column of a
// federated credential (PLAT-DATA-25) and the conditions column of an account
// (PLAT-PSA-25) under a NEW migration ID. A fresh database already has both
// columns from the CreateTable of the earlier migrations, so each statement is
// idempotent, and conditions is converged to NOT NULL DEFAULT '[]' in both
// cases.
func migrationSubjectIDsAndConditions() *gormigrate.Migration {
	const accounts = "platform_service_accounts"
	const creds = "platform_service_account_federated_credentials"
	return &gormigrate.Migration{
		ID: "2026121010000001",
		Migrate: func(tx *gorm.DB) error {
			for _, stmt := range []string{
				"ALTER TABLE " + creds + " ADD COLUMN IF NOT EXISTS subject_ids JSONB",
				"ALTER TABLE " + accounts + " ADD COLUMN IF NOT EXISTS conditions JSONB",
				"UPDATE " + accounts + " SET conditions = '[]'::jsonb WHERE conditions IS NULL",
				"ALTER TABLE " + accounts + " ALTER COLUMN conditions SET DEFAULT '[]'::jsonb",
				"ALTER TABLE " + accounts + " ALTER COLUMN conditions SET NOT NULL",
			} {
				if err := tx.Exec(stmt).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			if err := tx.Exec("ALTER TABLE " + creds + " DROP COLUMN IF EXISTS subject_ids").Error; err != nil {
				return err
			}
			return tx.Exec("ALTER TABLE " + accounts + " DROP COLUMN IF EXISTS conditions").Error
		},
	}
}
