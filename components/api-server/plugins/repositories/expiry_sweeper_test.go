package repositories

import (
	"context"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// The sweeper starts before the framework opens the database. A pass that
// runs before then waits and retries soon; it does not stop the API server
// (PLAT-DATA-38, "Expiry").
func TestVerificationSweepWaitsForTheDatabase(t *testing.T) {
	logged := false
	for _, env := range []*environments.Env{nil, {}} {
		next, done := verificationSweep(context.Background(), env, &logged)
		if done || next != expiryFirstSweepDelay {
			t.Fatalf("verificationSweep() = %v, %t, want %v, false", next, done, expiryFirstSweepDelay)
		}
	}
	if logged {
		t.Fatal("the enforcement start was logged before the database was open")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, done := verificationSweep(ctx, nil, &logged); !done {
		t.Fatal("verificationSweep() continued after its context was done")
	}
}
