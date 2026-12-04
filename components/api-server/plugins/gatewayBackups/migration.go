package gatewayBackups

import (
	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
)

// migration creates gateway_backups with raw SQL rendered from the model
// (SDLC-CONF-02); AutoMigrate is forbidden.
func migration() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026120300000001",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &GatewayBackup{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&GatewayBackup{})
		},
	}
}
