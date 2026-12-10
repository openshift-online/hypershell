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
	// WorkspaceCreator grants the automation workspace creation described in
	// GTW-ACC-17. Nil leaves an existing flag unchanged.
	WorkspaceCreator *bool
}

// ChangeRoleInput is one access change (GTW-ACC-05). Role is empty when the
// caller changes only the workspace creator flag (GTW-ACC-17).
type ChangeRoleInput struct {
	Role             string
	WorkspaceCreator *bool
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
	// WorkspaceCreator reports the automation workspace creation grant
	// (GTW-ACC-17). Always false for people and for owner and admin rows.
	WorkspaceCreator bool
	// CanViewServiceAccount is true when the caller may read the
	// PlatformServiceAccount (PLAT-PSA-06). It is nil for people (GTW-ACC-03).
	CanViewServiceAccount *bool
}

// OwnedWorkspaceItem is one workspace an automation identity created on the
// gateway (GTW-ACC-17).
type OwnedWorkspaceItem struct {
	GatewayID string
	UserID    string
	Workspace string
	CreatedAt time.Time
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
	workspaceCreatorGrant(context.Context, string, string) (bool, error)
	workspaceCreators(context.Context, string) (map[string]bool, error)
	setWorkspaceCreator(context.Context, string, string) error
	clearWorkspaceCreator(context.Context, string, string) error
	ownedWorkspaceByUser(context.Context, string, string) ([]OwnedWorkspace, error)
	ownedWorkspaceByName(context.Context, string, string) (OwnedWorkspace, bool, error)
	recordOwnedWorkspace(context.Context, string, string, string) (OwnedWorkspace, error)
}

type Service interface {
	List(ctx context.Context, gatewayID, callerUserID string, opts ListOptions) ([]GrantItem, WorkspaceSummary, int64, Capabilities, *APIError)
	Grant(ctx context.Context, gatewayID, callerUserID string, input GrantInput) (GrantItem, *APIError)
	ChangeRole(ctx context.Context, gatewayID, callerUserID, targetUserID string, input ChangeRoleInput) (GrantItem, *APIError)
	Revoke(ctx context.Context, gatewayID, callerUserID, targetUserID string) *APIError
	SearchDirectory(ctx context.Context, gatewayID, callerUserID, query string) ([]DirectoryCandidate, *APIError)
	LookupServiceAccount(ctx context.Context, gatewayID, callerUserID, clientID string) (ServiceAccountLookup, *APIError)
	// CreateOwnedWorkspace creates one workspace for the calling automation
	// identity and records its ownership (GTW-ACC-17). Created is false when the
	// caller already owned the name, which makes the request idempotent.
	CreateOwnedWorkspace(ctx context.Context, gatewayID, callerUserID, workspace string) (OwnedWorkspaceItem, bool, *APIError)
	// ListOwnedWorkspaces lists the workspaces the caller created on the gateway.
	ListOwnedWorkspaces(ctx context.Context, gatewayID, callerUserID string) ([]OwnedWorkspaceItem, *APIError)
	// GetOwnedWorkspace returns one workspace the caller created.
	GetOwnedWorkspace(ctx context.Context, gatewayID, callerUserID, workspace string) (OwnedWorkspaceItem, *APIError)
}

var (
	defaultWorkspaceBootstrapOverride defaultWorkspaceBootstrap.Service
	gatewayLookupOverride             gatewayLookup
)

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
	creators, err := s.dao.workspaceCreators(ctx, gatewayID)
	if err != nil {
		return nil, WorkspaceSummary{}, 0, Capabilities{}, serverError("unable to list gateway access")
	}
	items := make([]GrantItem, 0, len(rows))
	for _, r := range rows {
		item := grantItemFromRow(r)
		item.Workspaces = []string{}
		item.WorkspaceCreator = r.RoleName == roles.RoleGatewayViewer && creators[r.UserID]
		items = append(items, item)
	}
	summary := WorkspaceSummary{Names: []string{}, Visibility: defaultWorkspaceBootstrap.AvailableVisibility()}
	if len(items) > 0 || opts.Workspace != "" {
		visibility, aerr := s.enrichWorkspaceVisibility(ctx, gatewayID, items)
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

func (s *service) Grant(ctx context.Context, gatewayID, callerUserID string, input GrantInput) (GrantItem, *APIError) {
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
	if input.WorkspaceCreator != nil && *input.WorkspaceCreator {
		// GTW-ACC-17: only a user-tier service account can hold the flag. The
		// service-account half is checked below, once the target is resolved.
		if input.Role != TierUser {
			return GrantItem{}, validationProblem("workspace_creator requires the user role")
		}
		if serviceAccountID == "" {
			return GrantItem{}, validationProblem("workspace_creator requires a platform service account target")
		}
	}
	if _, aerr := s.authorizeManage(ctx, callerUserID, gatewayID, input.Role, ""); aerr != nil {
		return GrantItem{}, aerr
	}

	var targetUserID, subject string
	subjectType := defaultWorkspaceBootstrap.SubjectTypeUser
	if serviceAccountID != "" {
		// The account user already exists, and Keycloak holds its identity, so
		// the realm directory is not asked (PLAT-PSA-09).
		identity, aerr := resolvePlatformAccount(ctx, serviceAccountID)
		if aerr != nil {
			return GrantItem{}, aerr
		}
		targetUserID, subject = identity.UserID, identity.Subject
		subjectType = defaultWorkspaceBootstrap.SubjectTypeServiceAccount
	} else {
		// Resolve the identity against the Keycloak realm before any write (GTW-ACC-04).
		// Unknown -> 404, no pre-provision and no binding.
		dirUser, found, derr := s.directory.Resolve(ctx, input.Username)
		if derr != nil {
			if errors.Is(derr, ErrDirectoryUnavailable) {
				return GrantItem{}, serviceUnavailable("the identity directory is not available")
			}
			return GrantItem{}, serviceUnavailable("directory lookup failed")
		}
		if !found {
			return GrantItem{}, notFound(fmt.Sprintf("user %q was not found in the identity directory and cannot be granted access", input.Username))
		}

		// Pre-provision the HyperShell User from the directory record (upsert by
		// username), so the binding references a real user_id and the control plane
		// can resolve the Keycloak user by username.
		var uerr error
		targetUserID, uerr = s.users.UpsertByUsername(ctx, strings.ToLower(dirUser.Username), optStr(dirUser.Email), optStr(dirUser.Name))
		if uerr != nil {
			return GrantItem{}, serverError("unable to provision user record")
		}
		subject = dirUser.Subject
	}

	release, aerr := s.lock(ctx, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	defer release()

	// A grant that converges an existing owner is a change, not a fresh grant
	// (GTW-ACC-10): re-run owner-tier gating under the lock now that the target's
	// current tier is known, so an admin cannot demote or alter an owner (GTW-ACC-08).
	current, aerr := s.userTier(ctx, targetUserID, gatewayID)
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
	if input.Role == TierUser && current != TierUser && !input.SkipDefaultWorkspaceBootstrap {
		if aerr := s.bootstrapDefaultWorkspace(ctx, gatewayID, subject, subjectType); aerr != nil {
			return GrantItem{}, aerr
		}
	}
	if _, serr := s.bindings.SetGatewayRole(ctx, targetUserID, gatewayID, tierToRoleName(input.Role)); serr != nil {
		return GrantItem{}, fromServiceError(serr)
	}
	if aerr := s.applyWorkspaceCreator(ctx, gatewayID, targetUserID, input.Role, input.WorkspaceCreator); aerr != nil {
		return GrantItem{}, aerr
	}
	return s.grantItem(ctx, gatewayID, targetUserID, viewer)
}

func (s *service) ChangeRole(ctx context.Context, gatewayID, callerUserID, targetUserID string, input ChangeRoleInput) (GrantItem, *APIError) {
	tier := input.Role
	if tier != "" && tierToRoleName(tier) == "" {
		return GrantItem{}, validationProblem("role must be one of owner, admin, user")
	}
	if tier == "" && input.WorkspaceCreator == nil {
		return GrantItem{}, validationProblem("give a role, workspace_creator, or both")
	}
	release, aerr := s.lock(ctx, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	defer release()

	current, aerr := s.userTier(ctx, targetUserID, gatewayID)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	if current == "" {
		return GrantItem{}, notFound("user has no access to this gateway")
	}
	// A request that changes only the flag keeps the current tier for both
	// authorization and the write.
	if tier == "" {
		tier = current
	}
	viewer, aerr := s.authorizeManage(ctx, callerUserID, gatewayID, tier, current)
	if aerr != nil {
		return GrantItem{}, aerr
	}
	if input.WorkspaceCreator != nil && *input.WorkspaceCreator {
		if tier != TierUser {
			return GrantItem{}, validationProblem("workspace_creator requires the user role")
		}
		isAccount, aerr := s.isServiceAccountTarget(ctx, targetUserID)
		if aerr != nil {
			return GrantItem{}, aerr
		}
		if !isAccount {
			return GrantItem{}, validationProblem("workspace_creator requires a platform service account target")
		}
	}
	if aerr := s.guardLastOwner(ctx, gatewayID, targetUserID, tier); aerr != nil {
		return GrantItem{}, aerr
	}
	if tier == TierUser && current != TierUser {
		subject, subjectType, aerr := s.subjectForUser(ctx, targetUserID)
		if aerr != nil {
			return GrantItem{}, aerr
		}
		if aerr := s.bootstrapDefaultWorkspace(ctx, gatewayID, subject, subjectType); aerr != nil {
			return GrantItem{}, aerr
		}
	}
	if input.Role != "" && tier != current {
		if _, serr := s.bindings.SetGatewayRole(ctx, targetUserID, gatewayID, tierToRoleName(tier)); serr != nil {
			return GrantItem{}, fromServiceError(serr)
		}
	}
	if aerr := s.applyWorkspaceCreator(ctx, gatewayID, targetUserID, tier, input.WorkspaceCreator); aerr != nil {
		return GrantItem{}, aerr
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
	// The account loses any workspace creator grant and its ownership records;
	// the workspaces themselves stay on the gateway (GTW-ACC-17).
	if err := s.dao.clearWorkspaceCreator(ctx, gatewayID, targetUserID); err != nil {
		slog.ErrorContext(ctx, "Unable to release workspace ownership after revoke", "gateway_id", gatewayID, "error", err)
		return serverError("unable to release the account's workspace ownership")
	}
	return nil
}

func (s *service) SearchDirectory(ctx context.Context, gatewayID, callerUserID, query string) ([]DirectoryCandidate, *APIError) {
	tier, aerr := s.callerTier(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return nil, aerr
	}
	if tier != TierOwner && tier != TierAdmin {
		return nil, forbidden("only gateway owners and admins can search the directory")
	}
	candidates, err := directory.Search(ctx, s.directory, query)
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
func (s *service) subjectForUser(ctx context.Context, userID string) (string, string, *APIError) {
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
	dirUser, found, err := s.directory.Resolve(ctx, user.Username)
	if err != nil || !found || dirUser.Subject == "" {
		return "", "", serviceUnavailable("unable to resolve the target user's OIDC subject")
	}
	return dirUser.Subject, defaultWorkspaceBootstrap.SubjectTypeUser, nil
}

// isServiceAccountTarget reports whether the target user is a
// PlatformServiceAccount's account user, which is the only kind of identity that
// may hold the workspace creator grant (GTW-ACC-17).
func (s *service) isServiceAccountTarget(ctx context.Context, userID string) (bool, *APIError) {
	user, svcErr := s.users.Get(ctx, userID)
	if svcErr != nil {
		return false, serverError("unable to resolve target user")
	}
	return rbac.IsPlatformServiceAccountUsername(user.Username), nil
}

// applyWorkspaceCreator converges one grant's workspace creator flag
// (GTW-ACC-17). A tier other than user clears the flag and releases the
// account's ownership records; a nil request leaves the flag as it is.
func (s *service) applyWorkspaceCreator(ctx context.Context, gatewayID, userID, tier string, requested *bool) *APIError {
	if tier != TierUser {
		if err := s.dao.clearWorkspaceCreator(ctx, gatewayID, userID); err != nil {
			slog.ErrorContext(ctx, "Unable to clear workspace creator grant", "gateway_id", gatewayID, "error", err)
			return serverError("unable to clear the workspace creator grant")
		}
		return nil
	}
	if requested == nil {
		return nil
	}
	if *requested {
		if err := s.dao.setWorkspaceCreator(ctx, gatewayID, userID); err != nil {
			slog.ErrorContext(ctx, "Unable to store workspace creator grant", "gateway_id", gatewayID, "error", err)
			return serverError("unable to store the workspace creator grant")
		}
		return nil
	}
	// Clearing the flag also releases the names the account owned, so a later
	// grant does not inherit them (GTW-ACC-17).
	if err := s.dao.clearWorkspaceCreator(ctx, gatewayID, userID); err != nil {
		slog.ErrorContext(ctx, "Unable to clear workspace creator grant", "gateway_id", gatewayID, "error", err)
		return serverError("unable to clear the workspace creator grant")
	}
	return nil
}

// gatewayWorkspaceInput assembles the gateway details the control plane needs to
// act on the gateway as its bootstrap admin. It returns false when the gateway
// has not completed the bootstrap admin condition, so a caller can refuse rather
// than call a gateway that cannot serve the request.
func (s *service) gatewayWorkspaceInput(ctx context.Context, gatewayID string) (defaultWorkspaceBootstrap.Input, bool, *APIError) {
	if s.bootstrap == nil || s.gateways == nil {
		return defaultWorkspaceBootstrap.Input{}, false, serviceUnavailable("workspace operations are unavailable")
	}
	gateway, svcErr := s.gateways.Get(ctx, gatewayID)
	if svcErr != nil {
		return defaultWorkspaceBootstrap.Input{}, false, fromGatewayServiceError(svcErr)
	}
	if !gateways.IsProvisioningConditionComplete(
		gateway.ProvisioningConditions, gateways.ConditionDefaultWorkspaceBootstrapReady,
	) {
		return defaultWorkspaceBootstrap.Input{}, false, nil
	}
	var oidc struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
		Audience string `json:"audience"`
	}
	if gateway.Oidc == nil || json.Unmarshal([]byte(*gateway.Oidc), &oidc) != nil ||
		oidc.Issuer == "" || oidc.ClientID == "" || oidc.Audience == "" {
		return defaultWorkspaceBootstrap.Input{}, false, conflictErr("gateway OIDC client is not ready")
	}
	endpoint := ""
	if gateway.RouteAddress != nil {
		endpoint = gatewayEndpoint(*gateway.RouteAddress)
	}
	return defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID,
	}, true, nil
}

// CreateOwnedWorkspace creates one workspace for the calling automation identity
// and records the ownership (GTW-ACC-17). HyperShell performs the create with the
// gateway bootstrap admin, so the account itself never holds the gateway admin
// role; the account becomes the workspace's admin member instead.
func (s *service) CreateOwnedWorkspace(ctx context.Context, gatewayID, callerUserID, workspace string) (OwnedWorkspaceItem, bool, *APIError) {
	if err := defaultWorkspaceBootstrap.ValidateWorkspaceName(workspace); err != nil {
		return OwnedWorkspaceItem{}, false, validationProblem(err.Error())
	}
	tier, aerr := s.callerTier(ctx, callerUserID, gatewayID)
	if aerr != nil {
		return OwnedWorkspaceItem{}, false, aerr
	}
	if tier != TierUser {
		return OwnedWorkspaceItem{}, false, forbidden("workspace creation requires the user tier and the workspace creator grant")
	}
	granted, err := s.dao.workspaceCreatorGrant(ctx, gatewayID, callerUserID)
	if err != nil {
		return OwnedWorkspaceItem{}, false, serverError("unable to resolve the workspace creator grant")
	}
	if !granted {
		return OwnedWorkspaceItem{}, false, forbidden("workspace creation requires the workspace creator grant")
	}

	release, aerr := s.lock(ctx, gatewayID)
	if aerr != nil {
		return OwnedWorkspaceItem{}, false, aerr
	}
	defer release()

	existing, found, err := s.dao.ownedWorkspaceByName(ctx, gatewayID, workspace)
	if err != nil {
		return OwnedWorkspaceItem{}, false, serverError("unable to resolve workspace ownership")
	}
	if found {
		if existing.UserID != callerUserID {
			return OwnedWorkspaceItem{}, false, forbidden(fmt.Sprintf("workspace %q is owned by another identity", workspace))
		}
		return ownedWorkspaceItem(existing), false, nil
	}

	subject, subjectType, aerr := s.subjectForUser(ctx, callerUserID)
	if aerr != nil {
		return OwnedWorkspaceItem{}, false, aerr
	}
	if subjectType != defaultWorkspaceBootstrap.SubjectTypeServiceAccount {
		return OwnedWorkspaceItem{}, false, forbidden("workspace creation requires a platform service account")
	}
	input, ready, aerr := s.gatewayWorkspaceInput(ctx, gatewayID)
	if aerr != nil {
		return OwnedWorkspaceItem{}, false, aerr
	}
	if !ready {
		return OwnedWorkspaceItem{}, false, conflictErr("the gateway is not ready to create workspaces")
	}
	input.Subject = subject
	input.SubjectType = subjectType
	input.Role = TierUser
	if problem := s.bootstrap.EnsureOwnedWorkspace(ctx, input, workspace); problem != nil {
		return OwnedWorkspaceItem{}, false, fromBootstrapProblem(problem)
	}
	owned, err := s.dao.recordOwnedWorkspace(ctx, gatewayID, callerUserID, workspace)
	if err != nil {
		slog.ErrorContext(ctx, "Workspace was created on the gateway but its ownership could not be recorded",
			"gateway_id", gatewayID, "workspace", workspace, "error", err)
		return OwnedWorkspaceItem{}, false, serverError("unable to record workspace ownership")
	}
	return ownedWorkspaceItem(owned), true, nil
}

// ListOwnedWorkspaces lists the workspaces the caller created on the gateway.
func (s *service) ListOwnedWorkspaces(ctx context.Context, gatewayID, callerUserID string) ([]OwnedWorkspaceItem, *APIError) {
	rows, err := s.dao.ownedWorkspaceByUser(ctx, gatewayID, callerUserID)
	if err != nil {
		return nil, serverError("unable to list owned workspaces")
	}
	items := make([]OwnedWorkspaceItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, ownedWorkspaceItem(row))
	}
	return items, nil
}

// GetOwnedWorkspace returns one workspace the caller created. A workspace owned
// by another identity is refused with 403 rather than disclosed with 404
// (GTW-ACC-17).
func (s *service) GetOwnedWorkspace(ctx context.Context, gatewayID, callerUserID, workspace string) (OwnedWorkspaceItem, *APIError) {
	owned, found, err := s.dao.ownedWorkspaceByName(ctx, gatewayID, workspace)
	if err != nil {
		return OwnedWorkspaceItem{}, serverError("unable to resolve workspace ownership")
	}
	if !found {
		return OwnedWorkspaceItem{}, notFound(fmt.Sprintf("workspace %q was not found", workspace))
	}
	if owned.UserID != callerUserID {
		return OwnedWorkspaceItem{}, forbidden(fmt.Sprintf("workspace %q is owned by another identity", workspace))
	}
	return ownedWorkspaceItem(owned), nil
}

func ownedWorkspaceItem(owned OwnedWorkspace) OwnedWorkspaceItem {
	return OwnedWorkspaceItem{
		GatewayID: owned.GatewayID, UserID: owned.UserID,
		Workspace: owned.Workspace, CreatedAt: owned.CreatedAt,
	}
}

func (s *service) bootstrapDefaultWorkspace(ctx context.Context, gatewayID, subject, subjectType string) *APIError {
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
	problem := s.bootstrap.Bootstrap(ctx, defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID, Subject: subject,
		SubjectType: subjectType, Role: "user",
	})
	return fromBootstrapProblem(problem)
}

func (s *service) enrichWorkspaceVisibility(ctx context.Context, gatewayID string, items []GrantItem) (defaultWorkspaceBootstrap.WorkspaceVisibility, *APIError) {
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
		// stored with the account (PLAT-PSA-10).
		if items[index].ServiceAccountID != nil {
			accounts := rbac.PlatformAccounts()
			if accounts == nil {
				return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
			}
			identity, found, err := accounts.ByAccountID(ctx, *items[index].ServiceAccountID)
			if err != nil || !found || identity.Subject == "" {
				return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
			}
			subjectsByUsername[strings.ToLower(items[index].Username)] = identity.Subject
			continue
		}
		usernames = append(usernames, items[index].Username)
	}
	if len(usernames) > 0 {
		users, err := s.directory.ResolveMany(ctx, usernames)
		if err != nil {
			return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
		}
		for _, user := range users {
			if user.Subject != "" {
				subjectsByUsername[strings.ToLower(user.Username)] = user.Subject
			}
		}
		for _, username := range usernames {
			if _, found := subjectsByUsername[strings.ToLower(username)]; !found {
				return defaultWorkspaceBootstrap.WorkspaceVisibility{}, serviceUnavailable("unable to resolve workspace memberships")
			}
		}
	}

	visibility, problem := s.bootstrap.ListWorkspaceVisibility(ctx, defaultWorkspaceBootstrap.Input{
		GatewayID: gatewayID, GatewayNamespace: gateway.Namespace, GatewayEndpoint: endpoint,
		GatewayClusterID: gateway.ClusterId, Issuer: oidc.Issuer, GatewayClientID: oidc.ClientID,
	})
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
	if caller != TierOwner && caller != TierAdmin {
		return accessViewer{}, forbidden("only gateway owners and admins can manage access")
	}
	if (newTier == TierOwner || currentTier == TierOwner) && caller != TierOwner {
		return accessViewer{}, forbidden("only gateway owners can assign, change, or revoke the owner role")
	}
	return viewer, nil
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
	item := grantItemFromRow(row)
	if row.RoleName == roles.RoleGatewayViewer {
		creator, err := s.dao.workspaceCreatorGrant(ctx, gatewayID, userID)
		if err != nil {
			return GrantItem{}, serverError("unable to load the workspace creator grant")
		}
		item.WorkspaceCreator = creator
	}
	return item, nil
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
