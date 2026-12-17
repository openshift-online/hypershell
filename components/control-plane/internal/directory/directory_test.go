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
	noRetryDelay(t) // the realm import finishing between two reads is a realm change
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

var errChanged = fmt.Errorf("%w: users before position 99 changed between page reads", keycloak.ErrInconsistentListing)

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

func repeat(r listResult, n int) []listResult {
	out := make([]listResult, n)
	for i := range out {
		out[i] = r
	}
	return out
}

func script(parts ...[]listResult) *scriptedLister {
	var results []listResult
	for _, part := range parts {
		results = append(results, part...)
	}
	return &scriptedLister{results: results}
}

var danaAndDale = []keycloak.RealmUser{
	{Username: "dana", Name: "Dana Scully", Subject: "sub-dana"},
	{Username: "dale", Name: "Dale Cooper", Subject: "sub-dale"},
}

var (
	both     = listResult{users: danaAndDale}
	onlyDana = listResult{users: danaAndDale[:1]}
)

// seededWith publishes danaAndDale (the first refresh reads twice: a listing
// and its confirming read) and returns the projection.
func seededWith(t *testing.T, lister *scriptedLister) *Projection {
	t.Helper()
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())
	if got := searchUsernames(p, "da"); len(got) != 2 {
		t.Fatalf("seeded snapshot = %v, want [dana dale]", got)
	}
	if got := lister.callCount(); got != 2 {
		t.Fatalf("first refresh ListRealmUsers calls = %d, want 2 (a listing and its confirming read)", got)
	}
	return p
}

// GTW-ACC-09.03: a realm change during a refresh makes that read inconsistent;
// the refresh reads again in the same cycle, confirms the changed listing, and
// the projection still holds dana and dale, each exactly once.
func TestRefresh_RealmChangeDuringRefreshKeepsExistingUsers(t *testing.T) {
	noRetryDelay(t)
	withService := listResult{users: append(append([]keycloak.RealmUser(nil), danaAndDale...), keycloak.RealmUser{Username: "service-account-ci", Subject: "sub-ci"})}
	lister := script(repeat(both, 2), []listResult{{err: errChanged}}, repeat(withService, 2))
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())

	if got := lister.callCount(); got != 5 {
		t.Fatalf("ListRealmUsers calls = %d, want 5 (an inconsistent read, then a changed listing and its confirming read)", got)
	}
	if got := searchUsernames(p, "dana"); len(got) != 1 || got[0] != "dana" {
		t.Fatalf("Search(dana) = %v, want exactly [dana]", got)
	}
	if got := searchUsernames(p, "dale"); len(got) != 1 {
		t.Fatalf("Search(dale) = %v, want exactly [dale]", got)
	}
	if _, ok := p.Resolve("service-account-ci"); !ok {
		t.Fatal("the confirmed listing of the same cycle was not published")
	}
}

// GTW-ACC-09.04: when every read of a cycle is inconsistent, the previous
// snapshot is kept, the reads are bounded, and the next cycle reads again.
func TestRefresh_InconsistentReadsKeepPreviousSnapshot(t *testing.T) {
	noRetryDelay(t)
	lister := script(repeat(both, 2), repeat(listResult{err: errChanged}, refreshReads), repeat(onlyDana, 2))
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())

	if got := lister.callCount(); got != 2+refreshReads {
		t.Fatalf("ListRealmUsers calls = %d, want %d (bounded reads in one cycle)", got, 2+refreshReads)
	}
	if got := searchUsernames(p, "da"); len(got) != 2 {
		t.Fatalf("Search(da) after inconsistent reads = %v, want the previous snapshot [dana dale]", got)
	}

	p.refreshOnce(context.Background())
	if _, ok := p.Resolve("dale"); ok {
		t.Fatal("the next cycle did not read the realm again and publish the confirmed listing")
	}
}

// GTW-ACC-09.04: a cycle whose last read is a changed listing with no
// confirming read left keeps the previous snapshot.
func TestRefresh_UnconfirmedListingKeepsPreviousSnapshot(t *testing.T) {
	noRetryDelay(t)
	lister := script(repeat(both, 2), repeat(listResult{err: errChanged}, refreshReads-1), []listResult{onlyDana})
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 2+refreshReads {
		t.Fatalf("ListRealmUsers calls = %d, want %d", got, 2+refreshReads)
	}
	if _, ok := p.Resolve("dale"); !ok {
		t.Fatal("an unconfirmed listing replaced the previous snapshot")
	}
}

// Errors other than an inconsistent listing (Keycloak unavailable) are not
// retried within the cycle; the previous snapshot is kept.
func TestRefresh_UnavailableIsNotRetriedInCycle(t *testing.T) {
	noRetryDelay(t)
	lister := script(repeat(both, 2), []listResult{{err: errors.New("keycloak down")}})
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 3 {
		t.Fatalf("ListRealmUsers calls = %d, want 3", got)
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
	lister := script(repeat(listResult{err: errChanged}, 2*refreshReads), []listResult{both})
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
	if got := lister.callCount(); got <= 2*refreshReads {
		t.Fatalf("ListRealmUsers calls = %d, want more than %d (published by the startup retry)", got, 2*refreshReads)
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

// GTW-ACC-09.06: a refresh whose listing holds the same users as the
// published snapshot reads the realm once. A listing that gained a user is
// confirmed by a second read before it is published.
func TestRefresh_StableRealmReadsOncePerRefresh(t *testing.T) {
	withNew := listResult{users: append(append([]keycloak.RealmUser(nil), danaAndDale...), keycloak.RealmUser{Username: "dina", Subject: "sub-dina"})}
	lister := script(repeat(both, 4), repeat(withNew, 2))
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 4 {
		t.Fatalf("ListRealmUsers calls = %d, want 4 (one per refresh of the stable realm)", got)
	}
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 6 {
		t.Fatalf("ListRealmUsers calls = %d, want 6 (a changed listing and its confirming read)", got)
	}
	if _, ok := p.Resolve("dina"); !ok {
		t.Fatal("the new user was not published")
	}
}

// GTW-ACC-09.03: a listing that lacks a user of the previous snapshot is
// confirmed by a second read; a user missing from both reads was deleted and
// leaves the directory.
func TestRefresh_DeletedUserIsConfirmedByASecondRead(t *testing.T) {
	lister := script(repeat(both, 2), repeat(onlyDana, 2))
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 4 {
		t.Fatalf("ListRealmUsers calls = %d, want 4 (a listing without dale and its confirming read)", got)
	}
	if _, ok := p.Resolve("dale"); ok {
		t.Fatal("dale, missing from both reads, is still in the directory")
	}
	if _, ok := p.Resolve("dana"); !ok {
		t.Fatal("dana dropped out of the directory")
	}
}

// GTW-ACC-09.03: a listing that a realm change made skip an existing user is
// not published. Its confirming read holds the user, the reads disagree, and
// the cycle reads the realm again; dale never leaves the directory.
func TestRefresh_HiddenUserDoesNotLeaveTheDirectory(t *testing.T) {
	noRetryDelay(t)
	lister := script(repeat(both, 2), []listResult{
		onlyDana, // a realm change hid dale from this read
		both,     // the confirming read holds dale: the reads disagree
		both,     // the next read confirms the listing with dale
	})
	p := seededWith(t, lister)
	p.refreshOnce(context.Background())
	if got := lister.callCount(); got != 5 {
		t.Fatalf("ListRealmUsers calls = %d, want 5", got)
	}
	if got := searchUsernames(p, "dale"); len(got) != 1 {
		t.Fatalf("Search(dale) = %v, want exactly [dale]", got)
	}
}

// GTW-ACC-09.03: a listing that reached the realm user count can miss an
// existing user when a user created and deleted during the read took that
// user's place. The listing holds that short-lived user, so it differs from
// the snapshot (or is the first listing), its confirming read disagrees, and
// it is never published. This covers a user created since the last snapshot
// and the first refresh, which have no previous snapshot to compare against.
func TestRefresh_ListingWithAShortLivedUserIsNotPublished(t *testing.T) {
	dana, dale := danaAndDale[0], danaAndDale[1]
	phantom := keycloak.RealmUser{Username: "daisy", Subject: "sub-daisy"}
	skipped := listResult{users: []keycloak.RealmUser{dana, phantom}} // dale pushed past the count
	complete := listResult{users: []keycloak.RealmUser{dana, dale}}
	for _, tc := range []struct {
		name   string
		lister *scriptedLister
		seed   bool
	}{
		{name: "first refresh", lister: script([]listResult{skipped, complete, complete})},
		{name: "user created since the last snapshot", lister: script(repeat(onlyDana, 2), []listResult{skipped, complete, complete}), seed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			noRetryDelay(t)
			p := NewProjection(tc.lister, 0)
			if tc.seed {
				p.refreshOnce(context.Background())
			}
			p.refreshOnce(context.Background())
			if _, ok := p.Resolve("daisy"); ok {
				t.Fatal("the listing with the short-lived user was published")
			}
			if _, ok := p.Resolve("dale"); !ok {
				t.Fatal("dale, who existed for the whole refresh, is not in the directory")
			}
		})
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

// GTW-ACC-09.06: the reads of one cycle back off after an inconsistent
// result, each delay longer than the one before.
func TestRefresh_InconsistentReadsBackOff(t *testing.T) {
	old := inconsistentRetryDelay
	inconsistentRetryDelay = 20 * time.Millisecond
	t.Cleanup(func() { inconsistentRetryDelay = old })
	lister := &timedLister{result: func(int) listResult { return listResult{err: errChanged} }}
	p := NewProjection(lister, 0)
	p.refreshOnce(context.Background())

	starts, ends := lister.times()
	if len(starts) != refreshReads {
		t.Fatalf("ListRealmUsers calls = %d, want %d", len(starts), refreshReads)
	}
	for i := 1; i < len(starts); i++ {
		want := inconsistentRetryDelay << (i - 1)
		if gap := starts[i].Sub(ends[i-1]); gap < want {
			t.Fatalf("delay before read %d = %v, want at least %v", i+1, gap, want)
		}
	}
}

// GTW-ACC-09.06: a refresh cycle starts no sooner than the configured interval
// after the previous cycle ended, even when a cycle is slow. The first cycle
// is a listing and its confirming read; each later cycle of the stable realm
// is one listing.
func TestRun_CyclesNeverStartSoonerThanTheInterval(t *testing.T) {
	const interval = 40 * time.Millisecond
	lister := &timedLister{sleep: 60 * time.Millisecond, result: func(int) listResult { return both }}
	p := NewProjection(lister, interval)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = p.Run(ctx); close(done) }()
	deadline := time.After(5 * time.Second)
	for {
		if starts, _ := lister.times(); len(starts) >= 5 {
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
	for i := 2; i < len(ends); i++ {
		if gap := starts[i].Sub(ends[i-1]); gap < interval {
			t.Fatalf("listing %d started %v after the previous cycle ended, want at least %v", i+1, gap, interval)
		}
	}
}
