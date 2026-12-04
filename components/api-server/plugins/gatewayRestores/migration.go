package gatewayRestores

import (
	"time"

	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

func migration() *gormigrate.Migration {
	type GatewayRestore struct {
		db.Model
		BackupId                string
		TargetCluster           *string
		ClusterId               string
		GatewayId               string
		CreatedBy               string
		Phase                   string
		Message                 string
		Checks                  string
		ProviderSecretsRestored bool
		StartedAt               *time.Time
		CompletedAt             *time.Time
	}

	return &gormigrate.Migration{
		ID: "2026120310433958",
		Migrate: func(tx *gorm.DB) error {
			return tx.AutoMigrate(&GatewayRestore{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&GatewayRestore{})
		},
	}
}
