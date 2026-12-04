package serviceAccounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
)

// Gateway restore support (gateway-backup-restore.spec.md GTW-BKP-11, GTW-BKP-12;
// openshell-gateway-service-accounts.spec.md, restore exception). A restore
// undeletes each backed-up OpenShellGatewayServiceAccount row under its original
// ID in status restoring (the gateways plugin does that in the reactivation
// transaction). The methods here then recreate each row's Keycloak client with
// its backed-up client ID and secret, move the account's workspace grants from
// its old subject to the one Keycloak assigned, and set its final status. The
// reconciler, drift reconciliation, and orphan-client cleanup skip a restoring
// row until then.

// restoreFailedReason is the last_error of an account whose restore failed; the
// standard reconciler reclaims its client like any error account.
const restoreFailedReason = "restore_failed"

// RestoredClient is the outcome of recreating one restored account's client.
// Status is restoring when the client was created and the grant move is still
// to come, expired when the account's expires_at had passed (its client is
// created disabled), or error when the provisioner refused the client.
type RestoredClient struct {
	ID         string
	OldSubject string
	NewSubject string
	Status     string
}

// RestoreOutcome is the controller's result for one restored account after the
// grant move (GTW-BKP-12): its subjects and its final status (ready, expired, or
// error).
type RestoreOutcome struct {
	ID         string
	OldSubject string
	NewSubject string
	Status     string
}

// RestoreClients recreates the Keycloak client of every restored account of
// gatewayID through the service-account provisioner, with the client ID and
// client secret from the backup's service-accounts item, and records the new
// client UUID and subject (GTW-BKP-11 step 5). It is idempotent: an account
// whose client was already recreated is reported again without a second call.
// A provisioner failure for one account is reported as status error for that
// account and leaves it restoring, so the controller can retry; every other
// account still proceeds. The client secrets are passed to the provisioner only.
func (s *service) RestoreClients(ctx context.Context, gatewayID string, items []backupcontract.ServiceAccountItem) ([]RestoredClient, *APIError) {
	if s.provisioner == nil || !s.provisioner.Configured() {
		return nil, &APIError{Status: http.StatusServiceUnavailable, Code: "keycloak_unavailable", Message: "Service-account provisioning is unavailable"}
	}
	unlock, err := s.acquireGatewayLock(ctx, gatewayID)
	if err != nil {
		return nil, internalProblem()
	}
	defer unlock()

	gateway, oidc, problem := s.gateway(ctx, gatewayID, true)
	if problem != nil {
		return nil, problem
	}
	// Every account the reactivation left restoring must be in the request:
	// a partial request would leave the rest restoring with no client.
	restoring, err := s.dao.ListRestoring(ctx, gatewayID)
	if err != nil {
		return nil, internalProblem()
	}
	named := make(map[string]bool, len(items))
	for i := range items {
		named[items[i].ID] = true
	}
	var missing []string
	for _, id := range restoring {
		if !named[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return nil, validationProblem(fmt.Sprintf("the request is missing restoring service accounts %s", strings.Join(missing, ", ")))
	}
	now := s.now().UTC()
	results := make([]RestoredClient, 0, len(items))
	for i := range items {
		item := &items[i]
		account, problem := s.restoringAccount(ctx, gatewayID, item.ID)
		if problem != nil {
			return nil, problem
		}
		if item.ClientID != account.KeycloakClientID {
			return nil, validationProblem(fmt.Sprintf("service account %s: client_id does not match the restored record", item.ID))
		}
		// The backed-up subject is the one the reactivation stored; the
		// request cannot name another.
		oldSubject := account.RestoreOldSubject
		if item.Subject != "" && account.Status == StatusRestoring && item.Subject != oldSubject {
			return nil, validationProblem(fmt.Sprintf("service account %s: subject does not match the backed-up subject", item.ID))
		}
		if account.Status != StatusRestoring || account.KeycloakClientUUID != "" {
			// Already recreated by an earlier call for this restore.
			results = append(results, RestoredClient{ID: account.ID, OldSubject: oldSubject, NewSubject: account.Subject, Status: account.Status})
			continue
		}
		if item.ClientSecret == "" {
			return nil, validationProblem(fmt.Sprintf("service account %s: client_secret is required", item.ID))
		}
		expired := !account.ExpiresAt.After(now)
		spec := serviceAccountSpec(account, gateway, oidc)
		spec.ClientSecret = item.ClientSecret
		spec.Disabled = expired
		provisioned, provisionErr := s.provisioner.ProvisionServiceAccount(ctx, spec)
		if provisionErr != nil {
			slog.WarnContext(ctx, "Keycloak client of a restored service account could not be recreated",
				"gateway_id", gatewayID, "service_account_id", account.ID, "error", provisionErr)
			results = append(results, RestoredClient{ID: account.ID, OldSubject: oldSubject, Status: StatusError})
			continue
		}
		account.KeycloakClientUUID = provisioned.ClientUUID
		account.Subject = provisioned.Subject
		account.LastError = nil
		if expired {
			account.Status = StatusExpired
			account.RevokedAt = &now
		}
		if updated, err := s.dao.ConditionalUpdate(ctx, account, StatusRestoring); err != nil || !updated {
			return nil, internalProblem()
		}
		if err := s.audit(ctx, account, "system", "restore_client", "succeeded"); err != nil {
			return nil, internalProblem()
		}
		results = append(results, RestoredClient{ID: account.ID, OldSubject: oldSubject, NewSubject: account.Subject, Status: account.Status})
	}
	return results, nil
}

// CompleteRestore records the controller's grant-move outcome (GTW-BKP-12). For
// each account that is not in error and whose subject changed, it replaces the
// old subject with the new one in every live WorkspaceMembership of the
// gateway's AgentWorkspaces, then sets the account's final status. The new
// subject must be the one RestoreClients recorded. It returns the IDs of the
// WorkspaceMembership records it changed so the caller can emit their events.
// It is idempotent: an account already in its final status is left alone.
func (s *service) CompleteRestore(ctx context.Context, gatewayID string, outcomes []RestoreOutcome) ([]string, *APIError) {
	unlock, err := s.acquireGatewayLock(ctx, gatewayID)
	if err != nil {
		return nil, internalProblem()
	}
	defer unlock()

	var changed []string
	now := s.now().UTC()
	for _, outcome := range outcomes {
		switch outcome.Status {
		case StatusReady, StatusExpired, StatusError:
		default:
			return nil, validationProblem(fmt.Sprintf("service account %s: status must be ready, expired, or error", outcome.ID))
		}
		account, problem := s.restoringAccount(ctx, gatewayID, outcome.ID)
		if problem != nil {
			return nil, problem
		}
		if account.Status != StatusRestoring {
			if account.Status == outcome.Status || (account.Status == StatusExpired && outcome.Status != StatusError) {
				continue
			}
			return nil, &APIError{Status: http.StatusConflict, Code: "service_account_not_restoring",
				Message: fmt.Sprintf("service account %s is %s, not %s", account.ID, account.Status, StatusRestoring)}
		}
		if outcome.Status != StatusError && outcome.NewSubject != account.Subject {
			return nil, validationProblem(fmt.Sprintf("service account %s: new_subject does not match the recreated client", account.ID))
		}
		// The grant move starts only from the backed-up subject the
		// reactivation stored server-side.
		if outcome.Status != StatusError && outcome.OldSubject != account.RestoreOldSubject {
			return nil, validationProblem(fmt.Sprintf("service account %s: old_subject does not match the backed-up subject", account.ID))
		}
		if outcome.Status != StatusError && account.RestoreOldSubject != "" && outcome.NewSubject != "" && account.RestoreOldSubject != outcome.NewSubject {
			ids, err := s.dao.ReplaceWorkspaceSubject(ctx, gatewayID, account.RestoreOldSubject, outcome.NewSubject)
			if err != nil {
				return nil, internalProblem()
			}
			changed = append(changed, ids...)
		}
		switch outcome.Status {
		case StatusReady:
			account.Status = StatusReady
			account.LastError = nil
		case StatusExpired:
			account.Status = StatusExpired
			account.RevokedAt = &now
			account.LastError = nil
		case StatusError:
			account.Status = StatusError
			reason := restoreFailedReason
			account.LastError = &reason
		}
		account.RestoreOldSubject = ""
		if updated, err := s.dao.ConditionalUpdate(ctx, account, StatusRestoring); err != nil || !updated {
			return nil, internalProblem()
		}
		if err := s.audit(ctx, account, "system", "restore", account.Status); err != nil {
			return nil, internalProblem()
		}
	}
	return changed, nil
}

// FailRestoring moves every restoring account of gatewayID to error after its
// restore failed (GTW-BKP-11, Restart), so normal reconciliation reclaims their
// clients. It returns the number of accounts moved.
func (s *service) FailRestoring(ctx context.Context, gatewayID string) (int64, *APIError) {
	moved, err := s.dao.FailRestoring(ctx, gatewayID, restoreFailedReason)
	if err != nil {
		return 0, internalProblem()
	}
	return moved, nil
}

// restoringAccount loads a restored account of gatewayID. An unknown ID is a
// validation error: the controller may name only the accounts the reactivation
// undeleted for this gateway.
func (s *service) restoringAccount(ctx context.Context, gatewayID, id string) (*OpenShellGatewayServiceAccount, *APIError) {
	if id == "" {
		return nil, validationProblem("service account id is required")
	}
	account, err := s.dao.Get(ctx, gatewayID, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, validationProblem(fmt.Sprintf("service account %s is not a restored account of gateway %s", id, gatewayID))
	}
	if err != nil {
		return nil, internalProblem()
	}
	return account, nil
}
