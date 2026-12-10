package platformServiceAccounts

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func identityReady(statusValue string, observed int64) Condition {
	return Condition{Type: ConditionIdentityReady, Status: statusValue, Reason: "Reconciled", Message: "ok", ObservedGeneration: observed}
}

func withReason(c Condition, reason string) Condition {
	c.Reason = reason
	return c
}

func withMessage(c Condition, message string) Condition {
	c.Message = message
	return c
}

// A new condition and a status change take the new transition time; an
// unchanged status keeps the stored one; an equal condition is no change.
// Verifies: PLAT-PSA-29
func TestMergeCondition(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)

	merged, changed := mergeCondition(nil, identityReady(ConditionTrue, 1), t0)
	if !changed || len(merged) != 1 || !merged[0].LastTransitionTime.Equal(t0) {
		t.Fatalf("new condition = %#v, changed %v", merged, changed)
	}

	same, changed := mergeCondition(merged, identityReady(ConditionTrue, 1), t1)
	if changed || !same[0].LastTransitionTime.Equal(t0) {
		t.Fatalf("equal condition = %#v, changed %v", same, changed)
	}

	newer, changed := mergeCondition(merged, identityReady(ConditionTrue, 2), t1)
	if !changed || newer[0].ObservedGeneration != 2 || !newer[0].LastTransitionTime.Equal(t0) {
		t.Fatalf("same status, newer generation = %#v, changed %v", newer, changed)
	}

	flipped, changed := mergeCondition(merged, identityReady(ConditionFalse, 1), t1)
	if !changed || flipped[0].Status != ConditionFalse || !flipped[0].LastTransitionTime.Equal(t1) {
		t.Fatalf("status change = %#v, changed %v", flipped, changed)
	}
	if merged[0].Status != ConditionTrue {
		t.Fatalf("mergeCondition modified its input: %#v", merged)
	}

	other := Conditions{{Type: "Other", Status: ConditionTrue, LastTransitionTime: t0}}
	both, changed := mergeCondition(other, identityReady(ConditionUnknown, 0), t1)
	if !changed || len(both) != 2 || both.Find("Other") == nil || both.Find(ConditionIdentityReady) == nil {
		t.Fatalf("upsert next to another type = %#v, changed %v", both, changed)
	}
}

// Verifies: PLAT-PSA-29
func TestObservedGenerationProblem(t *testing.T) {
	stored := Conditions{identityReady(ConditionTrue, 3)}
	cases := []struct {
		name       string
		conditions Conditions
		generation int64
		observed   int64
		wantProb   bool
	}{
		{"equal to generation", stored, 4, 4, false},
		{"equal to stored", stored, 4, 3, false},
		{"below stored", stored, 4, 2, true},
		{"above generation", stored, 4, 5, true},
		{"no stored condition", nil, 1, 0, false},
		{"no stored condition, above generation", nil, 1, 2, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := observedGenerationProblem(tc.conditions, tc.generation, tc.observed)
			if (got != "") != tc.wantProb {
				t.Fatalf("observedGenerationProblem = %q, want problem %v", got, tc.wantProb)
			}
		})
	}
}

// Verifies: PLAT-PSA-29
func TestValidateReport(t *testing.T) {
	empty := ""
	uuid := "4b0a6f1c-7d2a-4c1e-9b8a-2f4d5e6a7b8c"
	notUUID := "attacker-chosen-subject"
	cases := []struct {
		name   string
		report IdentityReport
		want   codes.Code
	}{
		{"valid", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, 1), KeycloakClientUUID: &uuid}, codes.OK},
		{"missing id", IdentityReport{Condition: identityReady(ConditionTrue, 1)}, codes.InvalidArgument},
		{"wrong type", IdentityReport{ID: "psa-1", Condition: Condition{Type: "Ready", Status: ConditionTrue}}, codes.InvalidArgument},
		{"bad status", IdentityReport{ID: "psa-1", Condition: identityReady("Maybe", 1)}, codes.InvalidArgument},
		{"negative generation", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, -1)}, codes.InvalidArgument},
		{"empty uuid", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, 1), KeycloakClientUUID: &empty}, codes.InvalidArgument},
		{"empty subject", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, 1), Subject: &empty}, codes.InvalidArgument},
		{"valid subject", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, 1), KeycloakClientUUID: &uuid, Subject: &uuid}, codes.OK},
		{"uuid not a UUID", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, 1), KeycloakClientUUID: &notUUID}, codes.InvalidArgument},
		{"subject not a UUID", IdentityReport{ID: "psa-1", Condition: identityReady(ConditionTrue, 1), Subject: &notUUID}, codes.InvalidArgument},
		{"missing reason", IdentityReport{ID: "psa-1", Condition: withReason(identityReady(ConditionTrue, 1), "")}, codes.InvalidArgument},
		{"blank reason", IdentityReport{ID: "psa-1", Condition: withReason(identityReady(ConditionTrue, 1), "  ")}, codes.InvalidArgument},
		{"reason at the limit", IdentityReport{ID: "psa-1", Condition: withReason(identityReady(ConditionTrue, 1), strings.Repeat("R", maxReportReasonLength))}, codes.OK},
		{"reason over the limit", IdentityReport{ID: "psa-1", Condition: withReason(identityReady(ConditionTrue, 1), strings.Repeat("R", maxReportReasonLength+1))}, codes.InvalidArgument},
		{"message at the limit", IdentityReport{ID: "psa-1", Condition: withMessage(identityReady(ConditionTrue, 1), strings.Repeat("m", maxReportMessageLength))}, codes.OK},
		{"message over the limit", IdentityReport{ID: "psa-1", Condition: withMessage(identityReady(ConditionTrue, 1), strings.Repeat("m", maxReportMessageLength+1))}, codes.InvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := status.Code(validateReport(tc.report)); got != tc.want {
				t.Fatalf("validateReport = %s, want %s", got, tc.want)
			}
		})
	}
}

// Verifies: PLAT-PSA-29
func TestIdentityChanges(t *testing.T) {
	account := &PlatformServiceAccount{KeycloakClientUUID: "uuid-1", Subject: "sub-1"}
	same, other := "uuid-1", "uuid-2"
	sameSubject, otherSubject := "sub-1", "sub-2"
	if changes := identityChanges(account, IdentityReport{KeycloakClientUUID: &same, Subject: &sameSubject}, nil, false); changes != nil {
		t.Fatalf("equal report changes = %v, want nil", changes)
	}
	changes := identityChanges(account, IdentityReport{KeycloakClientUUID: &other, Subject: &otherSubject}, nil, false)
	if changes["keycloak_client_uuid"] != "uuid-2" || changes["subject"] != "sub-2" || len(changes) != 2 {
		t.Fatalf("recreate changes = %v", changes)
	}
	merged := Conditions{identityReady(ConditionTrue, 1)}
	changes = identityChanges(account, IdentityReport{}, merged, true)
	if _, ok := changes["conditions"]; !ok || len(changes) != 1 {
		t.Fatalf("condition changes = %v", changes)
	}
	for _, column := range []string{"generation", "status", "disabled_at", "updated_at"} {
		if _, ok := changes[column]; ok {
			t.Fatalf("a report writes %s", column)
		}
	}
}

// Verifies: PLAT-PSA-29
func TestConditionsValueAndScan(t *testing.T) {
	value, err := Conditions(nil).Value()
	if err != nil || value != "[]" {
		t.Fatalf("nil Value = %v, %v", value, err)
	}
	stored := Conditions{identityReady(ConditionTrue, 2)}
	value, err = stored.Value()
	if err != nil {
		t.Fatalf("Value: %v", err)
	}
	var fromString, fromBytes, fromNil Conditions
	if err := fromString.Scan(value); err != nil || len(fromString) != 1 || fromString[0].ObservedGeneration != 2 {
		t.Fatalf("Scan(string) = %#v, %v", fromString, err)
	}
	if err := fromBytes.Scan([]byte(`[{"type":"IdentityReady","status":"False"}]`)); err != nil || fromBytes[0].Status != ConditionFalse {
		t.Fatalf("Scan([]byte) = %#v, %v", fromBytes, err)
	}
	if err := fromNil.Scan(nil); err != nil || len(fromNil) != 0 {
		t.Fatalf("Scan(nil) = %#v, %v", fromNil, err)
	}
}

// A REST-created account presents an empty conditions array, never null.
// Verifies: PLAT-PSA-29
func TestPresentItemConditionsIsAnEmptyArray(t *testing.T) {
	body, err := json.Marshal(presentItem(&PlatformServiceAccount{}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if string(decoded["conditions"]) != "[]" {
		t.Fatalf("conditions = %s, want []", decoded["conditions"])
	}
	proto := ImportedAccountToProto(&PlatformServiceAccount{Conditions: Conditions{identityReady(ConditionTrue, 1)}})
	if len(proto.Conditions) != 1 || proto.Conditions[0].Type != ConditionIdentityReady {
		t.Fatalf("proto conditions = %v", proto.Conditions)
	}
}

// A disable and an enable each increment generation once; a repeated
// disable, which leaves disabled_at unchanged, does not.
// Verifies: PLAT-PSA-29
func TestSetEnabledIncrementsGenerationOnlyWhenDisabledAtChanges(t *testing.T) {
	f := newFixture()
	account := f.create(t, "dana", "fleet-bot").Account
	start := account.Generation

	disabled, _, problem := f.service.SetEnabled(context.Background(), "dana", account.ID, false)
	if problem != nil || disabled.Generation != start+1 {
		t.Fatalf("disable generation = %d, want %d (problem %v)", disabled.Generation, start+1, problem)
	}
	again, _, problem := f.service.SetEnabled(context.Background(), "dana", account.ID, false)
	if problem != nil || again.Generation != start+1 {
		t.Fatalf("repeated disable generation = %d, want %d (problem %v)", again.Generation, start+1, problem)
	}
	enabled, _, problem := f.service.SetEnabled(context.Background(), "dana", account.ID, true)
	if problem != nil || enabled.Generation != start+2 {
		t.Fatalf("enable generation = %d, want %d (problem %v)", enabled.Generation, start+2, problem)
	}
}
