package psaidentity

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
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
	// client-go starts OnStartedLeading in a goroutine and does not wait for it.
	// runMu makes the run of a new term wait until the run of the last term
	// returned, so two runs never overlap after a quick re-acquire.
	var runMu sync.Mutex
	for ctx.Err() == nil {
		// A new elector per term: Run blocks while competing and leading, and
		// returns after the lease is lost, when the run context is cancelled.
		// When run returns while this replica still leads, the term context is
		// cancelled so that the lease is released (ReleaseOnCancel) instead of
		// held by a replica that does no work.
		termCtx, cancelTerm := context.WithCancel(ctx)
		config := leaderelection.LeaderElectionConfig{
			Lock:            lock,
			LeaseDuration:   cfg.LeaseDuration,
			RenewDeadline:   cfg.RenewDeadline,
			RetryPeriod:     cfg.RetryPeriod,
			ReleaseOnCancel: true,
			Name:            LeaseName,
			Callbacks: leaderelection.LeaderCallbacks{
				OnStartedLeading: func(leaderCtx context.Context) {
					runMu.Lock()
					defer runMu.Unlock()
					defer cancelTerm()
					if leaderCtx.Err() != nil {
						return
					}
					run(leaderCtx)
				},
				OnStoppedLeading: func() {
					slog.InfoContext(ctx, "Platform service-account identity reconciler stopped: not the leader", "identity", cfg.Identity)
				},
			},
		}
		elector, err := leaderelection.NewLeaderElector(config)
		if err != nil {
			cancelTerm()
			return fmt.Errorf("configure leader election for Lease %s/%s: %w", cfg.Namespace, LeaseName, err)
		}
		elector.Run(termCtx)
		cancelTerm()
		if ctx.Err() == nil {
			// Wait one retry period before competing again, so a run that
			// returns at once does not spin.
			select {
			case <-ctx.Done():
			case <-time.After(cfg.RetryPeriod):
			}
		}
	}
	return nil
}
