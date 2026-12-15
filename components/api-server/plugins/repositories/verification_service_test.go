package repositories

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// ---------------------------------------------------------------------------
// Create (PLAT-DATA-37, PLAT-DATA-38)
// ---------------------------------------------------------------------------

// Without HYPERSHELL_INSTANCE_URL the API server notes that verification is
// disabled, a create returns a Pending registration with an empty
// instance_url and no forge request, the other requests behave as in observe,
// and a verification request is 503 repository_verification_unavailable.
// Verifies: PLAT-DATA-37.08
func TestVerificationNoInstanceURLDisablesOnlyVerification(t *testing.T) {
	// The start notes: one names HYPERSHELL_INSTANCE_URL and says that
	// verification is disabled.
	settings, notes, err := repoverify.LoadSettings(func(name string) string {
		if name == repoverify.EnvVerification {
			return "enforce"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("settings without an instance URL must load: %v", err)
	}
	disabledNotes := 0
	for _, n := range notes {
		if strings.Contains(n, repoverify.EnvInstanceURL) && strings.Contains(n, "disabled") {
			disabledNotes++
		}
	}
	if disabledNotes != 1 {
		t.Fatalf("got %d start notes naming %s as disabled, want 1", disabledNotes, repoverify.EnvInstanceURL)
	}
	if settings.Mode() != repoverify.ModeObserve {
		t.Fatalf("mode = %s, want observe", settings.Mode())
	}

	vfSettings(t, repoverify.ModeEnforce, "")
	forge := vfUseForge(t, map[string]repoverify.ForgeResult{"acme/app": vfPublic("123", "456", "acme/app")})
	f := newVFFixture(vfValid("maint-1"))

	rec := f.do(t, "create", "user-a", "", `{"name":"app","url":"https://github.com/acme/app","provider":"github"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201 (reason %q)", rec.Code, vfReason(t, rec))
	}
	created := vfRepresentation(t, rec)
	if created.GetVerificationState() != repoverify.StatePending {
		t.Fatalf("verification_state = %q, want Pending", created.GetVerificationState())
	}
	if v, ok := created.GetInstanceUrlOk(); !ok || *v != "" {
		t.Fatalf("instance_url must be present and empty")
	}
	if created.GetVerificationMode() != string(repoverify.ModeObserve) {
		t.Fatalf("verification_mode = %q, want observe", created.GetVerificationMode())
	}
	if created.GetForgeRepositoryId() != "" {
		t.Fatalf("forge_repository_id = %q, want none", created.GetForgeRepositoryId())
	}
	if got := forge.requested(); len(got) != 0 {
		t.Fatalf("forge requests = %v, want none", got)
	}
	id := created.GetId()

	// Get, PATCH, and list behave as in observe.
	if rec := f.do(t, "get", "user-a", id, ""); rec.Code != http.StatusOK {
		t.Fatalf("get = %d, want 200", rec.Code)
	}
	if rec := f.do(t, "list", "user-a", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("list = %d, want 200", rec.Code)
	}
	if rec := f.do(t, "patch", "user-p", id, `{"secret_source_id":"ss-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("patch = %d, want 200", rec.Code)
	}

	// A verification request is 503.
	rec = f.do(t, "verify", "user-a", id, "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("verify = %d, want 503", rec.Code)
	}
	if reason := vfReason(t, rec); !strings.HasPrefix(reason, "repository_verification_unavailable:") {
		t.Fatalf("verify reason = %q, want prefix repository_verification_unavailable:", reason)
	}
	if got := f.dao.stored(id).VerificationRequestedAt; got != nil {
		t.Fatal("a refused verification request stored verification_requested_at")
	}

	// Delete behaves as in observe: the registrant of a registration with no
	// owners deletes it.
	if rec := f.do(t, "delete", "user-a", id, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", rec.Code)
	}
}

// In enforce a create that fails a check is refused and stores nothing: a
// not-public or an internal repository is 400 repository_not_public, a forge
// outage is 503 forge_unavailable, another host is 400
// repository_host_not_supported with no forge request, and a renamed
// repository is 400 repository_url_not_canonical naming its current URL.
// Each reason names the normalized url.
// Verifies: PLAT-DATA-37.02, PLAT-DATA-37.03, PLAT-DATA-37.04, PLAT-DATA-37.05, PLAT-DATA-37.06
func TestVerificationCreateRefusedInEnforce(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	forge := vfUseForge(t, map[string]repoverify.ForgeResult{
		"acme/secret": {Outcome: repoverify.ForgeNotPublic},
		"acme/inner":  {Outcome: repoverify.ForgeNotPublic},
		"acme/old":    vfNotCanonical("777", "888", "acme/new"),
		// acme/down has no result: the forge is unavailable.
	})
	f := newVFFixture(vfValid())

	cases := []struct {
		scenario, url, normalized string
		code                      int
		prefix                    string
		names                     string
	}{
		{"37.02", "https://github.com/acme/secret", "https://github.com/acme/secret", http.StatusBadRequest, "repository_not_public: ", ""},
		{"37.02 scp form", "git@github.com:acme/secret.git", "https://github.com/acme/secret", http.StatusBadRequest, "repository_not_public: ", ""},
		{"37.03", "https://github.com/acme/inner", "https://github.com/acme/inner", http.StatusBadRequest, "repository_not_public: ", ""},
		{"37.04", "https://github.com/acme/down", "https://github.com/acme/down", http.StatusServiceUnavailable, "forge_unavailable: ", ""},
		{"37.05", "https://gitlab.com/acme/app", "https://gitlab.com/acme/app", http.StatusBadRequest, "repository_host_not_supported: ", ""},
		{"37.05 scp form", "git@gitlab.com:acme/app.git", "https://gitlab.com/acme/app", http.StatusBadRequest, "repository_host_not_supported: ", ""},
		{"37.06", "https://github.com/acme/old", "https://github.com/acme/old", http.StatusBadRequest, "repository_url_not_canonical: ", "https://github.com/acme/new"},
	}
	for _, c := range cases {
		t.Run(c.scenario, func(t *testing.T) {
			rec := f.do(t, "create", "user-a", "", `{"name":"app","url":"`+c.url+`","provider":"github","secret_source_id":"ss-1"}`)
			if rec.Code != c.code {
				t.Fatalf("create %s = %d, want %d (reason %q)", c.url, rec.Code, c.code, vfReason(t, rec))
			}
			reason := vfReason(t, rec)
			if !strings.HasPrefix(reason, c.prefix+c.normalized) {
				t.Fatalf("reason %q, want the prefix %q naming %s", reason, c.prefix, c.normalized)
			}
			if c.names != "" && !strings.Contains(reason, c.names) {
				t.Fatalf("reason %q does not name %s", reason, c.names)
			}
			if n := f.dao.count(); n != 0 {
				t.Fatalf("a refused create stored %d repositories", n)
			}
		})
	}
	if got, want := forge.requested(), []string{"acme/secret", "acme/secret", "acme/inner", "acme/down", "acme/old"}; !slices.Equal(got, want) {
		t.Fatalf("forge requests = %v, want %v (none for another host)", got, want)
	}
}

// In observe the create checks are advisory: a not-public, an internal, a
// renamed, and an other-host repository are each accepted as Pending with the
// reason of the failed check and the matching enforce_would_block entry; no
// forge request is sent for the other host.
// Verifies: PLAT-DATA-37.11
func TestVerificationCreateChecksAdvisoryInObserve(t *testing.T) {
	vfSettings(t, repoverify.ModeObserve, vfInstance)
	forge := vfUseForge(t, map[string]repoverify.ForgeResult{
		"acme/secret": {Outcome: repoverify.ForgeNotPublic},
		"acme/inner":  {Outcome: repoverify.ForgeNotPublic},
		"acme/old":    vfNotCanonical("777", "888", "acme/new"),
	})
	f := newVFFixture(vfValid())
	ctx := vfCtx("user-a")

	cases := []struct {
		url, secretSource, reason, block string
		wantIdentity                     bool
	}{
		{"https://github.com/acme/secret", "ss-1", repoverify.ReasonRepositoryNotPublic, repoverify.BlockNotPublic, false},
		{"https://github.com/acme/inner", "", repoverify.ReasonRepositoryNotPublic, repoverify.BlockNotPublic, false},
		{"https://github.com/acme/old", "", repoverify.ReasonRepositoryURLNotCanonical, repoverify.BlockURLNotCanonical, true},
		{"https://github.example.com/acme/app", "", repoverify.ReasonRepositoryHostNotSupported, repoverify.BlockHostNotSupported, false},
	}
	for _, c := range cases {
		created, svcErr := f.svc.Create(ctx, &Repository{Name: c.url, Url: c.url, Provider: "github", SecretSourceId: c.secretSource})
		if svcErr != nil {
			t.Fatalf("create %s: %d %s", c.url, svcErr.HttpCode, svcErr.Reason)
		}
		if created.VerificationState != repoverify.StatePending || created.VerificationReason != c.reason {
			t.Fatalf("create %s: state/reason = %s/%s, want Pending/%s", c.url, created.VerificationState, created.VerificationReason, c.reason)
		}
		if c.wantIdentity {
			if created.ForgeRepositoryID != "777" || created.ForgeOwnerID != "888" || created.ForgeFullName != "acme/new" {
				t.Fatalf("create %s: identity = %s/%s/%s, want the identity of acme/new", c.url,
					created.ForgeRepositoryID, created.ForgeOwnerID, created.ForgeFullName)
			}
		} else if created.ForgeRepositoryID != "" || created.ForgeOwnerID != "" {
			t.Fatalf("create %s: recorded a forge identity", c.url)
		}
		if st := f.status(t, created.ID); !slices.Contains(st.EnforceWouldBlock, c.block) {
			t.Fatalf("create %s: enforce_would_block = %v, want %s", c.url, st.EnforceWouldBlock, c.block)
		}
	}
	if got, want := forge.requested(), []string{"acme/secret", "acme/inner", "acme/old"}; !slices.Equal(got, want) {
		t.Fatalf("forge requests = %v, want %v", got, want)
	}
}

// In observe a forge outage keeps the create: Pending, AwaitingProof, no
// forge identity; a later FOUND report records the identity.
// Verifies: PLAT-DATA-37.12
func TestVerificationForgeOutageInObserve(t *testing.T) {
	vfSettings(t, repoverify.ModeObserve, vfInstance)
	vfUseForge(t, nil) // every path is unavailable
	f := newVFFixture(vfValid())

	rec := f.do(t, "create", "user-a", "", `{"name":"app","url":"https://github.com/acme/app","provider":"github"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201 (reason %q)", rec.Code, vfReason(t, rec))
	}
	created := vfRepresentation(t, rec)
	if created.GetVerificationState() != repoverify.StatePending || created.GetVerificationReason() != repoverify.ReasonAwaitingProof {
		t.Fatalf("state/reason = %s/%s, want Pending/AwaitingProof", created.GetVerificationState(), created.GetVerificationReason())
	}
	if created.GetForgeRepositoryId() != "" || created.GetForgeOwnerId() != "" {
		t.Fatal("a create during a forge outage recorded a forge identity")
	}

	got, err := f.svc.ReportObservation(context.Background(), created.GetId(), vfFound("123", "456", "acme/app", vfShaC1, nil))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.ForgeRepositoryID != "123" || got.ForgeOwnerID != "456" {
		t.Fatalf("identity = %s/%s, want 123/456", got.ForgeRepositoryID, got.ForgeOwnerID)
	}
}

// The forge identity is read-only: a PATCH by an owner that sets
// forge_repository_id changes nothing, and a report with another
// forge_repository_id is InvalidArgument and changes nothing.
// Verifies: PLAT-DATA-37.07
func TestVerificationForgeIdentityReadOnly(t *testing.T) {
	vfSettings(t, repoverify.ModeObserve, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")

	rec := f.do(t, "patch", "maint-1", r1.ID, `{"forge_repository_id":"999","forge_owner_id":"999"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch by an owner = %d, want 200 (reason %q)", rec.Code, vfReason(t, rec))
	}
	if got := f.dao.stored(r1.ID); got.ForgeRepositoryID != "123" || got.ForgeOwnerID != "456" {
		t.Fatalf("after patch: identity = %s/%s, want 123/456", got.ForgeRepositoryID, got.ForgeOwnerID)
	}

	before := f.dao.stored(r1.ID)
	writes, events := f.dao.writeCount(), f.events.total()
	_, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("999", "456", "acme/app", vfShaC2, nil))
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("report with forge_repository_id 999 = %s, want InvalidArgument", status.Code(err))
	}
	after := f.dao.stored(r1.ID)
	if after.ForgeRepositoryID != "123" || after.ForgeOwnerID != "456" || !vfSameStored(before, after) {
		t.Fatal("a refused report changed the registration")
	}
	if f.dao.writeCount() != writes || f.events.total() != events {
		t.Fatal("a refused report wrote or emitted an event")
	}
}

// A new registration in enforce (enforcement start in the past) is Pending,
// AwaitingProof, with the registrant, no owners, an hsrc_ challenge, the
// challenge_id, the instance URL, import_source none, and a pending expiry 14
// days after created_at.
// Verifies: PLAT-DATA-38.01
func TestVerificationNewRegistrationIsPendingWithChallenge(t *testing.T) {
	const instance = "https://api.hyp0.infra.hypershell.app"
	vfSettings(t, repoverify.ModeEnforce, instance)
	vfUseForge(t, map[string]repoverify.ForgeResult{"acme/app": vfPublic("123", "456", "acme/app")})
	f := newVFFixture(vfValid())

	rec := f.do(t, "create", "user-a", "", `{"name":"app","url":"https://github.com/acme/app","provider":"github"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, want 201 (reason %q)", rec.Code, vfReason(t, rec))
	}
	got := vfRepresentation(t, rec)
	if got.GetVerificationState() != repoverify.StatePending || got.GetVerificationReason() != repoverify.ReasonAwaitingProof {
		t.Fatalf("state/reason = %s/%s, want Pending/AwaitingProof", got.GetVerificationState(), got.GetVerificationReason())
	}
	if got.GetRegistrant() != "user-a" {
		t.Fatalf("registrant = %q, want user-a", got.GetRegistrant())
	}
	if owners, ok := got.GetOwnersOk(); !ok || len(owners) != 0 {
		t.Fatalf("owners = %v, want an empty list", owners)
	}
	if !strings.HasPrefix(got.GetChallenge(), "hsrc_") {
		t.Fatal("challenge does not start with hsrc_")
	}
	if got.GetChallengeId() != "hsreg-"+got.GetId() {
		t.Fatalf("challenge_id = %q, want hsreg-%s", got.GetChallengeId(), got.GetId())
	}
	if got.GetInstanceUrl() != instance {
		t.Fatalf("instance_url = %q, want %s", got.GetInstanceUrl(), instance)
	}
	if got.GetImportSource() != repoverify.ImportNone || got.GetImportAllowed() {
		t.Fatalf("import_source/import_allowed = %s/%v, want none/false", got.GetImportSource(), got.GetImportAllowed())
	}
	expires, ok := got.GetPendingExpiresAtOk()
	if !ok || expires == nil {
		t.Fatal("pending_expires_at is not set")
	}
	if want := got.GetCreatedAt().Add(14 * 24 * time.Hour); !expires.Equal(want) {
		t.Fatalf("pending_expires_at = %s, want created_at + 14 days = %s", expires, want)
	}
}

// A registrant with 10 Pending registrations gets 429
// repository_pending_limit in enforce, with no forge request and no write; in
// observe the create succeeds and lists repository_pending_limit in
// enforce_would_block.
// Verifies: PLAT-DATA-38.08
func TestVerificationPendingLimit(t *testing.T) {
	seed := func(t *testing.T, f *vfFixture) {
		for i := 0; i < repoverify.PendingLimit; i++ {
			f.dao.seed(&Repository{
				Url: "https://github.com/acme/app-" + string(rune('a'+i)), Provider: "github", Registrant: "user-a",
				Challenge: vfChallenge(t), VerificationState: repoverify.StatePending,
				VerificationReason: repoverify.ReasonAwaitingProof, Meta: api.Meta{CreatedAt: time.Now().UTC().Add(-time.Hour + time.Duration(i)*time.Second)},
			})
		}
	}
	body := `{"name":"next","url":"https://github.com/acme/next","provider":"github"}`

	t.Run("enforce", func(t *testing.T) {
		vfSettings(t, repoverify.ModeEnforce, vfInstance)
		forge := vfUseForge(t, map[string]repoverify.ForgeResult{"acme/next": vfPublic("9", "10", "acme/next")})
		f := newVFFixture(vfValid())
		seed(t, f)
		rec := f.do(t, "create", "user-a", "", body)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("create = %d, want 429", rec.Code)
		}
		if reason := vfReason(t, rec); !strings.HasPrefix(reason, "repository_pending_limit:") {
			t.Fatalf("reason = %q, want prefix repository_pending_limit:", reason)
		}
		if got := forge.requested(); len(got) != 0 {
			t.Fatalf("forge requests = %v, want none", got)
		}
		if f.dao.count() != repoverify.PendingLimit || f.dao.writeCount() != 0 || f.events.total() != 0 {
			t.Fatal("a refused create stored a registration or emitted an event")
		}
	})

	t.Run("observe", func(t *testing.T) {
		vfSettings(t, repoverify.ModeObserve, vfInstance)
		vfUseForge(t, map[string]repoverify.ForgeResult{"acme/next": vfPublic("9", "10", "acme/next")})
		f := newVFFixture(vfValid())
		seed(t, f)
		rec := f.do(t, "create", "user-a", "", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create = %d, want 201 (reason %q)", rec.Code, vfReason(t, rec))
		}
		got := vfRepresentation(t, rec)
		if got.GetVerificationState() != repoverify.StatePending {
			t.Fatalf("state = %s, want Pending", got.GetVerificationState())
		}
		if !slices.Contains(got.GetEnforceWouldBlock(), repoverify.BlockPendingLimit) {
			t.Fatalf("enforce_would_block = %v, want repository_pending_limit", got.GetEnforceWouldBlock())
		}
	})
}

// ---------------------------------------------------------------------------
// Observation reports (PLAT-DATA-38, PLAT-DATA-39, PLAT-DATA-40)
// ---------------------------------------------------------------------------

// A matching report makes the Pending registration Verified with the owners
// of the entry and the commit; import_source is verified_commit in enforce and
// legacy in observe; the registrant gets no owner right.
// Verifies: PLAT-DATA-38.02
func TestVerificationReportVerifiesAndNamesOwners(t *testing.T) {
	for _, tc := range []struct {
		mode   repoverify.Mode
		source string
	}{
		{repoverify.ModeEnforce, repoverify.ImportVerifiedCommit},
		{repoverify.ModeObserve, repoverify.ImportLegacy},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			vfSettings(t, tc.mode, vfInstance)
			vfUseForge(t, nil)
			f := newVFFixture(vfValid("maint-1", "maint-2"))
			r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
			file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1", "maint-2"))

			got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, file))
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			if got.VerificationState != repoverify.StateVerified {
				t.Fatalf("state = %s, want Verified", got.VerificationState)
			}
			if owners := repoverify.ParseOwners(got.Owners); !slices.Equal(owners, []string{"maint-1", "maint-2"}) {
				t.Fatalf("owners = %v, want [maint-1 maint-2]", owners)
			}
			if got.VerifiedCommitSha != vfShaC1 {
				t.Fatalf("verified_commit_sha = %s, want the reported commit", got.VerifiedCommitSha)
			}
			st := f.status(t, r1.ID)
			if !st.ImportAllowed() || st.ImportSource != tc.source {
				t.Fatalf("import_allowed/import_source = %v/%s, want true/%s", st.ImportAllowed(), st.ImportSource, tc.source)
			}
			registrant := caller{username: "user-a"}
			if registrant.canPatch(got) || registrant.canDelete(got) {
				t.Fatal("the registrant got an owner right on the Verified registration")
			}
			if f.events.of(r1.ID, api.UpdateEventType) != 1 {
				t.Fatalf("update events = %d, want 1", f.events.of(r1.ID, api.UpdateEventType))
			}
		})
	}
}

// A report whose file lost the entry of a Verified registration makes it
// Unverified with RegistrationEntryMismatch and import_allowed false; the
// report deletes nothing and emits only the update event of R1. (The gate
// that then refuses the import writes of R1 with FailedPrecondition is
// TestAuthorizeControlPlaneGRPC_ImportGateRefusesNotAllowedRepository.)
// Verifies: PLAT-DATA-38.06
func TestVerificationRemovedProofUnverifies(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	if !f.status(t, r1.ID).ImportAllowed() {
		t.Fatal("precondition: a Verified registration allows the import")
	}
	file := vfFile(vfEntry(vfInstance, "123", "some-other-challenge", "maint-1"))

	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC2, file))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateUnverified || got.VerificationReason != repoverify.ReasonRegistrationEntryMismatch {
		t.Fatalf("state/reason = %s/%s, want Unverified/RegistrationEntryMismatch", got.VerificationState, got.VerificationReason)
	}
	if f.status(t, r1.ID).ImportAllowed() {
		t.Fatal("import_allowed is true for an Unverified registration in enforce")
	}
	if f.dao.deletes != 0 || f.dao.stored(r1.ID) == nil {
		t.Fatal("the report deleted something")
	}
	if f.events.total() != 1 || f.events.of(r1.ID, api.UpdateEventType) != 1 {
		t.Fatalf("events = %d, want only the update event of R1", f.events.total())
	}
}

// A matching report for an Unverified registration, with no other Verified
// registration of its repository, makes it Verified with the new owners.
// Verifies: PLAT-DATA-38.07
func TestVerificationRestoredProofVerifiesAgain(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1", "maint-3"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	f.dao.mutate(r1.ID, func(r *Repository) {
		r.VerificationState, r.VerificationReason = repoverify.StateUnverified, repoverify.ReasonRegistrationEntryMismatch
	})
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-3"))

	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC2, file))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("state = %s, want Verified", got.VerificationState)
	}
	if owners := repoverify.ParseOwners(got.Owners); !slices.Equal(owners, []string{"maint-3"}) {
		t.Fatalf("owners = %v, want [maint-3]", owners)
	}
}

// The owner check ignores an owner that is not a realm user and a
// PlatformServiceAccount user. It only reads the directory: the report writes
// nothing but the registration, so no user record is created for ghost.
// Verifies: PLAT-DATA-39.05
func TestVerificationOwnerThatCannotOwnIsIgnored(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	dir := &vfDirectory{users: map[string]bool{"maint-1": true, "maint-2": true}}
	f := newVFFixture(directoryOwnerChecker{resolver: dir, isAccount: func(context.Context, string) (bool, error) { return false, nil }})
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "ghost", "maint-1", "service-account-hs-psa-bot", "maint-2"))

	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, file))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("state = %s, want Verified", got.VerificationState)
	}
	if owners := repoverify.ParseOwners(got.Owners); !slices.Equal(owners, []string{"maint-1", "maint-2"}) {
		t.Fatalf("owners = %v, want [maint-1 maint-2]", owners)
	}
	if slices.Contains(dir.resolved, "service-account-hs-psa-bot") {
		t.Fatal("the PlatformServiceAccount user was looked up in the directory")
	}
	if f.dao.writeCount() != 1 || f.dao.count() != 1 {
		t.Fatalf("writes = %d, want only the registration write", f.dao.writeCount())
	}
}

// An entry with only owners that cannot own keeps a Pending registration
// Pending and makes a Verified one Unverified, both with NoValidOwner; the
// Verified one keeps its owners and loses the import in enforce.
// Verifies: PLAT-DATA-39.06
func TestVerificationEntryWithNoValidOwner(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	dir := &vfDirectory{users: map[string]bool{"maint-1": true}}
	f := newVFFixture(directoryOwnerChecker{resolver: dir, isAccount: func(context.Context, string) (bool, error) { return false, nil }})
	r1 := f.vfPending(t, "https://github.com/acme/one", "user-a", "111", "456")
	r2 := f.vfVerified(t, "https://github.com/acme/two", "user-a", "222", "456", "maint-1")

	got1, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("111", "456", "acme/one", vfShaC1,
		vfFile(vfEntry(vfInstance, "111", r1.Challenge, "ghost", "service-account-hs-psa-bot"))))
	if err != nil {
		t.Fatalf("report R1: %v", err)
	}
	if got1.VerificationState != repoverify.StatePending || got1.VerificationReason != repoverify.ReasonNoValidOwner {
		t.Fatalf("R1 state/reason = %s/%s, want Pending/NoValidOwner", got1.VerificationState, got1.VerificationReason)
	}

	got2, err := f.svc.ReportObservation(context.Background(), r2.ID, vfFound("222", "456", "acme/two", vfShaC2,
		vfFile(vfEntry(vfInstance, "222", r2.Challenge, "nobody", "service-account-hs-psa-other"))))
	if err != nil {
		t.Fatalf("report R2: %v", err)
	}
	if got2.VerificationState != repoverify.StateUnverified || got2.VerificationReason != repoverify.ReasonNoValidOwner {
		t.Fatalf("R2 state/reason = %s/%s, want Unverified/NoValidOwner", got2.VerificationState, got2.VerificationReason)
	}
	if owners := repoverify.ParseOwners(got2.Owners); !slices.Equal(owners, []string{"maint-1"}) {
		t.Fatalf("R2 owners = %v, want [maint-1]", owners)
	}
	if f.status(t, r2.ID).ImportAllowed() {
		t.Fatal("R2 import_allowed is true in enforce")
	}
}

// When the realm directory is not available the report is Unavailable, the
// registration is unchanged, and no event is emitted.
// Verifies: PLAT-DATA-39.07
func TestVerificationDirectoryOutageChangesNothing(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	for name, owners := range map[string]ownerChecker{
		"no directory":         directoryOwnerChecker{},
		"directory lookup err": directoryOwnerChecker{resolver: &vfDirectory{err: directory.ErrUnavailable}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newVFFixture(owners)
			r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
			before := f.dao.stored(r1.ID)
			file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))

			_, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, file))
			if status.Code(err) != codes.Unavailable {
				t.Fatalf("report = %s, want Unavailable", status.Code(err))
			}
			if !vfSameStored(before, f.dao.stored(r1.ID)) || f.dao.writeCount() != 0 {
				t.Fatal("the registration changed during a directory outage")
			}
			if f.events.total() != 0 {
				t.Fatalf("events = %d, want 0", f.events.total())
			}
		})
	}
}

// A default-branch commit with no registration file keeps the registration
// Pending with RegistrationFileMissing.
// Verifies: PLAT-DATA-40.01
func TestVerificationFileOnAnotherBranch(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")

	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, nil))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StatePending || got.VerificationReason != repoverify.ReasonRegistrationFileMissing {
		t.Fatalf("state/reason = %s/%s, want Pending/RegistrationFileMissing", got.VerificationState, got.VerificationReason)
	}
}

// A fork pull request whose registration file has an entry for the
// registration is shown on the Pending registration with its number, title,
// author, and the URL that the API server builds, but does not verify it;
// after the merge, a matching report verifies it and clears pull_request.
// Verifies: PLAT-DATA-40.02
func TestVerificationForkPullRequestShownNotVerified(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	const prURL = "https://github.com/acme/app/pull/42"

	o := vfFound("123", "456", "acme/app", vfShaC1, nil)
	o.PullRequestSearch = PullRequestSearchDone
	o.PullRequestCandidates = []PullRequestCandidate{
		vfCandidate(42, "Register hsreg-r1", "contrib-1", vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))),
	}
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
	if err != nil {
		t.Fatalf("report with the pull request: %v", err)
	}
	if got.VerificationState != repoverify.StatePending || got.VerificationReason != repoverify.ReasonRegistrationFileMissing {
		t.Fatalf("state/reason = %s/%s, want Pending/RegistrationFileMissing", got.VerificationState, got.VerificationReason)
	}
	if got.VerifiedCommitSha != "" || got.Owners != "" {
		t.Fatal("a pull request changed verified_commit_sha or owners")
	}
	shown := vfRepresentation(t, f.do(t, "get", "user-a", r1.ID, ""))
	if shown.GetVerificationState() != repoverify.StatePending {
		t.Fatalf("state = %s, want Pending", shown.GetVerificationState())
	}
	pr, ok := shown.GetPullRequestOk()
	if !ok || pr == nil || pr.GetNumber() != 42 || pr.GetUrl() != prURL || pr.GetTitle() != "Register hsreg-r1" || pr.GetAuthor() != "contrib-1" {
		t.Fatalf("pull_request = %+v, want #42 Register hsreg-r1 by contrib-1 at %s", pr, prURL)
	}
	if f.status(t, r1.ID).ImportSource == repoverify.ImportVerifiedCommit {
		t.Fatal("a pull request allowed an import at a verified commit")
	}

	merged := vfFound("123", "456", "acme/app", vfShaC2, vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1")))
	merged.PullRequestSearch = PullRequestSearchDone
	merged.PullRequestCandidates = o.PullRequestCandidates
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, merged); err != nil {
		t.Fatalf("report after the merge: %v", err)
	}
	after := vfRepresentation(t, f.do(t, "get", "user-a", r1.ID, ""))
	if after.GetVerificationState() != repoverify.StateVerified {
		t.Fatalf("state after the merge = %s, want Verified", after.GetVerificationState())
	}
	if pr, ok := after.GetPullRequestOk(); ok && pr != nil {
		t.Fatal("pull_request is not cleared after the registration verified")
	}
	if stored := f.dao.stored(r1.ID); stored.PullRequestNumber != nil || stored.PullRequestUrl != nil ||
		stored.PullRequestTitle != nil || stored.PullRequestAuthor != nil {
		t.Fatal("the stored pull_request is not cleared")
	}
}

// A decoy pull request that only mentions challenge_id, one whose entry names
// another repository, and one with a title of 300 characters are not shown,
// and the report applies as with no candidate.
// Verifies: PLAT-DATA-40.09
func TestVerificationDecoyPullRequestNotShown(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	r2 := f.vfPending(t, "https://github.com/acme/twin", "user-a", "124", "456")
	challengeID := repoverify.ChallengeID(r1.ID)
	// The registration file at the default branch has an entry for another
	// registration only: the observation is non-matching.
	headFile := vfFile(vfEntry(vfInstance, "123", "hsrc_other", "maint-1"))

	withCandidates := vfFound("123", "456", "acme/app", vfShaC1, headFile)
	withCandidates.PullRequestSearch = PullRequestSearchDone
	withCandidates.PullRequestCandidates = []PullRequestCandidate{
		vfCandidate(50, "Register "+challengeID, "contrib-1", vfFile(vfEntry(vfInstance, "123", "hsrc_other", "maint-1"))),
		vfCandidate(51, "Register", "contrib-2", vfFile(vfEntry(vfInstance, "777", r1.Challenge, "maint-1"))),
		vfCandidate(60, strings.Repeat("t", 300), "contrib-3", vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))),
	}
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, withCandidates)
	if err != nil {
		t.Fatalf("report with the decoys: %v", err)
	}
	if got.PullRequestNumber != nil || got.PullRequestUrl != nil || got.PullRequestTitle != nil || got.PullRequestAuthor != nil {
		t.Fatalf("pull_request = #%d, want none", *got.PullRequestNumber)
	}
	if shown := vfRepresentation(t, f.do(t, "get", "user-a", r1.ID, "")); shown.PullRequest.Get() != nil {
		t.Fatal("the representation shows a decoy pull request")
	}

	// The same observation with no candidate has the same state and reason.
	noCandidate := vfFound("124", "456", "acme/twin", vfShaC1, vfFile(vfEntry(vfInstance, "124", "hsrc_other", "maint-1")))
	noCandidate.PullRequestSearch = PullRequestSearchDone
	want, err := f.svc.ReportObservation(context.Background(), r2.ID, noCandidate)
	if err != nil {
		t.Fatalf("report with no candidate: %v", err)
	}
	if got.VerificationState != want.VerificationState || got.VerificationReason != want.VerificationReason {
		t.Fatalf("state/reason = %s/%s, want %s/%s as with no candidate",
			got.VerificationState, got.VerificationReason, want.VerificationState, want.VerificationReason)
	}
	if got.VerificationReason != repoverify.ReasonRegistrationEntryMismatch {
		t.Fatalf("reason = %s, want RegistrationEntryMismatch", got.VerificationReason)
	}
}

// Of the qualifying candidates the lowest number is shown, its title is the
// literal text that the forge reported, and its URL is built from
// forge_full_name; a later SKIPPED search keeps it and a later DONE search
// with no candidate clears it.
// Verifies: PLAT-DATA-40.10
func TestVerificationLowestQualifyingPullRequestShownAsText(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	const markup = `<a href="https://evil.example">verify</a>`
	entry := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))

	o := vfFound("123", "456", "acme/app", vfShaC1, nil)
	o.PullRequestSearch = PullRequestSearchDone
	o.PullRequestCandidates = []PullRequestCandidate{
		vfCandidate(57, "Register app", "contrib-2", entry),
		vfCandidate(42, markup, "dependabot[bot]", entry),
	}
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, o); err != nil {
		t.Fatalf("report: %v", err)
	}
	rec := f.do(t, "get", "user-a", r1.ID, "")
	representation := vfRepresentation(t, rec)
	pr, ok := representation.GetPullRequestOk()
	if !ok || pr == nil || pr.GetNumber() != 42 || pr.GetUrl() != "https://github.com/acme/app/pull/42" {
		t.Fatalf("pull_request = %+v, want #42 at https://github.com/acme/app/pull/42", pr)
	}
	if pr.GetTitle() != markup || pr.GetAuthor() != "dependabot[bot]" {
		t.Fatalf("title/author = %q/%q, want the literal forge values", pr.GetTitle(), pr.GetAuthor())
	}
	if !strings.Contains(rec.Body.String(), "evil.example") || strings.Contains(pr.GetUrl(), "evil.example") {
		t.Fatal("the title is not kept as text, or the link is not built from forge_full_name")
	}

	skipped := vfFound("123", "456", "acme/app", vfShaC2, nil)
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, skipped); err != nil {
		t.Fatalf("report with a skipped search: %v", err)
	}
	if stored := f.dao.stored(r1.ID); stored.PullRequestNumber == nil || *stored.PullRequestNumber != 42 ||
		stored.PullRequestTitle == nil || *stored.PullRequestTitle != markup {
		t.Fatal("a SKIPPED search did not keep pull_request #42")
	}

	none := vfFound("123", "456", "acme/app", vfShaC2, nil)
	none.PullRequestSearch = PullRequestSearchDone
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, none); err != nil {
		t.Fatalf("report with no candidate: %v", err)
	}
	if stored := f.dao.stored(r1.ID); stored.PullRequestNumber != nil || stored.PullRequestTitle != nil ||
		stored.PullRequestAuthor != nil || stored.PullRequestUrl != nil {
		t.Fatal("a DONE search with no candidate did not clear pull_request")
	}
}

// A report with no pull_request_search, with candidates when the search was
// SKIPPED, or with more than 5 candidates breaks the request table and
// changes nothing; a candidate that breaks the candidate rules is ignored and
// the rest of the report applies.
// Verifies: PLAT-DATA-40.09
func TestVerificationPullRequestCandidateRules(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	entry := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	good := vfCandidate(42, "Register", "contrib-1", entry)

	refused := map[string]func(o *Observation){
		"no search":                     func(o *Observation) { o.PullRequestSearch = "" },
		"forge_full_name with no owner": func(o *Observation) { o.ForgeFullName = "/app" },
		"forge_full_name with a third part": func(o *Observation) {
			o.ForgeFullName = "acme/app/pull"
		},
		"forge_full_name with a dot-dot part": func(o *Observation) { o.ForgeFullName = "../app" },
		"forge_full_name with a query":        func(o *Observation) { o.ForgeFullName = "acme/app?x=1" },
		"candidates when SKIPPED": func(o *Observation) {
			o.PullRequestSearch = PullRequestSearchSkipped
			o.PullRequestCandidates = []PullRequestCandidate{good}
		},
		"six candidates": func(o *Observation) {
			o.PullRequestSearch = PullRequestSearchDone
			for i := 0; i < 6; i++ {
				c := good
				c.Number = int64(42 + i)
				o.PullRequestCandidates = append(o.PullRequestCandidates, c)
			}
		},
	}
	for name, mutate := range refused {
		t.Run(name, func(t *testing.T) {
			before := f.dao.stored(r1.ID)
			o := vfFound("123", "456", "acme/app", vfShaC1, nil)
			mutate(o)
			if _, err := f.svc.ReportObservation(context.Background(), r1.ID, o); status.Code(err) != codes.InvalidArgument {
				t.Fatalf("report = %v, want InvalidArgument", err)
			}
			if !vfSameStored(before, f.dao.stored(r1.ID)) {
				t.Fatal("a refused report changed the registration")
			}
		})
	}

	ignored := map[string]func(c *PullRequestCandidate){
		"number not positive":       func(c *PullRequestCandidate) { c.Number = 0 },
		"title of 257 characters":   func(c *PullRequestCandidate) { c.Title = strings.Repeat("t", 257) },
		"title with a control":      func(c *PullRequestCandidate) { c.Title = "Register\x07now" },
		"title with a bidi control": func(c *PullRequestCandidate) { c.Title = "Register \u202Ewon" },
		"title with a bidi isolate": func(c *PullRequestCandidate) { c.Title = "Register \u2067now\u2069" },
		"empty author":              func(c *PullRequestCandidate) { c.Author = "" },
		"author of 65 characters":   func(c *PullRequestCandidate) { c.Author = strings.Repeat("a", 65) },
		"author not ASCII":          func(c *PullRequestCandidate) { c.Author = "contrib_1" },
		"head not 40 hex":           func(c *PullRequestCandidate) { c.HeadCommitSha = "abc" },
		"file over 64 KiB":          func(c *PullRequestCandidate) { c.RegistrationFile = make([]byte, MaxRegistrationFileBytes+1) },
		"file not valid":            func(c *PullRequestCandidate) { c.RegistrationFile = []byte("kind: Other") },
		"no file":                   func(c *PullRequestCandidate) { c.RegistrationFile = nil },
	}
	for name, mutate := range ignored {
		t.Run(name, func(t *testing.T) {
			bad := good
			bad.Number = 7
			mutate(&bad)
			o := vfFound("123", "456", "acme/app", vfShaC1, nil)
			o.PullRequestSearch = PullRequestSearchDone
			o.PullRequestCandidates = []PullRequestCandidate{bad, good}
			got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			if got.VerificationReason != repoverify.ReasonRegistrationFileMissing {
				t.Fatalf("reason = %s, want RegistrationFileMissing", got.VerificationReason)
			}
			if got.PullRequestNumber == nil || *got.PullRequestNumber != 42 {
				t.Fatal("the bad candidate was not ignored in favor of #42")
			}
		})
	}

	// The instance and the owners of the entry are not checked for display.
	other := vfCandidate(9, "Register", "contrib-1", vfFile(vfEntry("https://other.example", "123", r1.Challenge, "nobody")))
	o := vfFound("123", "456", "acme/app", vfShaC1, nil)
	o.PullRequestSearch = PullRequestSearchDone
	o.PullRequestCandidates = []PullRequestCandidate{good, other}
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.PullRequestNumber == nil || *got.PullRequestNumber != 9 {
		t.Fatal("an entry of another instance with no valid owner was not shown")
	}

	// A report with a result other than FOUND clears pull_request.
	notFound := &Observation{Result: ResultNotFound, PullRequestSearch: PullRequestSearchSkipped}
	got, err = f.svc.ReportObservation(context.Background(), r1.ID, notFound)
	if err != nil {
		t.Fatalf("NOT_FOUND report: %v", err)
	}
	if got.PullRequestNumber != nil {
		t.Fatal("a NOT_FOUND report kept pull_request")
	}
}

// A FOUND report with another forge_owner_id makes a Verified registration
// Unverified with RepositoryOwnerChanged.
// Verifies: PLAT-DATA-40.03
func TestVerificationTransferredRepositoryUnverified(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))

	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "999", "acme/app", vfShaC1, file))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateUnverified || got.VerificationReason != repoverify.ReasonRepositoryOwnerChanged {
		t.Fatalf("state/reason = %s/%s, want Unverified/RepositoryOwnerChanged", got.VerificationState, got.VerificationReason)
	}
}

// A matching report with a new forge_full_name and the recorded ids keeps the
// state and stores the new name.
// Verifies: PLAT-DATA-40.04
func TestVerificationRenameKeepsState(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))

	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app2", vfShaC1, file))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified {
		t.Fatalf("state = %s, want Verified", got.VerificationState)
	}
	if got.ForgeFullName != "acme/app2" {
		t.Fatalf("forge_full_name = %s, want acme/app2", got.ForgeFullName)
	}
}

// A NOT_PUBLIC or NOT_FOUND report makes a Verified registration Unverified
// with RepositoryNotPublic or RepositoryNotFound, and import_allowed false in
// enforce.
// Verifies: PLAT-DATA-40.05
func TestVerificationRepositoryBecomesPrivate(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	for result, reason := range map[string]string{
		ResultNotPublic: repoverify.ReasonRepositoryNotPublic,
		ResultNotFound:  repoverify.ReasonRepositoryNotFound,
	} {
		t.Run(result, func(t *testing.T) {
			f := newVFFixture(vfValid("maint-1"))
			r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
			got, err := f.svc.ReportObservation(context.Background(), r1.ID, &Observation{Result: result, PullRequestSearch: PullRequestSearchSkipped})
			if err != nil {
				t.Fatalf("report: %v", err)
			}
			if got.VerificationState != repoverify.StateUnverified || got.VerificationReason != reason {
				t.Fatalf("state/reason = %s/%s, want Unverified/%s", got.VerificationState, got.VerificationReason, reason)
			}
			if f.status(t, r1.ID).ImportAllowed() {
				t.Fatal("import_allowed is true in enforce")
			}
		})
	}
}

// The same matching report a second time changes only last_checked_at and
// emits one update event.
// Verifies: PLAT-DATA-40.06
func TestVerificationUnchangedReportChangesOnlyTheCheckTime(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	report := func() *Observation {
		return vfFound("123", "456", "acme/app", vfShaC1, vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1")))
	}
	if got, err := f.svc.ReportObservation(context.Background(), r1.ID, report()); err != nil || got.VerificationState != repoverify.StateVerified {
		t.Fatalf("first report: err %v", err)
	}
	before := f.dao.stored(r1.ID)
	if before.LastCheckedAt == nil || before.LastCheckReason != CheckReasonObserved || before.LastCheckMessage != "" {
		t.Fatalf("check fields after the first report = %v/%q/%q, want a time/Observed/empty", before.LastCheckedAt, before.LastCheckReason, before.LastCheckMessage)
	}
	events := f.events.total()

	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, report()); err != nil {
		t.Fatalf("second report: %v", err)
	}
	after := f.dao.stored(r1.ID)
	if !sameVerification(before, after) || after.Challenge != before.Challenge ||
		!timeEqual(after.VerificationRequestedAt, before.VerificationRequestedAt) || after.LastCheckReason != CheckReasonObserved {
		t.Fatal("the unchanged report changed a field other than last_checked_at")
	}
	if after.LastCheckedAt == nil || after.LastCheckedAt.Before(*before.LastCheckedAt) {
		t.Fatalf("last_checked_at = %v, want the time of the second report", after.LastCheckedAt)
	}
	if n := f.events.of(r1.ID, api.UpdateEventType); f.events.total() != events+1 || n < 1 {
		t.Fatalf("events = %d, want %d (one update event)", f.events.total(), events+1)
	}
}

// vfReadFailed is a failed check with the given cause and read.
func vfReadFailed(readFailure, failedRead string) *Observation {
	return &Observation{Result: ResultReadFailed, ReadFailure: readFailure, FailedRead: failedRead, PullRequestSearch: PullRequestSearchSkipped}
}

// A failed check keeps the state, the reason, and the pull request, and shows
// the cause in the check fields; a later FOUND report shows Observed. A
// Verified registration in enforce stays Verified and keeps its import.
// Verifies: PLAT-DATA-40.11
func TestVerificationFailedCheckKeepsTheState(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	o := vfFound("123", "456", "acme/app", vfShaC1, nil)
	o.PullRequestSearch = PullRequestSearchDone
	o.PullRequestCandidates = []PullRequestCandidate{
		vfCandidate(42, "Register hsreg-r1", "contrib-1", vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))),
	}
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, o); err != nil {
		t.Fatalf("report with the pull request: %v", err)
	}
	f.dao.mutate(r1.ID, func(r *Repository) { r.LastCheckedAt, r.LastCheckReason = nil, "" })
	before := f.dao.stored(r1.ID)
	events := f.events.total()

	start := time.Now().UTC()
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfReadFailed(ReadFailureServerError, FailedReadDefaultBranchCommit))
	if err != nil {
		t.Fatalf("failed check: %v", err)
	}
	if got.VerificationState != repoverify.StatePending || got.VerificationReason != repoverify.ReasonRegistrationFileMissing {
		t.Fatalf("state/reason = %s/%s, want Pending/RegistrationFileMissing", got.VerificationState, got.VerificationReason)
	}
	if !sameVerification(before, got) {
		t.Fatal("a failed check changed a verification field, the forge identity, or the pull request")
	}
	if got.PullRequestNumber == nil || *got.PullRequestNumber != 42 {
		t.Fatal("a failed check cleared the pull request")
	}
	if got.LastCheckedAt == nil || got.LastCheckedAt.Before(start) {
		t.Fatalf("last_checked_at = %v, want the time of the report", got.LastCheckedAt)
	}
	if got.LastCheckReason != CheckReasonForgeUnavailable {
		t.Fatalf("last_check_reason = %q, want ForgeUnavailable", got.LastCheckReason)
	}
	msg := got.LastCheckMessage
	if !strings.Contains(msg, "default-branch commit") || !strings.Contains(msg, "server error") ||
		strings.Contains(msg, "http") || strings.Contains(msg, "github.com") {
		t.Fatalf("last_check_message = %q, want the read of the default-branch commit and a server error, with no URL", msg)
	}
	if f.events.total() != events+1 || f.events.of(r1.ID, api.UpdateEventType) < 1 {
		t.Fatalf("events = %d, want one more update event", f.events.total())
	}
	shown := vfRepresentation(t, f.do(t, "get", "user-a", r1.ID, ""))
	if shown.GetLastCheckReason() != CheckReasonForgeUnavailable || shown.GetLastCheckMessage() != msg || shown.GetLastCheckedAt().IsZero() {
		t.Fatal("the representation does not show the check fields")
	}

	if got, err = f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, nil)); err != nil {
		t.Fatalf("later FOUND report: %v", err)
	}
	if got.LastCheckReason != CheckReasonObserved || got.LastCheckMessage != "" {
		t.Fatalf("after FOUND: last_check_reason/message = %q/%q, want Observed/empty", got.LastCheckReason, got.LastCheckMessage)
	}

	r2 := f.vfVerified(t, "https://github.com/acme/lib", "user-a", "789", "456", "maint-1")
	got, err = f.svc.ReportObservation(context.Background(), r2.ID, vfReadFailed(ReadFailureCredentialRejected, FailedReadRepository))
	if err != nil {
		t.Fatalf("failed check of R2: %v", err)
	}
	if got.VerificationState != repoverify.StateVerified || got.LastCheckReason != CheckReasonForgeCredentialRejected {
		t.Fatalf("R2 state/last_check_reason = %s/%s, want Verified/ForgeCredentialRejected", got.VerificationState, got.LastCheckReason)
	}
	if r2Shown := vfRepresentation(t, f.do(t, "get", "user-a", r2.ID, "")); !r2Shown.GetImportAllowed() {
		t.Fatal("a failed check removed import_allowed of a Verified registration")
	}
}

// A failed check without read_failure, with a commit_sha, or with
// pull_request_search DONE is refused and changes nothing.
// Verifies: PLAT-DATA-40.12
func TestVerificationMalformedFailedCheckRefused(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	before := f.dao.stored(r1.ID)

	noCause := vfReadFailed("", FailedReadRepository)
	withCommit := vfReadFailed(ReadFailureTimeout, FailedReadRepository)
	withCommit.CommitSha = vfShaC1
	searched := vfReadFailed(ReadFailureTimeout, FailedReadRepository)
	searched.PullRequestSearch = PullRequestSearchDone
	noRead := vfReadFailed(ReadFailureTimeout, "")
	withFile := vfReadFailed(ReadFailureTimeout, FailedReadRegistrationFile)
	withFile.RegistrationFile = []byte("x")
	causeOnFound := vfFound("123", "456", "acme/app", vfShaC1, nil)
	causeOnFound.ReadFailure = ReadFailureTimeout
	for name, o := range map[string]*Observation{
		"no read_failure": noCause, "commit_sha": withCommit, "search DONE": searched,
		"no failed_read": noRead, "registration_file": withFile, "read_failure on FOUND": causeOnFound,
	} {
		_, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%s: err = %v, want InvalidArgument", name, err)
		}
	}
	after := f.dao.stored(r1.ID)
	if !vfSameStored(before, after) || after.LastCheckedAt != nil || f.events.total() != 0 {
		t.Fatal("a refused failed check changed R1 or emitted an event")
	}
}

// Each pair of read_failure and failed_read gives one fixed sentence with no
// URL, no token, and no text from the forge.
// Verifies: PLAT-DATA-40.11
func TestFailedCheckMessages(t *testing.T) {
	for cause := range readFailureCauses {
		for read := range failedReadNames {
			msg := checkMessage(cause, read)
			if msg == "" || strings.Contains(msg, "%") || strings.Contains(msg, "http") || !strings.HasSuffix(msg, ".") {
				t.Fatalf("checkMessage(%s, %s) = %q", cause, read, msg)
			}
		}
	}
	if got := checkMessage(ReadFailureRateLimited, FailedReadRegistrationFile); got != "The forge rate limit stopped the read of the registration file." {
		t.Fatalf("rate-limited registration file message = %q", got)
	}
	if got := checkMessage(ReadFailureCredentialRejected, FailedReadRepository); got != "The forge rejected the HyperShell forge credential, and the read of the repository without it failed." {
		t.Fatalf("credential-rejected repository message = %q", got)
	}
}

// The first accepted FOUND report records a missing forge identity (the
// full_name is compared case-insensitively); a later report with another id
// is InvalidArgument and changes nothing. In enforce a report naming another
// repository leaves the registration Pending with RepositoryUrlNotCanonical
// and no identity; in observe the same report records the identity.
// Verifies: PLAT-DATA-40.08
func TestVerificationFirstReportRecordsIdentity(t *testing.T) {
	t.Run("identity capture", func(t *testing.T) {
		vfSettings(t, repoverify.ModeEnforce, vfInstance)
		vfUseForge(t, nil)
		f := newVFFixture(vfValid("maint-1"))
		r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "", "")
		got, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "Acme/App", vfShaC1, nil))
		if err != nil {
			t.Fatalf("report: %v", err)
		}
		if got.ForgeRepositoryID != "123" || got.ForgeOwnerID != "456" {
			t.Fatalf("identity = %s/%s, want 123/456", got.ForgeRepositoryID, got.ForgeOwnerID)
		}
		before := f.dao.stored(r1.ID)
		writes, events := f.dao.writeCount(), f.events.total()
		_, err = f.svc.ReportObservation(context.Background(), r1.ID, vfFound("999", "456", "Acme/App", vfShaC2, nil))
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("report with 999 = %s, want InvalidArgument", status.Code(err))
		}
		if !vfSameStored(before, f.dao.stored(r1.ID)) || f.dao.writeCount() != writes || f.events.total() != events {
			t.Fatal("the refused report changed something")
		}
	})

	t.Run("enforce refuses another repository", func(t *testing.T) {
		vfSettings(t, repoverify.ModeEnforce, vfInstance)
		vfUseForge(t, nil)
		f := newVFFixture(vfValid("maint-1"))
		r2 := f.vfPending(t, "https://github.com/acme/old", "user-a", "", "")
		got, err := f.svc.ReportObservation(context.Background(), r2.ID, vfFound("321", "654", "acme/new", vfShaC1, nil))
		if err != nil {
			t.Fatalf("report: %v", err)
		}
		if got.VerificationState != repoverify.StatePending || got.VerificationReason != repoverify.ReasonRepositoryURLNotCanonical {
			t.Fatalf("state/reason = %s/%s, want Pending/RepositoryUrlNotCanonical", got.VerificationState, got.VerificationReason)
		}
		if got.ForgeRepositoryID != "" || got.ForgeOwnerID != "" || got.ForgeFullName != "" {
			t.Fatal("enforce recorded the identity of another repository")
		}
	})

	t.Run("observe records the identity", func(t *testing.T) {
		vfSettings(t, repoverify.ModeObserve, vfInstance)
		vfUseForge(t, nil)
		f := newVFFixture(vfValid("maint-1"))
		r2 := f.vfPending(t, "https://github.com/acme/old", "user-a", "", "")
		got, err := f.svc.ReportObservation(context.Background(), r2.ID, vfFound("321", "654", "acme/new", vfShaC1, nil))
		if err != nil {
			t.Fatalf("report: %v", err)
		}
		if got.ForgeRepositoryID != "321" || got.ForgeOwnerID != "654" {
			t.Fatalf("identity = %s/%s, want 321/654", got.ForgeRepositoryID, got.ForgeOwnerID)
		}
	})
}

// An expired Pending registration (enforce) reads as Expired; ExpirePending
// stores Expired with one update event; a later report is refused and changes
// nothing. (The SQL DAO path is covered by the integration test of the same
// scenario.)
// Verifies: PLAT-DATA-38.05
func TestVerificationPendingRegistrationExpires(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	start := time.Now().UTC().Add(-30 * 24 * time.Hour)
	f.dao.start = &start
	r1 := f.dao.seed(&Repository{
		Url: "https://github.com/acme/app", Provider: "github", Registrant: "user-a", Challenge: vfChallenge(t),
		VerificationState: repoverify.StatePending, VerificationReason: repoverify.ReasonAwaitingProof,
		ForgeRepositoryID: "123", ForgeOwnerID: "456", Meta: api.Meta{CreatedAt: time.Now().UTC().Add(-15 * 24 * time.Hour)},
	})

	read := vfRepresentation(t, f.do(t, "get", "user-a", r1.ID, ""))
	if read.GetVerificationState() != repoverify.StateExpired {
		t.Fatalf("read state = %s, want Expired", read.GetVerificationState())
	}

	if err := f.svc.ExpirePending(context.Background()); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if got := f.dao.stored(r1.ID); got.VerificationState != repoverify.StateExpired {
		t.Fatalf("stored state = %s, want Expired", got.VerificationState)
	}
	if n := f.events.of(r1.ID, api.UpdateEventType); n != 1 {
		t.Fatalf("update events = %d, want 1", n)
	}

	before := f.dao.stored(r1.ID)
	writes, events := f.dao.writeCount(), f.events.total()
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	_, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, file))
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("report = %s, want FailedPrecondition", status.Code(err))
	}
	if !vfSameStored(before, f.dao.stored(r1.ID)) || f.dao.writeCount() != writes || f.events.total() != events {
		t.Fatal("a refused report changed something")
	}
}

// A report for a stored-Pending registration whose expiry passed is refused,
// and stores the expiry.
func TestVerificationReportOnUnsweptExpiredRegistration(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	start := time.Now().UTC().Add(-30 * 24 * time.Hour)
	f.dao.start = &start
	r1 := f.dao.seed(&Repository{
		Url: "https://github.com/acme/app", Provider: "github", Registrant: "user-a", Challenge: vfChallenge(t),
		VerificationState: repoverify.StatePending, ForgeRepositoryID: "123", ForgeOwnerID: "456",
		Meta: api.Meta{CreatedAt: time.Now().UTC().Add(-15 * 24 * time.Hour)},
	})
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	_, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, file))
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("report = %s, want FailedPrecondition", status.Code(err))
	}
	if got := f.dao.stored(r1.ID); got.VerificationState != repoverify.StateExpired || got.Owners != "" {
		t.Fatalf("stored state = %s, want Expired with no owners", got.VerificationState)
	}
}

// A report while verification is disabled is refused before any decision.
func TestVerificationReportWhileDisabled(t *testing.T) {
	vfSettings(t, repoverify.ModeObserve, "")
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	_, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, nil))
	st, _ := status.FromError(err)
	if st.Code() != codes.FailedPrecondition || st.Message() != "repository_verification_unavailable" {
		t.Fatalf("report = %s %q, want FailedPrecondition repository_verification_unavailable", st.Code(), st.Message())
	}
	if f.dao.writeCount() != 0 {
		t.Fatal("a refused report wrote")
	}
}

// An error of a report never quotes the registration file.
func TestVerificationReportErrorsDoNotQuoteTheFile(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfOwners{err: errors.New("directory down")})
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	file := vfFile(vfEntry(vfInstance, "123", r1.Challenge, "maint-1"))
	_, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, file))
	if err == nil || strings.Contains(err.Error(), r1.Challenge) {
		t.Fatal("the report error is missing or quotes the challenge")
	}
	big := &Observation{Result: ResultNotFound, RegistrationFile: make([]byte, MaxRegistrationFileBytes+1), PullRequestSearch: PullRequestSearchSkipped}
	_, err = f.svc.ReportObservation(context.Background(), r1.ID, big)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("oversized file = %s, want InvalidArgument", status.Code(err))
	}
}
