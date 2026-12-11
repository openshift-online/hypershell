package platformServiceAccounts

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// ConditionIdentityReady is the only condition type the control plane
// writes. It is True when the Keycloak client and the Kubernetes
// ServiceAccount of an imported account match its record (PLAT-PSA-29).
const ConditionIdentityReady = "IdentityReady"

// Condition status values (PLAT-PSA-29).
const (
	ConditionTrue    = "True"
	ConditionFalse   = "False"
	ConditionUnknown = "Unknown"
)

// Condition is one entry of an account's conditions list. It carries no
// secret and no token.
type Condition struct {
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Reason             string    `json:"reason"`
	Message            string    `json:"message"`
	LastTransitionTime time.Time `json:"last_transition_time"`
	ObservedGeneration int64     `json:"observed_generation"`
}

// Conditions is the jsonb conditions column. It holds at most one condition
// of each type, and nil is stored as an empty list.
type Conditions []Condition

// Value stores the list as a JSON array, never as null.
func (c Conditions) Value() (driver.Value, error) {
	if c == nil {
		return "[]", nil
	}
	data, err := json.Marshal([]Condition(c))
	if err != nil {
		return nil, fmt.Errorf("encode platform service account conditions: %w", err)
	}
	return string(data), nil
}

// Scan reads the jsonb column.
func (c *Conditions) Scan(value any) error {
	var data []byte
	switch v := value.(type) {
	case nil:
		*c = Conditions{}
		return nil
	case []byte:
		data = v
	case string:
		data = []byte(v)
	default:
		return fmt.Errorf("decode platform service account conditions: unsupported type %T", value)
	}
	var out []Condition
	if err := json.Unmarshal(data, &out); err != nil {
		return fmt.Errorf("decode platform service account conditions: %w", err)
	}
	if out == nil {
		out = []Condition{}
	}
	*c = out
	return nil
}

// Find returns the condition of this type, or nil.
func (c Conditions) Find(conditionType string) *Condition {
	for i := range c {
		if c[i].Type == conditionType {
			return &c[i]
		}
	}
	return nil
}

// validConditionStatus reports whether status is True, False, or Unknown.
func validConditionStatus(status string) bool {
	switch status {
	case ConditionTrue, ConditionFalse, ConditionUnknown:
		return true
	}
	return false
}

// observedGenerationProblem checks a reported observed_generation against the
// stored IdentityReady condition and the account generation (STD-RCON-06).
// It returns an empty string when the value is in range.
func observedGenerationProblem(conditions Conditions, generation, observed int64) string {
	if observed > generation {
		return fmt.Sprintf("observed_generation %d is higher than the account generation %d", observed, generation)
	}
	if current := conditions.Find(ConditionIdentityReady); current != nil && observed < current.ObservedGeneration {
		return fmt.Sprintf("observed_generation %d is lower than the stored observed_generation %d", observed, current.ObservedGeneration)
	}
	return ""
}

func conditionEqual(a, b Condition) bool {
	return a.Type == b.Type && a.Status == b.Status && a.Reason == b.Reason && a.Message == b.Message &&
		a.ObservedGeneration == b.ObservedGeneration && a.LastTransitionTime.Equal(b.LastTransitionTime)
}

// mergeCondition upserts in by type and returns the new list and whether it
// differs from the stored one. last_transition_time is now when the status
// changes or the condition is new, and the stored time otherwise. The input
// list is not modified.
func mergeCondition(stored Conditions, in Condition, now time.Time) (Conditions, bool) {
	out := make(Conditions, 0, len(stored)+1)
	found := false
	changed := false
	for _, existing := range stored {
		if existing.Type != in.Type {
			out = append(out, existing)
			continue
		}
		if found {
			// At most one condition of each type: drop a duplicate.
			changed = true
			continue
		}
		found = true
		next := in
		if existing.Status == in.Status {
			next.LastTransitionTime = existing.LastTransitionTime
		} else {
			next.LastTransitionTime = now
		}
		if !conditionEqual(next, existing) {
			changed = true
		}
		out = append(out, next)
	}
	if !found {
		next := in
		next.LastTransitionTime = now
		out = append(out, next)
		changed = true
	}
	return out, changed
}
