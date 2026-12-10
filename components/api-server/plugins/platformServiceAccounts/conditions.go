package platformServiceAccounts

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// ConditionIdentityReady is the condition that the control plane writes for
// an imported account: True only when the account ServiceAccount exists and
// the account's service-account client trusts it (PLAT-PSA-25).
const ConditionIdentityReady = "IdentityReady"

// Condition is one status condition of an account.
type Condition struct {
	Type               string     `json:"type"`
	Status             string     `json:"status"`
	Reason             string     `json:"reason,omitempty"`
	Message            string     `json:"message,omitempty"`
	ObservedGeneration int64      `json:"observed_generation,omitempty"`
	LastTransitionTime *time.Time `json:"last_transition_time,omitempty"`
}

// Conditions is stored as a jsonb array.
type Conditions []Condition

// Value stores the conditions as jsonb. Nil stores as an empty array.
func (c Conditions) Value() (driver.Value, error) {
	if c == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]Condition(c))
	if err != nil {
		return nil, fmt.Errorf("encoding conditions: %w", err)
	}
	return string(b), nil
}

// Scan reads the conditions from jsonb. NULL reads as none.
func (c *Conditions) Scan(src any) error {
	*c = nil
	var b []byte
	switch v := src.(type) {
	case nil:
		return nil
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return fmt.Errorf("conditions: unsupported type %T", src)
	}
	if len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, (*[]Condition)(c))
}

// Get returns the condition of type t.
func (c Conditions) Get(t string) (Condition, bool) {
	for _, cond := range c {
		if cond.Type == t {
			return cond, true
		}
	}
	return Condition{}, false
}

// IdentityReady reports whether the account's IdentityReady condition is True.
func (a *PlatformServiceAccount) IdentityReady() bool {
	cond, ok := a.Conditions.Get(ConditionIdentityReady)
	return ok && cond.Status == "True"
}
