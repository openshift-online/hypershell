package engine

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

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
// (GTW-BKP-11 "Restart", CTRL-CORE-23.02). The progress is recorded in the
// GatewayRestore's own message, the only durable status field the control
// plane writes during Restoring: after each of steps 1-5 the message reads
// "Restoring: step N of 5 complete (<name>)". The message is written only by
// this engine, so parsing it back is exact, and it keeps the progress in the
// API record (the source of truth) rather than in cluster state a destination
// change could lose. Checking records its start the same way so the 15-minute
// check timeout survives a restart, and a failure after reactivation carries
// heldMarker so the provisioning hold is reloaded after a restart.
const (
	totalRestoreSteps = 5
	heldMarker        = "the gateway stays held until it is deleted"
	checkingPrefix    = "Checking: started "
)

var stepPattern = regexp.MustCompile(`^Restoring: step ([1-5]) of 5 complete`)

var stepNames = [totalRestoreSteps + 1]string{
	"",
	"namespace and JWT key",
	"Vault mount and provider secrets",
	"database",
	"Keycloak clients",
	"service accounts",
}

// stepMessage is the durable progress message after step n.
func stepMessage(n int, note string) string {
	msg := fmt.Sprintf("Restoring: step %d of %d complete (%s)", n, totalRestoreSteps, stepNames[n])
	if n == totalRestoreSteps {
		msg += "; provisioning released, waiting for the gateway to become ready"
	}
	return withNote(msg, note)
}

// completedStep parses the last completed restore step from a message.
func completedStep(message string) int {
	m := stepPattern.FindStringSubmatch(message)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return n
}

func checkingMessage(started time.Time, note string) string {
	return withNote(checkingPrefix+started.UTC().Format(time.RFC3339), note)
}

// checkingStarted parses the Checking start time; ok is false when the
// message carries none.
func checkingStarted(message string) (time.Time, bool) {
	rest, ok := strings.CutPrefix(message, checkingPrefix)
	if !ok {
		return time.Time{}, false
	}
	if i := strings.IndexByte(rest, ';'); i >= 0 {
		rest = rest[:i]
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(rest))
	return t, err == nil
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
		return completedStep(r.GetMessage()) < totalRestoreSteps
	case RestorePhaseFailed:
		return strings.Contains(r.GetMessage(), heldMarker)
	default:
		return false
	}
}
