package rbac

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/authz"
)

// PlatformServiceAccountUsernamePrefix starts the Keycloak user name of every
// PlatformServiceAccount: service-account-hs-psa-{id}.
const PlatformServiceAccountUsernamePrefix = "service-account-hs-psa-"

// PlatformAccountGate reports whether the PlatformServiceAccount whose account
// user is userID may act now. A disabled, deleting or deleted account may not.
type PlatformAccountGate func(ctx context.Context, userID string) (active bool, err error)

var platformAccountGate PlatformAccountGate

// RegisterPlatformAccountGate sets the gate. The platformServiceAccounts plugin
// registers it.
func RegisterPlatformAccountGate(gate PlatformAccountGate) {
	platformAccountGate = gate
}

// IsPlatformServiceAccountUsername reports whether username belongs to a
// PlatformServiceAccount.
func IsPlatformServiceAccountUsername(username string) bool {
	return strings.HasPrefix(strings.ToLower(username), PlatformServiceAccountUsernamePrefix)
}

// platformAccountStopped reports whether the caller is a PlatformServiceAccount
// that may not act. An access token stays valid for its lifetime after the
// account is disabled or deleted, because the token is verified offline. This
// check closes that window (PLAT-PSA-12, PLAT-PSA-13). It fails closed.
func platformAccountStopped(ctx context.Context, req authz.Request) bool {
	username := req.Subject.Username
	if username == "" && req.HTTP != nil {
		if payload, err := auth.GetAuthPayload(req.HTTP); err == nil && payload != nil {
			username = payload.Username
		}
	}
	if !IsPlatformServiceAccountUsername(username) {
		return false
	}
	userID := GetUserIDFromContext(ctx)
	if userID == "" || platformAccountGate == nil {
		return true
	}
	active, err := platformAccountGate(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "platform service-account state lookup failed, denying the request", "error", err)
		return true
	}
	return !active
}

// PlatformAccountIdentity is what other plugins may know about a
// PlatformServiceAccount: its account user and its OIDC subject.
type PlatformAccountIdentity struct {
	AccountID string
	UserID    string
	Subject   string
	// Active is false while the account is disabled, deleting, or not ready.
	Active bool
}

// PlatformAccountDirectory resolves PlatformServiceAccounts for plugins that
// must not import the platformServiceAccounts plugin (gateway access,
// PLAT-PSA-09). A deleted account is not found.
type PlatformAccountDirectory interface {
	ByAccountID(ctx context.Context, accountID string) (PlatformAccountIdentity, bool, error)
	ByUserID(ctx context.Context, userID string) (PlatformAccountIdentity, bool, error)
}

var platformAccountDirectory PlatformAccountDirectory

// RegisterPlatformAccountDirectory sets the directory. The
// platformServiceAccounts plugin registers it.
func RegisterPlatformAccountDirectory(directory PlatformAccountDirectory) {
	platformAccountDirectory = directory
}

// PlatformAccounts returns the registered directory, or nil.
func PlatformAccounts() PlatformAccountDirectory { return platformAccountDirectory }

// CallerIsPlatformServiceAccount reports whether the verified caller of the
// REST request is a PlatformServiceAccount.
func CallerIsPlatformServiceAccount(r *http.Request) bool {
	payload, err := auth.GetAuthPayload(r)
	return err == nil && payload != nil && IsPlatformServiceAccountUsername(payload.Username)
}
