package repositories

import (
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

func migration() *gormigrate.Migration {
	type Repository struct {
		db.Model
		Name           string
		Url            string
		Provider       string
		SecretSourceId string
		DefaultBranch  *string
		ImportPath     *string
		Status         *string
	}

	return &gormigrate.Migration{
		ID: "2026101000000001",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &Repository{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&Repository{})
		},
	}
}

// verificationMigration adds the verification fields of PLAT-DATA-38 and the
// enforcement start table of PLAT-DATA-44, and sets every existing
// registration to Pending with its own challenge (data-model.transitional.spec.md,
// PLAT-DATT-01). It changes no other field.
func verificationMigration() *gormigrate.Migration {
	columns := []string{
		"registrant text NOT NULL DEFAULT ''",
		"owners text NOT NULL DEFAULT ''",
		// An API server from before this migration still serves during a
		// rolling upgrade; a row it writes is Pending, and the sweeper gives
		// it a challenge (PLAT-DATT-01.04).
		"verification_state text NOT NULL DEFAULT 'Pending'",
		"verification_reason text NOT NULL DEFAULT 'AwaitingProof'",
		"challenge text NOT NULL DEFAULT ''",
		"forge_repository_id text NOT NULL DEFAULT ''",
		"forge_owner_id text NOT NULL DEFAULT ''",
		"forge_full_name text NOT NULL DEFAULT ''",
		"forge_default_branch text NOT NULL DEFAULT ''",
		"verified_at timestamptz",
		"verified_commit_sha text NOT NULL DEFAULT ''",
		"pull_request_number bigint",
		"pull_request_url text",
		"verification_requested_at timestamptz",
	}
	return &gormigrate.Migration{
		ID: "2026121100000001",
		Migrate: func(tx *gorm.DB) error {
			for _, c := range columns {
				if err := tx.Exec("ALTER TABLE repositories ADD COLUMN IF NOT EXISTS " + c).Error; err != nil {
					return fmt.Errorf("add repositories column %q: %w", c, err)
				}
			}
			if err := tx.Exec("CREATE TABLE IF NOT EXISTS " + repoverify.SettingsTable +
				" (id text PRIMARY KEY, enforcement_start timestamptz NOT NULL)").Error; err != nil {
				return fmt.Errorf("create %s: %w", repoverify.SettingsTable, err)
			}
			// The background pass looks for registrations with no challenge on
			// every run (PLAT-DATT-01.04); the partial index keeps that lookup
			// cheap once none is left.
			if err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_repositories_no_challenge ON repositories (created_at, id) " +
				"WHERE challenge = '' AND deleted_at IS NULL").Error; err != nil {
				return fmt.Errorf("create idx_repositories_no_challenge: %w", err)
			}
			var ids []string
			if err := tx.Raw("SELECT id FROM repositories WHERE challenge = ''").Scan(&ids).Error; err != nil {
				return fmt.Errorf("list repositories for the verification backfill: %w", err)
			}
			for _, id := range ids {
				challenge, err := repoverify.NewChallenge()
				if err != nil {
					return err
				}
				if err := tx.Exec(`UPDATE repositories SET challenge = ?, verification_state = ?, verification_reason = ?,
					registrant = '', owners = '', forge_repository_id = '', forge_owner_id = '',
					forge_full_name = '', forge_default_branch = '' WHERE id = ?`,
					challenge, repoverify.StatePending, repoverify.ReasonAwaitingProof, id).Error; err != nil {
					return fmt.Errorf("backfill the verification fields of repository %s: %w", id, err)
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			if err := tx.Exec("DROP INDEX IF EXISTS idx_repositories_no_challenge").Error; err != nil {
				return fmt.Errorf("drop idx_repositories_no_challenge: %w", err)
			}
			for _, c := range columns {
				name := strings.Fields(c)[0]
				if err := tx.Exec("ALTER TABLE repositories DROP COLUMN IF EXISTS " + name).Error; err != nil {
					return fmt.Errorf("drop repositories column %s: %w", name, err)
				}
			}
			return tx.Exec("DROP TABLE IF EXISTS " + repoverify.SettingsTable).Error
		},
	}
}

// pullRequestDisplayMigration adds the title and the author of the shown pull
// request (PLAT-DATA-38, PLAT-DATA-40 "Pull request detection"). It is
// additive: both are NULL until a report shows a pull request, and the
// existing pull_request_number and pull_request_url columns are kept.
func pullRequestDisplayMigration() *gormigrate.Migration {
	columns := []string{"pull_request_title", "pull_request_author"}
	return &gormigrate.Migration{
		ID: "2026121112000001",
		Migrate: func(tx *gorm.DB) error {
			for _, c := range columns {
				if err := tx.Exec("ALTER TABLE repositories ADD COLUMN IF NOT EXISTS " + c + " text").Error; err != nil {
					return fmt.Errorf("add repositories column %s: %w", c, err)
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			for _, c := range columns {
				if err := tx.Exec("ALTER TABLE repositories DROP COLUMN IF EXISTS " + c).Error; err != nil {
					return fmt.Errorf("drop repositories column %s: %w", c, err)
				}
			}
			return nil
		},
	}
}

// lastCheckMigration adds the check fields of the last accepted observation
// report and the answer to a verification request (PLAT-DATA-38, PLAT-DATA-40
// "Check fields"). It is additive and makes no backfill: last_checked_at and
// verification_request_answered_at are NULL and the reason and the message are
// empty until the first report after the upgrade.
func lastCheckMigration() *gormigrate.Migration {
	columns := []string{
		"last_checked_at timestamptz",
		"verification_request_answered_at timestamptz",
		"last_check_reason text NOT NULL DEFAULT ''",
		"last_check_message text NOT NULL DEFAULT ''",
	}
	return &gormigrate.Migration{
		ID: "2026121500000001",
		Migrate: func(tx *gorm.DB) error {
			for _, c := range columns {
				if err := tx.Exec("ALTER TABLE repositories ADD COLUMN IF NOT EXISTS " + c).Error; err != nil {
					return fmt.Errorf("add repositories column %q: %w", c, err)
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			for _, c := range columns {
				name := strings.Fields(c)[0]
				if err := tx.Exec("ALTER TABLE repositories DROP COLUMN IF EXISTS " + name).Error; err != nil {
					return fmt.Errorf("drop repositories column %s: %w", name, err)
				}
			}
			return nil
		},
	}
}
