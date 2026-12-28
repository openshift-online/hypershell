package ciTrusts

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// deletedGatewaySweepInterval is the period of the deleted-gateway CITrust
// sweep. It matches the control plane's periodic CITrust resync, which then
// finds the new tombstones through ListPendingCITrustRevocations.
const deletedGatewaySweepInterval = 5 * time.Minute

var deletedGatewaySweepOnce sync.Once

// startDeletedGatewaySweep starts, once per process, the periodic run of
// TombstoneTrustsOfDeletedGatewaysSQL (PLAT-CITR-29, "Tombstones from before
// durable deletion"). The migration runs it once; this sweep also covers a
// Gateway that an older API server deletes without the cascade during a
// rolling update. The statement is idempotent and safe on concurrent replicas.
// The first run waits one interval, so a short-lived process (a migration)
// never runs it.
func startDeletedGatewaySweep(dao RevocationDao) {
	deletedGatewaySweepOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(deletedGatewaySweepInterval)
			defer ticker.Stop()
			for range ticker.C {
				ctx, cancel := context.WithTimeout(context.Background(), deletedGatewaySweepInterval)
				if err := sweepTrustsOfDeletedGateways(ctx, dao); err != nil {
					slog.WarnContext(ctx, "CITrust deleted-gateway sweep failed, retrying at the next interval", "error", err)
				}
				cancel()
			}
		}()
	})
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
