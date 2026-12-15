package reconciler

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Verifies: OSG-SVCX-03.03, OSG-SVCX-02.04
func TestServiceExposureDriftDoesNotReopenProvisioning(t *testing.T) {
	// Every ingress gate is met, so the listener is renderable; exposure
	// drift alone must still not reopen provisioning.
	config := filepath.Join(t.TempDir(), "apps.json")
	if err := os.WriteFile(config, []byte(`{"Domain":"apps.example.test","GatewayName":"openshift-default","TLSEnforcementApproval":"SUPPORTEX-1","ProxyImage":"proxy:1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HYPERSHELL_APPS_CONFIG", config)
	for _, enabled := range []bool{true, false} {
		r, client := newRolloutReconciler(t, "gw-exposure", hashOf(t, "700m"), "700m")
		event := runningGatewayEvent("gw-exposure")
		mode := "managed"
		event.Resource.WorkspaceMode = &mode
		disabled := "disabled"
		event.Resource.GatewayServiceRouting = &disabled
		// The live gateway has no service listener or grants file, and the
		// owner changed the setting at an unchanged generation.
		event.Resource.ServiceDiscoveryEnabled = &enabled
		event.Resource.ServiceExposureGeneration = 2
		event.Resource.ObservedServiceExposureGeneration = 1
		if err := r.Handle(context.Background(), event); err != nil {
			t.Fatalf("Handle: %v", err)
		}
		if client.updates != 0 {
			t.Fatalf("exposure %v reopened full provisioning (%d applies)", enabled, client.updates)
		}
	}
}
