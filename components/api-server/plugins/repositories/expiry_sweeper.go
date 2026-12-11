package repositories

import (
	"context"
	"log/slog"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// expirySweepInterval keeps the stored state of a Pending registration at
// most 10 minutes behind its pending_expires_at (PLAT-DATA-38, "Expiry").
const expirySweepInterval = 5 * time.Minute

// expiryFirstSweepDelay lets the framework open the database first: the sweeper
// starts from the serve command's PreRunE, before the database is up.
const expiryFirstSweepDelay = 15 * time.Second

// StartVerificationSweeper starts the background work of repository
// verification on a serving API server: in the mode enforce it stores and logs
// the enforcement start (PLAT-DATA-44, "Enforcement start"), and it stores
// Expired for each Pending registration after its pending_expires_at, with one
// update event each (PLAT-DATA-38). It returns at once; the work runs until
// ctx is done.
func StartVerificationSweeper(ctx context.Context, env *environments.Env) {
	go runVerificationSweeper(ctx, env)
}

func runVerificationSweeper(ctx context.Context, env *environments.Env) {
	timer := time.NewTimer(expiryFirstSweepDelay)
	defer timer.Stop()
	logged := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if !logged && repoverify.Current().Enforce() {
			start, err := repoverify.EnsureEnforcementStart(ctx, env.Database.SessionFactory.New(ctx))
			if err != nil {
				slog.ErrorContext(ctx, "repository verification enforcement start could not be stored", "error", err)
				timer.Reset(expiryFirstSweepDelay)
				continue
			}
			slog.InfoContext(ctx, "repository verification enforcement start", "enforcement_start", start.Format(time.RFC3339))
			logged = true
		}
		if err := Service(&env.Services).ExpirePending(ctx); err != nil {
			slog.ErrorContext(ctx, "repository registration expiry sweep failed", "error", err)
		}
		timer.Reset(expirySweepInterval)
	}
}
