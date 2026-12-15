package defaultworkspace

import (
	"context"
	"testing"

	dm "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	os "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/grpc"
)

type restartClient struct {
	os.OpenShellClient
	id            string
	phase         os.SandboxPhase
	stops, starts []string
}

func (c *restartClient) response() *os.SandboxResponse {
	return &os.SandboxResponse{Sandbox: &os.Sandbox{Metadata: &dm.ObjectMeta{Id: c.id}, Status: &os.SandboxStatus{Phase: c.phase}}}
}
func (c *restartClient) GetSandbox(context.Context, *os.GetSandboxRequest, ...grpc.CallOption) (*os.SandboxResponse, error) {
	return c.response(), nil
}
func (c *restartClient) StopSandbox(_ context.Context, r *os.StopSandboxRequest, _ ...grpc.CallOption) (*os.SandboxResponse, error) {
	c.stops = append(c.stops, r.RequestId)
	return c.response(), nil
}
func (c *restartClient) StartSandbox(_ context.Context, r *os.StartSandboxRequest, _ ...grpc.CallOption) (*os.SandboxResponse, error) {
	c.starts = append(c.starts, r.RequestId)
	return c.response(), nil
}

// Verifies: OSG-SVCX-17.01
func TestResumeAfterLostRestartAcknowledgments(t *testing.T) {
	c := &restartClient{id: "original", phase: os.SandboxPhase_SANDBOX_PHASE_READY}
	check := func(phase, want string, stop bool) {
		t.Helper()
		got, err := reconcileRestart(t.Context(), c, "demo", "original", "operation", phase, stop)
		if err != nil || got != want {
			t.Fatalf("%s => %s, %v", phase, got, err)
		}
	}
	check("restarting", "starting", true)
	check("restarting", "starting", true)
	if len(c.stops) != 2 || c.stops[0] != c.stops[1] {
		t.Fatal("stop retry lost its idempotency key")
	}
	// Stop completed while the controller was down. No supervisor pod remains.
	c.phase = os.SandboxPhase_SANDBOX_PHASE_STOPPED
	check("restarting", "starting", false)
	check("starting", "verifying", false)
	check("starting", "verifying", false)
	if len(c.starts) != 2 || c.starts[0] != c.starts[1] || c.starts[0] == c.stops[0] {
		t.Fatal("start retry idempotency")
	}
	c.phase = os.SandboxPhase_SANDBOX_PHASE_READY
	check("starting", "verifying", true)
	c.id = "new"
	check("restarting", "failed", true)
	c.phase = os.SandboxPhase_SANDBOX_PHASE_STOPPED
	check("starting", "failed", false)
	if len(c.stops) != 2 || len(c.starts) != 2 {
		t.Fatal("unexpected extra mutation")
	}
}
