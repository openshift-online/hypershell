package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// The v0.1.12 CLI timeout and the driver's bootstrap grace are both 300s.
// Read before rollback and within the one-minute CLI renewal margin.
// The worker only uses prepared arguments, never the suite or its logger.
// Join it before proceeding to readiness checks.
func observeSlowCanary(parent context.Context, read func(context.Context) string) func() string {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan string, 1)
	go func() {
		select {
		case <-ctx.Done():
			done <- ""
		case <-time.After(45 * time.Second):
			probe, stop := context.WithTimeout(ctx, 5*time.Second)
			defer stop()
			done <- read(probe)
		}
	}()
	return func() string {
		cancel()
		return <-done
	}
}

const canaryUnavailable = "status unavailable"

type canaryOutput []byte

func (out *canaryOutput) Write(p []byte) (int, error) {
	if len(*out)+len(p) > 256<<10 {
		return 0, io.ErrShortWrite
	}
	*out = append(*out, p...)
	return len(p), nil
}

// The JSON may include full policy and private metadata. Do not stream it,
// stderr or error details to the human or structured runner log.
func readCanaryStatus(ctx context.Context, name string, env []string, bin string, args ...string) string {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var data canaryOutput
	cmd.Stdout = &data
	// Bound waits on inherited output descriptors of a wrapper's child.
	cmd.WaitDelay = 250 * time.Millisecond
	if cmd.Run() != nil {
		return canaryUnavailable
	}
	return canarySummary(name, data)
}

func knownStatus(value string, allowed ...string) string {
	if slices.Contains(allowed, value) {
		return value
	}
	return "unknown"
}

func canarySummary(name string, data []byte) string {
	var s struct {
		Name, Phase string
		Admission   struct {
			State, Error string
		} `json:"configuration_admission"`
		Provisioning struct {
			Phase         string
			DriverPending *bool  `json:"driver_operation_pending"`
			Started       string `json:"admission_start_time"`
			Rejected      string `json:"first_rejection_time"`
		}
		Conditions []struct{ Type, Status, Reason string }
	}
	if json.Unmarshal(data, &s) != nil || s.Name != name {
		return canaryUnavailable
	}
	p := s.Provisioning
	pending := "unknown"
	if p.DriverPending != nil {
		pending = fmt.Sprint(*p.DriverPending)
	}
	var result strings.Builder
	fmt.Fprintf(&result, "phase=%s provisioning=%s driver_pending=%s admission=%s started=%t rejected=%t admission_error=%t",
		knownStatus(s.Phase, "Provisioning", "Ready", "Error", "Deleting", "Stopped", "Suspended"),
		knownStatus(p.Phase, "preparation", "admission", "ready"), pending,
		knownStatus(s.Admission.State, "pending", "accepted", "rejected"), p.Started != "", p.Rejected != "", s.Admission.Error != "")
	for _, c := range s.Conditions[:min(len(s.Conditions), 16)] {
		kind := knownStatus(c.Type, "Ready", "ConfigurationReady", "DesiredConfigurationReady", "PodScheduled", "Bootstrapping", "WorkloadIdentity")
		status := knownStatus(c.Status, "True", "False", "Unknown")
		reason := knownStatus(c.Reason,
			"ConfigurationPending", "ConfigurationInvalid", "ConfigurationAccepted",
			"SupervisorNotConnected", "Unschedulable", "GenerationStarting",
			"DependenciesNotReady", "DependenciesReady", "BackendReady", "DriverResolved",
			"ComputeResourceMissing", "PodTerminated", "PodTerminating", "ProvisioningDeadlineElapsed")
		fmt.Fprintf(&result, " %s=%s/%s", kind, status, reason)
	}
	return result.String()
}
