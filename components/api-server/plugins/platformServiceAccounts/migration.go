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
