package ciTrusts

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// deletedGatewaySweepInterval is the period of the deleted-gateway CITrust
// sweep. It matches the control plane's periodic CITrust resync, which then
// finds the new tombstones through ListPendingCITrustRevocations.
const deletedGatewaySweepInterval = 5 * time.Minute

// StartDeletedGatewaySweeper launches the periodic run of
// TombstoneTrustsOfDeletedGatewaysSQL (PLAT-CITR-29, "Tombstones from before
// durable deletion"). The migration runs the statement once; the sweep also
// tombstones the CITrusts of a Gateway that an older API server deletes
// without the cascade during a rolling update, so their access is revoked.
// The statement is idempotent and safe on concurrent replicas. The goroutine
// exits when ctx is cancelled. It is serve-only; the migrate command never
// calls it.
func StartDeletedGatewaySweeper(ctx context.Context, env *environments.Env) {
	// Called before the framework initializes the database: the DAO holds the
	// session factory by pointer and first uses it at the first tick.
	dao := NewCITrustDao(&env.Database.SessionFactory)
	go runDeletedGatewaySweepLoop(ctx, dao, deletedGatewaySweepInterval)
}

func runDeletedGatewaySweepLoop(ctx context.Context, dao RevocationDao, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			passCtx, cancel := context.WithTimeout(ctx, interval)
			if err := sweepTrustsOfDeletedGateways(passCtx, dao); err != nil {
				slog.WarnContext(passCtx, "CITrust deleted-gateway sweep failed, retrying at the next interval", "error", err)
			}
			cancel()
		}
	}
}

// sweepTrustsOfDeletedGateways runs one pass of the deleted-gateway sweep.
func sweepTrustsOfDeletedGateways(ctx context.Context, dao RevocationDao) error {
	n, err := dao.TombstoneTrustsOfDeletedGateways(ctx)
	if err != nil {
		return fmt.Errorf("tombstone the CITrusts of deleted gateways: %w", err)
	}
	if n > 0 {
		slog.InfoContext(ctx, "Tombstoned the CITrusts of deleted gateways", "count", n)
	}
	return nil
}
