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
	UserID             *string    `json:"user_id,omitempty" gorm:"index"`
	CreatedByUserID    string     `json:"created_by_user_id" gorm:"not null;index"`
	KeycloakClientID   string     `json:"client_id" gorm:"not null;uniqueIndex"`
	KeycloakClientUUID string     `json:"-" gorm:"column:keycloak_client_uuid"`
	Subject            string     `json:"subject"`
	SecretGeneratedAt  *time.Time `json:"secret_generated_at,omitempty"`
	DisabledAt         *time.Time `json:"disabled_at,omitempty"`
	LastError          *string    `json:"last_error,omitempty"`
	// Owners is not stored on the record. List and Get fill it from the owner
	// table, for a whole page in one query (PLAT-PSA-20). Nil means "not
	// loaded".
	Owners []Owner `json:"-" gorm:"-"`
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
