package repositories

import (
	"context"
	"fmt"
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
// update event each (PLAT-DATA-38). In every mode it gives a registration
// that an API server from before the verification migration wrote during a
// rolling upgrade its own challenge (PLAT-DATT-01.04). It returns at once;
// the work runs until ctx is done.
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
		next, done := verificationSweep(ctx, env, &logged)
		if done {
			return
		}
		timer.Reset(next)
	}
}

// verificationSweep runs one pass and returns the delay to the next pass. It
// waits, and retries soon, while the framework has not yet opened the database
// or built the services; a failure in one pass is logged and never stops the
// API server.
func verificationSweep(ctx context.Context, env *environments.Env, logged *bool) (next time.Duration, done bool) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "repository verification sweep failed unexpectedly", "error", fmt.Sprint(r))
			next, done = expirySweepInterval, false
		}
	}()
	if ctx.Err() != nil {
		return 0, true
	}
	if env == nil || env.Database.SessionFactory == nil {
		return expiryFirstSweepDelay, false
	}
	svc := Service(&env.Services)
	if svc == nil {
		return expiryFirstSweepDelay, false
	}
	if !*logged && repoverify.Current().Enforce() {
		start, err := repoverify.EnsureEnforcementStart(ctx, env.Database.SessionFactory)
		if err != nil {
			slog.ErrorContext(ctx, "repository verification enforcement start could not be stored", "error", err)
			return expiryFirstSweepDelay, false
		}
		slog.InfoContext(ctx, "repository verification enforcement start", "enforcement_start", start.Format(time.RFC3339))
		*logged = true
	}
	if err := svc.BackfillChallenges(ctx); err != nil {
		slog.ErrorContext(ctx, "repository challenge backfill failed", "error", err)
	}
	if err := svc.ExpirePending(ctx); err != nil {
		slog.ErrorContext(ctx, "repository registration expiry sweep failed", "error", err)
	}
	return expirySweepInterval, false
}
