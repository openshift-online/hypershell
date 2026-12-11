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
	PullRequestTitle        *string    `json:"-"`
	PullRequestAuthor       *string    `json:"-"`
	VerificationRequestedAt *time.Time `json:"verification_requested_at"`
	// PullRequestUrl is the column pull_request_url. It is unused: the API
	// server builds the pull request URL from forge_full_name at read time
	// (PLAT-DATA-40, "Pull request"), reads no value from it, and writes only
	// NULL. The column is kept for rollout compatibility, because an API server
	// from before pullRequestTitleMigration still reads and writes it during a
	// rolling update.
	PullRequestUrl *string `json:"-"`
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
