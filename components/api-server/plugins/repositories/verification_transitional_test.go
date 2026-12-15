package repositories

import (
	"context"
	"net/http"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
)

// Registrations created before verification (data-model.transitional.spec.md,
// PLAT-DATT-01).

// A platform:admin reads the challenge of a registration with no registrant
// and no owners; a gateway:creator gets 404 and does not list it; once a matching observation makes
// it Verified with owners, the platform:admin no longer reads it.
// Verifies: PLAT-DATT-01.02
func TestTransitionalAdminReadsChallengeUntilOwners(t *testing.T) {
	vfSettings(t, repoverify.ModeObserve, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/openshift-online/hypershell", "", "", "")

	read := func(user string) (bool, string) {
		t.Helper()
		rec := f.do(t, "get", user, r1.ID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get by %s = %d, want 200", user, rec.Code)
		}
		v := vfRepresentation(t, rec)
		return vfHasChallenge(t, rec.Body.Bytes()), v.GetChallenge()
	}
	if has, got := read("user-p"); !has || got != r1.Challenge {
		t.Fatalf("platform:admin carries challenge = %v (matches %v), want the stored challenge", has, got == r1.Challenge)
	}
	if rec := f.do(t, "get", "user-b", r1.ID, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get by user-b = %d, want 404", rec.Code)
	}
	if items := vfListChallenges(t, f.do(t, "list", "user-p", "", "").Body.Bytes()); !items[r1.ID] {
		t.Fatal("the list response to the platform:admin does not carry the challenge of R1")
	}
	if _, listed := vfListChallenges(t, f.do(t, "list", "user-b", "", "").Body.Bytes())[r1.ID]; listed {
		t.Fatal("the list response to user-b contains R1")
	}

	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	got, err := f.svc.ReportObservation(context.Background(), r1.ID,
		vfFound("123", "456", "openshift-online/hypershell", vfShaC1, file))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("state = %s, want Verified", got.VerificationState)
	}
	if has, _ := read("user-p"); has {
		t.Fatal("a platform:admin reads the challenge of a registration that has owners")
	}
	if has, _ := read("maint-1"); !has {
		t.Fatal("the owner does not read the challenge")
	}
}

// Two registrations of one repository from before the unique-URL rule: in
// observe both import with import_source legacy, only the import holder may
// import PlatformServiceAccounts; in enforce the other one imports nothing.
// Verifies: PLAT-DATT-01.03
func TestTransitionalDuplicatesFromBeforeUniqueURL(t *testing.T) {
	for _, mode := range []repoverify.Mode{repoverify.ModeObserve, repoverify.ModeEnforce} {
		t.Run(string(mode), func(t *testing.T) {
			vfSettings(t, mode, vfInstance)
			vfUseForge(t, nil)
			f := newVFFixture(vfValid())
			r1 := f.vfPending(t, "https://github.com/acme/app", "", "", "")
			r2 := f.vfPending(t, "https://GitHub.com/acme/app.git", "", "", "")
			if mode == repoverify.ModeEnforce {
				// Both existed before the instance first ran in enforce.
				start := f.dao.stored(r2.ID).CreatedAt.Add(1)
				f.dao.start = &start
			}

			s1, s2 := f.status(t, r1.ID), f.status(t, r2.ID)
			if !s1.ImportHolder || s2.ImportHolder {
				t.Fatalf("holders: r1 %t, r2 %t, want only r1", s1.ImportHolder, s2.ImportHolder)
			}
			if s1.ImportSource != repoverify.ImportLegacy {
				t.Fatalf("r1 import_source = %q, want legacy", s1.ImportSource)
			}
			want2 := repoverify.ImportLegacy
			if mode == repoverify.ModeEnforce {
				want2 = repoverify.ImportNone
			}
			if s2.ImportSource != want2 {
				t.Fatalf("r2 import_source = %q in %s, want %q", s2.ImportSource, mode, want2)
			}
			// The PlatformServiceAccount import gate (PLAT-PSA-27, refusal 5)
			// requires import_allowed and the import holder: R2 is refused.
			if s2.ImportAllowed() && s2.ImportHolder {
				t.Fatal("r2 may import PlatformServiceAccounts")
			}
			if !s1.ImportAllowed() || !s1.ImportHolder {
				t.Fatal("r1 may not import PlatformServiceAccounts")
			}
		})
	}
}
