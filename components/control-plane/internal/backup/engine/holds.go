package engine

import (
	"fmt"
	"sort"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// Restore phases (GTW-BKP-02).
const (
	RestorePhasePending   = "Pending"
	RestorePhaseVerifying = "Verifying"
	RestorePhaseRestoring = "Restoring"
	RestorePhaseChecking  = "Checking"
	RestorePhaseSucceeded = "Succeeded"
	RestorePhaseFailed    = "Failed"
)

// Durable restore progress.
//
// A restore that restarts resumes from its first incomplete step
// (GTW-BKP-11 "Restart", CTRL-CORE-23.02). The progress lives in the
// GatewayRestore's structured status fields, in the API record (the source of
// truth) rather than in cluster state a destination change could lose:
// completed_steps counts the steps 1 to 5 that are complete,
// checking_started_at keeps the 15-minute check timeout across a restart, and
// holds_gateway marks a failure after reactivation so the provisioning hold
// is reloaded after a restart. The message only describes the progress to
// people; nothing parses it.
const (
	totalRestoreSteps = 5
	heldNote          = "the gateway stays held until it is deleted"
)

var stepNames = [totalRestoreSteps + 1]string{
	"",
	"namespace and JWT key",
	"Vault mount and provider secrets",
	"database",
	"Keycloak clients",
	"service accounts",
}

// stepMessage describes the progress after step n.
func stepMessage(n int, note string) string {
	msg := fmt.Sprintf("Restoring: step %d of %d complete (%s)", n, totalRestoreSteps, stepNames[n])
	if n == totalRestoreSteps {
		msg += "; provisioning released, waiting for the gateway to become ready"
	}
	return withNote(msg, note)
}

// completedSteps is the restore's durable progress, bounded to 0..5.
func completedSteps(r *pb.GatewayRestore) int {
	n := int(r.GetCompletedSteps())
	if n < 0 {
		return 0
	}
	if n > totalRestoreSteps {
		return totalRestoreSteps
	}
	return n
}

func withNote(msg, note string) string {
	if note == "" {
		return msg
	}
	return msg + "; " + note
}

// HoldsFromRestores computes the provisioning holds from GatewayRestore
// records after a restart (GTW-BKP-11): a restore in Restoring whose steps
// 1-5 are not complete, or a restore that failed after reactivation, holds
// its gateway. For a gateway with several restores, the newest decides.
func HoldsFromRestores(restores []*pb.GatewayRestore) map[string]string {
	sorted := append([]*pb.GatewayRestore(nil), restores...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].GetMetadata().GetCreatedAt().AsTime().Before(sorted[j].GetMetadata().GetCreatedAt().AsTime())
	})
	holds := map[string]string{}
	for _, r := range sorted {
		gatewayID := r.GetGatewayId()
		if gatewayID == "" {
			continue
		}
		if restoreHolds(r) {
			holds[gatewayID] = r.GetMetadata().GetId()
		} else {
			delete(holds, gatewayID)
		}
	}
	return holds
}

func restoreHolds(r *pb.GatewayRestore) bool {
	switch r.GetPhase() {
	case RestorePhaseRestoring:
		return completedSteps(r) < totalRestoreSteps
	case RestorePhaseFailed:
		return r.GetHoldsGateway()
	default:
		return false
	}
}
