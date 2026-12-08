package gatewayAccess

import (
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

// WorkspaceCreatorGrant is the per-gateway capability that lets a
// PlatformServiceAccount create workspaces and own the ones it created
// (GTW-ACC-17). It is a flag on the account's gateway access grant, not a tier:
// the account keeps gateway:viewer and the Role Bridge still assigns only
// openshell-user.
//
// The row is hard-deleted when the grant is cleared or the account's access is
// revoked, so a later grant can create it again; it is not historical state.
type WorkspaceCreatorGrant struct {
	ID        string    `gorm:"primaryKey"`
	GatewayID string    `gorm:"not null;index:idx_workspace_creator_gateway_user,unique"`
	UserID    string    `gorm:"not null;index:idx_workspace_creator_gateway_user,unique"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (WorkspaceCreatorGrant) TableName() string {
	return "gateway_workspace_creator_grants"
}

func (g *WorkspaceCreatorGrant) BeforeCreate(_ *gorm.DB) error {
	if g.ID == "" {
		g.ID = api.NewID()
	}
	return nil
}

// OwnedWorkspace records a workspace an automation identity created on a
// gateway (GTW-ACC-17). HyperShell stores ownership rather than reading it back
// from the gateway, so it survives an API server restart; the gateway remains the
// system of record for the workspace itself.
//
// The row is hard-deleted when the account's grant is released, so the name
// becomes available to another granted identity (and a still-existing workspace
// then fails closed on the gateway side). A soft delete would keep the unique
// (gateway, workspace) constraint occupied.
type OwnedWorkspace struct {
	ID        string    `gorm:"primaryKey"`
	GatewayID string    `gorm:"not null;index:idx_owned_workspace_gateway_name,unique"`
	UserID    string    `gorm:"not null;index"`
	Workspace string    `gorm:"not null;index:idx_owned_workspace_gateway_name,unique"`
	CreatedAt time.Time `gorm:"not null"`
}

func (OwnedWorkspace) TableName() string {
	return "gateway_owned_workspaces"
}

func (w *OwnedWorkspace) BeforeCreate(_ *gorm.DB) error {
	if w.ID == "" {
		w.ID = api.NewID()
	}
	return nil
}
