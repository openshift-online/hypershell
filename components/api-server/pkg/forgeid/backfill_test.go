package forgeid

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
)

type fakeStore struct {
	rows     []BackfillRow
	listErr  error
	recorded map[string]cisubject.IDs
	failID   string
}

func (s *fakeStore) MissingIDs(context.Context) ([]BackfillRow, error) { return s.rows, s.listErr }

func (s *fakeStore) RecordIDs(_ context.Context, row BackfillRow, ids cisubject.IDs) error {
	if row.ID == s.failID {
		return errors.New("write failed")
	}
	if s.recorded == nil {
		s.recorded = map[string]cisubject.IDs{}
	}
	s.recorded[row.ID] = ids
	return nil
}

type mapResolver map[string]error

func (r mapResolver) Resolve(_ context.Context, _, _ string, s cisubject.Subject) (cisubject.IDs, error) {
	if err := r[*s.Repository]; err != nil {
		return cisubject.IDs{}, err
	}
	return cisubject.IDs{RepositoryID: "1", RepositoryOwnerID: "2"}, nil
}

// Verifies: PLAT-CITT-04
func TestBackfill_ContinuesPastFailuresAndReportsThem(t *testing.T) {
	store := &fakeStore{failID: "t4", rows: []BackfillRow{
		{Kind: "CITrust", ID: "t1", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/ok")}},
		{Kind: "CITrust", ID: "t2", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/gone")}},
		{Kind: "FederatedCredential", ID: "t3", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/down")}},
		{Kind: "FederatedCredential", ID: "t4", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/ok2")}},
		{Kind: "FederatedCredential", ID: "t5", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/ok3")}},
	}}
	resolver := mapResolver{
		"a/gone": &NotFoundError{Key: "subject.repository", Value: "a/gone", Detail: "not found"},
		"a/down": &UnavailableError{Key: "subject.repository", Detail: "down"},
	}
	recorded, err := Backfill(context.Background(), store, resolver)
	if recorded != 2 || len(store.recorded) != 2 || store.recorded["t1"].RepositoryID != "1" || store.recorded["t5"].RepositoryID != "1" {
		t.Fatalf("recorded = %d %+v", recorded, store.recorded)
	}
	if !errors.Is(err, ErrNotFound) || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("error = %v, want every row failure joined", err)
	}
}

func TestBackfill_ListFailureIsReturned(t *testing.T) {
	if _, err := Backfill(context.Background(), &fakeStore{listErr: errors.New("db down")}, mapResolver{}); err == nil {
		t.Fatal("list failure swallowed")
	}
}

type signalStore struct {
	fakeStore
	done chan cisubject.IDs
}

func (s *signalStore) RecordIDs(_ context.Context, _ BackfillRow, ids cisubject.IDs) error {
	s.done <- ids
	return nil
}

func TestBackfillLoop_WaitsForReadyAndRunsAtStart(t *testing.T) {
	store := &signalStore{
		fakeStore: fakeStore{rows: []BackfillRow{{Kind: "CITrust", ID: "t1", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/ok")}}}},
		done:      make(chan cisubject.IDs, 1),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var readyCalls atomic.Int32
	stopped := make(chan struct{})
	go func() {
		runBackfillLoop(ctx, store, mapResolver{}, time.Hour, func() bool { return readyCalls.Add(1) > 2 }, time.Millisecond)
		close(stopped)
	}()
	select {
	case ids := <-store.done:
		if ids.RepositoryID != "1" {
			t.Fatalf("ids = %+v", ids)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("backfill did not run at start")
	}
	if readyCalls.Load() < 3 {
		t.Fatalf("ran before the store was ready (ready calls = %d)", readyCalls.Load())
	}
	cancel()
	<-stopped
}

// A rate-limited lookup stops the run, so the backfill does not spend more
// of the shared forge quota.
// Verifies: PLAT-CITT-04
func TestBackfill_StopsOnRateLimit(t *testing.T) {
	store := &fakeStore{rows: []BackfillRow{
		{Kind: "CITrust", ID: "t1", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/limited")}},
		{Kind: "CITrust", ID: "t2", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/ok")}},
	}}
	resolver := mapResolver{"a/limited": &UnavailableError{Key: "subject.repository", Detail: "429", RateLimited: true}}
	recorded, err := Backfill(context.Background(), store, resolver)
	if recorded != 0 || len(store.recorded) != 0 {
		t.Fatalf("the run continued after a rate limit: recorded %d", recorded)
	}
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("error = %v, want the rate limit reported", err)
	}
}

type lockingStore struct {
	fakeStore
	free     bool
	unlocked bool
}

func (s *lockingStore) TryLock(context.Context) (func(), bool, error) {
	if !s.free {
		return nil, false, nil
	}
	return func() { s.unlocked = true }, true, nil
}

// Only the replica that holds the advisory lock runs the backfill.
// Verifies: PLAT-CITT-04
func TestBackfill_RunsOnlyWithTheLock(t *testing.T) {
	rows := []BackfillRow{{Kind: "CITrust", ID: "t1", Forge: "github", Subject: cisubject.Subject{Repository: ptr("a/ok")}}}
	held := &lockingStore{fakeStore: fakeStore{rows: rows}}
	runBackfillOnce(context.Background(), held, mapResolver{})
	if len(held.recorded) != 0 {
		t.Fatal("the backfill ran while another replica held the lock")
	}
	free := &lockingStore{fakeStore: fakeStore{rows: rows}, free: true}
	runBackfillOnce(context.Background(), free, mapResolver{})
	if len(free.recorded) != 1 || !free.unlocked {
		t.Fatalf("recorded %d, unlocked %v", len(free.recorded), free.unlocked)
	}
}
