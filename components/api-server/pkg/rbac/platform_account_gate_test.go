package rbac

import (
	"context"
	"errors"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
)

func TestPlatformAccountStopped(t *testing.T) {
	const account = "service-account-hs-psa-3mw4on7147dzzx4p66uvcxgxbg3"
	withUser := context.WithValue(context.Background(), ContextUserIDKey, "user-1")
	tests := []struct {
		name     string
		ctx      context.Context
		username string
		gate     PlatformAccountGate
		want     bool
	}{
		{name: "a human user is never looked up", ctx: withUser, username: "alice", gate: nil, want: false},
		{name: "a gateway service account is never looked up", ctx: withUser, username: "service-account-hs-sa-1", gate: nil, want: false},
		{name: "an active account passes", ctx: withUser, username: account, gate: func(context.Context, string) (bool, error) { return true, nil }, want: false},
		{name: "upper case in the user name is still an account", ctx: withUser, username: "Service-Account-HS-PSA-1", gate: func(context.Context, string) (bool, error) { return false, nil }, want: true},
		{name: "a disabled or deleted account is stopped", ctx: withUser, username: account, gate: func(context.Context, string) (bool, error) { return false, nil }, want: true},
		{name: "a lookup failure stops the account", ctx: withUser, username: account, gate: func(context.Context, string) (bool, error) { return false, errors.New("database down") }, want: true},
		{name: "no gate stops the account", ctx: withUser, username: account, gate: nil, want: true},
		{name: "no local user stops the account", ctx: context.Background(), username: account, gate: func(context.Context, string) (bool, error) { return true, nil }, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := platformAccountGate
			RegisterPlatformAccountGate(test.gate)
			t.Cleanup(func() { RegisterPlatformAccountGate(previous) })
			got := platformAccountStopped(test.ctx, authz.Request{Subject: authz.Subject{Username: test.username}})
			if got != test.want {
				t.Errorf("platformAccountStopped() = %v, want %v", got, test.want)
			}
		})
	}
}

// Verifies: PLAT-PSA-12.03
func TestAuthorizeDeniesStoppedPlatformAccount(t *testing.T) {
	previous := platformAccountGate
	RegisterPlatformAccountGate(func(context.Context, string) (bool, error) { return false, nil })
	t.Cleanup(func() { RegisterPlatformAccountGate(previous) })
	authorizer := NewAuthorizer(Dependencies{}, AuthzConfig{EnforceRBAC: true})
	ctx := context.WithValue(context.Background(), ContextUserIDKey, "user-1")
	for _, request := range []authz.Request{
		{Subject: authz.Subject{Username: "service-account-hs-psa-1"}, GRPCMethod: "/hypershell.v1.GatewayService/CreateGateway"},
		{Subject: authz.Subject{Username: "service-account-hs-psa-1"}},
	} {
		decision, err := authorizer.Authorize(ctx, request)
		if err != nil || decision.Allowed {
			t.Errorf("Authorize() = %+v, %v, want a deny", decision, err)
		}
	}
}
