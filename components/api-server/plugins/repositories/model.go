package repositories

import (
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

type Repository struct {
	api.Meta
	Name           string  `json:"name"`
	Url            string  `json:"url"`
	Provider       string  `json:"provider"`
	SecretSourceId string  `json:"secret_source_id"`
	DefaultBranch  *string `json:"default_branch"`
	ImportPath     *string `json:"import_path"`
	Status         *string `json:"status"`

	// Verification fields (PLAT-DATA-37, PLAT-DATA-38). Only the API server
	// writes them; a client value is ignored (PLAT-DATA-10).
	Registrant              string     `json:"registrant"`
	Owners                  string     `json:"-"` // JSON array of usernames
	VerificationState       string     `json:"verification_state"`
	VerificationReason      string     `json:"verification_reason"`
	Challenge               string     `json:"-"`
	ForgeRepositoryID       string     `json:"forge_repository_id"`
	ForgeOwnerID            string     `json:"forge_owner_id"`
	ForgeFullName           string     `json:"forge_full_name"`
	ForgeDefaultBranch      string     `json:"forge_default_branch"`
	VerifiedAt              *time.Time `json:"verified_at"`
	VerifiedCommitSha       string     `json:"verified_commit_sha"`
	PullRequestNumber       *int64     `json:"-"`
	PullRequestUrl          *string    `json:"-"`
	PullRequestTitle        *string    `json:"-"`
	PullRequestAuthor       *string    `json:"-"`
	VerificationRequestedAt *time.Time `json:"verification_requested_at"`

	// Check fields (PLAT-DATA-38, PLAT-DATA-40 "Check fields"): the last
	// accepted observation report, whatever its result.
	VerificationRequestAnsweredAt *time.Time `json:"verification_request_answered_at"`
	LastCheckedAt                 *time.Time `json:"last_checked_at"`
	LastCheckReason               string     `json:"last_check_reason"`
	LastCheckMessage              string     `json:"last_check_message"`
}

type RepositoryList []*Repository

// RepositoryPatchRequest is the REST PATCH body. Only secret_source_id
// changes; the other fields are set at create only and are accepted only with
// the stored value (PLAT-DATA-10, "Writable after create").
type RepositoryPatchRequest struct {
	SecretSourceId *string `json:"secret_source_id"`
	DefaultBranch  *string `json:"default_branch"`
	ImportPath     *string `json:"import_path"`
	Name           *string `json:"name"`
	Url            *string `json:"url"`
	Provider       *string `json:"provider"`
}

func (d *Repository) BeforeCreate(tx *gorm.DB) error {
	if d.ID == "" {
		d.ID = api.NewID()
	}
	return nil
}
