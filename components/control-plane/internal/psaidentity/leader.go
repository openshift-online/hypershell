package psaidentity

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/leaderelection"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
)

// Lease timings of the recorded leader-election exception (STD-RCON-12).
const (
	LeaseDuration = 15 * time.Second
	RenewDeadline = 10 * time.Second
	RetryPeriod   = 2 * time.Second
)

// LeaderConfig configures RunWithLeaderElection.
type LeaderConfig struct {
	Kube kubernetes.Interface
	// Namespace is HYPERSHELL_NAMESPACE, the control plane's own namespace.
	Namespace string
	// Identity is the unique holder identity of this replica (the pod name).
	Identity      string
	LeaseDuration time.Duration
	RenewDeadline time.Duration
	RetryPeriod   time.Duration
}

// RunWithLeaderElection runs run only while this replica holds the Lease
// hypershell-platform-service-account-identity. The context passed to run ends
// when the lease is lost, before any further write. It competes again after a
// lost lease, and returns when ctx ends.
func RunWithLeaderElection(ctx context.Context, cfg LeaderConfig, run func(context.Context)) error {
	if cfg.LeaseDuration == 0 {
		cfg.LeaseDuration = LeaseDuration
	}
	if cfg.RenewDeadline == 0 {
		cfg.RenewDeadline = RenewDeadline
	}
	if cfg.RetryPeriod == 0 {
		cfg.RetryPeriod = RetryPeriod
	}
	lock := &resourcelock.LeaseLock{
		LeaseMeta:  metav1.ObjectMeta{Name: LeaseName, Namespace: cfg.Namespace},
		Client:     cfg.Kube.CoordinationV1(),
		LockConfig: resourcelock.ResourceLockConfig{Identity: cfg.Identity},
	}
	elector, err := leaderelection.NewLeaderElector(leaderelection.LeaderElectionConfig{
		Lock:            lock,
		LeaseDuration:   cfg.LeaseDuration,
		RenewDeadline:   cfg.RenewDeadline,
		RetryPeriod:     cfg.RetryPeriod,
		ReleaseOnCancel: true,
		Name:            LeaseName,
		Callbacks: leaderelection.LeaderCallbacks{
			OnStartedLeading: run,
			OnStoppedLeading: func() {
				slog.InfoContext(ctx, "Platform service-account identity reconciler stopped: not the leader", "identity", cfg.Identity)
			},
		},
	})
	if err != nil {
		return fmt.Errorf("configure leader election for Lease %s/%s: %w", cfg.Namespace, LeaseName, err)
	}
	for ctx.Err() == nil {
		// Run blocks while competing and leading; it returns after the lease is
		// lost, and the run context has then been cancelled.
		elector.Run(ctx)
	}
	return nil
}
