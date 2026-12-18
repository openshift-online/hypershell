package e2e

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Verifies: E2E-CORE-49.04
func TestSlowCanaryObservation(t *testing.T) {
	for _, mode := range []string{"fast", "slow", "timeout", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var reads atomic.Int32
				stop := observeSlowCanary(t.Context(), func(ctx context.Context) string {
					reads.Add(1)
					if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) != 5*time.Second {
						t.Error("diagnostic must be bounded to five seconds")
					}
					if mode == "slow" {
						return "snapshot"
					}
					<-ctx.Done()
					return ctx.Err().Error()
				})
				time.Sleep(44 * time.Second)
				synctest.Wait()
				if reads.Load() != 0 {
					t.Fatal("early read")
				}
				if mode == "fast" {
					if stop() != "" || reads.Load() != 0 {
						t.Fatal("read for completed create")
					}
					return
				}
				time.Sleep(time.Second)
				synctest.Wait()
				if reads.Load() != 1 {
					t.Fatal("missing snapshot")
				}
				if mode != "cancel" {
					time.Sleep(5 * time.Minute)
					synctest.Wait()
				}
				want := map[string]string{"slow": "snapshot", "timeout": context.DeadlineExceeded.Error(), "cancel": context.Canceled.Error()}[mode]
				if got := stop(); got != want || reads.Load() != 1 {
					t.Fatalf("snapshot %q reads %d", got, reads.Load())
				}
			})
		})
	}
}

// Verifies: E2E-CORE-49.04
func TestCanaryStatusDoesNotLogPrivateOutput(t *testing.T) {
	const private = "private-value"
	const sample = `{"name":"canary","phase":"Provisioning","policy":"private-value",
	"configuration_admission":{"state":"pending","error":"private-value"},
	"provisioning":{"phase":"preparation","driver_operation_pending":false},
	"conditions":[{"type":"ConfigurationReady","status":"False","reason":"ConfigurationPending","message":"private-value"},
	{"type":"private-value","status":"private-value","reason":"private-value"}]}`
	summary := readCanaryStatus(t.Context(), "canary", nil, "sh", "-c", "echo private-value >&2; echo '"+sample+"'")
	for _, want := range []string{"phase=Provisioning", "provisioning=preparation", "driver_pending=false", "admission=pending", "admission_error=true", "ConfigurationReady=False/ConfigurationPending", "unknown=unknown/unknown"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(summary, private) || strings.Contains(canarySummary("canary", []byte(strings.ReplaceAll(sample, "Provisioning", private))), private) {
		t.Fatal("leaked private output")
	}
	for _, cmd := range []string{
		"echo private-value; exit 1",
		"echo private-value >&2; echo '{'",
		"echo '{\"name\":\"another\"}'",
		"printf '%300000s' ' '; echo '{\"name\":\"canary\"}'",
	} {
		if readCanaryStatus(t.Context(), "canary", nil, "sh", "-c", cmd) != canaryUnavailable {
			t.Fatal("unexpected diagnostic output")
		}
	}
}
