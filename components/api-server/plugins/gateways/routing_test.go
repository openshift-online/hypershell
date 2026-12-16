package gateways

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// The routing record moves only from absent to legacy or disabled, or from
// legacy to disabled, and never back.
// Verifies: OSG-SVXT-01, OSG-SVXT-01.06, OSG-SVXT-03
func TestServiceRoutingChangeIsOneWay(t *testing.T) {
	legacy, disabled := serviceRoutingLegacy, serviceRoutingDisabled
	tests := []struct {
		name string
		from *string
		to   string
		want bool
	}{
		{"absent to legacy", nil, legacy, true},
		{"absent to disabled", nil, disabled, true},
		{"legacy to disabled", &legacy, disabled, true},
		{"legacy unchanged", &legacy, legacy, true},
		{"disabled unchanged", &disabled, disabled, true},
		{"disabled to legacy", &disabled, legacy, false},
		{"disabled to absent", &disabled, "", false},
		{"legacy to absent", &legacy, "", false},
		{"unknown value", nil, "enabled", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := serviceRoutingChangeAllowed(tt.from, tt.to); got != tt.want {
				t.Fatalf("change allowed = %v, want %v", got, tt.want)
			}
		})
	}
}

// Every writer through the Replace funnel (user, import, control-plane status
// replacement) preserves the stored record and cutover, so a stale or forged
// value cannot move the record back.
// Verifies: OSG-SVXT-01.06
func TestReplaceFunnelPreservesServiceRouting(t *testing.T) {
	disabled, legacy, phase, by := serviceRoutingDisabled, serviceRoutingLegacy, cutoverSwitching, "owner"
	at := time.Unix(1700000000, 0)
	for _, kind := range []rbac.GatewayWriterKind{rbac.GatewayWriterUser, rbac.GatewayWriterImport, rbac.GatewayWriterControlPlane} {
		current := &Gateway{GatewayServiceRouting: &disabled, ServiceRoutingCutoverPhase: &phase, ServiceRoutingCutoverRequestedBy: &by, ServiceRoutingCutoverRequestedAt: &at}
		for _, incoming := range []*Gateway{{GatewayServiceRouting: &legacy}, {}} {
			if err := enforceGatewayFieldPolicyUpdate(context.Background(), kind, current, incoming); err != nil {
				t.Fatalf("writer %v: %v", kind, err)
			}
			if derefString(incoming.GatewayServiceRouting) != disabled || derefString(incoming.ServiceRoutingCutoverPhase) != phase ||
				derefString(incoming.ServiceRoutingCutoverRequestedBy) != by || !incoming.ServiceRoutingCutoverRequestedAt.Equal(at) {
				t.Fatalf("writer %v changed the routing record: %+v", kind, incoming)
			}
		}
	}
}

// The controller's phase transitions (OSG-SVXT-02).
// Verifies: OSG-SVXT-02, OSG-SVXT-02.04, OSG-SVXT-02.05
func TestCutoverPhaseTransitions(t *testing.T) {
	allowed := map[[2]string]bool{
		{cutoverRequested, cutoverSwitching}: true,
		{cutoverRequested, cutoverBlocked}:   true,
		{cutoverSwitching, cutoverCompleted}: true,
		{cutoverSwitching, cutoverSwitching}: true,
		{cutoverBlocked, cutoverBlocked}:     true,
		{cutoverCompleted, cutoverCompleted}: true,
	}
	phases := []string{"", cutoverRequested, cutoverBlocked, cutoverSwitching, cutoverCompleted}
	for _, from := range phases {
		for _, to := range []string{cutoverBlocked, cutoverSwitching, cutoverCompleted} {
			if got := cutoverPhaseAllowed(from, to); got != allowed[[2]string{from, to}] {
				t.Fatalf("%q -> %q allowed = %v", from, to, got)
			}
		}
	}
}

// A cutover without confirm true or without the reviewed version is 400 and
// records nothing.
// Verifies: OSG-SVXT-02, OSG-SVXT-06.01
func TestCutoverRequiresConfirmation(t *testing.T) {
	for _, body := range []string{`{"version":"v"}`, `{"version":"v","confirm":false}`, `{"confirm":true}`, `{"version":"","confirm":true}`, `{"version":"v","confirm":true,"extra":1}`, `not json`} {
		req := httptest.NewRequest(http.MethodPost, "/api/hypershell/v1/gateways/a/services/cutover", strings.NewReader(body))
		w := httptest.NewRecorder()
		// A nil connection proves the request is rejected before any write.
		requestCutover(w, req, nil, "a")
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "confirmation_required") {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
}

// Only gateway:owner or gateway:admin on the gateway may request a cutover;
// platform:admin alone and gateway:viewer can read the gateway and are denied
// with 403 before any lookup. A caller who cannot read the gateway gets 404,
// so the gateway's existence is not disclosed.
// Verifies: OSG-SVXT-02.07, SEC-RBAC-40
func TestCutoverRequiresGatewayRole(t *testing.T) {
	id, other := "legacy", "other"
	for name, tc := range map[string]struct {
		bindings serviceTestBindings
		want     int
	}{
		"platform admin":         {serviceTestBindings{{Scope: "platform", RoleName: "platform:admin"}}, http.StatusForbidden},
		"viewer":                 {serviceTestBindings{{Scope: "gateway", RoleName: "gateway:viewer", GatewayID: &id}}, http.StatusForbidden},
		"no binding":             {serviceTestBindings{}, http.StatusNotFound},
		"owner of other gateway": {serviceTestBindings{{Scope: "gateway", RoleName: "gateway:owner", GatewayID: &other}}, http.StatusNotFound},
	} {
		h := gatewayHandler{enforceRBAC: true, bindingLookup: tc.bindings}
		ctx := context.WithValue(t.Context(), rbac.ContextUserIDKey, "user")
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/hypershell/v1/gateways/legacy/services/cutover", strings.NewReader(`{"version":"v","confirm":true}`))
		w := httptest.NewRecorder()
		h.services(w, mux.SetURLVars(req, map[string]string{"id": id}))
		if w.Code != tc.want {
			t.Fatalf("%s: %d, want %d", name, w.Code, tc.want)
		}
	}
}

// The review version binds the reviewed services and deployed configuration
// and ignores heartbeat-only data; the review names sandboxes that need a
// restart and the first unmet precondition.
// Verifies: OSG-SVXT-02.03, OSG-SVXT-02.08, OSG-SVXT-02.09
func TestCutoverReview(t *testing.T) {
	legacy, state, reason, on, now := serviceRoutingLegacy, exposureLegacyRouting, reasonCutoverAvailable, true, time.Now()
	rec := inventoryRecord{Routing: &legacy, State: &state, Reason: &reason, Enabled: &on, Seen: &now, Connected: &on, GatewayObservedGeneration: 3}
	items := []serviceItem{{ID: "a", Version: "1", LegacyURL: "https://gw.example/a", Expires: 1}}
	missing := []supervisor{{Sandbox: "b", Version: "x"}}
	review := rec.cutoverReview(reviewInputOf(items, missing))
	if !review.Allowed || review.Reason != reasonCutoverAvailable || review.AffectedServices != 1 || len(review.RestartRequired) != 1 || review.RestartRequired[0] != "b" || len(review.Version) != 32 {
		t.Fatalf("review = %+v", review)
	}
	items[0].Expires = 2
	if rec.cutoverReview(reviewInputOf(items, missing)).Version != review.Version {
		t.Fatal("lease expiry changed the review version")
	}
	for name, change := range map[string]func(r *inventoryRecord, i *[]serviceItem){
		"service added":         func(_ *inventoryRecord, i *[]serviceItem) { *i = append(*i, serviceItem{ID: "c", Version: "1"}) },
		"service version":       func(_ *inventoryRecord, i *[]serviceItem) { (*i)[0].Version = "2" },
		"observed generation":   func(r *inventoryRecord, _ *[]serviceItem) { r.GatewayObservedGeneration = 4 },
		"exposure acknowledged": func(r *inventoryRecord, _ *[]serviceItem) { r.ObservedGeneration = 1 },
	} {
		r, i := rec, append([]serviceItem(nil), items...)
		change(&r, &i)
		if r.cutoverReview(reviewInputOf(i, missing)).Version == review.Version {
			t.Fatalf("%s did not change the review version", name)
		}
	}
	stale := now.Add(-time.Minute)
	disabled, blockedReason := serviceRoutingDisabled, "application_ingress_not_configured"
	for want, r := range map[string]inventoryRecord{
		reasonRoutingNotLegacy: {Routing: &disabled},
		reasonInventoryStale:   {Routing: &legacy, State: &state, Reason: &reason, Seen: &stale, Connected: &on},
		blockedReason:          {Routing: &legacy, State: &state, Reason: &blockedReason, Seen: &now, Connected: &on},
	} {
		if got := r.cutoverReview(reviewInput{}); got.Allowed || got.Reason != want {
			t.Fatalf("want %s, got %+v", want, got)
		}
	}
	// A blocked or stalled cutover carries the controller's reason so the
	// console and CLI can show it with its recovery step (OSG-SVXT-05).
	for phase, wantReason := range map[string]string{cutoverBlocked: "application_gateway_not_found", cutoverSwitching: "image_digest_changed", cutoverRequested: "", cutoverCompleted: ""} {
		p, cr := phase, "image_digest_changed"
		if phase == cutoverBlocked {
			cr = "application_gateway_not_found"
		}
		r := rec
		r.CutoverPhase, r.CutoverReason = &p, &cr
		if got := r.cutoverReview(reviewInput{}); got.CutoverReason != wantReason || got.Phase != phase {
			t.Fatalf("phase %s: review %+v, want cutover_reason %q", phase, got, wantReason)
		}
	}
}

// reviewInputOf builds the review input the data store computes, with the
// same row format and digest as loadReviewInput.
func reviewInputOf(items []serviceItem, missing []supervisor) reviewInput {
	rows := []string{}
	for _, s := range items {
		rows = append(rows, "s"+reviewFieldSeparator+s.ID+reviewFieldSeparator+s.Version+reviewFieldSeparator+s.LegacyURL)
	}
	in := reviewInput{Affected: int64(len(items)), RestartTotal: int64(len(missing))}
	for _, s := range missing {
		rows = append(rows, "m"+reviewFieldSeparator+s.Sandbox+reviewFieldSeparator+s.Version)
		in.Restart = append(in.Restart, s.Sandbox)
	}
	in.Digest = digestReviewRows(rows)
	return in
}

// The review lists at most the first 100 sandboxes that need a restart and
// reports the full number only when the list is cut (STD-API-01).
// Verifies: OSG-SVXT-02.10, STD-API-01.02
func TestCutoverReviewBoundsRestartRequired(t *testing.T) {
	legacy := serviceRoutingLegacy
	rec := inventoryRecord{Routing: &legacy}
	names := make([]string, maxListedSupervisors)
	for i := range names {
		names[i] = fmt.Sprintf("box-%03d", i)
	}
	review := rec.cutoverReview(reviewInput{Restart: names, RestartTotal: 250})
	if len(review.RestartRequired) != maxListedSupervisors || review.RestartRequiredTotal != 250 {
		t.Fatalf("restart_required %d, total %d", len(review.RestartRequired), review.RestartRequiredTotal)
	}
	if got := rec.cutoverReview(reviewInput{Restart: names[:2], RestartTotal: 2}); got.RestartRequiredTotal != 0 {
		t.Fatalf("total set for a complete list: %d", got.RestartRequiredTotal)
	}
}

// reviewRowSeparator and reviewFieldSeparator join the rows of the SQL review
// digest (chr(30) and chr(31) in loadReviewInput); text cannot hold NUL.
const (
	reviewRowSeparator   = "\x1e"
	reviewFieldSeparator = "\x1f"
)

// digestReviewRows is the Go form of the SQL review digest in
// loadReviewInput: the hex SHA-256 of the rows in byte order, joined by
// reviewRowSeparator.
func digestReviewRows(rows []string) string {
	if len(rows) == 0 {
		return ""
	}
	sorted := append([]string(nil), rows...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, reviewRowSeparator)))
	return hex.EncodeToString(sum[:])
}
