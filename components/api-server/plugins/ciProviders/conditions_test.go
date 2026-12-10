package ciProviders

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// Conditions are upserted by type; last_transition_time moves only when the
// status changes, and conditions of other types are kept.
// Verifies: PLAT-DATA-24, PLAT-CITR-21
func TestUpsertConditions(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	existing := []Condition{
		{Type: "BrokerOnlyExchange", Status: "False", Reason: "PublicRequester", Message: "public", LastTransitionTime: t0},
		{Type: "Other", Status: "True", Reason: "Fine", Message: "ok", LastTransitionTime: t0},
	}

	t.Run("same status keeps the transition time", func(t *testing.T) {
		got, err := upsertConditions(existing, []Condition{{Type: "BrokerOnlyExchange", Status: "False", Reason: "ExtraRequester", Message: "names hypershell-e2e"}}, t1)
		if err != nil {
			t.Fatalf("upsertConditions: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("len = %d, want 2", len(got))
		}
		if got[0].Reason != "ExtraRequester" || got[0].Message != "names hypershell-e2e" {
			t.Errorf("condition not updated: %+v", got[0])
		}
		if !got[0].LastTransitionTime.Equal(t0) {
			t.Errorf("last_transition_time = %v, want %v", got[0].LastTransitionTime, t0)
		}
		if got[1] != existing[1] {
			t.Errorf("other condition changed: %+v", got[1])
		}
		if existing[0].Reason != "PublicRequester" {
			t.Errorf("input slice mutated: %+v", existing[0])
		}
	})

	t.Run("status change sets the transition time", func(t *testing.T) {
		got, err := upsertConditions(existing, []Condition{{Type: "BrokerOnlyExchange", Status: "True", Reason: "Restricted", Message: "only ci-federation"}}, t1)
		if err != nil {
			t.Fatalf("upsertConditions: %v", err)
		}
		if got[0].Status != "True" || !got[0].LastTransitionTime.Equal(t1) {
			t.Errorf("condition = %+v, want True at %v", got[0], t1)
		}
	})

	t.Run("new type is appended", func(t *testing.T) {
		got, err := upsertConditions(nil, []Condition{{Type: "BrokerOnlyExchange", Status: "Unknown", Reason: "CheckFailed", Message: "x"}}, t1)
		if err != nil {
			t.Fatalf("upsertConditions: %v", err)
		}
		if len(got) != 1 || got[0].Type != "BrokerOnlyExchange" || !got[0].LastTransitionTime.Equal(t1) {
			t.Errorf("got %+v", got)
		}
	})

	t.Run("invalid status is rejected", func(t *testing.T) {
		if _, err := upsertConditions(nil, []Condition{{Type: "BrokerOnlyExchange", Status: "Maybe"}}, t1); err == nil {
			t.Fatal("want an error for status Maybe")
		}
		if _, err := upsertConditions(nil, []Condition{{Status: "True"}}, t1); err == nil {
			t.Fatal("want an error for an empty type")
		}
	})
}

func TestConditionsRoundTrip(t *testing.T) {
	encoded, err := encodeConditions(nil)
	if err != nil || encoded != "[]" {
		t.Fatalf("encodeConditions(nil) = %q, %v", encoded, err)
	}
	decoded, err := decodeConditions("")
	if err != nil || len(decoded) != 0 {
		t.Fatalf("decodeConditions(\"\") = %v, %v", decoded, err)
	}
	if _, err := decodeConditions("{not json"); err == nil {
		t.Fatal("want a parse error")
	}
}

// memoryService answers Get and Replace from one stored provider.
type memoryService struct {
	CIProviderService
	item *CIProvider
}

func (s *memoryService) Get(context.Context, string) (*CIProvider, *errors.ServiceError) {
	c := *s.item
	return &c, nil
}

func (s *memoryService) Replace(_ context.Context, p *CIProvider) (*CIProvider, *errors.ServiceError) {
	c := *p
	s.item = &c
	return p, nil
}

// UpdateCIProvider upserts conditions and returns them; it leaves conditions
// untouched when the request carries none.
// Verifies: PLAT-DATA-24
func TestUpdateCIProviderUpsertsConditions(t *testing.T) {
	alias := "github-actions"
	svc := &memoryService{item: &CIProvider{Forge: "github", Issuer: "https://token.actions.githubusercontent.com", StatusIdpAlias: &alias, Conditions: "[]"}}
	svc.item.ID = "prov-1"
	h := &ciProviderGRPCHandler{service: svc}

	resp, err := h.UpdateCIProvider(t.Context(), &pb.UpdateCIProviderRequest{
		Id: "prov-1",
		Conditions: []*pb.CIProviderCondition{
			{Type: "BrokerOnlyExchange", Status: "False", Reason: "PublicRequester", Message: "Federation client \"ci-federation\" is public."},
		},
	})
	if err != nil {
		t.Fatalf("UpdateCIProvider: %v", err)
	}
	conds := resp.GetCiProvider().GetConditions()
	if len(conds) != 1 || conds[0].GetReason() != "PublicRequester" || conds[0].GetLastTransitionTime() == nil {
		t.Fatalf("conditions = %v", conds)
	}

	// A status-only write without conditions keeps them.
	resp, err = h.UpdateCIProvider(t.Context(), &pb.UpdateCIProviderRequest{Id: "prov-1", StatusIdpAlias: &alias})
	if err != nil {
		t.Fatalf("UpdateCIProvider: %v", err)
	}
	if len(resp.GetCiProvider().GetConditions()) != 1 {
		t.Fatalf("conditions dropped: %v", resp.GetCiProvider().GetConditions())
	}

	// An invalid status is InvalidArgument.
	_, err = h.UpdateCIProvider(t.Context(), &pb.UpdateCIProviderRequest{
		Id:         "prov-1",
		Conditions: []*pb.CIProviderCondition{{Type: "BrokerOnlyExchange", Status: "maybe"}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", status.Code(err))
	}

	presented, svcErr := PresentCIProvider(svc.item)
	if svcErr != nil {
		t.Fatalf("PresentCIProvider: %v", svcErr)
	}
	if presented.Status == nil || len(presented.Status.Conditions) != 1 || presented.Status.Conditions[0].Type != "BrokerOnlyExchange" {
		t.Fatalf("REST status.conditions = %+v", presented.Status)
	}
}

// Written conditions have a count and length limit, and a merge that changes
// nothing reports no change.
// Verifies: PLAT-CITR-21
func TestConditionLimitsAndNoChangeMerge(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	long := strings.Repeat("x", maxConditionMessageLength+1)
	if _, err := upsertConditions(nil, []Condition{{Type: "BrokerOnlyExchange", Status: ConditionStatusFalse, Message: long}}, now); err == nil {
		t.Error("a message over the limit was accepted")
	}
	var many []Condition
	for i := 0; i <= maxConditions; i++ {
		many = append(many, Condition{Type: fmt.Sprintf("Type%d", i), Status: ConditionStatusTrue})
	}
	if _, err := upsertConditions(nil, many, now); err == nil {
		t.Error("more condition types than the limit were accepted")
	}
	update := []Condition{{Type: "BrokerOnlyExchange", Status: ConditionStatusTrue, Reason: "BrokerOnly", Message: "only the broker"}}
	stored, changed, err := mergeConditionsColumn("[]", update, now)
	if err != nil || !changed {
		t.Fatalf("first merge: changed=%t err=%v", changed, err)
	}
	// Postgres returns jsonb with other spacing; the comparison is by value.
	spaced := strings.ReplaceAll(stored, `":`, `": `)
	if _, changed, err := mergeConditionsColumn(spaced, update, now.Add(time.Minute)); err != nil || changed {
		t.Fatalf("repeated merge: changed=%t err=%v; want no change", changed, err)
	}
}
