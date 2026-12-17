package apps

import (
	"testing"
	"time"
)

// Verifies: OSG-SVCX-19.01
func TestDiscoveryBackoff(t *testing.T) {
	for i, seconds := range []int{2, 4, 8, 16, 32, 32, 32} {
		limit := time.Duration(seconds) * time.Second
		if got := retryDelay(i + 1); got > limit || got < limit*3/4 {
			t.Fatalf("attempt %d: %v", i+1, got)
		}
	}
}

func TestServiceLevels(t *testing.T) {
	now := time.Now()
	c := &controller{enabled: map[string]bool{"a": true}, views: map[string][]route{"a": {{Host: "live", Version: "v1", Until: now.Add(time.Minute)}, {Host: "expired", Until: now}}}, served: map[string]bool{"live": true}, servedBy: map[string]string{"live": "b"}, public: map[string]string{"live": "v1"}}
	c.prepared("a", "service_workspace_failed")
	c.health["a"].last = now.Add(-time.Minute)
	c.health["a"].disconnected = true
	c.restartPhase("a", "starting", now.Add(-time.Second))
	c.restartPhase("a", "starting", now)
	got := c.serviceLevels(now)
	for key, want := range map[string]int64{"desired": 1, "served": 0, "disconnected": 1, "public_desired": 1, "public_served": 0, "discovery_age_seconds": 60, "restart_age_seconds": 1, "starting": 1, "preparation_failed": 1, "listener_expiry_seconds": -1} {
		if got[key] != want {
			t.Fatalf("%s: %v", key, got)
		}
	}
	c.servedBy["live"] = "a"
	if c.serviceLevels(now)["public_served"] != 1 {
		t.Fatal("did not count applied public policy")
	}
	delete(c.health, "a")
	delete(c.enabled, "a")
	for k, v := range c.serviceLevels(now) {
		if k != "listener_expiry_seconds" && v != 0 {
			t.Errorf("stale %s = %d", k, v)
		}
	}
}

// Verifies: OSG-SVCX-19.01
func TestDiscoveryFailureCondition(t *testing.T) {
	c := &controller{enabled: map[string]bool{"a": true}, exposure: map[string][2]string{"a": {"enabled", ""}}}
	c.prepared("a", "service_workspace_failed")
	c.health["a"].disconnected = true
	for _, want := range []string{"service_workspace_failed", "service_discovery_disconnected"} {
		if state, reason, ok := c.observation("a"); !ok || state != "unavailable" || reason != want {
			t.Fatalf("%s: %s %s", want, state, reason)
		}
		c.prepared("a", "")
	}
	c.health["a"].disconnected = false
	if state, reason, _ := c.observation("a"); state != "enabling" || reason != ReasonRoutesPending {
		t.Fatalf("before snapshot: %s %s", state, reason)
	}
}
