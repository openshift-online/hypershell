package gatewayAccess

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/logger"
)

// States of the default-workspace membership of a user-tier grant
// (GTW-ACC-19). A grant or role change to the user tier records the membership
// as pending and answers; a background worker adds the member after the
// RoleBinding commits.
const (
	DefaultWorkspacePending = "pending"
	DefaultWorkspaceReady   = "ready"
	DefaultWorkspaceFailed  = "failed"
)

// Reason codes of a failed default-workspace membership attempt. A failure of
// the AddMember call itself carries the code of the bootstrap service, for
// example default_workspace_bootstrap_failed.
const (
	reasonAccessLookupFailed   = "access_lookup_failed"
	reasonGatewayLookupFailed  = "gateway_lookup_failed"
	reasonGatewayOIDCNotReady  = "gateway_oidc_not_ready"
	reasonSubjectUnresolved    = "subject_unresolved"
	reasonBootstrapUnavailable = "default_workspace_bootstrap_unavailable"
)

const (
	// defaultWorkspaceInterval is how often the worker looks for due rows.
	defaultWorkspaceInterval = 2 * time.Second
	// defaultWorkspaceBatch is the most rows that one pass claims.
	defaultWorkspaceBatch = 10
	// defaultWorkspaceLease is how long a claimed row stays hidden from other
	// passes and replicas. It is longer than one attempt, so a row is never
	// worked on twice at once; a worker that stops mid-attempt leaves the row
	// due again after the lease.
	defaultWorkspaceLease = 2 * time.Minute
	// defaultWorkspaceFirstRetry and defaultWorkspaceMaxRetry bound the
	// exponential backoff between failed attempts.
	defaultWorkspaceFirstRetry = 2 * time.Second
	defaultWorkspaceMaxRetry   = 5 * time.Minute
)

// defaultWorkspaceAttemptTimeout bounds one attempt: subject resolution and
// AddMember. A just-created gateway answered AddMember in about 11 seconds in
// the Kind runs of #1381, so the attempt has more room than the request
// deadline of GTW-ACC-17.
var defaultWorkspaceAttemptTimeout = 30 * time.Second

// SetDefaultWorkspaceAttemptTimeoutForTest shortens the attempt timeout so a
// test of a gateway that does not answer does not wait 30 seconds. It returns
// a function that restores it.
func SetDefaultWorkspaceAttemptTimeoutForTest(timeout time.Duration) func() {
	previous := defaultWorkspaceAttemptTimeout
	defaultWorkspaceAttemptTimeout = timeout
	return func() { defaultWorkspaceAttemptTimeout = previous }
}

// DefaultWorkspaceState is the default-workspace membership state of one
// user-tier grant (GTW-ACC-03, GTW-ACC-19). Reason and Message are set when
// Status is failed. The JSON tags are the response shape; the presenter
// converts GrantItem directly.
type DefaultWorkspaceState struct {
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// defaultWorkspaceStateFromRow returns the state of a row, or nil when the
// grant has no tracked membership or is no longer at the user tier.
func defaultWorkspaceStateFromRow(r accessRow) *DefaultWorkspaceState {
	if r.DefaultWorkspaceStatus == nil || roleNameToTier(r.RoleName) != TierUser {
		return nil
	}
	state := &DefaultWorkspaceState{Status: *r.DefaultWorkspaceStatus}
	if state.Status == DefaultWorkspaceFailed {
		if r.DefaultWorkspaceReason != nil {
			state.Reason = *r.DefaultWorkspaceReason
		}
		if r.DefaultWorkspaceMessage != nil {
			state.Message = *r.DefaultWorkspaceMessage
		}
	}
	return state
}

// defaultWorkspaceClaim is one row claimed by a worker pass.
type defaultWorkspaceClaim struct {
	ID            string `gorm:"column:id"`
	GatewayID     string `gorm:"column:gateway_id"`
	UserID        string `gorm:"column:user_id"`
	Attempts      int    `gorm:"column:attempts"`
	CorrelationID string `gorm:"column:correlation_id"`
}

// enqueueDefaultWorkspace records the membership of a user-tier grant as
// pending and due now. It runs in the request transaction, so the worker sees
// the row only after the RoleBinding commits. A repeated call resets the row,
// so a new grant gets a fresh first attempt.
func (d *dao) enqueueDefaultWorkspace(ctx context.Context, gatewayID, userID, correlationID string) error {
	err := (*d.sessionFactory).New(ctx).Exec(`
		INSERT INTO default_workspace_memberships
			(id, gateway_id, user_id, status, attempts, next_attempt_at, correlation_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, 0, now(), ?, now(), now())
		ON CONFLICT (gateway_id, user_id) DO UPDATE SET
			status = EXCLUDED.status, reason_code = NULL, reason_message = NULL, attempts = 0,
			next_attempt_at = now(), last_attempt_at = NULL, lease_token = NULL,
			correlation_id = EXCLUDED.correlation_id, updated_at = now()
	`, api.NewID(), gatewayID, userID, DefaultWorkspacePending, correlationID).Error
	if err != nil {
		db.MarkForRollback(ctx, err)
	}
	return err
}

// deleteDefaultWorkspace stops tracking the membership of a grant that left
// the user tier or was revoked. It removes no OpenShell member (GTW-BOOT-05).
func (d *dao) deleteDefaultWorkspace(ctx context.Context, gatewayID, userID string) error {
	err := (*d.sessionFactory).New(ctx).
		Exec(`DELETE FROM default_workspace_memberships WHERE gateway_id = ? AND user_id = ?`, gatewayID, userID).Error
	if err != nil {
		db.MarkForRollback(ctx, err)
	}
	return err
}

// claimDefaultWorkspaces claims up to limit due rows for one pass. The claim
// commits at once: it moves next_attempt_at past the lease and stamps the rows
// with token, so no other pass or replica claims them, and no database lock is
// held across a control-plane call. SKIP LOCKED lets replicas claim in
// parallel.
func (d *dao) claimDefaultWorkspaces(ctx context.Context, limit int, lease time.Duration, token string) ([]defaultWorkspaceClaim, error) {
	claims := []defaultWorkspaceClaim{}
	err := (*d.sessionFactory).New(ctx).Raw(`
		UPDATE default_workspace_memberships
		SET lease_token = ?, next_attempt_at = now() + CAST(? AS integer) * interval '1 second'
		WHERE id IN (
			SELECT id FROM default_workspace_memberships
			WHERE status <> ? AND next_attempt_at <= now()
			ORDER BY next_attempt_at
			LIMIT ?
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, gateway_id, user_id, attempts, correlation_id
	`, token, int(lease.Seconds()), DefaultWorkspaceReady, limit).Scan(&claims).Error
	return claims, err
}

// finishDefaultWorkspace records the outcome of an attempt on a claimed row.
// It changes the row only while the claim holds: a grant, role change, or
// revoke after the claim wins over the attempt's outcome.
func (d *dao) finishDefaultWorkspace(ctx context.Context, id, token string, outcome defaultWorkspaceOutcome) error {
	g := (*d.sessionFactory).New(ctx)
	if outcome.ready {
		return g.Exec(`
			UPDATE default_workspace_memberships
			SET status = ?, reason_code = NULL, reason_message = NULL, attempts = attempts + 1,
				last_attempt_at = now(), lease_token = NULL, updated_at = now()
			WHERE id = ? AND lease_token = ?
		`, DefaultWorkspaceReady, id, token).Error
	}
	return g.Exec(`
		UPDATE default_workspace_memberships
		SET status = ?, reason_code = ?, reason_message = ?, attempts = attempts + 1,
			last_attempt_at = now(), next_attempt_at = now() + CAST(? AS integer) * interval '1 millisecond',
			lease_token = NULL, updated_at = now()
		WHERE id = ? AND lease_token = ?
	`, DefaultWorkspaceFailed, outcome.reason, outcome.message, outcome.retryAfter.Milliseconds(), id, token).Error
}

// dropClaimedDefaultWorkspace deletes a claimed row whose grant is gone.
func (d *dao) dropClaimedDefaultWorkspace(ctx context.Context, id, token string) error {
	return (*d.sessionFactory).New(ctx).
		Exec(`DELETE FROM default_workspace_memberships WHERE id = ? AND lease_token = ?`, id, token).Error
}

// defaultWorkspaceOutcome is the result of one attempt.
type defaultWorkspaceOutcome struct {
	ready      bool
	drop       bool
	reason     string
	message    string
	retryAfter time.Duration
}

// defaultWorkspaceRetryAfter is the backoff after the attempts-th failed
// attempt: it doubles from defaultWorkspaceFirstRetry up to
// defaultWorkspaceMaxRetry. The worker retries for as long as the grant is at
// the user tier (GTW-ACC-19).
func defaultWorkspaceRetryAfter(attempts int) time.Duration {
	retry := defaultWorkspaceFirstRetry
	for i := 1; i < attempts && retry < defaultWorkspaceMaxRetry; i++ {
		retry *= 2
	}
	if retry > defaultWorkspaceMaxRetry {
		retry = defaultWorkspaceMaxRetry
	}
	return retry
}

// tracksDefaultWorkspace reports whether HyperShell tracks the
// default-workspace membership of a new user-tier grant on the gateway: it
// does when the gateway's own bootstrap has completed. A gateway whose
// DefaultWorkspaceBootstrapReady condition is not complete adds its user-tier
// members itself when it completes (GTW-BOOT-02). It is a database read and
// makes no control-plane call. A missing gateway is 404, before any write.
func (s *service) tracksDefaultWorkspace(ctx context.Context, gatewayID string) (bool, *APIError) {
	if s.gateways == nil {
		return false, serviceUnavailable("default-workspace bootstrap is unavailable")
	}
	gateway, svcErr := s.gateways.Get(ctx, gatewayID)
	if svcErr != nil {
		return false, fromGatewayServiceError(svcErr)
	}
	return gateways.IsProvisioningConditionComplete(
		gateway.ProvisioningConditions, gateways.ConditionDefaultWorkspaceBootstrapReady,
	), nil
}

// planDefaultWorkspace decides, under the access lock and before the
// RoleBinding write, what a change of the target from current to newTier does
// to its tracked default-workspace membership (GTW-ACC-19).
func (s *service) planDefaultWorkspace(ctx context.Context, gatewayID, newTier, current string, skip bool) (defaultWorkspacePlan, *APIError) {
	if newTier != TierUser {
		return defaultWorkspaceUntrack, nil
	}
	if !needsDefaultWorkspaceBootstrap(newTier, current, skip) {
		return defaultWorkspaceKeep, nil
	}
	tracked, aerr := s.tracksDefaultWorkspace(ctx, gatewayID)
	if aerr != nil || !tracked {
		return defaultWorkspaceKeep, aerr
	}
	return defaultWorkspaceEnqueue, nil
}

// defaultWorkspacePlan is what a grant or role change does to the tracked
// membership of its target.
type defaultWorkspacePlan int

const (
	// defaultWorkspaceKeep leaves the tracked membership as it is.
	defaultWorkspaceKeep defaultWorkspacePlan = iota
	// defaultWorkspaceEnqueue records the membership as pending.
	defaultWorkspaceEnqueue
	// defaultWorkspaceUntrack stops tracking the membership, because the
	// grant left the user tier. It removes no OpenShell member (GTW-BOOT-05).
	defaultWorkspaceUntrack
)

// applyDefaultWorkspace carries out plan in the request transaction, after
// the RoleBinding write. It makes no control-plane call: the worker adds the
// member after the transaction commits (GTW-ACC-19).
func (s *service) applyDefaultWorkspace(ctx context.Context, gatewayID, userID string, plan defaultWorkspacePlan) *APIError {
	switch plan {
	case defaultWorkspaceEnqueue:
		if err := s.dao.enqueueDefaultWorkspace(ctx, gatewayID, userID, logger.GetOperationID(ctx)); err != nil {
			return serverError("unable to record the default-workspace membership")
		}
	case defaultWorkspaceUntrack:
		if err := s.dao.deleteDefaultWorkspace(ctx, gatewayID, userID); err != nil {
			return serverError("unable to update the default-workspace membership")
		}
	}
	return nil
}

// reconcileDefaultWorkspaces runs one worker pass: it claims the due rows and
// attempts each, at most defaultWorkspaceBatch at a time, and returns how many
// rows it claimed. Every attempt is idempotent: AddMember of an existing
// member succeeds (GTW-BOOT-03).
func (s *service) reconcileDefaultWorkspaces(ctx context.Context) (int, error) {
	token := api.NewID()
	claims, err := s.dao.claimDefaultWorkspaces(ctx, defaultWorkspaceBatch, defaultWorkspaceLease, token)
	if err != nil {
		return 0, fmt.Errorf("claim default-workspace memberships: %w", err)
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
					errs <- fmt.Errorf("default-workspace attempt for gateway %s panicked: %v", claim.GatewayID, r)
				}
			}()
			errs <- s.reconcileDefaultWorkspace(ctx, claim, token)
		}(claim)
	}
	var firstErr error
	for range claims {
		if err := <-errs; err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return len(claims), firstErr
}

// reconcileDefaultWorkspace makes one attempt for a claimed row and records
// its outcome.
func (s *service) reconcileDefaultWorkspace(ctx context.Context, claim defaultWorkspaceClaim, token string) error {
	if claim.CorrelationID != "" {
		ctx = context.WithValue(ctx, logger.OpIDKey, claim.CorrelationID)
	}
	outcome := s.attemptDefaultWorkspace(ctx, claim)
	var err error
	switch {
	case outcome.drop:
		err = s.dao.dropClaimedDefaultWorkspace(ctx, claim.ID, token)
	case outcome.ready:
		err = s.dao.finishDefaultWorkspace(ctx, claim.ID, token, outcome)
		if err == nil {
			slog.InfoContext(ctx, "Default-workspace member added",
				"gateway_id", claim.GatewayID, "attempt", claim.Attempts+1)
		}
	default:
		outcome.retryAfter = defaultWorkspaceRetryAfter(claim.Attempts + 1)
		err = s.dao.finishDefaultWorkspace(ctx, claim.ID, token, outcome)
		if err == nil {
			slog.WarnContext(ctx, "Default-workspace member not added; will retry",
				"gateway_id", claim.GatewayID, "attempt", claim.Attempts+1,
				"reason", outcome.reason, "retry_after_ms", outcome.retryAfter.Milliseconds())
		}
	}
	if err != nil {
		return fmt.Errorf("record default-workspace attempt for gateway %s: %w", claim.GatewayID, err)
	}
	return nil
}

// attemptDefaultWorkspace checks that the grant still needs the member and
// adds it. The whole attempt, its database reads included, is bounded by
// defaultWorkspaceAttemptTimeout, so it always ends well inside the lease and
// no other replica takes the row while it runs. The caller records the
// outcome with its own context, so an attempt that times out is still
// recorded.
func (s *service) attemptDefaultWorkspace(ctx context.Context, claim defaultWorkspaceClaim) defaultWorkspaceOutcome {
	attempt, cancel := context.WithTimeout(ctx, defaultWorkspaceAttemptTimeout)
	defer cancel()
	tier, aerr := s.userTier(attempt, claim.UserID, claim.GatewayID)
	if aerr != nil {
		return defaultWorkspaceOutcome{reason: reasonAccessLookupFailed, message: aerr.Message}
	}
	if tier != TierUser {
		return defaultWorkspaceOutcome{drop: true}
	}
	if s.bootstrap == nil || s.gateways == nil {
		return defaultWorkspaceOutcome{reason: reasonBootstrapUnavailable, message: "default-workspace bootstrap is unavailable"}
	}
	gateway, svcErr := s.gateways.Get(attempt, claim.GatewayID)
	if svcErr != nil {
		if svcErr.Is404() {
			return defaultWorkspaceOutcome{drop: true}
		}
		return defaultWorkspaceOutcome{reason: reasonGatewayLookupFailed, message: "unable to read the gateway"}
	}
	input, ok := defaultWorkspaceInput(gateway, claim.GatewayID)
	if !ok {
		return defaultWorkspaceOutcome{reason: reasonGatewayOIDCNotReady, message: "gateway OIDC client is not ready"}
	}
	subject, subjectType, aerr := s.subjectForUser(attempt, attempt, claim.GatewayID, claim.UserID)
	if aerr != nil {
		return defaultWorkspaceOutcome{reason: reasonSubjectUnresolved, message: aerr.Message}
	}
	input.Subject, input.SubjectType = subject, subjectType
	done := dependencyCall(attempt, "add_member", claim.GatewayID)
	problem := s.bootstrap.Bootstrap(attempt, input)
	done(problem != nil)
	if problem != nil {
		return defaultWorkspaceOutcome{reason: problem.Code, message: problem.Message}
	}
	return defaultWorkspaceOutcome{ready: true}
}

// defaultWorkspaceInput builds the AddMember input of a gateway, without the
// subject. It reports false when the gateway's OIDC client is not ready.
func defaultWorkspaceInput(gateway *gateways.Gateway, gatewayID string) (defaultWorkspaceBootstrap.Input, bool) {
	var oidc struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
		Audience string `json:"audience"`
	}
	if gateway.Oidc == nil || json.Unmarshal([]byte(*gateway.Oidc), &oidc) != nil ||
		oidc.Issuer == "" || oidc.ClientID == "" || oidc.Audience == "" {
		return defaultWorkspaceBootstrap.Input{}, false
	}
	endpoint := ""
	if gateway.RouteAddress != nil {
		endpoint = gatewayEndpoint(*gateway.RouteAddress)
	}
	return defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID,
		Role: "user",
	}, true
}

// StartDefaultWorkspaceReconciler starts the worker that adds user-tier
// grantees to their gateway's default workspace after the grant commits
// (GTW-ACC-19). It is called from the serve command's PreRunE, before the
// framework builds the services, so the loop looks the service up on each tick
// until it is registered, then keeps that one service. Building the service
// opens a directory gRPC client, so the loop must not build one per tick.
func StartDefaultWorkspaceReconciler(ctx context.Context, env *environments.Env) {
	go runDefaultWorkspaceLoop(ctx, env, defaultWorkspaceInterval)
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
			slog.ErrorContext(ctx, "Default-workspace membership pass panicked", "panic", fmt.Sprint(r))
		}
	}()
	if _, err := svc.reconcileDefaultWorkspaces(ctx); err != nil {
		slog.ErrorContext(ctx, "Default-workspace membership pass failed", "error", err)
	}
}

// RunDefaultWorkspaceReconcileForTest runs exactly one worker pass with the
// registered service and returns the number of rows it claimed, so tests
// drive the worker deterministically.
func RunDefaultWorkspaceReconcileForTest(ctx context.Context) (int, error) {
	svc, ok := ServiceFrom(&environments.Environment().Services).(*service)
	if !ok {
		return 0, fmt.Errorf("the gateway access service is not registered")
	}
	return svc.reconcileDefaultWorkspaces(ctx)
}
