package appsverifier

import (
	"os"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier/testdata/kindmatrix"
)

// Verifies: OSG-SVCX-30.01, OSG-SVCX-33.02, OSG-SVCX-33.03
// The controller-backed suite exits before this test starts. Only publication
// RPCs are possible here. There is no controller Check or Process listener.
func TestKindReplicaSSOBearer(t *testing.T) {
	if os.Getenv("HS_BEARER_PORT") == "" {
		t.Skip("requires disposable managed Kind fixture")
	}
	kindmatrix.Run(t, 18082, func(b kindmatrix.Backend) (string, kindmatrix.Publish) {
		f := startReplica(t, b.Issuer, b.CA)
		addr := launchLoopback(t, "./envoy", object{"Kind": true, "Client": f.clientDir, "App": ".", "Host": b.Host, "Backend": b.Port, "Local": f.port})
		route := appsedge.Route{Gateway: kindmatrix.Gateway, Workspace: "default", Sandbox: "probe", Service: b.Service, Host: b.Host, IP: "10.2.3.4", Version: "v1", Generation: "g1", PodUID: "uid", SandboxID: "id"}
		t.Cleanup(func() {
			// Each host receives a wrong-audience denial and four valid calls.
			t.Logf("%s replica checks=%d streams=%d policy publications=%d identity lookups=%d", b.Service, f.checks.Load(), f.streams.Load(), f.calls.Load(), f.lookups.Load())
			if f.checks.Load() != 5 || f.streams.Load() != 5 || f.observed.Load() != 4 {
				t.Error("missing replica authorization or stream calls from the pinned Envoy client")
			}
			if f.publications != 3 || f.calls.Load() != f.publications || f.lookups.Load() != 1 {
				t.Error("unexpected publication or controller identity call during application traffic")
			}
		})
		return addr, func(t *testing.T, public bool) {
			now := time.Now()
			route.Public = public
			route.ProxyCA = nil
			if !public {
				route.ProxyCA = b.CA
			}
			route.Until = now.Add(5 * time.Second)
			f.publish(t, appsedge.Snapshot{Installation: "hyp0", IssuedAt: now, Routes: []appsedge.Route{route}})
		}
	})
}
