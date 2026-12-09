package restorehold

import (
	"context"
	"errors"
	"testing"
)

// Verifies: CTRL-CORE-23.02
// After a restart the durable restore records hold the gateway before any
// in-process hold exists.
func TestHeldLoadsDurableHoldsOnFirstUse(t *testing.T) {
	calls := 0
	r := New(func(context.Context) (map[string]string, error) {
		calls++
		return map[string]string{"gw-1": "restore-1"}, nil
	})
	restoreID, held, err := r.Held(t.Context(), "gw-1")
	if err != nil || !held || restoreID != "restore-1" {
		t.Fatalf("Held = %q %v %v, want restore-1 held", restoreID, held, err)
	}
	if _, held, _ := r.Held(t.Context(), "gw-2"); held {
		t.Fatal("gw-2 must not be held")
	}
	if calls != 1 {
		t.Fatalf("loader called %d times, want 1", calls)
	}
}

func TestLoadFailureIsReturnedAndRetried(t *testing.T) {
	fail := true
	r := New(func(context.Context) (map[string]string, error) {
		if fail {
			return nil, errors.New("api unavailable")
		}
		return map[string]string{"gw-1": "restore-1"}, nil
	})
	if _, _, err := r.Held(t.Context(), "gw-1"); err == nil {
		t.Fatal("a load failure must be returned so provisioning is retried")
	}
	fail = false
	if _, held, err := r.Held(t.Context(), "gw-1"); err != nil || !held {
		t.Fatalf("Held after recovery = %v %v", held, err)
	}
}

func TestInProcessChangesWinOverLoadedState(t *testing.T) {
	r := New(func(context.Context) (map[string]string, error) {
		return map[string]string{"gw-1": "restore-1", "gw-2": "restore-2"}, nil
	})
	r.Release("gw-1", "restore-1")
	r.Hold("gw-3", "restore-3")
	if _, held, _ := r.Held(t.Context(), "gw-1"); held {
		t.Fatal("a hold released in process must stay released")
	}
	if _, held, _ := r.Held(t.Context(), "gw-2"); !held {
		t.Fatal("gw-2 must be held from the durable state")
	}
	if _, held, _ := r.Held(t.Context(), "gw-3"); !held {
		t.Fatal("gw-3 must be held")
	}
}

func TestReleaseKeepsAnotherRestoresHold(t *testing.T) {
	r := New(nil)
	r.Hold("gw-1", "restore-2")
	r.Release("gw-1", "restore-1")
	if id, held, _ := r.Held(t.Context(), "gw-1"); !held || id != "restore-2" {
		t.Fatal("another restore's hold must be kept")
	}
}

func TestNilRegistryHoldsNothing(t *testing.T) {
	var r *Registry
	if _, held, err := r.Held(t.Context(), "gw-1"); held || err != nil {
		t.Fatal("nil registry must hold nothing")
	}
}
