package platformServiceAccounts

import (
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

const (
	StatusProvisioning = "provisioning"
	StatusReady        = "ready"
	// StatusDegraded marks an account whose Keycloak client does not yet match
	// the requested enabled state. Reconciliation converges it.
	StatusDegraded = "degraded"
	StatusDisabled = "disabled"
	StatusDeleting = "deleting"
	StatusError    = "error"
)

// PlatformServiceAccount is the durable, non-secret record of a platform-wide
// machine identity (PLAT-PSA-01). Client secrets and access tokens must never
// be added to it.
type PlatformServiceAccount struct {
	api.Meta
	Name        string  `json:"name" gorm:"not null"`
	Description *string `json:"description,omitempty"`
	CostCenter  *string `json:"cost_center,omitempty" gorm:"index"`
	Status      string  `json:"status" gorm:"not null;index"`
	// UserID is the account user. It is set once Keycloak has returned the
	// service-account username, so it is empty only while provisioning.
	UserID *string `json:"user_id,omitempty" gorm:"index"`
	// CreatedByUserID is the REST creator. It is nil for an imported account
	// (PLAT-PSA-27).
	CreatedByUserID *string `json:"created_by_user_id" gorm:"index"`
	// RepositoryID is the importing Repository of an imported account. It is
	// set only by the import write path at create, never changes, and is the
	// only record of the account's origin (PLAT-PSA-23). Nil for a
	// REST-created account.
	RepositoryID *string `json:"repository_id" gorm:"column:repository_id;index"`
	// SourceCommitSha is the 40-hex commit from which the declarative .hypershell
	// import last created or changed this account (PLAT-DATA-11, "Source commit").
	// It is read-only: set server-side only from the import metadata
	// (x-hypershell-import-commit-sha), never from a client body, and nil for a
	// REST-created account. A change of it alone does not increment Generation.
	SourceCommitSha *string `json:"source_commit_sha" gorm:"column:source_commit_sha"`
	// SourcePath is the repository-relative path of the file that declared this
	// resource at SourceCommitSha (PLAT-DATA-11, "Source path"). It is read-only:
	// set server-side only from the source_path of an import write, never from a
	// client body; empty when no file of the repository declared it, and nil for a
	// resource created directly through the REST API or hsctl apply.
	SourcePath         *string    `json:"source_path" gorm:"column:source_path"`
	KeycloakClientID   string     `json:"client_id" gorm:"not null;uniqueIndex"`
	KeycloakClientUUID string     `json:"-" gorm:"column:keycloak_client_uuid"`
	Subject            string     `json:"subject"`
	SecretGeneratedAt  *time.Time `json:"secret_generated_at,omitempty"`
	DisabledAt         *time.Time `json:"disabled_at,omitempty"`
	LastError          *string    `json:"last_error,omitempty"`
	// Generation starts at 1 and increments in each transaction that changes
	// a declared field, disabled_at, or the status to deleting (PLAT-PSA-29).
	Generation int64 `json:"generation" gorm:"not null;default:1"`
	// Conditions is written only by ReportPlatformServiceAccountIdentity
	// (PLAT-PSA-29). The account Dao's Update never writes it.
	Conditions Conditions `json:"-" gorm:"type:jsonb;not null;default:'[]'"`
	// Owners is not stored on the record. List and Get fill it from the owner
	// table, for a whole page in one query (PLAT-PSA-20). Nil means "not
	// loaded".
	Owners []Owner `json:"-" gorm:"-"`
	// FederatedCredentials is not stored on the record. List and Get fill it
	// from the federated credential table, ordered by name (PLAT-PSA-24).
	// Nil means "not loaded".
	FederatedCredentials []FederatedCredential `json:"-" gorm:"-"`
	// RepositoryURL is not stored. Readers fill it from the importing
	// Repository at response time; nil when RepositoryID is nil or the
	// Repository no longer exists (PLAT-PSA-24).
	RepositoryURL *string `json:"-" gorm:"-"`
}

// IsImported reports whether the account was created by the .hypershell
// import (PLAT-PSA-23).
func (a *PlatformServiceAccount) IsImported() bool {
	return a.RepositoryID != nil && *a.RepositoryID != ""
}

func (PlatformServiceAccount) TableName() string { return "platform_service_accounts" }

func (a *PlatformServiceAccount) BeforeCreate(_ *gorm.DB) error {
	if a.ID == "" {
		a.ID = api.NewID()
	}
	return nil
}

// PlatformServiceAccountOwner links a human user to an account they manage
// (PLAT-PSA-05).
type PlatformServiceAccountOwner struct {
	ServiceAccountID string    `json:"service_account_id" gorm:"primaryKey"`
	UserID           string    `json:"user_id" gorm:"primaryKey;index"`
	CreatedAt        time.Time `json:"created_at"`
}

func (PlatformServiceAccountOwner) TableName() string { return "platform_service_account_owners" }

// Owner is an owner with the details of its user record, so that a caller
// does not need the users inventory to show who owns an account
// (PLAT-PSA-20). Name and Email are nil when the user record has none.
type Owner struct {
	ServiceAccountID string    `gorm:"column:service_account_id"`
	UserID           string    `gorm:"column:user_id"`
	Username         string    `gorm:"column:username"`
	Name             *string   `gorm:"column:name"`
	Email            *string   `gorm:"column:email"`
	CreatedAt        time.Time `gorm:"column:created_at"`
}

// FederatedCredential is one federated credential of an imported account
// (PLAT-PSA-24). It holds no CI token and no secret. Only the import write
// path (PLAT-PSA-28) writes it, and its rows are deleted with the account.
type FederatedCredential struct {
	ID                  string  `json:"id" gorm:"primaryKey"`
	ServiceAccountID    string  `json:"service_account_id" gorm:"not null;index"`
	Name                string  `json:"name" gorm:"not null"`
	CIProviderID        string  `json:"ci_provider_id" gorm:"column:ci_provider_id;not null;index"`
	SubjectRepository   *string `json:"subject_repository" gorm:"column:subject_repository"`
	SubjectProjectPath  *string `json:"subject_project_path" gorm:"column:subject_project_path"`
	SubjectRef          *string `json:"subject_ref" gorm:"column:subject_ref"`
	SubjectEnvironment  *string `json:"subject_environment" gorm:"column:subject_environment"`
	SubjectWorkflowRef  *string `json:"subject_workflow_ref" gorm:"column:subject_workflow_ref"`
	SubjectRefProtected *bool   `json:"subject_ref_protected" gorm:"column:subject_ref_protected"`
	// SubjectEvents is the GitHub event allowlist (PLAT-DATA-25), stored
	// sorted as a JSON array; NULL means not set.
	SubjectEvents *[]string `json:"subject_events" gorm:"column:subject_events;serializer:json;type:jsonb"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	// ProviderName is not stored. Readers fill it from ci_providers so the
	// REST representation can show the CIProvider name (PLAT-PSA-24).
	ProviderName string `json:"-" gorm:"-"`
}

func (FederatedCredential) TableName() string {
	return "platform_service_account_federated_credentials"
}

func (c *FederatedCredential) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = api.NewID()
	}
	return nil
}
