package serviceAccounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
	"gorm.io/gorm"
)

// The default-workspace membership of an openshell-user service account is
// asynchronous (GTW-BOOT-04): Create records it as pending in the request
// transaction and answers with the one-time credential; a background worker
// adds the service account's subject to the gateway's default workspace after
// the account commits, retrying with backoff. The state is the
// default_workspace field of the service-account representation.

// Reason codes of a failed attempt. A failure of the AddMember call itself
// carries the code of the bootstrap service, for example
// default_workspace_bootstrap_failed.
const (
	reasonGatewayLookupFailed = "gateway_lookup_failed"
	reasonGatewayOIDCNotReady = "gateway_oidc_not_ready"
	reasonAccountLookupFailed = "service_account_lookup_failed"
	reasonAccountNotReady     = "service_account_not_ready"
	reasonSubjectUnresolved   = "subject_unresolved"
	reasonEnqueueFailed       = "default_workspace_enqueue_failed"
)

// defaultWorkspaceAttemptTimeout bounds one attempt. A just-created gateway
// answered AddMember in about 11 seconds in the Kind runs of #1381, so an
// attempt has more room than a request.
var defaultWorkspaceAttemptTimeout = 30 * time.Second

// defaultWorkspaceMigration creates the membership table of service accounts.
// It is separate from the account table because the account DAO writes whole
// rows, which would overwrite the worker's state.
func defaultWorkspaceMigration() *gormigrate.Migration {
	return &gormigrate.Migration{
		ID: "2026121212000001",
		Migrate: func(tx *gorm.DB) error {
			for _, statement := range []string{
				`CREATE TABLE IF NOT EXISTS service_account_default_workspace_memberships (
					id text PRIMARY KEY,
					service_account_id text NOT NULL,
					gateway_id text NOT NULL,
					status text NOT NULL,
					reason_code text,
					reason_message text,
					attempts integer NOT NULL DEFAULT 0,
					next_attempt_at timestamptz NOT NULL,
					last_attempt_at timestamptz,
					lease_token text,
					correlation_id text NOT NULL DEFAULT '',
					created_at timestamptz NOT NULL,
					updated_at timestamptz NOT NULL
				)`,
				`CREATE UNIQUE INDEX IF NOT EXISTS idx_sa_default_workspace_memberships_account
					ON service_account_default_workspace_memberships (service_account_id)`,
				`CREATE INDEX IF NOT EXISTS idx_sa_default_workspace_memberships_due
					ON service_account_default_workspace_memberships (next_attempt_at) WHERE status <> 'ready'`,
			} {
				if err := tx.Exec(statement).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Exec(`DROP TABLE IF EXISTS service_account_default_workspace_memberships`).Error
		},
	}
}

// defaultWorkspaceClaim is one membership row claimed by a worker pass.
type defaultWorkspaceClaim struct {
	ID               string `gorm:"column:id"`
	ServiceAccountID string `gorm:"column:service_account_id"`
	GatewayID        string `gorm:"column:gateway_id"`
	Attempts         int    `gorm:"column:attempts"`
	CorrelationID    string `gorm:"column:correlation_id"`
}

// defaultWorkspaceOutcome is the result of one attempt.
type defaultWorkspaceOutcome struct {
	ready      bool
	drop       bool
	reason     string
	message    string
	retryAfter time.Duration
}

// defaultWorkspaceRow is the stored state of one membership.
type defaultWorkspaceRow struct {
	ServiceAccountID string  `gorm:"column:service_account_id"`
	Status           string  `gorm:"column:status"`
	ReasonCode       *string `gorm:"column:reason_code"`
	ReasonMessage    *string `gorm:"column:reason_message"`
}

// enqueueDefaultWorkspace records the membership of an account as pending and
// due now. It runs in the request transaction, so the worker sees the row only
// after the ready account commits.
func (d *sqlServiceAccountDao) enqueueDefaultWorkspace(ctx context.Context, accountID, gatewayID, correlationID string) error {
	err := d.session(ctx).Exec(`
		INSERT INTO service_account_default_workspace_memberships
			(id, service_account_id, gateway_id, status, attempts, next_attempt_at, correlation_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, now(), ?, now(), now())
		ON CONFLICT (service_account_id) DO UPDATE SET
			status = EXCLUDED.status, reason_code = NULL, reason_message = NULL, attempts = 0,
			next_attempt_at = now(), last_attempt_at = NULL, lease_token = NULL,
			correlation_id = EXCLUDED.correlation_id, updated_at = now()
	`, api.NewID(), accountID, gatewayID, defaultWorkspaceBootstrap.MembershipPending, correlationID).Error
	if err != nil {
		db.MarkForRollback(ctx, err)
	}
	return err
}

// defaultWorkspaceStates returns the tracked membership state of each listed
// account that has one, keyed by account ID, in one query.
func (d *sqlServiceAccountDao) defaultWorkspaceStates(ctx context.Context, accountIDs []string) (map[string]defaultWorkspaceBootstrap.MembershipState, error) {
	states := map[string]defaultWorkspaceBootstrap.MembershipState{}
	if len(accountIDs) == 0 {
		return states, nil
	}
	rows := []defaultWorkspaceRow{}
	if err := d.session(ctx).Raw(`
		SELECT service_account_id, status, reason_code, reason_message
		FROM service_account_default_workspace_memberships
		WHERE service_account_id IN ?
	`, accountIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		states[row.ServiceAccountID] = membershipState(row)
	}
	return states, nil
}

// membershipState converts a stored row to its representation. Reason and
// message are shown only for a failed membership.
func membershipState(row defaultWorkspaceRow) defaultWorkspaceBootstrap.MembershipState {
	state := defaultWorkspaceBootstrap.MembershipState{Status: row.Status}
	if state.Status == defaultWorkspaceBootstrap.MembershipFailed {
		if row.ReasonCode != nil {
			state.Reason = *row.ReasonCode
		}
		if row.ReasonMessage != nil {
			state.Message = *row.ReasonMessage
		}
	}
	return state
}

// claimDefaultWorkspaces claims up to limit due rows for one pass. The claim
// commits at once: it moves next_attempt_at past the lease and stamps the rows
// with token, so no other pass or replica claims them, and no database lock is
// held across a control-plane call. SKIP LOCKED lets replicas claim in
// parallel.
func (d *sqlServiceAccountDao) claimDefaultWorkspaces(ctx context.Context, limit int, lease time.Duration, token string) ([]defaultWorkspaceClaim, error) {
	claims := []defaultWorkspaceClaim{}
	err := d.session(ctx).Raw(`
		UPDATE service_account_default_workspace_memberships
		SET lease_token = ?, next_attempt_at = now() + CAST(? AS integer) * interval '1 second'
		WHERE id IN (
			SELECT id FROM service_account_default_workspace_memberships
			WHERE status <> ? AND next_attempt_at <= now()
			ORDER BY next_attempt_at
			LIMIT ?
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, service_account_id, gateway_id, attempts, correlation_id
	`, token, int(lease.Seconds()), defaultWorkspaceBootstrap.MembershipReady, limit).Scan(&claims).Error
	return claims, err
}

// finishDefaultWorkspace records the outcome of an attempt on a claimed row.
// It changes the row only while the claim holds.
func (d *sqlServiceAccountDao) finishDefaultWorkspace(ctx context.Context, id, token string, outcome defaultWorkspaceOutcome) error {
	g := d.session(ctx)
	if outcome.ready {
		return g.Exec(`
			UPDATE service_account_default_workspace_memberships
			SET status = ?, reason_code = NULL, reason_message = NULL, attempts = attempts + 1,
				last_attempt_at = now(), lease_token = NULL, updated_at = now()
			WHERE id = ? AND lease_token = ?
		`, defaultWorkspaceBootstrap.MembershipReady, id, token).Error
	}
	return g.Exec(`
		UPDATE service_account_default_workspace_memberships
		SET status = ?, reason_code = ?, reason_message = ?, attempts = attempts + 1,
			last_attempt_at = now(), next_attempt_at = now() + CAST(? AS integer) * interval '1 millisecond',
			lease_token = NULL, updated_at = now()
		WHERE id = ? AND lease_token = ?
	`, defaultWorkspaceBootstrap.MembershipFailed, outcome.reason, outcome.message, outcome.retryAfter.Milliseconds(), id, token).Error
}

// dropDefaultWorkspace deletes a claimed row whose account no longer needs
// the member: it is gone, no longer active, or no longer openshell-user.
func (d *sqlServiceAccountDao) dropDefaultWorkspace(ctx context.Context, id, token string) error {
	return d.session(ctx).
		Exec(`DELETE FROM service_account_default_workspace_memberships WHERE id = ? AND lease_token = ?`, id, token).Error
}

// tracksDefaultWorkspace reports whether Create records a default-workspace
// membership for the new account: it does for an openshell-user account that
// did not opt out, on a gateway whose own bootstrap has completed. A gateway
// whose DefaultWorkspaceBootstrapReady condition is not complete adds its
// members itself when it completes (GTW-BOOT-02).
func tracksDefaultWorkspace(input CreateInput, gateway *gateways.Gateway) bool {
	return input.Role == RoleUser && !input.SkipDefaultWorkspaceBootstrap &&
		gateways.IsProvisioningConditionComplete(
			gateway.ProvisioningConditions, gateways.ConditionDefaultWorkspaceBootstrapReady,
		)
}

// wantsDefaultWorkspace reports whether an account still needs its tracked
// default-workspace member: an openshell-user account that is not revoked,
// expired, or being deleted (GTW-BOOT-04).
func wantsDefaultWorkspace(account *OpenShellGatewayServiceAccount, now time.Time) bool {
	switch account.Status {
	case StatusProvisioning, StatusReady, StatusDegraded:
	default:
		return false
	}
	return account.Role == RoleUser && account.ExpiresAt.After(now)
}

// attachDefaultWorkspace sets the default_workspace state of each account
// that still needs its tracked membership. Other accounts carry no state.
func (s *service) attachDefaultWorkspace(ctx context.Context, accounts ...*OpenShellGatewayServiceAccount) error {
	now := s.now()
	ids := make([]string, 0, len(accounts))
	for _, account := range accounts {
		account.DefaultWorkspace = nil
		if wantsDefaultWorkspace(account, now) {
			ids = append(ids, account.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	states, err := s.dao.defaultWorkspaceStates(ctx, ids)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		if state, ok := states[account.ID]; ok && wantsDefaultWorkspace(account, now) {
			state := state
			account.DefaultWorkspace = &state
		}
	}
	return nil
}

// attachMutatedDefaultWorkspace sets the default_workspace state of an
// account that a role update or a revocation returns. The change runs in the
// request transaction, which commits only after a success response, and a
// failed read aborts that transaction. The request therefore fails with 500
// and the change rolls back, as for any other internal failure, instead of
// answering success for a change that is not stored.
func (s *service) attachMutatedDefaultWorkspace(ctx context.Context, account *OpenShellGatewayServiceAccount) *APIError {
	if account == nil {
		return nil
	}
	if err := s.attachDefaultWorkspace(ctx, account); err != nil {
		slog.ErrorContext(ctx, "Reading the default-workspace state of a changed service account failed",
			"gateway_id", account.GatewayID, "service_account_id", account.ID, "error", err)
		return internalProblem()
	}
	return nil
}

// reconcileDefaultWorkspaces runs one worker pass: it claims the due rows and
// attempts each, at most WorkerBatch at a time, and returns how many rows it
// claimed. Every attempt is idempotent: AddMember of an existing member
// succeeds (GTW-BOOT-03).
func (s *service) reconcileDefaultWorkspaces(ctx context.Context) (int, error) {
	token := api.NewID()
	claimCtx, cancelClaim := context.WithTimeout(ctx, defaultWorkspaceBootstrap.WorkerWriteTimeout)
	claims, err := s.dao.claimDefaultWorkspaces(claimCtx, defaultWorkspaceBootstrap.WorkerBatch, defaultWorkspaceBootstrap.WorkerLease, token)
	cancelClaim()
	if err != nil {
		return 0, fmt.Errorf("claim service-account default-workspace memberships: %w", err)
	}
	if len(claims) == 0 {
		return 0, nil
	}
	errs := make(chan error, len(claims))
	for _, claim := range claims {
		go func(claim defaultWorkspaceClaim) {
			// A panic in one attempt must not stop the API server. The row
			// stays claimed and is due again after the lease.
			defer func() {
				if r := recover(); r != nil {
					errs <- fmt.Errorf("default-workspace attempt for service account %s panicked: %v", claim.ServiceAccountID, r)
				}
			}()
			errs <- s.reconcileDefaultWorkspace(ctx, claim, token)
		}(claim)
	}
	var all []error
	for range claims {
		if err := <-errs; err != nil {
			all = append(all, err)
		}
	}
	return len(claims), errors.Join(all...)
}

// reconcileDefaultWorkspace makes one attempt for a claimed row and records
// its outcome.
func (s *service) reconcileDefaultWorkspace(ctx context.Context, claim defaultWorkspaceClaim, token string) error {
	if claim.CorrelationID != "" {
		ctx = context.WithValue(ctx, logger.OpIDKey, claim.CorrelationID)
	}
	outcome := s.attemptDefaultWorkspace(ctx, claim)
	// The outcome is recorded with a fresh bound, so an attempt that
	// used its whole timeout is still recorded.
	writeCtx, cancel := context.WithTimeout(ctx, defaultWorkspaceBootstrap.WorkerWriteTimeout)
	defer cancel()
	var err error
	switch {
	case outcome.drop:
		err = s.dao.dropDefaultWorkspace(writeCtx, claim.ID, token)
	case outcome.ready:
		err = s.dao.finishDefaultWorkspace(writeCtx, claim.ID, token, outcome)
		if err == nil {
			slog.InfoContext(ctx, "Service account added to the default workspace",
				"gateway_id", claim.GatewayID, "service_account_id", claim.ServiceAccountID, "attempt", claim.Attempts+1)
		}
	default:
		outcome.retryAfter = defaultWorkspaceBootstrap.RetryAfter(claim.Attempts + 1)
		err = s.dao.finishDefaultWorkspace(writeCtx, claim.ID, token, outcome)
		if err == nil {
			slog.WarnContext(ctx, "Service account not added to the default workspace; will retry",
				"gateway_id", claim.GatewayID, "service_account_id", claim.ServiceAccountID, "attempt", claim.Attempts+1,
				"reason", outcome.reason, "retry_after_ms", outcome.retryAfter.Milliseconds())
		}
	}
	if err != nil {
		return fmt.Errorf("record default-workspace attempt for service account %s: %w", claim.ServiceAccountID, err)
	}
	return nil
}

// attemptDefaultWorkspace checks that the account still needs the member and
// adds it. The whole attempt, its database reads included, is bounded by
// defaultWorkspaceAttemptTimeout, so it ends well inside the lease. The caller
// records the outcome with its own context, so an attempt that times out is
// still recorded.
func (s *service) attemptDefaultWorkspace(ctx context.Context, claim defaultWorkspaceClaim) defaultWorkspaceOutcome {
	attempt, cancel := context.WithTimeout(ctx, defaultWorkspaceAttemptTimeout)
	defer cancel()
	account, err := s.dao.Get(attempt, claim.GatewayID, claim.ServiceAccountID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return defaultWorkspaceOutcome{drop: true}
	}
	if err != nil {
		return defaultWorkspaceOutcome{reason: reasonAccountLookupFailed, message: "unable to read the service account"}
	}
	switch {
	case !wantsDefaultWorkspace(account, s.now()):
		return defaultWorkspaceOutcome{drop: true}
	case account.Status == StatusProvisioning:
		return defaultWorkspaceOutcome{reason: reasonAccountNotReady, message: "the service account is still being created"}
	case account.Subject == "":
		return defaultWorkspaceOutcome{reason: reasonSubjectUnresolved, message: "the service account has no subject"}
	}
	if s.bootstrap == nil || s.gateways == nil {
		return defaultWorkspaceOutcome{reason: defaultWorkspaceBootstrap.ReasonBootstrapUnavailable, message: "default-workspace bootstrap is unavailable"}
	}
	gateway, oidc, problem := s.gateway(attempt, claim.GatewayID, true)
	if problem != nil {
		switch problem.Status {
		case http.StatusNotFound:
			return defaultWorkspaceOutcome{drop: true}
		case http.StatusInternalServerError:
			return defaultWorkspaceOutcome{reason: reasonGatewayLookupFailed, message: "unable to read the gateway"}
		default:
			return defaultWorkspaceOutcome{reason: reasonGatewayOIDCNotReady, message: "gateway OIDC client is not ready"}
		}
	}
	endpoint := ""
	if gateway.RouteAddress != nil {
		endpoint = gatewayEndpoint(*gateway.RouteAddress)
	}
	if bootstrapProblem := s.bootstrap.Bootstrap(attempt, defaultWorkspaceBootstrap.Input{
		GatewayID: gateway.ID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID,
		Subject: account.Subject, SubjectType: defaultWorkspaceBootstrap.SubjectTypeServiceAccount, Role: "user",
	}); bootstrapProblem != nil {
		return defaultWorkspaceOutcome{reason: bootstrapProblem.Code, message: bootstrapProblem.Message}
	}
	return defaultWorkspaceOutcome{ready: true}
}

// StartDefaultWorkspaceReconciler starts the worker that adds openshell-user
// service accounts to their gateway's default workspace after the account
// commits (GTW-BOOT-04). It is called from the serve command's PreRunE, before
// the framework builds the services, so the loop looks the service up on each
// tick until it is registered, then keeps that one service.
func StartDefaultWorkspaceReconciler(ctx context.Context, env *environments.Env) {
	go runDefaultWorkspaceLoop(ctx, env, defaultWorkspaceBootstrap.WorkerInterval)
}

func runDefaultWorkspaceLoop(ctx context.Context, env *environments.Env, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var svc *service
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if svc == nil {
				registered, ok := ServiceFrom(&env.Services).(*service)
				if !ok {
					continue
				}
				svc = registered
			}
			runDefaultWorkspacePass(ctx, svc)
		}
	}
}

// runDefaultWorkspacePass runs one pass and logs its error. A panic in the
// pass is logged and does not stop the loop or the API server.
func runDefaultWorkspacePass(ctx context.Context, svc *service) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "Service-account default-workspace pass panicked", "panic", fmt.Sprint(r))
		}
	}()
	if _, err := svc.reconcileDefaultWorkspaces(ctx); err != nil {
		slog.ErrorContext(ctx, "Service-account default-workspace pass failed", "error", err)
	}
}

// RunDefaultWorkspaceReconcileForTest runs exactly one worker pass with the
// registered service and returns the number of rows it claimed, so tests
// drive the worker deterministically.
func RunDefaultWorkspaceReconcileForTest(ctx context.Context) (int, error) {
	svc, ok := ServiceFrom(&environments.Environment().Services).(*service)
	if !ok {
		return 0, fmt.Errorf("the service-account service is not registered")
	}
	return svc.reconcileDefaultWorkspaces(ctx)
}
