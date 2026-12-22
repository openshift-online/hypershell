package providerBindings

import (
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

type ProviderBinding struct {
	api.Meta
	Name            string  `json:"name"`
	WorkspaceId     string  `json:"workspace_id"`
	ProviderSpecId  string  `json:"provider_spec_id"`
	SecretSourceId  string  `json:"secret_source_id"`
	RefreshStrategy *string `json:"refresh_strategy" gorm:"type:jsonb"`
	// RepositoryId is the ownership mark set by the control-plane declarative
	// import reconciler when this resource originates from a Repository's
	// .hypershell import. It is nil for resources created directly through the
	// REST API or hsctl apply, which are never pruned by the import. It is
	// read-only in the client contract (set server-side, never by a client).
	RepositoryId *string `json:"repository_id"`
	// SourceCommitSha is the 40-hex commit from which the declarative .hypershell
	// import last created or changed this resource (PLAT-DATA-11, "Source commit").
	// It is read-only: set server-side only from the import metadata
	// (x-hypershell-import-commit-sha), never from a client body, and nil for a
	// resource created directly through the REST API or hsctl apply.
	SourceCommitSha *string `json:"source_commit_sha"`
	// SourcePath is the repository-relative path of the file that declared this
	// resource at SourceCommitSha (PLAT-DATA-11, "Source path"). It is read-only:
	// set server-side only from the source_path of an import write, never from a
	// client body; empty when no file of the repository declared it, and nil for a
	// resource created directly through the REST API or hsctl apply.
	SourcePath *string `json:"source_path"`
	Status     *string `json:"status"`
}

type ProviderBindingList []*ProviderBinding

type ProviderBindingPatchRequest struct {
	Name            *string `json:"name"`
	SecretSourceId  *string `json:"secret_source_id"`
	RefreshStrategy *string `json:"refresh_strategy"`
}

func (d *ProviderBinding) BeforeCreate(tx *gorm.DB) error {
	if d.ID == "" {
		d.ID = api.NewID()
	}
	return nil
}
