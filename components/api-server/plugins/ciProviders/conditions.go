package ciProviders

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// emptyConditions is the stored value of a CIProvider with no conditions.
const emptyConditions = "[]"

// Condition statuses (PLAT-DATA-24).
const (
	ConditionStatusTrue    = "True"
	ConditionStatusFalse   = "False"
	ConditionStatusUnknown = "Unknown"
)

// Condition is one status condition of a CIProvider (PLAT-DATA-24). The list
// holds at most one condition of each Type. Only the control plane writes
// conditions, for example BrokerOnlyExchange (PLAT-CITR-21).
type Condition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason"`
	Message            string    `json:"message"`
	LastTransitionTime time.Time `json:"last_transition_time"`
}

// decodeConditions parses the stored conditions column. An empty value is an
// empty list.
func decodeConditions(raw string) ([]Condition, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var conditions []Condition
	if err := json.Unmarshal([]byte(raw), &conditions); err != nil {
		return nil, fmt.Errorf("parse CIProvider conditions: %w", err)
	}
	return conditions, nil
}

// encodeConditions renders conditions for the conditions column.
func encodeConditions(conditions []Condition) (string, error) {
	if len(conditions) == 0 {
		return emptyConditions, nil
	}
	raw, err := json.Marshal(conditions)
	if err != nil {
		return "", fmt.Errorf("marshal CIProvider conditions: %w", err)
	}
	return string(raw), nil
}

// validateCondition checks one written condition: a type and one of the three
// statuses are required.
func validateCondition(c Condition) error {
	if strings.TrimSpace(c.Type) == "" {
		return fmt.Errorf("condition type is required")
	}
	switch c.Status {
	case ConditionStatusTrue, ConditionStatusFalse, ConditionStatusUnknown:
	default:
		return fmt.Errorf("condition %q has status %q; want %s, %s, or %s",
			c.Type, c.Status, ConditionStatusTrue, ConditionStatusFalse, ConditionStatusUnknown)
	}
	return nil
}

// upsertConditions merges updates into existing by type and returns the new
// list. A condition of a new type is appended. A condition of an existing type
// replaces status, reason, and message; last_transition_time is set to now only
// when the type is new or its status changes, and is kept otherwise. Conditions
// that updates does not name are kept unchanged. When updates holds the same
// type more than once, the last one wins.
func upsertConditions(existing, updates []Condition, now time.Time) ([]Condition, error) {
	out := make([]Condition, len(existing))
	copy(out, existing)
	for _, u := range updates {
		if err := validateCondition(u); err != nil {
			return nil, err
		}
		found := false
		for i := range out {
			if out[i].Type != u.Type {
				continue
			}
			found = true
			if out[i].Status != u.Status || out[i].LastTransitionTime.IsZero() {
				out[i].LastTransitionTime = now
			}
			out[i].Status = u.Status
			out[i].Reason = u.Reason
			out[i].Message = u.Message
			break
		}
		if !found {
			out = append(out, Condition{
				Type:               u.Type,
				Status:             u.Status,
				Reason:             u.Reason,
				Message:            u.Message,
				LastTransitionTime: now,
			})
		}
	}
	return out, nil
}
