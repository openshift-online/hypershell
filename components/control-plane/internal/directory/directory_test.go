package directory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
)

type fakeLister struct {
	users []keycloak.RealmUser
	err   error
}

func (f fakeLister) ListRealmUsers(context.Context) ([]keycloak.RealmUser, error) {
	return f.users, f.err
}

func seeded() *Projection {
	p := NewProjection(fakeLister{users: []keycloak.RealmUser{
		{Username: "dana", Name: "Dana Scully", Email: "dana@x"},
		{Username: "dale", Name: "Dale Cooper"},
		{Username: "mulder", Name: "Fox Mulder"},
	}}, 0)
	p.refreshOnce(context.Background())
	return p
}

func TestSearch_SubstringOverUsernameAndName(t *testing.T) {
	p := seeded()
	got := p.Search("da", 50)
	if len(got) != 2 {
		t.Fatalf("Search(da) = %d users, want 2 (dana, dale)", len(got))
	}
	// Name match: "cooper" only matches dale's name.
	if got := p.Search("cooper", 50); len(got) != 1 || got[0].Username != "dale" {
		t.Fatalf("Search(cooper) = %v, want [dale]", got)
	}
}

func TestSearch_LimitCaps(t *testing.T) {
	if got := seeded().Search("", 1); len(got) != 1 {
		t.Fatalf("Search('' , limit 1) = %d, want 1", len(got))
	}
}

func TestResolve_ExactCaseInsensitive(t *testing.T) {
	p := seeded()
	u, ok := p.Resolve("DANA")
	if !ok || u.Email != "dana@x" {
		t.Fatalf("Resolve(DANA) = %v, %v; want dana found", u, ok)
	}
	if _, ok := p.Resolve("ghost"); ok {
		t.Fatal("Resolve(ghost) found a user that is not in the realm")
	}
}

// emptyThenPopulated returns no users on the first call (Keycloak realm import
// not finished) and one user afterwards.
type emptyThenPopulated struct{ calls int }

func (l *emptyThenPopulated) ListRealmUsers(context.Context) ([]keycloak.RealmUser, error) {
	l.calls++
	if l.calls == 1 {
		return nil, nil
	}
	return []keycloak.RealmUser{{Username: "alice"}}, nil
}

// Run must refill the snapshot via the startup fast-retry when the first refresh
// came back empty, without waiting for the (here: very long) steady interval.
func TestRun_FastRetriesWhileEmpty(t *testing.T) {
	old := startupRetryInterval
	startupRetryInterval = time.Millisecond
	defer func() { startupRetryInterval = old }()

	p := NewProjection(&emptyThenPopulated{}, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = p.Run(ctx) }()

	deadline := time.After(2 * time.Second)
	for {
		if _, ok := p.Resolve("alice"); ok {
			return
		}
		select {
		case <-deadline:
			t.Fatal("snapshot stayed empty; startup fast-retry did not refill after the realm became ready")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestRefresh_KeepsPreviousSnapshotOnError(t *testing.T) {
	p := seeded()
	p.lister = fakeLister{err: errors.New("keycloak down")}
	p.refreshOnce(context.Background())
	if _, ok := p.Resolve("dana"); !ok {
		t.Fatal("a failed refresh must keep the previous snapshot")
	}
}

// listResult is one scripted ListRealmUsers outcome.
type listResult struct {
	users []keycloak.RealmUser
	err   error
}

// scriptedLister returns its results in order, then repeats the last one.
type scriptedLister struct {
	mu      sync.Mutex
	results []listResult
	calls   int
}

func (l *scriptedLister) ListRealmUsers(context.Context) ([]keycloak.RealmUser, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	result := l.results[min(l.calls, len(l.results)-1)]
	l.calls++
	return result.users, result.err
}

func (l *scriptedLister) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

var errChanged = fmt.Errorf("%w: user count went from 3 to 4 to 4", keycloak.ErrInconsistentListing)

func noRetryDelay(t *testing.T) {
	t.Helper()
	old := inconsistentRetryDelay
	inconsistentRetryDelay = 0
	t.Cleanup(func() { inconsistentRetryDelay = old })
}

func searchUsernames(p *Projection, query string) []string {
	var names []string
	for _, u := range p.Search(query, 50) {
		names = append(names, u.Username)
	}
	return names
}

var danaAndDale = []keycloak.RealmUser{
	{Username: "dana", Name: "Dana Scully", Subject: "sub-dana"},
	{Username: "dale", Name: "Dale Cooper", Subject: "sub-dale"},
}

// GTW-ACC-09.03: a realm change during a refresh makes that read inconsistent;
// the refresh reads again in the same cycle and the projection still holds
// dana and dale, each exactly once.
func TestRefresh_RealmChangeDuringRefreshKeepsExistingUsers(t *testing.T) {
	noRetryDelay(t)
	withService := append(append([]keycloak.RealmUser(nil), danaAndDale...), keycloak.RealmUser{Username: "service-account-ci", Subject: "sub-ci"})
	lister := &scriptedLister{results: []listResult{{users: danaAndDale}, {err: errChanged}, {users: withService}}}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())
	p.refreshOnce(context.Background())

	if got := lister.callCount(); got != 3 {
		t.Fatalf("ListRealmUsers calls = %d, want 3 (one read, then an inconsistent read retried in the same cycle)", got)
	}
	if got := searchUsernames(p, "dana"); len(got) != 1 || got[0] != "dana" {
		t.Fatalf("Search(dana) = %v, want exactly [dana]", got)
	}
	if got := searchUsernames(p, "dale"); len(got) != 1 {
		t.Fatalf("Search(dale) = %v, want exactly [dale]", got)
	}
	if _, ok := p.Resolve("service-account-ci"); !ok {
		t.Fatal("the consistent re-read in the same cycle was not published")
	}
}

// GTW-ACC-09.04: when every read of a cycle is inconsistent, the previous
// snapshot is kept, the reads are bounded, and the next cycle reads again.
func TestRefresh_InconsistentReadsKeepPreviousSnapshot(t *testing.T) {
	noRetryDelay(t)
	lister := &scriptedLister{results: []listResult{{users: danaAndDale}, {err: errChanged}, {err: errChanged}, {err: errChanged}, {users: danaAndDale[:1]}}}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())
	p.refreshOnce(context.Background())

	if got := lister.callCount(); got != 1+refreshAttempts {
		t.Fatalf("ListRealmUsers calls = %d, want %d (bounded retries in one cycle)", got, 1+refreshAttempts)
	}
	if got := searchUsernames(p, "da"); len(got) != 2 {
		t.Fatalf("Search(da) after inconsistent reads = %v, want the previous snapshot [dana dale]", got)
	}

	p.refreshOnce(context.Background())
	if _, ok := p.Resolve("dale"); ok {
		t.Fatal("the next cycle did not read the realm again and publish the consistent listing")
	}
}

// Errors other than an inconsistent listing (Keycloak unavailable) are not
// retried within the cycle; the previous snapshot is kept.
func TestRefresh_UnavailableIsNotRetriedInCycle(t *testing.T) {
	noRetryDelay(t)
	lister := &scriptedLister{results: []listResult{{users: danaAndDale}, {err: errors.New("keycloak down")}}}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 2 {
		t.Fatalf("ListRealmUsers calls = %d, want 2", got)
	}
	if _, ok := p.Resolve("dana"); !ok {
		t.Fatal("a failed refresh must keep the previous snapshot")
	}
}

// GTW-ACC-09.05: a first refresh that cannot publish a consistent listing
// publishes nothing, and Run reads the realm again on the startup retry cycle.
// Run's own first refresh fails too, so only the startup retry (not the
// one-hour steady interval) can publish the snapshot.
func TestRun_FirstRefreshInconsistentPublishesNothing(t *testing.T) {
	noRetryDelay(t)
	results := make([]listResult, 0, 2*refreshAttempts+1)
	for range 2 * refreshAttempts {
		results = append(results, listResult{err: errChanged})
	}
	lister := &scriptedLister{results: append(results, listResult{users: danaAndDale})}
	p := NewProjection(lister, time.Hour)
	p.refreshOnce(context.Background())
	if p.snapshot() != nil {
		t.Fatalf("first inconsistent refresh published %v, want no snapshot", p.snapshot())
	}
	if got := searchUsernames(p, ""); len(got) != 0 {
		t.Fatalf("Search before the first published snapshot = %v, want none", got)
	}

	old := startupRetryInterval
	startupRetryInterval = time.Millisecond
	defer func() { startupRetryInterval = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = p.Run(ctx) }()
	deadline := time.After(2 * time.Second)
	for {
		if _, ok := p.Resolve("dana"); ok {
			break
		}
		select {
		case <-deadline:
			t.Fatal("Run did not read the realm again after a first refresh that published nothing")
		case <-time.After(time.Millisecond):
		}
	}
	if got := lister.callCount(); got <= 2*refreshAttempts {
		t.Fatalf("ListRealmUsers calls = %d, want more than %d (published by the startup retry)", got, 2*refreshAttempts)
	}
}

// GTW-ACC-09: a search returns each realm user at most once, even if a
// snapshot held a user twice.
func TestSearch_ReturnsEachUserAtMostOnce(t *testing.T) {
	p := NewProjection(fakeLister{users: []keycloak.RealmUser{
		{Username: "dana", Subject: "sub-dana"},
		{Username: "dana", Subject: "sub-dana"},
		{Username: "dale", Subject: "sub-dale"},
	}}, 0)
	p.refreshOnce(context.Background())
	if got := searchUsernames(p, "dana"); len(got) != 1 {
		t.Fatalf("Search(dana) = %v, want one candidate", got)
	}
}

// GTW-ACC-09.06: a refresh of a stable realm, or of one that only gained
// users, reads the realm once.
func TestRefresh_StableRealmReadsOncePerRefresh(t *testing.T) {
	withNew := append(append([]keycloak.RealmUser(nil), danaAndDale...), keycloak.RealmUser{Username: "dina", Subject: "sub-dina"})
	lister := &scriptedLister{results: []listResult{{users: danaAndDale}, {users: danaAndDale}, {users: withNew}}}
	p := NewProjection(lister, 0)
	for range 3 {
		p.refreshOnce(context.Background())
	}
	if got := lister.callCount(); got != 3 {
		t.Fatalf("ListRealmUsers calls = %d, want 3 (one per refresh)", got)
	}
	if _, ok := p.Resolve("dina"); !ok {
		t.Fatal("the new user was not published")
	}
}

// GTW-ACC-09.03: a listing that lacks a user of the previous snapshot is read
// again; a user missing from both reads was deleted and leaves the directory.
func TestRefresh_DeletedUserIsConfirmedByASecondRead(t *testing.T) {
	lister := &scriptedLister{results: []listResult{{users: danaAndDale}, {users: danaAndDale[:1]}, {users: danaAndDale[:1]}}}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 3 {
		t.Fatalf("ListRealmUsers calls = %d, want 3 (one read, then a listing without dale read again)", got)
	}
	if _, ok := p.Resolve("dale"); ok {
		t.Fatal("dale, missing from both reads, is still in the directory")
	}
	if _, ok := p.Resolve("dana"); !ok {
		t.Fatal("dana dropped out of the directory")
	}
}

// GTW-ACC-09.03: a listing that a realm change made skip an existing user is
// not published. Its re-read holds the user, the reads disagree, and the
// cycle reads the realm again; dale never leaves the directory.
func TestRefresh_HiddenUserDoesNotLeaveTheDirectory(t *testing.T) {
	noRetryDelay(t)
	lister := &scriptedLister{results: []listResult{
		{users: danaAndDale},
		{users: danaAndDale[:1]}, // a realm change hid dale from this read
		{users: danaAndDale},     // the re-read holds dale: the reads disagree
		{users: danaAndDale},     // the next read of the cycle
	}}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 4 {
		t.Fatalf("ListRealmUsers calls = %d, want 4", got)
	}
	if got := searchUsernames(p, "dale"); len(got) != 1 {
		t.Fatalf("Search(dale) = %v, want exactly [dale]", got)
	}
}

// timedLister records when each ListRealmUsers call starts and ends.
type timedLister struct {
	mu     sync.Mutex
	result func(call int) listResult
	sleep  time.Duration
	starts []time.Time
	ends   []time.Time
}

func (l *timedLister) ListRealmUsers(context.Context) ([]keycloak.RealmUser, error) {
	l.mu.Lock()
	call := len(l.starts)
	l.starts = append(l.starts, time.Now())
	l.mu.Unlock()
	time.Sleep(l.sleep)
	r := l.result(call)
	l.mu.Lock()
	l.ends = append(l.ends, time.Now())
	l.mu.Unlock()
	return r.users, r.err
}

func (l *timedLister) times() ([]time.Time, []time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]time.Time(nil), l.starts...), append([]time.Time(nil), l.ends...)
}

// GTW-ACC-09.06: the reads of one cycle back off, each delay longer than the
// one before.
func TestRefresh_InconsistentReadsBackOff(t *testing.T) {
	old := inconsistentRetryDelay
	inconsistentRetryDelay = 20 * time.Millisecond
	t.Cleanup(func() { inconsistentRetryDelay = old })
	lister := &timedLister{result: func(int) listResult { return listResult{err: errChanged} }}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())

	starts, ends := lister.times()
	if len(starts) != refreshAttempts {
		t.Fatalf("ListRealmUsers calls = %d, want %d", len(starts), refreshAttempts)
	}
	for i := 1; i < len(starts); i++ {
		want := inconsistentRetryDelay << (i - 1)
		if gap := starts[i].Sub(ends[i-1]); gap < want {
			t.Fatalf("delay before read %d = %v, want at least %v", i+1, gap, want)
		}
	}
}

// GTW-ACC-09.06: a refresh cycle starts no sooner than the configured interval
// after the previous cycle ended, even when a cycle is slow.
func TestRun_CyclesNeverStartSoonerThanTheInterval(t *testing.T) {
	const interval = 40 * time.Millisecond
	lister := &timedLister{sleep: 60 * time.Millisecond, result: func(int) listResult { return listResult{users: danaAndDale} }}
	p := NewProjection(lister, interval)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = p.Run(ctx); close(done) }()
	deadline := time.After(5 * time.Second)
	for {
		if starts, _ := lister.times(); len(starts) >= 4 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("Run did not refresh 4 times")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done

	starts, ends := lister.times()
	for i := 1; i < len(ends); i++ {
		if gap := starts[i].Sub(ends[i-1]); gap < interval {
			t.Fatalf("cycle %d started %v after the previous one ended, want at least %v", i+1, gap, interval)
		}
	}
}
