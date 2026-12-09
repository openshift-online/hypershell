package gatewayRestores

import (
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"gorm.io/gorm"
)

// Restore phases (gateway-backup-restore.spec.md GTW-BKP-02). The control plane
// writes every phase after Pending.
const (
	PhasePending   = "Pending"
	PhaseVerifying = "Verifying"
	PhaseRestoring = "Restoring"
	PhaseChecking  = "Checking"
	PhaseSucceeded = "Succeeded"
	PhaseFailed    = "Failed"
)

// Values of rebuild_sandboxes (GTW-BKP-13).
const (
	RebuildNone = "none"
	RebuildAll  = "all"
)

// IsRestorePhase reports whether phase is in the restore phase vocabulary.
func IsRestorePhase(phase string) bool {
	switch phase {
	case PhasePending, PhaseVerifying, PhaseRestoring, PhaseChecking, PhaseSucceeded, PhaseFailed:
		return true
	}
	return false
}

// nextRestorePhase is the one forward step each non-terminal phase may take
// (GTW-BKP-10 to GTW-BKP-14).
var nextRestorePhase = map[string]string{
	PhasePending:   PhaseVerifying,
	PhaseVerifying: PhaseRestoring,
	PhaseRestoring: PhaseChecking,
	PhaseChecking:  PhaseSucceeded,
}

// RestoreTransitionAllowed reports whether a restore may move from phase from
// to phase to: Pending, Verifying, Restoring, Checking, Succeeded in order;
// any non-terminal phase to Failed; a non-terminal phase to itself (a progress
// message); and Succeeded to itself, which may change only the sandbox list.
// Failed is final.
func RestoreTransitionAllowed(from, to string) bool {
	if from == "" {
		from = PhasePending
	}
	switch {
	case from == PhaseFailed:
		return false
	case from == to:
		return true
	case from == PhaseSucceeded:
		return false
	case to == PhaseFailed:
		return true
	}
	return nextRestorePhase[from] == to
}

// IsTerminalPhase reports whether a restore in phase has finished.
func IsTerminalPhase(phase string) bool {
	return phase == PhaseSucceeded || phase == PhaseFailed
}

// GatewayRestore records one platform-admin request to restore one
// GatewayBackup and the outcome the destination control plane reports
// (GTW-BKP-02). Only the status fields change after create; the control plane
// writes them, and the rebuild action moves sandbox entries to requested.
type GatewayRestore struct {
	api.Meta
	BackupID         string  `json:"backup_id" gorm:"column:backup_id;not null;index"`
	TargetCluster    *string `json:"target_cluster" gorm:"column:target_cluster"`
	ClusterID        string  `json:"cluster_id" gorm:"column:cluster_id;not null;index"`
	GatewayID        string  `json:"gateway_id" gorm:"column:gateway_id;not null;index"`
	CreatedBy        string  `json:"created_by" gorm:"column:created_by;not null"`
	Phase            string  `json:"phase" gorm:"column:phase;not null"`
	Message          string  `json:"message" gorm:"column:message;not null;default:''"`
	RebuildSandboxes string  `json:"rebuild_sandboxes" gorm:"column:rebuild_sandboxes;not null;default:'none'"`
	// Checks is the JSON-encoded list of checks after restore (GTW-BKP-14);
	// NULL until the control plane reports them.
	Checks                  *string `json:"checks" gorm:"column:checks;type:jsonb"`
	ProviderSecretsRestored bool    `json:"provider_secrets_restored" gorm:"column:provider_secrets_restored;not null;default:false"`
	// Sandboxes is the JSON-encoded list of backed-up sandboxes and their
	// rebuild_state (GTW-BKP-13); NULL until the control plane lists them. It
	// holds only workspace, name, state, and message, never a definition.
	Sandboxes   *string    `json:"sandboxes" gorm:"column:sandboxes;type:jsonb"`
	StartedAt   *time.Time `json:"started_at" gorm:"column:started_at"`
	CompletedAt *time.Time `json:"completed_at" gorm:"column:completed_at"`
	// CompletedSteps is how many of the restore steps 1 to 5 are complete
	// (GTW-BKP-11); the controller resumes from the next one after a restart.
	CompletedSteps int32 `json:"completed_steps" gorm:"column:completed_steps;not null;default:0"`
	// CheckingStartedAt is when the restore entered Checking (GTW-BKP-14).
	CheckingStartedAt *time.Time `json:"checking_started_at" gorm:"column:checking_started_at"`
	// HoldsGateway is true when the restore failed after its gateway was
	// reactivated; the gateway stays held until it is deleted (GTW-BKP-11).
	HoldsGateway bool `json:"holds_gateway" gorm:"column:holds_gateway;not null;default:false"`
}

// MaxCompletedSteps is the number of restore steps of GTW-BKP-11.
const MaxCompletedSteps = 5

// TableName pins the clean snake_case table name.
func (GatewayRestore) TableName() string { return "gateway_restores" }

type GatewayRestoreList []*GatewayRestore

func (d *GatewayRestore) BeforeCreate(tx *gorm.DB) error {
	if d.ID == "" {
		d.ID = api.NewID()
	}
	return nil
}
