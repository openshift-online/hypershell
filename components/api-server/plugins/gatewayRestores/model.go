package gatewayRestores

import (
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

type GatewayRestore struct {
	api.Meta
	BackupId                string     `json:"backup_id"`
	TargetCluster           *string    `json:"target_cluster"`
	ClusterId               string     `json:"cluster_id"`
	GatewayId               string     `json:"gateway_id"`
	CreatedBy               string     `json:"created_by"`
	Phase                   string     `json:"phase"`
	Message                 string     `json:"message"`
	Checks                  string     `json:"checks"`
	ProviderSecretsRestored bool       `json:"provider_secrets_restored"`
	StartedAt               *time.Time `json:"started_at"`
	CompletedAt             *time.Time `json:"completed_at"`
}

type GatewayRestoreList []*GatewayRestore
type GatewayRestoreIndex map[string]*GatewayRestore

func (l GatewayRestoreList) Index() GatewayRestoreIndex {
	index := GatewayRestoreIndex{}
	for _, o := range l {
		index[o.ID] = o
	}
	return index
}

func (d *GatewayRestore) BeforeCreate(tx *gorm.DB) error {
	d.ID = api.NewID()
	return nil
}

type GatewayRestorePatchRequest struct {
	BackupId                *string    `json:"backup_id,omitempty"`
	TargetCluster           *string    `json:"target_cluster,omitempty"`
	ClusterId               *string    `json:"cluster_id,omitempty"`
	GatewayId               *string    `json:"gateway_id,omitempty"`
	CreatedBy               *string    `json:"created_by,omitempty"`
	Phase                   *string    `json:"phase,omitempty"`
	Message                 *string    `json:"message,omitempty"`
	Checks                  *string    `json:"checks,omitempty"`
	ProviderSecretsRestored *bool      `json:"provider_secrets_restored,omitempty"`
	StartedAt               *time.Time `json:"started_at,omitempty"`
	CompletedAt             *time.Time `json:"completed_at,omitempty"`
}
