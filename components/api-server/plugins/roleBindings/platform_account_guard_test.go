package roleBindings

import (
	"context"
	"net/http"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
)

type oneUserDao struct {
	users.UserDao
	username string
}

func (d oneUserDao) Get(context.Context, string) (*users.User, error) {
	return &users.User{Username: d.username}, nil
}

// A platform service account holds gateway roles only; a global role would
// let it act across the platform (PLAT-PSA-11).
func TestGuardPlatformServiceAccountTarget(t *testing.T) {
	userID, gatewayID := "user-1", "gateway-1"
	for _, test := range []struct {
		name     string
		username string
		binding  RoleBinding
		refused  bool
	}{
		{name: "global role for an account", username: "service-account-hs-psa-abc", binding: RoleBinding{Scope: ScopeGlobal, UserID: &userID}, refused: true},
		{name: "gateway role for an account", username: "service-account-hs-psa-abc", binding: RoleBinding{Scope: ScopeGateway, UserID: &userID, GatewayID: &gatewayID}},
		{name: "global role for a user", username: "alice", binding: RoleBinding{Scope: ScopeGlobal, UserID: &userID}},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &sqlRoleBindingService{userDao: oneUserDao{username: test.username}}
			problem := service.guardPlatformServiceAccountTarget(context.Background(), "fleet:reader", &test.binding)
			if refused := problem != nil; refused != test.refused {
				t.Fatalf("refused = %v, want %v (%v)", refused, test.refused, problem)
			}
			if problem != nil && problem.HttpCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", problem.HttpCode)
			}
		})
	}
}
