package gatewayBackups

import (
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

// Backup phases (gateway-backup-restore.spec.md GTW-BKP-01). The control plane
// writes every phase after Pending.
const (
	PhasePending   = "Pending"
	PhaseRunning   = "Running"
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
)

// IsBackupPhase reports whether phase is in the backup phase vocabulary.
func IsBackupPhase(phase string) bool {
	switch phase {
	case PhasePending, PhaseRunning, PhaseSucceeded, PhaseFailed:
		return true
	}
	return false
}

// BackupTransitionAllowed reports whether a backup may move from phase from to
// phase to (GTW-BKP-08): Pending to Running; Running to Running again (a run
// restarted by a controller restart); Running to Succeeded or Failed; Pending
// to Failed (a controller without a backup store). Succeeded and Failed are
// final.
func BackupTransitionAllowed(from, to string) bool {
	if from == "" {
		from = PhasePending
	}
	switch from {
	case PhasePending:
		return to == PhaseRunning || to == PhaseFailed
	case PhaseRunning:
		return to == PhaseRunning || to == PhaseSucceeded || to == PhaseFailed
	}
	return false
}

// GatewayBackup records one platform-admin request to back up one gateway and
// the outcome the owning control plane reports (GTW-BKP-01). Only the status
// fields change after create; the control plane writes them.
type GatewayBackup struct {
	api.Meta
	GatewayID   string `json:"gateway_id" gorm:"column:gateway_id;not null;index"`
	GatewayName string `json:"gateway_name" gorm:"column:gateway_name;not null"`
	ClusterID   string `json:"cluster_id" gorm:"column:cluster_id;not null;index"`
	CreatedBy   string `json:"created_by" gorm:"column:created_by;not null"`
	Phase       string `json:"phase" gorm:"column:phase;not null"`
	Message     string `json:"message" gorm:"column:message;not null;default:''"`
	// Manifest is the JSON-encoded manifest summary (GTW-BKP-05); NULL until the
	// backup succeeds.
	Manifest    *string    `json:"manifest" gorm:"column:manifest;type:jsonb"`
	StartedAt   *time.Time `json:"started_at" gorm:"column:started_at"`
	CompletedAt *time.Time `json:"completed_at" gorm:"column:completed_at"`
}

// TableName pins the clean snake_case table name.
func (GatewayBackup) TableName() string { return "gateway_backups" }

type GatewayBackupList []*GatewayBackup

func (d *GatewayBackup) BeforeCreate(tx *gorm.DB) error {
	if d.ID == "" {
		d.ID = api.NewID()
	}
	return nil
}
