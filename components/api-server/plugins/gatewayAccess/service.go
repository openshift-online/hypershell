package gatewayAccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/defaultWorkspaceBootstrap"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roles"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// Console access tiers. The management plane distinguishes three per-gateway
// roles; the console and gateway distinguish only the tiers below.
const (
	TierOwner = "owner"
	TierAdmin = "admin"
	TierUser  = "user"
)

// The per-gateway advisory-lock domain is owned by the roleBindings package
// (roleBindings.GatewayAccessLockType / GatewayAccessLockID) so this facade and the
// low-level /role_bindings resource serialize last-owner mutations in one domain
// (SEC-RBAC-25, GTW-ACC-07). Reference the shared symbols rather than re-declaring
// the string here, so the two paths cannot diverge.

func tierToRoleName(tier string) string {
	switch tier {
	case TierOwner:
		return roles.RoleGatewayOwner
	case TierAdmin:
		return roles.RoleGatewayAdmin
	case TierUser:
		return roles.RoleGatewayViewer
	default:
		return ""
	}
}

func roleNameToTier(name string) string {
	switch name {
	case roles.RoleGatewayOwner:
		return TierOwner
	case roles.RoleGatewayAdmin:
		return TierAdmin
	case roles.RoleGatewayViewer:
		return TierUser
	default:
		return ""
	}
}

var tierRank = map[string]int{TierUser: 1, TierAdmin: 2, TierOwner: 3}

// Subject type filter values for the access list (GTW-ACC-03).
const (
	TypeUser           = "user"
	TypeServiceAccount = "service_account"
)

// ListOptions follows the shared list contract. Role is a console tier filter
// (owner/admin/user); Type keeps only people (user) or only
// PlatformServiceAccounts (service_account); Search is a literal substring over
// username, the shown name, and the client ID (GTW-ACC-03).
type ListOptions struct {
	Page      int
	Size      int
	Search    string
	Role      string
	Type      string
	Workspace string
	Sort      string
	Order     string
}

// GrantInput identifies the target of a grant by directory identity (GTW-ACC-04).
type GrantInput struct {
	Username string
	Subject  string
	// ServiceAccountID names a PlatformServiceAccount as the target, in place
	// of Username (PLAT-PSA-09).
	ServiceAccountID              string
	Role                          string
	SkipDefaultWorkspaceBootstrap bool
}

// GrantItem is the enriched access grant returned to callers (GTW-ACC-03 shape).
type GrantItem struct {
	RoleBindingID string
	UserID        string
	Username      string
	Name          *string
	Email         *string
	Role          string
	GrantedAt     time.Time
	Workspaces    []string
	// ServiceAccountID is set when the grant belongs to a
	// PlatformServiceAccount. It is the service-account marker (PLAT-PSA-09).
	ServiceAccountID *string
	// ClientID is the stored client ID of the PlatformServiceAccount. It is
	// nil for people (GTW-ACC-03).
	ClientID *string
	// CanViewServiceAccount is true when the caller may read the
	// PlatformServiceAccount (PLAT-PSA-06). It is nil for people (GTW-ACC-03).
	CanViewServiceAccount *bool
}

// Capabilities tells the console what the caller may do, so it can gate controls
// (WEB-ACC-07/08). The server remains authoritative.
type Capabilities struct {
	CallerRole      string
	CanManageAccess bool
	CanManageOwners bool
}

// DirectoryCandidate is a realm user returned by the directory search (GTW-ACC-09).
type DirectoryCandidate struct {
	Username string
	Name     string
	Email    string
	Subject  string
}

// ServiceAccountLookup is the PlatformServiceAccount found by its client ID
// before a grant (GTW-ACC-16). It carries no other attribute of the account.
type ServiceAccountLookup struct {
	ID        string
	Name      string
	Status    string
	HasAccess bool
	// Role is the account's current tier on the gateway; empty when HasAccess
	// is false.
	Role string
}

type bindingService interface {
	FindBindingsByUserID(context.Context, string) ([]rbac.BindingSummary, error)
	SetGatewayRole(context.Context, string, string, string) (*roleBindings.RoleBinding, *trexerrors.ServiceError)
	RevokeGatewayAccess(context.Context, string, string) (int, *trexerrors.ServiceError)
}

type userDirectory interface {
	Get(context.Context, string) (*users.User, *trexerrors.ServiceError)
	GetByUsername(context.Context, string) (*users.User, *trexerrors.ServiceError)
	UpsertByUsername(context.Context, string, *string, *string) (string, error)
}

type gatewayLookup interface {
	Get(context.Context, string) (*gateways.Gateway, *trexerrors.ServiceError)
}

type daoService interface {
	list(context.Context, string, ListOptions, accessViewer) ([]accessRow, int64, error)
	getForUser(context.Context, string, string, accessViewer) (accessRow, bool, error)
	ownerUserIDs(context.Context, string) ([]string, error)
	serviceAccountByClientID(context.Context, string) (serviceAccountRow, bool, error)
}

type Service interface {
	List(ctx context.Context, gatewayID, callerUserID string, opts ListOptions) ([]GrantItem, WorkspaceSummary, int64, Capabilities, *APIError)
	Grant(ctx context.Context, gatewayID, callerUserID string, input GrantInput) (GrantItem, *APIError)
	ChangeRole(ctx context.Context, gatewayID, callerUserID, targetUserID, tier string) (GrantItem, *APIError)
	Revoke(ctx context.Context, gatewayID, callerUserID, targetUserID string) *APIError
	SearchDirectory(ctx context.Context, gatewayID, callerUserID, query string) ([]DirectoryCandidate, *APIError)
	LookupServiceAccount(ctx context.Context, gatewayID, callerUserID, clientID string) (ServiceAccountLookup, *APIError)
}

// DefaultDependencyDeadline is how long after an access facade request starts
// every control-plane call of that request must end, when
// EnvDependencyDeadline is not set (GTW-ACC-17). With the one second the
// request needs after the deadline, the 13-second response bound stays inside
// the 15-second Envoy route timeout of Kind and the 30-second OpenShift router
// timeout.
const DefaultDependencyDeadline = 12 * time.Second

// EnvDependencyDeadline names the setting that replaces the default
// dependency deadline. Its value is a Go duration, for example "10s".
const EnvDependencyDeadline = "HYPERSHELL_ACCESS_DEPENDENCY_DEADLINE"

// Bounds of a configured dependency deadline. The response bound is the
// deadline plus one second, and it must stay inside the longest route timeout
// that this repository deploys, the 30-second OpenShift router timeout, with
// at least one more second for the work before the facade starts.
const (
	minDependencyDeadline = time.Second
	maxDependencyDeadline = 28 * time.Second
)

var (
	defaultWorkspaceBootstrapOverride defaultWorkspaceBootstrap.Service
	gatewayLookupOverride             gatewayLookup
	dependencyDeadline                = DefaultDependencyDeadline
)

// ConfigureDependencyDeadline reads EnvDependencyDeadline through getenv and
// sets the dependency deadline of every access facade request. An unset value
// keeps DefaultDependencyDeadline. A set but invalid value is an error that
// names the setting, so the server does not start with a deadline it did not
// ask for (GTW-ACC-17). The deadline in use is logged at INFO, so the logs of a
// run show the budget that the call timing records are measured against.
func ConfigureDependencyDeadline(getenv func(string) string) error {
	raw := strings.TrimSpace(getenv(EnvDependencyDeadline))
	if raw == "" {
		dependencyDeadline = DefaultDependencyDeadline
		slog.Info("Access dependency deadline", "deadline_ms", dependencyDeadline.Milliseconds(), "source", "default")
		return nil
	}
	deadline, err := time.ParseDuration(raw)
	if err != nil {
		return fmt.Errorf("%s must be a duration such as 12s, got %q", EnvDependencyDeadline, raw)
	}
	if deadline < minDependencyDeadline || deadline > maxDependencyDeadline {
		return fmt.Errorf("%s must be between %s and %s, got %s", EnvDependencyDeadline, minDependencyDeadline, maxDependencyDeadline, deadline)
	}
	dependencyDeadline = deadline
	slog.Info("Access dependency deadline", "deadline_ms", dependencyDeadline.Milliseconds(), "source", EnvDependencyDeadline)
	return nil
}

// DependencyDeadline returns the dependency deadline that access facade
// requests use.
func DependencyDeadline() time.Duration {
	return dependencyDeadline
}

// SetDependencyDeadlineForTest shortens the dependency deadline so tests of
// GTW-ACC-17 do not wait for the full deadline. It returns a function that
// restores it.
func SetDependencyDeadlineForTest(deadline time.Duration) func() {
	previous := dependencyDeadline
	dependencyDeadline = deadline
	return func() { dependencyDeadline = previous }
}

// dependencyContext returns the context for the control-plane calls of one
// access facade request: it ends at the request's dependency deadline, which
// is dependencyDeadline after started, the time the facade started to handle
// the request (GTW-ACC-17). A longer timeout of a client cannot extend it,
// because every client timeout is derived from this context. Database calls
// keep the request context, so the deadline never interrupts the request
// transaction.
func dependencyContext(ctx context.Context, started time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, started.Add(dependencyDeadline))
}

// dependencyCall times one control-plane call of an access facade request.
// The returned function logs the call at INFO with its duration, the part of
// the dependency deadline that was left when it started, and its outcome, so
// the logs show which hop is slow (GTW-ACC-17). It logs no subject, username,
// token, or other identity data.
func dependencyCall(deps context.Context, call, gatewayID string) func(failed bool) {
	callStarted := time.Now()
	budgetLeft := int64(-1)
	if deadline, ok := deps.Deadline(); ok {
		budgetLeft = deadline.Sub(callStarted).Milliseconds()
	}
	return func(failed bool) {
		outcome := "ok"
		switch {
		case !failed:
		case errors.Is(deps.Err(), context.DeadlineExceeded):
			outcome = "deadline_exceeded"
		case errors.Is(deps.Err(), context.Canceled):
			outcome = "canceled"
		default:
			outcome = "error"
		}
		slog.InfoContext(deps, "Access dependency call",
			"call", call, "gateway_id", gatewayID,
			"duration_ms", time.Since(callStarted).Milliseconds(),
			"budget_left_ms", budgetLeft, "outcome", outcome)
	}
}

// resolveManyBatch is the most usernames that one directory subject
// resolution may carry: the control plane refuses a larger ResolveUsers call.
const resolveManyBatch = 100

func SetDefaultWorkspaceBootstrapForTest(service defaultWorkspaceBootstrap.Service) {
	defaultWorkspaceBootstrapOverride = service
}

func SetGatewayLookupForTest(lookup gatewayLookup) {
	gatewayLookupOverride = lookup
}

type service struct {
	dao       daoService
	bindings  bindingService
	users     userDirectory
	directory DirectoryResolver
	locks     db.LockFactory
	gateways  gatewayLookup
	bootstrap defaultWorkspaceBootstrap.Service
}

func NewService(d daoService, bindings bindingService, userService userDirectory, resolver DirectoryResolver, locks db.LockFactory, gatewayService gatewayLookup, bootstrap defaultWorkspaceBootstrap.Service) Service {
	if resolver == nil {
		resolver = directory.Unconfigured{}
	}
	return &service{dao: d, bindings: bindings, users: userService, directory: resolver, locks: locks, gateways: gatewayService, bootstrap: bootstrap}
}

var _ Service = &service{}

// highestGatewayTier returns the highest gateway-scoped tier (owner > admin >
// user) among summaries for gatewayID, or "" if none. It considers only explicit
// gateway-scoped bindings.
func highestGatewayTier(summaries []rbac.BindingSummary, gatewayID string) string {
	best := ""
	for _, b := range summaries {
		if b.Scope != roleBindings.ScopeGateway || b.GatewayID == nil || *b.GatewayID != gatewayID {
			continue
		}
		t := roleNameToTier(b.RoleName)
		if t != "" && tierRank[t] > tierRank[best] {
			best = t
		}
	}
	return best
}

// userTier returns the user's highest gateway tier on gatewayID (owner > admin
// > user), or "" if the user has no gateway-scoped binding there. It reflects
// only explicit gateway-scoped bindings, so it is the correct reading of a
// target user's current tier. Authorization and capability decisions use
// callerTier instead, which also honors platform:admin.
func (s *service) userTier(ctx context.Context, userID, gatewayID string) (string, *APIError) {
	summaries, err := s.bindings.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return "", serverError("unable to resolve access")
	}
	return highestGatewayTier(summaries, gatewayID), nil
}

// callerTier returns the caller's EFFECTIVE management tier on gatewayID. A
// platform:admin is owner-equivalent on every gateway (GTW-ACC-08) even without a
// per-gateway binding, so it resolves to owner; this governs manage
// authorization (authorizeManage), directory search, and the capabilities
// reported to the console (List). Resolving a platform admin as owner here never
// creates a binding for the caller, so it confers no gateway login
// (security/rbac-enforcement.spec.md, OpenShell Role Bridge).
func (s *service) callerTier(ctx context.Context, userID, gatewayID string) (string, *APIError) {
	tier, _, aerr := s.callerAccess(ctx, userID, gatewayID)
	return tier, aerr
}

// callerAccess is callerTier plus the viewer that access rows are computed
// for: whether the caller is a platform:admin decides can_view_service_account
// (GTW-ACC-03). Both come from one read of the caller's bindings.
func (s *service) callerAccess(ctx context.Context, userID, gatewayID string) (string, accessViewer, *APIError) {
	summaries, err := s.bindings.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return "", accessViewer{}, serverError("unable to resolve access")
	}
	viewer := accessViewer{userID: userID}
	for _, b := range summaries {
		if b.RoleName == roles.RolePlatformAdmin {
			viewer.platformAdmin = true
			return TierOwner, viewer, nil
		}
	}
	return highestGatewayTier(summaries, gatewayID), viewer, nil
}

func (s *service) List(ctx context.Context, gatewayID, callerUserID string, opts ListOptions) ([]GrantItem, WorkspaceSummary, int64, Capabilities, *APIError) {
	started := time.Now()
	tier, viewer, aerr := s.callerAccess(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return nil, WorkspaceSummary{}, 0, Capabilities{}, aerr
	}
	allRowsOptions := opts
	allRowsOptions.Page = 1
	allRowsOptions.Size = 0
	rows, _, err := s.dao.list(ctx, gatewayID, allRowsOptions, viewer)
	if err != nil {
		return nil, WorkspaceSummary{}, 0, Capabilities{}, serverError("unable to list gateway access")
	}
	items := make([]GrantItem, 0, len(rows))
	// The list query reads the subjects of all PlatformServiceAccount rows, so
	// the list needs no lookup per account row (GTW-ACC-17).
	accountSubjects := make(map[string]string)
	for _, r := range rows {
		item := grantItemFromRow(r)
		item.Workspaces = []string{}
		items = append(items, item)
		if r.ServiceAccountID != nil && r.ServiceAccountSubject != nil {
			accountSubjects[r.UserID] = *r.ServiceAccountSubject
		}
	}
	summary := WorkspaceSummary{Names: []string{}, Visibility: defaultWorkspaceBootstrap.AvailableVisibility()}
	if len(items) > 0 || opts.Workspace != "" {
		deps, cancel := dependencyContext(ctx, started)
		visibility, aerr := s.enrichWorkspaceVisibility(ctx, deps, gatewayID, items, accountSubjects)
		cancel()
		if aerr != nil {
			// Without a workspace filter the access rows are still correct, so
			// show them and mark workspace data unavailable (GTW-BOOT-08.03).
			// A filtered request cannot be answered without workspace data.
			degraded, ok := defaultWorkspaceBootstrap.DegradedVisibility(aerr.Status, aerr.Code, aerr.Message)
			if !ok || opts.Workspace != "" {
				return nil, WorkspaceSummary{}, 0, Capabilities{}, aerr
			}
			for index := range items {
				items[index].Workspaces = []string{}
			}
			summary.Visibility = degraded
		} else {
			summary.Names = uniqueSortedWorkspaces(visibility.Workspaces)
			if opts.Workspace != "" && !containsWorkspace(summary.Names, opts.Workspace) {
				return nil, WorkspaceSummary{}, 0, Capabilities{}, validationProblem("workspace filter is not valid")
			}
			if opts.Workspace != "" {
				items = filterItemsByWorkspace(items, opts.Workspace)
			}
		}
	}
	caps := Capabilities{
		CallerRole:      tier,
		CanManageAccess: tier == TierOwner || tier == TierAdmin,
		CanManageOwners: tier == TierOwner,
	}
	total := int64(len(items))
	if opts.Size > 0 {
		start := (opts.Page - 1) * opts.Size
		if start < 0 || start >= len(items) {
			items = []GrantItem{}
		} else {
			end := start + opts.Size
			if end > len(items) {
				end = len(items)
			}
			items = items[start:end]
		}
	}
	return items, summary, total, caps, nil
}

// WorkspaceSummary carries the gateway-level workspace names for an access
// list and whether workspace data could be read.
type WorkspaceSummary struct {
	Names      []string
	Visibility defaultWorkspaceBootstrap.VisibilityStatus
}

// grantTarget is the resolved target of a grant. userID is empty for a person
// whom HyperShell has not provisioned yet.
type grantTarget struct {
	userID      string
	username    string
	email       string
	name        string
	subject     string
	subjectType string
	person      bool
}

// Grant gives a user or a PlatformServiceAccount a tier on the gateway
// (GTW-ACC-04). Its control-plane calls (realm validation and AddMember) run
// before it takes the gateway's access lock or writes anything, and end at the
// dependency deadline, so a slow control plane never makes another request
// wait (GTW-ACC-17). Under the lock it reads the target's tier again and
// applies GTW-ACC-08 and GTW-ACC-07 before it writes the RoleBinding.
func (s *service) Grant(ctx context.Context, gatewayID, callerUserID string, input GrantInput) (GrantItem, *APIError) {
	started := time.Now()
	if tierToRoleName(input.Role) == "" {
		return GrantItem{}, validationProblem("role must be one of owner, admin, user")
	}
	serviceAccountID := strings.TrimSpace(input.ServiceAccountID)
	if serviceAccountID != "" && strings.TrimSpace(input.Username) != "" {
		return GrantItem{}, validationProblem("give either username or service_account_id, not both")
	}
	if serviceAccountID == "" && strings.TrimSpace(input.Username) == "" {
		return GrantItem{}, validationProblem("username or service_account_id is required")
	}
	callerTier, _, aerr := s.callerAccess(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	if aerr := checkManage(callerTier, input.Role, ""); aerr != nil {
		return GrantItem{}, aerr
	}
	deps, cancel := dependencyContext(ctx, started)
	defer cancel()

	target, aerr := s.resolveGrantTarget(ctx, deps, gatewayID, serviceAccountID, input.Username)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	// Read the target's tier without the lock and apply the same rules as
	// under the lock, so AddMember runs only for a grant that will be written
	// unless a concurrent change happens (GTW-ACC-17).
	current := ""
	if target.userID != "" {
		if current, aerr = s.userTier(ctx, target.userID, gatewayID); aerr != nil {
			return GrantItem{}, aerr
		}
		if aerr := checkManage(callerTier, input.Role, current); aerr != nil {
			return GrantItem{}, aerr
		}
		if aerr := s.guardLastOwner(ctx, gatewayID, target.userID, input.Role); aerr != nil {
			return GrantItem{}, aerr
		}
	}
	bootstrapped := false
	if needsDefaultWorkspaceBootstrap(input.Role, current, input.SkipDefaultWorkspaceBootstrap) {
		if aerr := s.bootstrapDefaultWorkspace(ctx, deps, gatewayID, target.subject, target.subjectType); aerr != nil {
			return GrantItem{}, aerr
		}
		bootstrapped = true
	}

	targetUserID := target.userID
	if target.person {
		// Pre-provision the HyperShell User from the directory record (upsert by
		// username) after the control-plane calls, so the binding references a
		// real user_id and no row lock or profile lock waits on the control
		// plane (GTW-ACC-04, GTW-ACC-17).
		var uerr error
		targetUserID, uerr = s.users.UpsertByUsername(ctx, target.username, optStr(target.email), optStr(target.name))
		if uerr != nil {
			return GrantItem{}, serverError("unable to provision user record")
		}
	}

	release, aerr := s.lock(ctx, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	defer release()

	// A grant that converges an existing owner is a change, not a fresh grant
	// (GTW-ACC-10): re-run owner-tier gating under the lock now that the target's
	// current tier is known, so an admin cannot demote or alter an owner (GTW-ACC-08).
	current, aerr = s.userTier(ctx, targetUserID, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	viewer, aerr := s.authorizeManage(ctx, callerUserID, gatewayID, input.Role, current)
	if aerr != nil {
		return GrantItem{}, aerr
	}

	// A grant that converges an existing owner to a lower tier is a change
	// (GTW-ACC-10); apply last-owner protection.
	if aerr := s.guardLastOwner(ctx, gatewayID, targetUserID, input.Role); aerr != nil {
		return GrantItem{}, aerr
	}
	if !bootstrapped && needsDefaultWorkspaceBootstrap(input.Role, current, input.SkipDefaultWorkspaceBootstrap) {
		return GrantItem{}, accessChangedConcurrently()
	}
	if _, serr := s.bindings.SetGatewayRole(ctx, targetUserID, gatewayID, tierToRoleName(input.Role)); serr != nil {
		return GrantItem{}, fromServiceError(serr)
	}
	return s.grantItem(ctx, gatewayID, targetUserID, viewer)
}

// resolveGrantTarget finds the user or PlatformServiceAccount that a grant
// names, without a database write. The realm validation of a person is a
// control-plane call and uses deps (GTW-ACC-04, GTW-ACC-17).
func (s *service) resolveGrantTarget(ctx, deps context.Context, gatewayID, serviceAccountID, username string) (grantTarget, *APIError) {
	if serviceAccountID != "" {
		// The account user already exists, and Keycloak holds its identity, so
		// the realm directory is not asked (PLAT-PSA-09).
		identity, aerr := resolvePlatformAccount(ctx, serviceAccountID)
		if aerr != nil {
			return grantTarget{}, aerr
		}
		return grantTarget{
			userID: identity.UserID, subject: identity.Subject,
			subjectType: defaultWorkspaceBootstrap.SubjectTypeServiceAccount,
		}, nil
	}
	// Resolve the identity against the Keycloak realm before any write (GTW-ACC-04).
	// Unknown -> 404, no pre-provision and no binding.
	done := dependencyCall(deps, "realm_validation", gatewayID)
	dirUser, found, derr := s.directory.Resolve(deps, username)
	done(derr != nil)
	if derr != nil {
		if errors.Is(derr, ErrDirectoryUnavailable) {
			return grantTarget{}, serviceUnavailable("the identity directory is not available")
		}
		return grantTarget{}, serviceUnavailable("directory lookup failed")
	}
	if !found {
		return grantTarget{}, notFound(fmt.Sprintf("user %q was not found in the identity directory and cannot be granted access", username))
	}
	target := grantTarget{
		username: strings.ToLower(dirUser.Username), email: dirUser.Email, name: dirUser.Name,
		subject: dirUser.Subject, subjectType: defaultWorkspaceBootstrap.SubjectTypeUser, person: true,
	}
	existing, svcErr := s.users.GetByUsername(ctx, target.username)
	switch {
	case svcErr == nil:
		target.userID = existing.ID
	case svcErr.Is404():
	default:
		return grantTarget{}, serverError("unable to resolve target user")
	}
	return target, nil
}

// needsDefaultWorkspaceBootstrap reports whether a change to newTier from
// current must add the target to the default workspace first (GTW-BOOT-03).
func needsDefaultWorkspaceBootstrap(newTier, current string, skip bool) bool {
	return newTier == TierUser && current != TierUser && !skip
}

// accessChangedConcurrently is the answer when the tier read under the lock
// needs an AddMember call that the request did not make (GTW-ACC-17).
func accessChangedConcurrently() *APIError {
	return conflictErr("the access of this user changed during the request; retry the request")
}

// ChangeRole changes a user's tier in place (GTW-ACC-05). It follows the grant
// rules of GTW-ACC-17: the subject resolution and AddMember of a change to the
// user tier run before the lock and end at the dependency deadline; under the
// lock the target's tier is read again and GTW-ACC-08 and GTW-ACC-07 apply.
func (s *service) ChangeRole(ctx context.Context, gatewayID, callerUserID, targetUserID, tier string) (GrantItem, *APIError) {
	started := time.Now()
	if tierToRoleName(tier) == "" {
		return GrantItem{}, validationProblem("role must be one of owner, admin, user")
	}
	current, aerr := s.userTier(ctx, targetUserID, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	if current == "" {
		return GrantItem{}, notFound("user has no access to this gateway")
	}
	if _, aerr := s.authorizeManage(ctx, callerUserID, gatewayID, tier, current); aerr != nil {
		return GrantItem{}, aerr
	}
	if aerr := s.guardLastOwner(ctx, gatewayID, targetUserID, tier); aerr != nil {
		return GrantItem{}, aerr
	}
	bootstrapped := false
	if needsDefaultWorkspaceBootstrap(tier, current, false) {
		deps, cancel := dependencyContext(ctx, started)
		defer cancel()
		subject, subjectType, aerr := s.subjectForUser(ctx, deps, gatewayID, targetUserID)
		if aerr != nil {
			return GrantItem{}, aerr
		}
		if aerr := s.bootstrapDefaultWorkspace(ctx, deps, gatewayID, subject, subjectType); aerr != nil {
			return GrantItem{}, aerr
		}
		bootstrapped = true
	}

	release, aerr := s.lock(ctx, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	defer release()

	current, aerr = s.userTier(ctx, targetUserID, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	if current == "" {
		return GrantItem{}, notFound("user has no access to this gateway")
	}
	viewer, aerr := s.authorizeManage(ctx, callerUserID, gatewayID, tier, current)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	if aerr := s.guardLastOwner(ctx, gatewayID, targetUserID, tier); aerr != nil {
		return GrantItem{}, aerr
	}
	if !bootstrapped && needsDefaultWorkspaceBootstrap(tier, current, false) {
		return GrantItem{}, accessChangedConcurrently()
	}
	if _, serr := s.bindings.SetGatewayRole(ctx, targetUserID, gatewayID, tierToRoleName(tier)); serr != nil {
		return GrantItem{}, fromServiceError(serr)
	}
	return s.grantItem(ctx, gatewayID, targetUserID, viewer)
}

func (s *service) Revoke(ctx context.Context, gatewayID, callerUserID, targetUserID string) *APIError {
	release, aerr := s.lock(ctx, gatewayID)
	if aerr != nil {
		return aerr
	}
	defer release()

	current, aerr := s.userTier(ctx, targetUserID, gatewayID)
	if aerr != nil {
		return aerr
	}
	if current == "" {
		return notFound("user has no access to this gateway")
	}
	// Revoking to no access is an owner-tier operation when the target is an
	// owner (the "new tier" is none, i.e. not owner).
	if _, aerr := s.authorizeManage(ctx, callerUserID, gatewayID, "", current); aerr != nil {
		return aerr
	}
	if aerr := s.guardLastOwner(ctx, gatewayID, targetUserID, ""); aerr != nil {
		return aerr
	}
	if _, serr := s.bindings.RevokeGatewayAccess(ctx, targetUserID, gatewayID); serr != nil {
		return fromServiceError(serr)
	}
	return nil
}

func (s *service) SearchDirectory(ctx context.Context, gatewayID, callerUserID, query string) ([]DirectoryCandidate, *APIError) {
	started := time.Now()
	tier, aerr := s.callerTier(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return nil, aerr
	}
	if tier != TierOwner && tier != TierAdmin {
		return nil, forbidden("only gateway owners and admins can search the directory")
	}
	deps, cancel := dependencyContext(ctx, started)
	defer cancel()
	done := dependencyCall(deps, "directory_search", gatewayID)
	candidates, err := directory.Search(deps, s.directory, query)
	done(err != nil)
	if err != nil {
		if errors.Is(err, directory.ErrUnavailable) {
			return nil, serviceUnavailable("the identity directory is not available")
		}
		return nil, serviceUnavailable("directory search failed")
	}
	out := make([]DirectoryCandidate, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, DirectoryCandidate(c))
	}
	return out, nil
}

// LookupServiceAccount finds one PlatformServiceAccount by its exact client ID
// so that a caller can confirm the account and its state before a grant
// (GTW-ACC-16). The account may be owned by anyone. Authorization is checked
// before the client ID is validated or looked up, and the lookup changes
// nothing.
func (s *service) LookupServiceAccount(ctx context.Context, gatewayID, callerUserID, clientID string) (ServiceAccountLookup, *APIError) {
	tier, aerr := s.callerTier(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return ServiceAccountLookup{}, aerr
	}
	if tier != TierOwner && tier != TierAdmin {
		return ServiceAccountLookup{}, forbidden("only gateway owners and admins can look up a platform service account")
	}
	if strings.TrimSpace(clientID) == "" {
		return ServiceAccountLookup{}, validationProblem("client_id is required")
	}
	// An exact, case-sensitive match only. A malformed or partial value
	// matches no account and is reported the same as an unknown one.
	row, found, err := s.dao.serviceAccountByClientID(ctx, clientID)
	if err != nil {
		slog.ErrorContext(ctx, "platform service account lookup by client ID failed", "gateway_id", gatewayID, "error", err)
		return ServiceAccountLookup{}, serverError("unable to look up the platform service account")
	}
	if !found {
		return ServiceAccountLookup{}, notFound("no platform service account has this client ID")
	}
	result := ServiceAccountLookup{ID: row.ID, Name: row.Name, Status: row.Status}
	if row.UserID != nil && *row.UserID != "" {
		current, aerr := s.userTier(ctx, *row.UserID, gatewayID)
		if aerr != nil {
			return ServiceAccountLookup{}, aerr
		}
		result.HasAccess, result.Role = current != "", current
	}
	return result, nil
}

// resolvePlatformAccount returns the identity of an active
// PlatformServiceAccount. An unknown or deleted account is 404.
func resolvePlatformAccount(ctx context.Context, serviceAccountID string) (rbac.PlatformAccountIdentity, *APIError) {
	accounts := rbac.PlatformAccounts()
	if accounts == nil {
		return rbac.PlatformAccountIdentity{}, serviceUnavailable("platform service accounts are not available")
	}
	identity, found, err := accounts.ByAccountID(ctx, serviceAccountID)
	if err != nil {
		return rbac.PlatformAccountIdentity{}, serverError("unable to resolve the platform service account")
	}
	if !found {
		return rbac.PlatformAccountIdentity{}, notFound(fmt.Sprintf("platform service account %q was not found and cannot be granted access", serviceAccountID))
	}
	if !identity.Active {
		return rbac.PlatformAccountIdentity{}, conflictErr("the platform service account is not ready or is disabled")
	}
	return identity, nil
}

// subjectForUser returns the OIDC subject of a grant target and whether it is
// a user or a service account. The realm directory holds no service accounts,
// so an account user is resolved from its PlatformServiceAccount.
// The directory resolution is a control-plane call and uses deps (GTW-ACC-17).
func (s *service) subjectForUser(ctx, deps context.Context, gatewayID, userID string) (string, string, *APIError) {
	user, svcErr := s.users.Get(ctx, userID)
	if svcErr != nil {
		return "", "", serverError("unable to resolve target user")
	}
	if rbac.IsPlatformServiceAccountUsername(user.Username) {
		accounts := rbac.PlatformAccounts()
		if accounts == nil {
			return "", "", serviceUnavailable("platform service accounts are not available")
		}
		identity, found, err := accounts.ByUserID(ctx, userID)
		if err != nil || !found || identity.Subject == "" {
			return "", "", serviceUnavailable("unable to resolve the service account's OIDC subject")
		}
		return identity.Subject, defaultWorkspaceBootstrap.SubjectTypeServiceAccount, nil
	}
	done := dependencyCall(deps, "subject_resolution", gatewayID)
	dirUser, found, err := s.directory.Resolve(deps, user.Username)
	done(err != nil)
	if err != nil || !found || dirUser.Subject == "" {
		return "", "", serviceUnavailable("unable to resolve the target user's OIDC subject")
	}
	return dirUser.Subject, defaultWorkspaceBootstrap.SubjectTypeUser, nil
}

// bootstrapDefaultWorkspace adds the subject to the gateway's default
// workspace. The AddMember call uses deps, so it ends at the dependency
// deadline (GTW-ACC-17, GTW-BOOT-10). Database reads use ctx.
func (s *service) bootstrapDefaultWorkspace(ctx, deps context.Context, gatewayID, subject, subjectType string) *APIError {
	if s.bootstrap == nil || s.gateways == nil {
		return serviceUnavailable("default-workspace bootstrap is unavailable")
	}
	gateway, svcErr := s.gateways.Get(ctx, gatewayID)
	if svcErr != nil {
		return fromGatewayServiceError(svcErr)
	}
	if !gateways.IsProvisioningConditionComplete(
		gateway.ProvisioningConditions, gateways.ConditionDefaultWorkspaceBootstrapReady,
	) {
		return nil
	}
	var oidc struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
		Audience string `json:"audience"`
	}
	if gateway.Oidc == nil || json.Unmarshal([]byte(*gateway.Oidc), &oidc) != nil ||
		oidc.Issuer == "" || oidc.ClientID == "" || oidc.Audience == "" {
		return conflictErr("gateway OIDC client is not ready")
	}
	endpoint := ""
	if gateway.RouteAddress != nil {
		endpoint = gatewayEndpoint(*gateway.RouteAddress)
	}
	done := dependencyCall(deps, "add_member", gatewayID)
	problem := s.bootstrap.Bootstrap(deps, defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID, Subject: subject,
		SubjectType: subjectType, Role: "user",
	})
	done(problem != nil)
	return fromBootstrapProblem(problem)
}

// enrichWorkspaceVisibility fills the workspaces of the user-tier rows. It
// makes at most one directory subject resolution, for all people together, and
// one workspace-visibility lookup, both ended by deps at the dependency
// deadline. accountSubjects maps the user ID of each PlatformServiceAccount row
// to its stored subject, read by the list query itself (GTW-ACC-17). Database
// reads use ctx.
func (s *service) enrichWorkspaceVisibility(ctx, deps context.Context, gatewayID string, items []GrantItem, accountSubjects map[string]string) (defaultWorkspaceBootstrap.WorkspaceVisibility, *APIError) {
	if s.bootstrap == nil || s.gateways == nil {
		return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("workspace visibility is unavailable")
	}
	gateway, svcErr := s.gateways.Get(ctx, gatewayID)
	if svcErr != nil {
		return defaultWorkspaceBootstrap.WorkspaceVisibility{}, fromGatewayServiceError(svcErr)
	}
	if !gateways.IsProvisioningConditionComplete(
		gateway.ProvisioningConditions, gateways.ConditionDefaultWorkspaceBootstrapReady,
	) {
		return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("workspace visibility is unavailable")
	}
	var oidc struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
		Audience string `json:"audience"`
	}
	if gateway.Oidc == nil || json.Unmarshal([]byte(*gateway.Oidc), &oidc) != nil ||
		oidc.Issuer == "" || oidc.ClientID == "" || oidc.Audience == "" {
		return defaultWorkspaceBootstrap.WorkspaceVisibility{}, conflictErr("gateway OIDC client is not ready")
	}
	endpoint := ""
	if gateway.RouteAddress != nil {
		endpoint = gatewayEndpoint(*gateway.RouteAddress)
	}

	usernames := make([]string, 0)
	subjectsByUsername := make(map[string]string, len(items))
	for index := range items {
		if items[index].Role != TierUser {
			continue
		}
		// A service account is not in the user directory; its subject is
		// stored with the account (PLAT-PSA-10) and read by the list query.
		if items[index].ServiceAccountID != nil {
			subject := accountSubjects[items[index].UserID]
			if subject == "" {
				return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
			}
			subjectsByUsername[strings.ToLower(items[index].Username)] = subject
			continue
		}
		usernames = append(usernames, items[index].Username)
	}
	if len(usernames) > 0 {
		// The control plane resolves at most resolveManyBatch usernames per
		// call, so a list makes one resolution per batch (GTW-ACC-17).
		for start := 0; start < len(usernames); start += resolveManyBatch {
			end := min(start+resolveManyBatch, len(usernames))
			done := dependencyCall(deps, "subject_resolution", gatewayID)
			users, err := s.directory.ResolveMany(deps, usernames[start:end])
			done(err != nil)
			if err != nil {
				return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
			}
			for _, user := range users {
				if user.Subject != "" {
					subjectsByUsername[strings.ToLower(user.Username)] = user.Subject
				}
			}
		}
		for _, username := range usernames {
			if _, found := subjectsByUsername[strings.ToLower(username)]; !found {
				return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
			}
		}
	}

	done := dependencyCall(deps, "workspace_visibility", gatewayID)
	visibility, problem := s.bootstrap.ListWorkspaceVisibility(deps, defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID,
	})
	done(problem != nil)
	if problem != nil {
		return defaultWorkspaceBootstrap.WorkspaceVisibility{}, fromBootstrapProblem(problem)
	}
	workspacesBySubject := make(map[string][]string)
	for _, membership := range visibility.Memberships {
		workspacesBySubject[membership.Subject] = append(workspacesBySubject[membership.Subject], membership.Workspace)
	}
	for index := range items {
		if items[index].Role != TierUser {
			continue
		}
		subject := subjectsByUsername[strings.ToLower(items[index].Username)]
		workspaces := append([]string(nil), workspacesBySubject[subject]...)
		sort.Strings(workspaces)
		items[index].Workspaces = workspaces
	}
	return visibility, nil
}

func uniqueSortedWorkspaces(workspaces []string) []string {
	unique := make(map[string]struct{}, len(workspaces))
	for _, workspace := range workspaces {
		if workspace != "" {
			unique[workspace] = struct{}{}
		}
	}
	result := make([]string, 0, len(unique))
	for workspace := range unique {
		result = append(result, workspace)
	}
	sort.Strings(result)
	return result
}

func containsWorkspace(workspaces []string, workspace string) bool {
	for _, candidate := range workspaces {
		if candidate == workspace {
			return true
		}
	}
	return false
}

func filterItemsByWorkspace(items []GrantItem, workspace string) []GrantItem {
	filtered := make([]GrantItem, 0, len(items))
	for _, item := range items {
		if item.Role != TierUser || containsWorkspace(item.Workspaces, workspace) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func fromBootstrapProblem(problem *defaultWorkspaceBootstrap.APIError) *APIError {
	if problem == nil {
		return nil
	}
	return &APIError{Status: problem.Status, Code: problem.Code, Message: problem.Message}
}

func gatewayEndpoint(routeAddress string) string {
	endpoint := strings.TrimSpace(routeAddress)
	if strings.HasPrefix(endpoint, "grpcs://") {
		return "https://" + strings.TrimPrefix(endpoint, "grpcs://")
	}
	if strings.HasPrefix(endpoint, "grpc://") {
		return "http://" + strings.TrimPrefix(endpoint, "grpc://")
	}
	return endpoint
}

// authorizeManage enforces GTW-ACC-08: the caller must be owner or admin, and any
// operation touching the Owner tier (assigning owner, or changing/revoking a
// user who currently holds owner) requires the caller to be an owner.
// newTier is "" for revoke; currentTier is "" for a fresh grant.
// It returns the caller as the viewer of the resulting access row.
func (s *service) authorizeManage(ctx context.Context, callerUserID, gatewayID, newTier, currentTier string) (accessViewer, *APIError) {
	caller, viewer, aerr := s.callerAccess(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return accessViewer{}, aerr
	}
	if aerr := checkManage(caller, newTier, currentTier); aerr != nil {
		return accessViewer{}, aerr
	}
	return viewer, nil
}

// checkManage applies GTW-ACC-08 to a caller whose effective tier is known.
func checkManage(caller, newTier, currentTier string) *APIError {
	if caller != TierOwner && caller != TierAdmin {
		return forbidden("only gateway owners and admins can manage access")
	}
	if (newTier == TierOwner || currentTier == TierOwner) && caller != TierOwner {
		return forbidden("only gateway owners can assign, change, or revoke the owner role")
	}
	return nil
}

// guardLastOwner rejects an operation (demote or revoke) that would remove the
// last remaining owner (GTW-ACC-07). newTier is "" for revoke.
func (s *service) guardLastOwner(ctx context.Context, gatewayID, targetUserID, newTier string) *APIError {
	if newTier == TierOwner {
		return nil
	}
	owners, err := s.dao.ownerUserIDs(ctx, gatewayID)
	if err != nil {
		return serverError("unable to evaluate gateway owners")
	}
	isOwner := false
	for _, id := range owners {
		if id == targetUserID {
			isOwner = true
			break
		}
	}
	if !isOwner || newTier == TierOwner {
		return nil
	}
	if len(owners) <= 1 {
		return conflictErr("this gateway must keep at least one owner; assign another owner before demoting or removing this one")
	}
	return nil
}

func (s *service) grantItem(ctx context.Context, gatewayID, userID string, viewer accessViewer) (GrantItem, *APIError) {
	row, found, err := s.dao.getForUser(ctx, gatewayID, userID, viewer)
	if err != nil {
		return GrantItem{}, serverError("unable to load grant")
	}
	if !found {
		return GrantItem{}, serverError("grant not found after write")
	}
	return grantItemFromRow(row), nil
}

func grantItemFromRow(r accessRow) GrantItem {
	return GrantItem{
		RoleBindingID:         r.RoleBindingID,
		UserID:                r.UserID,
		Username:              r.Username,
		Name:                  r.Name,
		Email:                 r.Email,
		Role:                  roleNameToTier(r.RoleName),
		GrantedAt:             r.GrantedAt,
		Workspaces:            []string{},
		ServiceAccountID:      r.ServiceAccountID,
		ClientID:              r.ClientID,
		CanViewServiceAccount: r.CanViewServiceAccount,
	}
}

func (s *service) lock(ctx context.Context, gatewayID string) (func(), *APIError) {
	if s.locks == nil {
		return func() {}, nil
	}
	owner, err := s.locks.NewAdvisoryLock(ctx, roleBindings.GatewayAccessLockID(gatewayID), roleBindings.GatewayAccessLockType)
	if err != nil {
		return nil, serverError("unable to acquire access lock")
	}
	return func() { s.locks.Unlock(ctx, owner) }, nil
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
