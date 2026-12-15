package gateways

import (
	"encoding/json"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// Verifies: OSG-SVCX-17.01, SEC-RBAC-40.03
func TestRestartRecoveryWindow(t *testing.T) {
	now := time.Unix(5000, 0)
	for _, tc := range []struct {
		phase                   string
		age                     time.Duration
		result, operation, want string
		dispatched              bool
	}{
		{"queued", 16 * time.Second, "", "", "failed", false},
		{"restarting", 14 * time.Minute, "starting", "op", "starting", true},
		{"starting", 14 * time.Minute, "ready", "stale", "starting", true},
		{"verifying", 14 * time.Minute, "starting", "op", "verifying", true},
		{"starting", 15 * time.Minute, "", "", "failed", false},
		{"failed", 61 * time.Second, "", "", "", false},
	} {
		prior := restart{supervisor: supervisor{Sandbox: "demo", Version: "id:uid", RestartAllowed: true}, State: tc.phase, Operation: "op", At: now.Add(-tc.age).Unix()}
		data, err := json.Marshal(prior)
		if err != nil {
			t.Fatal(err)
		}
		// Discovery disconnected during recovery. Never lose a dispatched start.
		reply := &pb.SyncServicesResponse{}
		req := &pb.SyncServicesRequest{Result: &pb.SupervisorRestart{Sandbox: "demo", Version: "id:uid", Operation: tc.operation, State: tc.result}}
		_, raw, err := syncRestarts(snapshot{Restart: string(data)}, req, false, reply, now)
		var got restart
		if err != nil || json.Unmarshal([]byte(raw), &got) != nil || got.State != tc.want || (reply.Restart != nil) != tc.dispatched || (tc.dispatched && reply.Restart.Operation != "op") {
			t.Errorf("%+v: got state %q, dispatched %v, err %v", tc, got.State, reply.Restart != nil, err)
		}
	}
}
