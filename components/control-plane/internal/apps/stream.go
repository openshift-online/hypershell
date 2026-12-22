package apps

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"

	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
)

const (
	authzFilter  = "envoy.filters.http.ext_authz"
	streamFilter = "envoy.filters.http.ext_proc"
)

// The decision travels only in Envoy's request metadata. A user header cannot
// select a different installation or turn a protected stream into a public one.
func streamDecision(r route, public bool) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%t", r.Gateway.Name, r.Host, r.Version, r.IP+"\x00"+r.PodUID+"\x00"+r.SandboxID+"\x00"+r.Generation, public))))
}

type streamMonitor struct {
	ep.UnimplementedExternalProcessorServer
	c *controller
}

func (m streamMonitor) nextCheck(host, decision string, now time.Time) time.Duration {
	m.c.mu.RLock()

	r, ok := m.c.index[host]
	if deadline := m.c.syncExpiry[r.Gateway.Name]; m.c.managed && deadline.Before(r.Until) {
		r.Until = deadline
	}
	served, public := m.c.routeVerifiedLocked(host, now), m.c.public[host] == r.Version
	m.c.mu.RUnlock()
	if !ok || !served || !now.Before(r.Until) || decision != streamDecision(r, public) {
		return 0
	}
	// Leave time to deliver the reset before the advertised lease expires.
	return min(time.Second, r.Until.Sub(now)-500*time.Millisecond)
}

func (m streamMonitor) Process(s ep.ExternalProcessor_ProcessServer) error {
	return appsedge.Monitor(s, func(host, decision string, now time.Time) (time.Duration, <-chan struct{}) {
		return m.nextCheck(host, decision, now), nil
	})
}

func streamPatch(sni, cluster string) object {
	return object{
		"applyTo": "HTTP_FILTER",
		"match": object{"context": "GATEWAY", "listener": object{
			"portNumber": int64(443),
			"filterChain": object{"sni": sni, "filter": object{
				"name":      "envoy.filters.network.http_connection_manager",
				"subFilter": object{"name": authzFilter},
			}},
		}},
		"patch": object{"operation": "INSERT_AFTER", "value": object{
			"name": streamFilter, "typed_config": appsverifier.StreamConfig(cluster),
		}},
	}
}

// Reset streams when the control connection stops responding, even if the
// operating system has not yet detected a broken TCP connection.
func streamKeepalive(local bool) object {
	if local {
		// Limit a stalled loopback verifier to less than one policy lifetime.
		return object{"interval": "2s", "timeout": "1s"}
	}
	return object{"interval": "4s", "timeout": "3s"}
}
