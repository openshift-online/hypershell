package repoverify

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func tp(t time.Time) *time.Time { return &t }

// newReg returns a registration of acme/app on github.com, created at created
// by user-a, with a recorded forge identity that matches its url.
func newReg(id string, created time.Time, state, reason string) Registration {
	return Registration{
		ID:                id,
		CreatedAt:         created,
		URL:               "https://github.com/acme/app",
		Provider:          "github",
		Registrant:        "user-a",
		State:             state,
		Reason:            reason,
		ForgeRepositoryID: "123",
		ForgeFullName:     "acme/app",
	}
}

// legacyReg returns a registration from before verification existed: no
// registrant, no owners, and no forge identity.
func legacyReg(id string, created time.Time) Registration {
	r := newReg(id, created, StatePending, ReasonAwaitingProof)
	r.Registrant = ""
	r.ForgeRepositoryID = ""
	r.ForgeFullName = ""
	return r
}

func onRepo(r Registration, path, forgeID string) Registration {
	r.URL = "https://github.com/" + path
	r.ForgeFullName = path
	r.ForgeRepositoryID = forgeID
	return r
}

func statusOf(t *testing.T, all []Registration, c Context, id string) Status {
	t.Helper()
	st, ok := Compute(all, c)[id]
	if !ok {
		t.Fatalf("Compute has no status for %s", id)
	}
	return st
}

func observeAt(now time.Time, start *time.Time) Context {
	return Context{Mode: ModeObserve, Now: now, EnforcementStart: start}
}

func enforceAt(now time.Time, start time.Time) Context {
	return Context{Mode: ModeEnforce, Now: now, EnforcementStart: &start}
}

// Verifies: PLAT-DATA-38.05
// Verifies: PLAT-DATA-38.06
// Verifies: PLAT-DATA-38.07
func TestTransitionTable(t *testing.T) {
	const x = ReasonRegistrationEntryMismatch
	cases := []struct {
		from          string
		matching      bool
		otherVerified bool
		reason        string
		to            string
		toReason      string
		ok            bool
	}{
		{StatePending, true, false, "", StateVerified, ReasonVerified, true},
		{StatePending, true, true, "", StatePending, ReasonRepositoryAlreadyVerified, true},
		{StatePending, false, false, x, StatePending, x, true},
		{StatePending, false, true, ReasonRepositoryNotPublic, StatePending, ReasonRepositoryNotPublic, true},
		{StateVerified, true, false, "", StateVerified, ReasonVerified, true},
		{StateVerified, true, true, "", StateVerified, ReasonVerified, true},
		// 38.06: a removed proof makes a Verified registration Unverified.
		{StateVerified, false, false, x, StateUnverified, x, true},
		{StateVerified, false, false, ReasonNoValidOwner, StateUnverified, ReasonNoValidOwner, true},
		// 38.07: a restored proof verifies again.
		{StateUnverified, true, false, "", StateVerified, ReasonVerified, true},
		{StateUnverified, true, true, "", StateUnverified, ReasonRepositoryAlreadyVerified, true},
		{StateUnverified, false, false, ReasonRepositoryNotFound, StateUnverified, ReasonRepositoryNotFound, true},
		// 38.05 and the closed states: the report is refused and nothing changes.
		{StateSuperseded, true, false, "", StateSuperseded, "", false},
		{StateSuperseded, false, false, x, StateSuperseded, "", false},
		{StateExpired, true, false, "", StateExpired, "", false},
		{StateExpired, false, true, x, StateExpired, "", false},
		{"", true, false, "", "", "", false},
	}
	for _, tc := range cases {
		name := fmt.Sprintf("%s matching=%t other=%t reason=%s", tc.from, tc.matching, tc.otherVerified, tc.reason)
		t.Run(name, func(t *testing.T) {
			to, toReason, ok := Transition(tc.from, tc.matching, tc.otherVerified, tc.reason)
			if to != tc.to || toReason != tc.toReason || ok != tc.ok {
				t.Fatalf("Transition = (%q, %q, %t), want (%q, %q, %t)", to, toReason, ok, tc.to, tc.toReason, tc.ok)
			}
			if Closed(tc.from) == tc.ok && tc.from != "" {
				t.Fatalf("Closed(%q) = %t disagrees with ok=%t", tc.from, Closed(tc.from), tc.ok)
			}
		})
	}
}

// Verifies: PLAT-DATA-38.05
func TestPendingExpiry(t *testing.T) {
	start := t0.Add(-30 * day)
	cases := []struct {
		name       string
		reg        Registration
		c          Context
		wantExpiry *time.Time
		wantState  string
	}{
		{
			name:       "38.05 enforce: pending past its expiry reads Expired",
			reg:        newReg("r1", t0.Add(-15*day), StatePending, ReasonAwaitingProof),
			c:          enforceAt(t0, start),
			wantExpiry: tp(t0.Add(-1 * day)),
			wantState:  StateExpired,
		},
		{
			name:       "enforce: at pending_expires_at the read is Expired",
			reg:        newReg("r1", t0.Add(-14*day), StatePending, ReasonAwaitingProof),
			c:          enforceAt(t0, start),
			wantExpiry: tp(t0),
			wantState:  StateExpired,
		},
		{
			name:       "enforce: just before pending_expires_at the read is Pending",
			reg:        newReg("r1", t0.Add(-14*day+time.Nanosecond), StatePending, ReasonAwaitingProof),
			c:          enforceAt(t0, start),
			wantExpiry: tp(t0.Add(time.Nanosecond)),
			wantState:  StatePending,
		},
		{
			name:       "enforce: created before the enforcement start counts from the start",
			reg:        newReg("r1", t0.Add(-100*day), StatePending, ReasonAwaitingProof),
			c:          enforceAt(t0, t0.Add(-3*day)),
			wantExpiry: tp(t0.Add(11 * day)),
			wantState:  StatePending,
		},
		{
			name:       "enforce: no stored start counts from created_at",
			reg:        newReg("r1", t0.Add(-20*day), StatePending, ReasonAwaitingProof),
			c:          Context{Mode: ModeEnforce, Now: t0},
			wantExpiry: tp(t0.Add(-6 * day)),
			wantState:  StateExpired,
		},
		{
			name:      "observe: no expiry, still Pending after 100 days",
			reg:       newReg("r1", t0.Add(-100*day), StatePending, ReasonAwaitingProof),
			c:         observeAt(t0, tp(start)),
			wantState: StatePending,
		},
		{
			name:      "enforce: an Unverified registration has no expiry",
			reg:       newReg("r1", t0.Add(-100*day), StateUnverified, ReasonRegistrationEntryMismatch),
			c:         enforceAt(t0, start),
			wantState: StateUnverified,
		},
		{
			name:      "enforce: a Verified registration has no expiry",
			reg:       newReg("r1", t0.Add(-100*day), StateVerified, ReasonVerified),
			c:         enforceAt(t0, start),
			wantState: StateVerified,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exp := PendingExpiresAt(tc.reg, tc.c)
			switch {
			case tc.wantExpiry == nil && exp != nil:
				t.Fatalf("PendingExpiresAt = %s, want nil", exp)
			case tc.wantExpiry != nil && (exp == nil || !exp.Equal(*tc.wantExpiry)):
				t.Fatalf("PendingExpiresAt = %v, want %s", exp, tc.wantExpiry)
			}
			if got := EffectiveState(tc.reg, tc.c); got != tc.wantState {
				t.Fatalf("EffectiveState = %q, want %q", got, tc.wantState)
			}
			st := statusOf(t, []Registration{tc.reg}, tc.c, tc.reg.ID)
			if st.State != tc.wantState {
				t.Fatalf("Compute state = %q, want %q", st.State, tc.wantState)
			}
			if tc.wantState == StateExpired {
				if st.ImportAllowed() {
					t.Fatalf("an Expired registration imports (%s)", st.ImportSource)
				}
				// A later observation report is refused and changes nothing.
				if !Closed(st.State) {
					t.Fatalf("Closed(%q) = false", st.State)
				}
				if to, _, ok := Transition(st.State, true, false, ""); ok || to != StateExpired {
					t.Fatalf("a report for an Expired registration was accepted")
				}
			}
		})
	}
}

// Verifies: PLAT-DATA-38.08
func TestPendingLimit(t *testing.T) {
	type regs = []Registration
	pendingOf := func(registrant string, n int, firstCreated time.Time) regs {
		out := regs{}
		for i := 0; i < n; i++ {
			r := onRepo(newReg(fmt.Sprintf("%s-%02d", registrant, i), firstCreated.Add(time.Duration(i)*time.Hour),
				StatePending, ReasonAwaitingProof), fmt.Sprintf("%s/repo-%02d", registrant, i), fmt.Sprintf("%s%d", registrant, i))
			r.Registrant = registrant
			out = append(out, r)
		}
		return out
	}
	start := t0.Add(-60 * day)
	cases := []struct {
		name      string
		all       regs
		overLimit map[string]bool
	}{
		{
			name:      "38.08 the 11th pending registration of user-a",
			all:       pendingOf("user-a", 11, t0.Add(-2*day)),
			overLimit: map[string]bool{"user-a-10": true},
		},
		{
			name:      "10 pending registrations are within the limit",
			all:       pendingOf("user-a", 10, t0.Add(-2*day)),
			overLimit: map[string]bool{},
		},
		{
			name: "12 pending: the two latest are over the limit",
			all:  pendingOf("user-a", 12, t0.Add(-2*day)),
			overLimit: map[string]bool{
				"user-a-10": true,
				"user-a-11": true,
			},
		},
		{
			name: "verified registrations and other registrants do not count",
			all: func() regs {
				all := pendingOf("user-a", 10, t0.Add(-2*day))
				v := onRepo(newReg("user-a-verified", t0.Add(-3*day), StateVerified, ReasonVerified), "user-a/verified", "v1")
				u := onRepo(newReg("user-a-unverified", t0.Add(-3*day), StateUnverified, ReasonNoValidOwner), "user-a/unverified", "v2")
				all = append(all, v, u)
				return append(all, pendingOf("user-b", 5, t0.Add(-2*day))...)
			}(),
			overLimit: map[string]bool{},
		},
		{
			name: "registrations with no registrant are not limited",
			all: func() regs {
				all := regs{}
				for i := 0; i < 11; i++ {
					r := onRepo(legacyReg(fmt.Sprintf("legacy-%02d", i), t0.Add(time.Duration(-i)*day)),
						fmt.Sprintf("acme/legacy-%02d", i), "")
					all = append(all, r)
				}
				return all
			}(),
			overLimit: map[string]bool{},
		},
		{
			name: "equal created_at is ordered by the lowest id",
			all: func() regs {
				all := pendingOf("user-a", 10, t0.Add(-2*day))
				for i := range all {
					all[i].CreatedAt = t0.Add(-1 * day)
				}
				extra := onRepo(newReg("user-a-00a", t0.Add(-1*day), StatePending, ReasonAwaitingProof), "user-a/extra", "x1")
				return append(all, extra)
			}(),
			overLimit: map[string]bool{"user-a-09": true},
		},
	}
	for _, tc := range cases {
		for _, c := range []Context{observeAt(t0, nil), enforceAt(t0, start)} {
			t.Run(tc.name+" "+string(c.Mode), func(t *testing.T) {
				got := Compute(tc.all, c)
				for _, r := range tc.all {
					st := got[r.ID]
					has := contains(st.EnforceWouldBlock, BlockPendingLimit)
					if has != tc.overLimit[r.ID] {
						t.Fatalf("%s: repository_pending_limit listed=%t, want %t (%v)", r.ID, has, tc.overLimit[r.ID], st.EnforceWouldBlock)
					}
				}
			})
		}
	}

	t.Run("expired registrations do not count in enforce", func(t *testing.T) {
		all := pendingOf("user-a", 10, t0.Add(-2*day))
		expired := onRepo(newReg("user-a-old", t0.Add(-30*day), StatePending, ReasonAwaitingProof), "user-a/old", "o1")
		all = append(all, expired)
		c := enforceAt(t0, start)
		got := Compute(all, c)
		if got["user-a-old"].State != StateExpired {
			t.Fatalf("user-a-old state = %q, want Expired", got["user-a-old"].State)
		}
		for _, r := range all {
			if contains(got[r.ID].EnforceWouldBlock, BlockPendingLimit) {
				t.Fatalf("%s lists repository_pending_limit", r.ID)
			}
		}
	})
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// Verifies: PLAT-DATA-44.05
func TestObserveKeepsImportOfPendingRegistration(t *testing.T) {
	r1 := legacyReg("r1", t0.Add(-365*day))
	r2 := newReg("r2", t0, StatePending, ReasonAwaitingProof)
	r2.Registrant = "user-x"
	all := []Registration{r1, r2}

	for _, now := range []time.Time{t0, t0.Add(30 * day)} {
		got := Compute(all, observeAt(now, nil))
		s1, s2 := got["r1"], got["r2"]
		if s1.State != StatePending || s1.ImportSource != ImportLegacy || !s1.ImportHolder || !s1.ImportAllowed() {
			t.Fatalf("at %s: R1 = %+v, want Pending with import_source legacy", now, s1)
		}
		if s1.PendingExpiresAt != nil {
			t.Fatalf("at %s: R1 pending_expires_at = %s, want null", now, s1.PendingExpiresAt)
		}
		if !reflect.DeepEqual(s1.EnforceWouldBlock, []string{BlockNotVerified}) {
			t.Fatalf("at %s: R1 enforce_would_block = %v, want [repository_not_verified]", now, s1.EnforceWouldBlock)
		}
		if s2.ImportSource != ImportNone || s2.ImportAllowed() || s2.ImportHolder {
			t.Fatalf("at %s: R2 = %+v, want import_source none", now, s2)
		}
		if !contains(s2.EnforceWouldBlock, BlockNotVerified) {
			t.Fatalf("at %s: R2 enforce_would_block = %v lacks repository_not_verified", now, s2.EnforceWouldBlock)
		}
	}
}

// Verifies: PLAT-DATA-44.06
// Verifies: PLAT-DATA-38.06
func TestUnverifiedImportByMode(t *testing.T) {
	// R1 was Verified and lost its proof; R0 is an older squatter that never verified.
	r1 := newReg("r1", t0.Add(-50*day), StateVerified, ReasonVerified)
	r1.VerifiedAt = tp(t0.Add(-40 * day))
	r1.OwnerCount = 1
	r0 := newReg("r0", t0.Add(-60*day), StatePending, ReasonAwaitingProof)
	r0.Registrant = "user-x"

	// The new default-branch file no longer has the entry of R1.
	file := mustParse(t, registrationYAML(entryYAML(hyp0, "123", challengeB, "[maint-9]")))
	if _, ok := file.MatchEntry(hyp0, r1.ForgeRepositoryID, challengeA); ok {
		t.Fatalf("a file without the entry of R1 matched")
	}
	to, reason, ok := Transition(r1.State, false, false, ReasonRegistrationEntryMismatch)
	if !ok || to != StateUnverified || reason != ReasonRegistrationEntryMismatch {
		t.Fatalf("Transition = (%q, %q, %t), want Unverified RegistrationEntryMismatch", to, reason, ok)
	}
	r1.State, r1.Reason = to, reason
	all := []Registration{r0, r1}
	start := t0.Add(-10 * day)

	obs := Compute(all, observeAt(t0, &start))
	if s := obs["r1"]; s.State != StateUnverified || s.ImportSource != ImportLegacy || !s.ImportHolder {
		t.Fatalf("observe: R1 = %+v, want Unverified with import_source legacy", s)
	}
	if !reflect.DeepEqual(obs["r1"].EnforceWouldBlock, []string{BlockNotVerified}) {
		t.Fatalf("observe: R1 enforce_would_block = %v, want [repository_not_verified]", obs["r1"].EnforceWouldBlock)
	}
	if s := obs["r0"]; s.ImportSource != ImportNone {
		t.Fatalf("observe: the older R0 took over the import: %+v", s)
	}

	enf := Compute(all, enforceAt(t0, start))
	if s := enf["r1"]; s.State != StateUnverified || s.ImportSource != ImportNone || s.ImportAllowed() {
		t.Fatalf("enforce: R1 = %+v, want Unverified with import_source none", s)
	}
}

// Verifies: PLAT-DATA-38.07
func TestRestoredProofVerifiesAgain(t *testing.T) {
	r1 := newReg("r1", t0.Add(-50*day), StateUnverified, ReasonRegistrationEntryMismatch)
	r1.VerifiedAt = tp(t0.Add(-40 * day))
	other := onRepo(newReg("r9", t0.Add(-50*day), StateVerified, ReasonVerified), "acme/other", "999")
	all := []Registration{r1, other}

	file := mustParse(t, registrationYAML(entryYAML(hyp0, "123", challengeA, "[maint-3]")))
	e, ok := file.MatchEntry(hyp0, r1.ForgeRepositoryID, challengeA)
	if !ok || !reflect.DeepEqual(e.Owners, []string{"maint-3"}) {
		t.Fatalf("the restored entry did not match with owners [maint-3]")
	}
	otherVerified := false
	for _, r := range all {
		if r.ID != r1.ID && SameRepository(r, r1) && r.State == StateVerified {
			otherVerified = true
		}
	}
	if otherVerified {
		t.Fatalf("a registration of another repository counted as the same repository")
	}
	to, reason, ok := Transition(r1.State, true, otherVerified, "")
	if !ok || to != StateVerified || reason != ReasonVerified {
		t.Fatalf("Transition = (%q, %q, %t), want Verified", to, reason, ok)
	}
	r1.State, r1.Reason = to, reason
	if s := statusOf(t, []Registration{r1, other}, enforceAt(t0, t0.Add(-10*day)), "r1"); s.ImportSource != ImportVerifiedCommit {
		t.Fatalf("enforce: R1 import_source = %q, want verified_commit", s.ImportSource)
	}
}

// Verifies: PLAT-DATA-44.07
func TestGracePeriodStartsAtEnforcementStart(t *testing.T) {
	start := t0.Add(-3 * day)
	r1 := newReg("r1", t0.Add(-40*day), StatePending, ReasonAwaitingProof)
	r2 := onRepo(newReg("r2", t0.Add(-1*day), StatePending, ReasonAwaitingProof), "acme/new-app", "456")
	r2same := newReg("r2same", t0.Add(-1*day), StatePending, ReasonAwaitingProof)
	r2same.Registrant = "user-x"
	all := []Registration{r1, r2, r2same}

	now := Compute(all, enforceAt(t0, start))
	s1 := now["r1"]
	if s1.PendingExpiresAt == nil || !s1.PendingExpiresAt.Equal(start.Add(14*day)) {
		t.Fatalf("R1 pending_expires_at = %v, want 14 days after the enforcement start", s1.PendingExpiresAt)
	}
	if s1.State != StatePending || s1.ImportSource != ImportLegacy || !s1.ImportHolder {
		t.Fatalf("R1 = %+v, want Pending with import_source legacy (grace import)", s1)
	}
	s2 := now["r2"]
	if s2.PendingExpiresAt == nil || !s2.PendingExpiresAt.Equal(r2.CreatedAt.Add(14*day)) {
		t.Fatalf("R2 pending_expires_at = %v, want 14 days after created_at", s2.PendingExpiresAt)
	}
	if s2.ImportSource != ImportNone || !s2.ImportHolder {
		t.Fatalf("R2 = %+v, want import holder with import_source none (created after the start)", s2)
	}
	if s := now["r2same"]; s.ImportSource != ImportNone {
		t.Fatalf("a second registration of R1's repository imports: %+v", s)
	}

	later := Compute(all, enforceAt(t0.Add(12*day), start))
	if s := later["r1"]; s.State != StateExpired || s.ImportSource != ImportNone {
		t.Fatalf("12 days later R1 = %+v, want Expired with import_source none", s)
	}
	if s := later["r2"]; s.State != StatePending || s.ImportSource != ImportNone {
		t.Fatalf("12 days later R2 = %+v, want Pending with import_source none", s)
	}
}

// Verifies: PLAT-DATA-44.08
func TestGraceImportStopsWhenNotPublic(t *testing.T) {
	start := t0.Add(-3 * day)
	cases := []struct {
		reason        string
		wantEnforce   string
		wantNotPublic bool
	}{
		{ReasonAwaitingProof, ImportLegacy, false},
		{ReasonRegistrationFileMissing, ImportLegacy, false},
		{ReasonRepositoryNotPublic, ImportNone, true},
		{ReasonRepositoryNotFound, ImportNone, true},
		{ReasonRepositoryURLNotCanonical, ImportNone, false},
		{ReasonRepositoryHostNotSupported, ImportNone, false},
	}
	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			r1 := newReg("r1", t0.Add(-40*day), StatePending, tc.reason)
			all := []Registration{r1}
			enf := statusOf(t, all, enforceAt(t0, start), "r1")
			if enf.ImportSource != tc.wantEnforce {
				t.Fatalf("enforce: import_source = %q, want %q", enf.ImportSource, tc.wantEnforce)
			}
			obs := statusOf(t, all, observeAt(t0, &start), "r1")
			if obs.ImportSource != ImportLegacy {
				t.Fatalf("observe: import_source = %q, want legacy", obs.ImportSource)
			}
			if contains(obs.EnforceWouldBlock, BlockNotPublic) != tc.wantNotPublic {
				t.Fatalf("observe: enforce_would_block = %v, repository_not_public want %t", obs.EnforceWouldBlock, tc.wantNotPublic)
			}
		})
	}
}

// Verifies: PLAT-DATA-44.09
func TestImportSourceObserveEnforceTable(t *testing.T) {
	start := t0.Add(-5 * day)
	type want struct {
		state  string
		source string
		expiry bool
	}
	second := func(holderState string) []Registration {
		h := newReg("holder", t0.Add(-2*day), holderState, ReasonVerified)
		if holderState != StateVerified {
			h.Reason = ReasonAwaitingProof
		}
		s := newReg("target", t0.Add(-1*day), StatePending, ReasonAwaitingProof)
		s.Registrant = "user-x"
		return []Registration{h, s}
	}
	cases := []struct {
		name    string
		all     []Registration
		now     time.Time
		observe want
		enforce want
	}{
		{
			name:    "Pending registration created after the enforcement start",
			all:     []Registration{newReg("target", t0.Add(-1*day), StatePending, ReasonAwaitingProof)},
			now:     t0,
			observe: want{StatePending, ImportLegacy, false},
			enforce: want{StatePending, ImportNone, true},
		},
		{
			name:    "Verified registration",
			all:     []Registration{newReg("target", t0.Add(-30*day), StateVerified, ReasonVerified)},
			now:     t0,
			observe: want{StateVerified, ImportLegacy, false},
			enforce: want{StateVerified, ImportVerifiedCommit, false},
		},
		{
			name:    "Unverified registration",
			all:     []Registration{newReg("target", t0.Add(-30*day), StateUnverified, ReasonRegistrationEntryMismatch)},
			now:     t0,
			observe: want{StateUnverified, ImportLegacy, false},
			enforce: want{StateUnverified, ImportNone, false},
		},
		{
			name:    "second registration of a repository with a Verified holder",
			all:     second(StateVerified),
			now:     t0,
			observe: want{StatePending, ImportNone, false},
			enforce: want{StatePending, ImportNone, true},
		},
		{
			name:    "second registration of a repository with a Pending holder",
			all:     second(StatePending),
			now:     t0,
			observe: want{StatePending, ImportNone, false},
			enforce: want{StatePending, ImportNone, true},
		},
		{
			name:    "Pending created before the start, before the end of its 14 days",
			all:     []Registration{newReg("target", t0.Add(-40*day), StatePending, ReasonAwaitingProof)},
			now:     start.Add(14*day - time.Second),
			observe: want{StatePending, ImportLegacy, false},
			enforce: want{StatePending, ImportLegacy, true},
		},
		{
			name:    "Pending created before the start, after the end of its 14 days",
			all:     []Registration{newReg("target", t0.Add(-40*day), StatePending, ReasonAwaitingProof)},
			now:     start.Add(14*day + time.Second),
			observe: want{StatePending, ImportLegacy, false},
			enforce: want{StateExpired, ImportNone, true},
		},
		{
			name:    "stored Superseded registration",
			all:     []Registration{newReg("target", t0.Add(-40*day), StateSuperseded, ReasonSuperseded)},
			now:     t0,
			observe: want{StateSuperseded, ImportNone, false},
			enforce: want{StateSuperseded, ImportNone, false},
		},
		{
			name:    "stored Expired registration after a return to observe",
			all:     []Registration{newReg("target", t0.Add(-40*day), StateExpired, ReasonExpired)},
			now:     t0,
			observe: want{StateExpired, ImportNone, false},
			enforce: want{StateExpired, ImportNone, false},
		},
	}
	for _, tc := range cases {
		for _, mode := range []Mode{ModeObserve, ModeEnforce} {
			t.Run(tc.name+" "+string(mode), func(t *testing.T) {
				w := tc.observe
				c := observeAt(tc.now, &start)
				if mode == ModeEnforce {
					w = tc.enforce
					c = enforceAt(tc.now, start)
				}
				st := statusOf(t, tc.all, c, "target")
				if st.State != w.state || st.ImportSource != w.source || (st.PendingExpiresAt != nil) != w.expiry {
					t.Fatalf("status = state %q, import_source %q, expiry set %t; want %q, %q, %t",
						st.State, st.ImportSource, st.PendingExpiresAt != nil, w.state, w.source, w.expiry)
				}
				if st.ImportAllowed() != (w.source != ImportNone) {
					t.Fatalf("import_allowed = %t with import_source %q", st.ImportAllowed(), st.ImportSource)
				}
				// At most one registration of a repository imports.
				importing := 0
				for _, s := range Compute(tc.all, c) {
					if s.ImportAllowed() {
						importing++
					}
				}
				if importing > 1 {
					t.Fatalf("%d registrations of one repository import", importing)
				}
			})
		}
	}
}

func TestEnforceWouldBlock(t *testing.T) {
	limitFiller := func() []Registration {
		out := []Registration{}
		for i := 0; i < PendingLimit; i++ {
			out = append(out, onRepo(newReg(fmt.Sprintf("fill-%02d", i), t0.Add(-10*day), StatePending, ReasonAwaitingProof),
				fmt.Sprintf("acme/fill-%02d", i), fmt.Sprintf("f%d", i)))
		}
		return out
	}
	cases := []struct {
		name   string
		target Registration
		others []Registration
		want   []string
	}{
		{
			name: "every condition, in the order of the table",
			target: func() Registration {
				r := newReg("target", t0, StatePending, ReasonRepositoryNotPublic)
				r.URL = "https://gitlab.com/acme/app"
				r.ForgeFullName = "acme/other"
				r.ForgeRepositoryID = "t1"
				return r
			}(),
			others: limitFiller(),
			want:   []string{BlockHostNotSupported, BlockNotPublic, BlockURLNotCanonical, BlockPendingLimit, BlockNotVerified},
		},
		{
			name:   "Verified on github.com with its current name",
			target: newReg("target", t0, StateVerified, ReasonVerified),
			want:   []string{},
		},
		{
			name: "rename after verification is not listed",
			target: func() Registration {
				r := newReg("target", t0, StateVerified, ReasonVerified)
				r.ForgeFullName = "acme/renamed"
				return r
			}(),
			want: []string{},
		},
		{
			name: "Unverified after a rename lists url_not_canonical",
			target: func() Registration {
				r := newReg("target", t0, StateUnverified, ReasonRegistrationEntryMismatch)
				r.ForgeFullName = "acme/renamed"
				return r
			}(),
			want: []string{BlockURLNotCanonical, BlockNotVerified},
		},
		{
			name:   "Pending with reason RepositoryUrlNotCanonical",
			target: newReg("target", t0, StatePending, ReasonRepositoryURLNotCanonical),
			want:   []string{BlockURLNotCanonical, BlockNotVerified},
		},
		{
			name: "forge_full_name differs only in ASCII case",
			target: func() Registration {
				r := newReg("target", t0, StatePending, ReasonAwaitingProof)
				r.URL = "https://github.com/ACME/App"
				return r
			}(),
			want: []string{BlockNotVerified},
		},
		{
			name:   "Unverified because the repository is not found",
			target: newReg("target", t0, StateUnverified, ReasonRepositoryNotFound),
			want:   []string{BlockNotPublic, BlockNotVerified},
		},
		{
			name: "host not supported in observe",
			target: func() Registration {
				r := legacyReg("target", t0)
				r.URL = "https://github.example.com/acme/app"
				r.Reason = ReasonRepositoryHostNotSupported
				return r
			}(),
			want: []string{BlockHostNotSupported, BlockNotVerified},
		},
	}
	for _, tc := range cases {
		for _, c := range []Context{observeAt(t0, nil), enforceAt(t0, t0.Add(-30*day))} {
			t.Run(tc.name+" "+string(c.Mode), func(t *testing.T) {
				all := append([]Registration{tc.target}, tc.others...)
				got := statusOf(t, all, c, "target").EnforceWouldBlock
				if len(got) != len(tc.want) || (len(got) > 0 && !reflect.DeepEqual(got, tc.want)) {
					t.Fatalf("enforce_would_block = %v, want %v", got, tc.want)
				}
			})
		}
	}
}

func TestImportHolder(t *testing.T) {
	cases := []struct {
		name   string
		all    []Registration
		holder string
	}{
		{
			name: "earliest created_at when none was ever Verified",
			all: []Registration{
				newReg("b", t0.Add(-1*day), StatePending, ReasonAwaitingProof),
				newReg("a", t0.Add(-2*day), StatePending, ReasonAwaitingProof),
			},
			holder: "a",
		},
		{
			name: "lowest id on equal created_at",
			all: []Registration{
				newReg("b", t0, StatePending, ReasonAwaitingProof),
				newReg("a", t0, StatePending, ReasonAwaitingProof),
			},
			holder: "a",
		},
		{
			name: "latest verified_at wins over an earlier created_at",
			all: func() []Registration {
				old := newReg("old", t0.Add(-9*day), StatePending, ReasonAwaitingProof)
				lost := newReg("lost", t0.Add(-5*day), StateUnverified, ReasonRegistrationEntryMismatch)
				lost.VerifiedAt = tp(t0.Add(-4 * day))
				older := newReg("older-verified", t0.Add(-8*day), StateUnverified, ReasonRegistrationEntryMismatch)
				older.VerifiedAt = tp(t0.Add(-7 * day))
				return []Registration{old, older, lost}
			}(),
			holder: "lost",
		},
		{
			name: "the Verified registration",
			all: []Registration{
				newReg("p", t0.Add(-9*day), StatePending, ReasonAwaitingProof),
				newReg("v", t0.Add(-1*day), StateVerified, ReasonVerified),
			},
			holder: "v",
		},
		{
			name: "Superseded is never the holder",
			all: []Registration{
				newReg("s", t0.Add(-9*day), StateSuperseded, ReasonSuperseded),
				newReg("p", t0.Add(-1*day), StatePending, ReasonAwaitingProof),
			},
			holder: "p",
		},
		{
			name: "renamed url with the same forge id is the same repository",
			all: []Registration{
				onRepo(newReg("new", t0.Add(-1*day), StatePending, ReasonAwaitingProof), "acme/new", "123"),
				onRepo(newReg("old", t0.Add(-2*day), StatePending, ReasonAwaitingProof), "acme/old", "123"),
			},
			holder: "old",
		},
		{
			name: "url case variants are the same repository",
			all: []Registration{
				func() Registration {
					r := newReg("upper", t0.Add(-2*day), StatePending, ReasonAwaitingProof)
					r.URL, r.ForgeRepositoryID = "https://GitHub.com/ACME/APP", ""
					return r
				}(),
				func() Registration {
					r := newReg("lower", t0.Add(-1*day), StatePending, ReasonAwaitingProof)
					r.ForgeRepositoryID = ""
					return r
				}(),
			},
			holder: "upper",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Compute(tc.all, observeAt(t0, nil))
			for _, r := range tc.all {
				if got[r.ID].ImportHolder != (r.ID == tc.holder) {
					t.Fatalf("%s holder=%t, want holder %s", r.ID, got[r.ID].ImportHolder, tc.holder)
				}
				if got[r.ID].ImportAllowed() != (r.ID == tc.holder) {
					t.Fatalf("%s import_source=%q in observe, want legacy only for %s", r.ID, got[r.ID].ImportSource, tc.holder)
				}
			}
		})
	}
}

// A later Pending registration of the same repository by another user does not
// change the import holder or its import, in either mode: a Verified holder
// and a Pending holder in its legacy (grace) import keep their import_source,
// and the duplicate imports nothing.
// Verifies: PLAT-DATA-44.10
func TestLaterDuplicateDoesNotStopHolder(t *testing.T) {
	start := t0.Add(-2 * day)
	holders := map[string]Registration{
		"verified": func() Registration {
			r := newReg("r1", t0.Add(-30*day), StateVerified, ReasonVerified)
			r.VerifiedAt = tp(t0.Add(-20 * day))
			r.OwnerCount = 1
			return r
		}(),
		"pending legacy": legacyReg("r1", t0.Add(-30*day)),
	}
	modes := map[string]Context{
		"observe": observeAt(t0, &start),
		"enforce": enforceAt(t0, start),
	}
	for holderName, holder := range holders {
		for modeName, c := range modes {
			t.Run(holderName+" in "+modeName, func(t *testing.T) {
				before := statusOf(t, []Registration{holder}, c, "r1")
				if !before.ImportHolder || !before.ImportAllowed() {
					t.Fatalf("setup: r1 holder=%t import_source=%q, want the importing holder", before.ImportHolder, before.ImportSource)
				}
				dup := newReg("r2", t0.Add(-1*time.Hour), StatePending, ReasonAwaitingProof)
				dup.Registrant = "user-x"
				all := []Registration{holder, dup}
				after := statusOf(t, all, c, "r1")
				if !after.ImportHolder || after.ImportSource != before.ImportSource || after.ImportAllowed() != before.ImportAllowed() {
					t.Fatalf("r1 after the duplicate: holder=%t import_source=%q, want holder with %q",
						after.ImportHolder, after.ImportSource, before.ImportSource)
				}
				d := statusOf(t, all, c, "r2")
				if d.ImportHolder || d.ImportSource != ImportNone {
					t.Fatalf("r2: holder=%t import_source=%q, want no import", d.ImportHolder, d.ImportSource)
				}
			})
		}
	}
}

func TestSameRepository(t *testing.T) {
	a := newReg("a", t0, StatePending, "")
	cases := []struct {
		name string
		b    Registration
		want bool
	}{
		{"equal url", newReg("b", t0, StatePending, ""), true},
		{"url case and .git", func() Registration {
			r := a
			r.URL = "https://GITHUB.com/Acme/App.git"
			r.ForgeRepositoryID = ""
			return r
		}(), true},
		{"same forge id, other url", onRepo(a, "acme/renamed", "123"), true},
		{"other url and forge id", onRepo(a, "acme/other", "999"), false},
		{"other url and no forge id", onRepo(a, "acme/other", ""), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SameRepository(a, tc.b); got != tc.want {
				t.Fatalf("SameRepository = %t, want %t", got, tc.want)
			}
			if got := SameRepository(tc.b, a); got != tc.want {
				t.Fatalf("SameRepository = %t, want %t", got, tc.want)
			}
		})
	}
}

// The repository path comparison folds only ASCII letters (PLAT-DATA-37).
func TestEqualFoldASCII(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"Acme/App", "acme/app", true},
		{"acme/app", "acme/apps", false},
		{"acme/\u212aey", "acme/key", false}, // KELVIN SIGN folds to k only in Unicode
		{"", "", true},
	}
	for _, tc := range cases {
		if got := EqualFoldASCII(tc.a, tc.b); got != tc.want {
			t.Errorf("EqualFoldASCII(%q, %q) = %t, want %t", tc.a, tc.b, got, tc.want)
		}
	}
}
