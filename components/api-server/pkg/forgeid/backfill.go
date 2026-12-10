package forgeid

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

// BackfillInterval is how often the backfill of stored matchers without IDs
// runs after the first run at start (PLAT-CITT-04).
const BackfillInterval = time.Hour

// BackfillRow is one stored github or gitlab matcher that has no recorded
// IDs: a CITrust or a PlatformServiceAccount federated credential.
type BackfillRow struct {
	// Kind names the stored matcher kind for logs ("CITrust" or
	// "FederatedCredential").
	Kind         string
	ID           string
	CIProviderID string
	Forge        string
	Issuer       string
	Subject      cisubject.Subject
}

// BackfillLocker is implemented by a store that can make one API server
// replica run the backfill at a time. TryLock returns ok false, and no
// error, when another replica holds the lock.
type BackfillLocker interface {
	TryLock(ctx context.Context) (unlock func(), ok bool, err error)
}

// BackfillStore reads the matchers without IDs and records resolved IDs.
type BackfillStore interface {
	// MissingIDs returns every stored github or gitlab matcher with no
	// recorded IDs.
	MissingIDs(ctx context.Context) ([]BackfillRow, error)
	// RecordIDs records ids for row. It writes nothing when the stored
	// matcher no longer has the subject and provider of row, or already has
	// IDs, so a concurrent write wins.
	RecordIDs(ctx context.Context, row BackfillRow, ids cisubject.IDs) error
}

// Backfill resolves and records the IDs of every stored matcher without IDs
// (PLAT-CITT-04). A row that fails is logged without the token and skipped,
// and the run continues; the returned error joins every row failure, so none
// is swallowed. It returns the number of rows recorded.
func Backfill(ctx context.Context, store BackfillStore, resolver Resolver) (int, error) {
	rows, err := store.MissingIDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("listing matchers without forge IDs: %w", err)
	}
	recorded := 0
	var errs []error
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		ids, err := resolver.Resolve(ctx, row.Forge, row.Issuer, row.Subject)
		if err == nil && ids.IsZero() {
			err = errors.New("the forge returned no IDs")
		}
		if err != nil {
			slog.WarnContext(ctx, "forge identity backfill: matcher not resolved", "kind", row.Kind, "id", row.ID, "error", err)
			errs = append(errs, fmt.Errorf("%s %s: %w", row.Kind, row.ID, err))
			if errors.Is(err, ErrRateLimited) {
				// Each further lookup would also be refused and would use
				// more of the shared quota. The next run continues.
				errs = append(errs, errors.New("the forge rate-limited the backfill; the run stopped and the next run continues"))
				break
			}
			continue
		}
		if err := store.RecordIDs(ctx, row, ids); err != nil {
			slog.WarnContext(ctx, "forge identity backfill: IDs not recorded", "kind", row.Kind, "id", row.ID, "error", err)
			errs = append(errs, fmt.Errorf("%s %s: recording IDs: %w", row.Kind, row.ID, err))
			continue
		}
		recorded++
	}
	return recorded, errors.Join(errs...)
}

// StartBackfill runs Backfill at start and then every interval until ctx is
// cancelled. ready reports whether the store can be used yet (the database is
// initialized after the serve command starts); the first run waits for it.
func StartBackfill(ctx context.Context, store BackfillStore, resolver Resolver, interval time.Duration, ready func() bool) {
	go runBackfillLoop(ctx, store, resolver, interval, ready, 5*time.Second)
}

func runBackfillLoop(ctx context.Context, store BackfillStore, resolver Resolver, interval time.Duration, ready func() bool, poll time.Duration) {
	for ready != nil && !ready() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(poll):
		}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		runBackfillOnce(ctx, store, resolver)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runBackfillOnce(ctx context.Context, store BackfillStore, resolver Resolver) {
	if locker, ok := store.(BackfillLocker); ok {
		unlock, locked, err := locker.TryLock(ctx)
		if err != nil {
			slog.WarnContext(ctx, "forge identity backfill: the run lock is not available; the run is skipped", "error", err)
			return
		}
		if !locked {
			// Another replica runs the backfill now.
			return
		}
		defer unlock()
	}
	recorded, err := Backfill(ctx, store, resolver)
	if err != nil {
		slog.WarnContext(ctx, "forge identity backfill finished with failures", "recorded", recorded, "error", err)
		return
	}
	if recorded > 0 {
		slog.InfoContext(ctx, "forge identity backfill finished", "recorded", recorded)
	}
}
