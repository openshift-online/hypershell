package gatewayAccess

import (
	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
	"gorm.io/gorm"
)

// migration creates the automation workspace creator grant and the workspace
// ownership record (GTW-ACC-17). Both are keyed by gateway and user, and
// ownership is unique per gateway and workspace name, so two identities can
// never own the same name.
func migration() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026120809000001",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &WorkspaceCreatorGrant{}, &OwnedWorkspace{})
		},
		Rollback: func(tx *gorm.DB) error {
			if err := tx.Migrator().DropTable(&OwnedWorkspace{}); err != nil {
				return err
			}
			return tx.Migrator().DropTable(&WorkspaceCreatorGrant{})
		},
	}
}
