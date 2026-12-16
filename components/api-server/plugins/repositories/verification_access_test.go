package repositories

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// vfHasChallenge reports whether a JSON Repository response carries the
// challenge key. It never returns or prints the value.
func vfHasChallenge(t *testing.T, raw []byte) bool {
	t.Helper()
	var out map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("response is not a JSON object")
	}
	_, ok := out["challenge"]
	return ok
}

// vfListChallenges returns, per id, whether the list response carries the
// challenge of that item.
func vfListChallenges(t *testing.T, raw []byte) map[string]bool {
	t.Helper()
	var list struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("list response is not a RepositoryList")
	}
	out := map[string]bool{}
	for _, item := range list.Items {
		var id string
		_ = json.Unmarshal(item["id"], &id)
		_, ok := item["challenge"]
		out[id] = ok
	}
	return out
}

// ---------------------------------------------------------------------------
// Access (PLAT-DATA-41)
// ---------------------------------------------------------------------------

// Only the registrant and the owners see the challenge, in a get and in a
// list; a platform:admin sees R1 but not its challenge.
// Verifies: PLAT-DATA-41.01
func TestVerificationChallengeVisibility(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")

	for user, want := range map[string]bool{"user-a": true, "maint-1": true, "user-p": false} {
		rec := f.do(t, "get", user, r1.ID, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get by %s = %d, want 200", user, rec.Code)
		}
		if got := vfHasChallenge(t, rec.Body.Bytes()); got != want {
			t.Fatalf("get by %s carries challenge = %v, want %v", user, got, want)
		}
		if want {
			if v := vfRepresentation(t, rec); v.GetChallenge() != r1.Challenge {
				t.Fatalf("get by %s carries a challenge that is not the stored one", user)
			}
		}
		list := f.do(t, "list", user, "", "")
		if list.Code != http.StatusOK {
			t.Fatalf("list by %s = %d, want 200", user, list.Code)
		}
		items := vfListChallenges(t, list.Body.Bytes())
		seen, listed := items[r1.ID]
		if !listed {
			t.Fatalf("list by %s does not include R1", user)
		}
		if seen != want {
			t.Fatalf("list by %s carries challenge = %v, want %v", user, seen, want)
		}
	}

	// Another gateway:creator does not see R1 at all, so it never reads the
	// challenge (PLAT-DATA-41, "Visible registrations").
	if rec := f.do(t, "get", "user-b", r1.ID, ""); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), r1.Challenge) {
		t.Fatalf("get by user-b = %d %s, want a 404 without the challenge", rec.Code, rec.Body.String())
	}
	if _, listed := vfListChallenges(t, f.do(t, "list", "user-b", "", "").Body.Bytes())[r1.ID]; listed {
		t.Fatal("list by user-b includes R1")
	}
}

// The registrant and another gateway:creator cannot delete or PATCH a
// Verified registration (403, R1 unchanged); an owner deletes it.
// Verifies: PLAT-DATA-41.02
func TestVerificationOnlyOwnersDeleteVerified(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")
	before := f.dao.stored(r1.ID)

	for _, user := range []string{"user-a", "user-b"} {
		if rec := f.do(t, "delete", user, r1.ID, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("delete by %s = %d, want 403", user, rec.Code)
		}
		if rec := f.do(t, "patch", user, r1.ID, `{"secret_source_id":"ss-2"}`); rec.Code != http.StatusForbidden {
			t.Fatalf("patch by %s = %d, want 403", user, rec.Code)
		}
	}
	after := f.dao.stored(r1.ID)
	if after == nil || !vfSameStored(before, after) || f.dao.deletes != 0 || f.events.total() != 0 {
		t.Fatal("a refused request changed R1")
	}

	if rec := f.do(t, "delete", "maint-1", r1.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete by maint-1 = %d, want 204", rec.Code)
	}
	if f.dao.stored(r1.ID) != nil {
		t.Fatal("R1 still exists after the owner delete")
	}
}

// The registrant deletes a Pending registration that has no owners; another
// gateway:creator gets 403.
// Verifies: PLAT-DATA-41.03
func TestVerificationRegistrantDeletesPending(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")

	if rec := f.do(t, "delete", "user-b", r1.ID, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("delete by user-b = %d, want 403", rec.Code)
	}
	if f.dao.stored(r1.ID) == nil {
		t.Fatal("the refused delete removed R1")
	}
	if rec := f.do(t, "delete", "user-a", r1.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete by user-a = %d, want 204", rec.Code)
	}
	if f.dao.stored(r1.ID) != nil {
		t.Fatal("R1 still exists after the registrant delete")
	}
}

// An owner with no role: a delete by user-c (no role, not an owner) is 403
// and the delete by maint-1 succeeds. (The 403 of the PATCH and the
// verification request of maint-1 come from the middleware gate:
// TestRepositoryGateOwnerWithoutRole in pkg/rbac.)
// Verifies: PLAT-DATA-41.04, SEC-RBAC-19.06
func TestVerificationOwnerWithoutRoleDeletes(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")

	if rec := f.do(t, "delete", "user-c", r1.ID, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("delete by user-c = %d, want 403", rec.Code)
	}
	if f.dao.stored(r1.ID) == nil {
		t.Fatal("the refused delete removed R1")
	}
	if rec := f.do(t, "delete", "maint-1", r1.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete by maint-1 = %d, want 204", rec.Code)
	}
}

// A platform:admin that is not an owner PATCHes secret_source_id, requests a
// verification, and deletes R1; no response carries the challenge.
// Verifies: PLAT-DATA-41.05
func TestVerificationAdminHasOwnerRights(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1")

	rec := f.do(t, "patch", "user-p", r1.ID, `{"secret_source_id":"ss-2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch by user-p = %d, want 200 (reason %q)", rec.Code, vfReason(t, rec))
	}
	if vfHasChallenge(t, rec.Body.Bytes()) {
		t.Fatal("the patch response carries the challenge")
	}
	if got := f.dao.stored(r1.ID).SecretSourceId; got != "ss-2" {
		t.Fatalf("secret_source_id = %q, want ss-2", got)
	}

	rec = f.do(t, "verify", "user-p", r1.ID, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("verify by user-p = %d, want 202 (reason %q)", rec.Code, vfReason(t, rec))
	}
	if vfHasChallenge(t, rec.Body.Bytes()) {
		t.Fatal("the verify response carries the challenge")
	}

	rec = f.do(t, "delete", "user-p", r1.ID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete by user-p = %d, want 204", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "challenge") {
		t.Fatal("the delete response carries the challenge")
	}
}

// ---------------------------------------------------------------------------
// Verification request (PLAT-DATA-43)
// ---------------------------------------------------------------------------

// The registrant requests a verification: 202 with verification_requested_at
// set to the time of the request, still Pending, one update event.
// Verifies: PLAT-DATA-43.01
func TestVerificationRequestAccepted(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")

	before := time.Now().UTC()
	rec := f.do(t, "verify", "user-a", r1.ID, "{}")
	after := time.Now().UTC()
	if rec.Code != http.StatusAccepted {
		t.Fatalf("verify = %d, want 202 (reason %q)", rec.Code, vfReason(t, rec))
	}
	got := vfRepresentation(t, rec)
	requested, ok := got.GetVerificationRequestedAtOk()
	if !ok || requested == nil {
		t.Fatal("verification_requested_at is not set")
	}
	if requested.Before(before.Add(-time.Second)) || requested.After(after.Add(time.Second)) {
		t.Fatalf("verification_requested_at = %s, want the time of the request", requested)
	}
	if got.GetVerificationState() != repoverify.StatePending {
		t.Fatalf("state = %s, want Pending", got.GetVerificationState())
	}
	if n := f.events.of(r1.ID, api.UpdateEventType); n != 1 || f.events.total() != 1 {
		t.Fatalf("events = %d (update %d), want one update event", f.events.total(), n)
	}
}

// A second request 20 seconds after an accepted one is 429 with Retry-After
// 40 and changes nothing; a request 61 seconds after it is accepted.
// Verifies: PLAT-DATA-43.02
func TestVerificationRequestRateLimited(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1", "maint-2"))
	r1 := f.vfVerified(t, "https://github.com/acme/app", "user-a", "123", "456", "maint-1", "maint-2")
	f.dao.mutate(r1.ID, func(r *Repository) {
		at := time.Now().UTC().Add(-20 * time.Second)
		r.VerificationRequestedAt = &at
	})
	before := f.dao.stored(r1.ID)

	rec := f.do(t, "verify", "maint-2", r1.ID, "")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("verify = %d, want 429", rec.Code)
	}
	if reason := vfReason(t, rec); !strings.HasPrefix(reason, "repository_verify_rate_limited:") {
		t.Fatalf("reason = %q, want prefix repository_verify_rate_limited:", reason)
	}
	if got := rec.Header().Get("Retry-After"); got != "40" {
		t.Fatalf("Retry-After = %q, want 40", got)
	}
	if !vfSameStored(before, f.dao.stored(r1.ID)) || f.events.total() != 0 {
		t.Fatal("a refused request changed R1 or emitted an event")
	}

	f.dao.mutate(r1.ID, func(r *Repository) {
		at := time.Now().UTC().Add(-61 * time.Second)
		r.VerificationRequestedAt = &at
	})
	if rec := f.do(t, "verify", "maint-2", r1.ID, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("verify 61 seconds later = %d, want 202 (reason %q)", rec.Code, vfReason(t, rec))
	}
}

// A verification request whose read fails is answered by the failed check;
// a report that carries an older request time does not answer a newer request.
// Verifies: PLAT-DATA-43.05
func TestVerificationRequestAnsweredByFailedCheck(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid("maint-1"))
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	if _, err := f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, nil)); err != nil {
		t.Fatalf("first report: %v", err)
	}

	rec := f.do(t, "verify", "user-a", r1.ID, "{}")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("verify = %d, want 202", rec.Code)
	}
	shown := vfRepresentation(t, rec)
	if answered, ok := shown.GetVerificationRequestAnsweredAtOk(); ok && answered != nil {
		t.Fatal("verification_request_answered_at is set before any answer")
	}
	requested := *f.dao.stored(r1.ID).VerificationRequestedAt
	o := vfReadFailed(ReadFailureServerError, FailedReadRepository)
	// The control plane sends the time at microsecond precision.
	at := requested.Truncate(time.Microsecond)
	o.VerificationRequestedAt = &at
	got, err := f.svc.ReportObservation(context.Background(), r1.ID, o)
	if err != nil {
		t.Fatalf("failed check: %v", err)
	}
	if got.VerificationRequestAnsweredAt == nil || !got.VerificationRequestAnsweredAt.Equal(*got.LastCheckedAt) ||
		got.VerificationRequestAnsweredAt.Before(requested.Truncate(time.Microsecond)) {
		t.Fatalf("verification_request_answered_at = %v, want last_checked_at %v", got.VerificationRequestAnsweredAt, got.LastCheckedAt)
	}
	if got.VerificationState != repoverify.StatePending || got.VerificationReason != repoverify.ReasonRegistrationFileMissing ||
		got.LastCheckReason != CheckReasonForgeUnavailable {
		t.Fatalf("state/reason/last_check_reason = %s/%s/%s", got.VerificationState, got.VerificationReason, got.LastCheckReason)
	}

	f.dao.mutate(r1.ID, func(r *Repository) {
		at := time.Now().UTC().Add(-61 * time.Second)
		r.VerificationRequestedAt = &at
		answered := at.Add(-time.Second)
		r.VerificationRequestAnsweredAt = &answered
	})
	if rec := f.do(t, "verify", "user-a", r1.ID, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("verify 61 seconds later = %d, want 202", rec.Code)
	}
	second := *f.dao.stored(r1.ID).VerificationRequestedAt
	answeredBefore := *f.dao.stored(r1.ID).VerificationRequestAnsweredAt
	stale := vfReadFailed(ReadFailureServerError, FailedReadRepository)
	stale.VerificationRequestedAt = &at
	if got, err = f.svc.ReportObservation(context.Background(), r1.ID, stale); err != nil {
		t.Fatalf("report of the older request: %v", err)
	}
	if !got.VerificationRequestAnsweredAt.Equal(answeredBefore) || !got.VerificationRequestAnsweredAt.Before(second) {
		t.Fatal("a report of an older request answered the newer request")
	}
	if got, err = f.svc.ReportObservation(context.Background(), r1.ID, vfFound("123", "456", "acme/app", vfShaC1, nil)); err != nil {
		t.Fatalf("report of no request: %v", err)
	}
	if !got.VerificationRequestAnsweredAt.Equal(answeredBefore) {
		t.Fatal("a report of no request changed verification_request_answered_at")
	}
}

// Another gateway:creator cannot request a verification of a Pending
// registration with no owners; a platform:admin can.
// Verifies: PLAT-DATA-43.03
func TestVerificationRequestByOtherCaller(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	before := f.dao.stored(r1.ID)

	if rec := f.do(t, "verify", "user-b", r1.ID, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("verify by user-b = %d, want 403", rec.Code)
	}
	if !vfSameStored(before, f.dao.stored(r1.ID)) || f.events.total() != 0 {
		t.Fatal("a refused request changed R1")
	}
	if rec := f.do(t, "verify", "user-p", r1.ID, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("verify by user-p = %d, want 202 (reason %q)", rec.Code, vfReason(t, rec))
	}
}

// A verification request for a Superseded or an Expired registration is 409
// repository_registration_closed and changes neither.
// Verifies: PLAT-DATA-43.04
func TestVerificationRequestClosedRegistration(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/one", "user-a", "111", "456")
	r2 := f.vfPending(t, "https://github.com/acme/two", "user-a", "222", "456")
	f.dao.mutate(r1.ID, func(r *Repository) {
		r.VerificationState, r.VerificationReason = repoverify.StateSuperseded, repoverify.ReasonSuperseded
	})
	f.dao.mutate(r2.ID, func(r *Repository) {
		r.VerificationState, r.VerificationReason = repoverify.StateExpired, repoverify.ReasonExpired
	})

	for _, id := range []string{r1.ID, r2.ID} {
		before := f.dao.stored(id)
		rec := f.do(t, "verify", "user-a", id, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("verify %s = %d, want 409", id, rec.Code)
		}
		if reason := vfReason(t, rec); !strings.HasPrefix(reason, "repository_registration_closed:") {
			t.Fatalf("reason = %q, want prefix repository_registration_closed:", reason)
		}
		if !vfSameStored(before, f.dao.stored(id)) {
			t.Fatalf("the refused request changed %s", id)
		}
	}
	if f.events.total() != 0 {
		t.Fatalf("events = %d, want 0", f.events.total())
	}
}

// A verification request with a non-empty body is refused.
func TestVerificationRequestBodyMustBeEmpty(t *testing.T) {
	vfSettings(t, repoverify.ModeEnforce, vfInstance)
	vfUseForge(t, nil)
	f := newVFFixture(vfValid())
	r1 := f.vfPending(t, "https://github.com/acme/app", "user-a", "123", "456")
	if rec := f.do(t, "verify", "user-a", r1.ID, `{"force":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("verify with a body = %d, want 400", rec.Code)
	}
	if f.dao.stored(r1.ID).VerificationRequestedAt != nil {
		t.Fatal("a refused request stored verification_requested_at")
	}
}
