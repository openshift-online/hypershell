package platformServiceAccounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/plugins/users"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	trexerrors "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"gorm.io/gorm"
)

const (
	// ManagementScope is the optional Keycloak client scope that puts the
	// management API audience in an access token (PLAT-PSA-07).
	ManagementScope = "hypershell-api-access"

	AccessTokenLifetimeSeconds = 300

	// MaxOwners is the owner maximum of an account (PLAT-PSA-05). It is also
	// the most owners an account representation carries (PLAT-PSA-20), which
	// keeps that embedded array bounded (STD-API-01).
	MaxOwners = 20

	lockType db.LockType = "platform-service-accounts"

	// provisioningReclaimAfter is how long a record may stay in provisioning
	// before reconciliation treats the create as interrupted. It is well above
	// the provisioner call timeout.
	provisioningReclaimAfter = 15 * time.Minute

	reconcileScanLimit = 200
)

var costCenterPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// APIError carries a stable public error code without exposing provider
// responses or credentials.
type APIError struct {
	Status  int
	Code    string
	Message string
	// Fields are extra response fields beside code and reason, such as the
	// gateway_ids and hidden_count of a deletion refusal (PLAT-PSA-13).
	Fields map[string]any
}

func (e *APIError) Error() string { return e.Message }

type BindingStore interface {
	FindBindingsByUserID(ctx context.Context, userID string) ([]rbac.BindingSummary, error)
	// RevokeGatewayAccess and SyncJWTRoles perform no caller authorization.
	// Deletion needs that: the caller owns the account, not its gateways, and
	// reconciliation has no caller at all.
	RevokeGatewayAccess(ctx context.Context, userID string, gatewayID string) (int, *trexerrors.ServiceError)
	SyncJWTRoles(ctx context.Context, userID string, jwtRoles []string) error
}

type UserStore interface {
	Get(ctx context.Context, id string) (*users.User, *trexerrors.ServiceError)
	UpsertByUsername(ctx context.Context, username string, email *string, name *string) (string, error)
}

// Connection is the non-secret information a client needs to obtain tokens.
type Connection struct {
	Issuer                     string `json:"issuer"`
	TokenEndpoint              string `json:"token_endpoint"`
	GrantType                  string `json:"grant_type"`
	ClientID                   string `json:"client_id"`
	ManagementScope            string `json:"management_scope"`
	AccessTokenLifetimeSeconds int    `json:"access_token_lifetime_seconds"`
}

type Credential struct {
	Connection
	ClientSecret string `json:"client_secret"`
}

type CreateInput struct {
	Name        string
	Description *string
	CostCenter  *string
}

// UpdateInput changes only the fields that are not nil. An empty Description
// or CostCenter clears the stored value.
type UpdateInput struct {
	Name        *string
	Description *string
	CostCenter  *string
}

// GatewayListOptions selects a page of the account's gateways (PLAT-PSA-19).
type GatewayListOptions struct {
	Page      int
	Size      int
	SoleOwner bool
}

// GatewayPage is one page of the gateways the caller can access. HiddenCount
// counts the matching gateways the caller cannot access; nothing else about
// them is returned.
type GatewayPage struct {
	Items       []AccountGateway
	Total       int64
	HiddenCount int64
}

type SecretResult struct {
	Account    *PlatformServiceAccount
	Credential Credential
}

type Service interface {
	Create(ctx context.Context, userID string, input CreateInput) (*SecretResult, *APIError)
	List(ctx context.Context, userID string, options ListOptions) ([]PlatformServiceAccount, int64, *APIError)
	Get(ctx context.Context, userID, id string) (*PlatformServiceAccount, *APIError)
	Update(ctx context.Context, userID, id string, input UpdateInput) (*PlatformServiceAccount, *APIError)
	RegenerateSecret(ctx context.Context, userID, id string) (*SecretResult, *APIError)
	// SetEnabled returns complete = false when the request is stored and
	// Keycloak has not converged yet.
	SetEnabled(ctx context.Context, userID, id string, enabled bool) (account *PlatformServiceAccount, complete bool, problem *APIError)
	Delete(ctx context.Context, userID, id string) (account *PlatformServiceAccount, complete bool, problem *APIError)
	Owners(ctx context.Context, userID, id string) ([]Owner, *APIError)
	// Gateways lists the gateways of the account that the caller can access
	// and counts the others (PLAT-PSA-19).
	Gateways(ctx context.Context, userID, id string, options GatewayListOptions) (*GatewayPage, *APIError)
	AddOwner(ctx context.Context, userID, id, ownerUserID string) (*Owner, *APIError)
	// AddOwnerByUsername adds the realm user with this username as an owner
	// and creates its user record when it has none (PLAT-PSA-22). added is
	// false when the user already was an owner.
	AddOwnerByUsername(ctx context.Context, userID, id, username string) (owner *Owner, added bool, problem *APIError)
	// SearchOwnerDirectory returns realm users who can be added as owners
	// (PLAT-PSA-21).
	SearchOwnerDirectory(ctx context.Context, userID, id, query string) ([]directory.User, *APIError)
	RemoveOwner(ctx context.Context, userID, id, ownerUserID string) *APIError
	// AccountForUser returns the account whose account user is userID, or nil.
	AccountForUser(ctx context.Context, userID string) (*PlatformServiceAccount, error)
	ConnectionFor(account *PlatformServiceAccount) Connection
	ReconcileOnce(ctx context.Context) error
}

type service struct {
	dao         Dao
	bindings    BindingStore
	users       UserStore
	provisioner Provisioner
	// directory is the Keycloak realm directory projection, shared with the
	// gateway access facade (PLAT-PSA-21, PLAT-PSA-22).
	directory   directory.Resolver
	lockFactory db.LockFactory
	issuer      string
	now         func() time.Time
}

func NewService(dao Dao, bindings BindingStore, userStore UserStore, provisioner Provisioner, resolver directory.Resolver, lockFactory db.LockFactory, issuer string) Service {
	if resolver == nil {
		resolver = directory.Unconfigured{}
	}
	return &service{dao: dao, bindings: bindings, users: userStore, provisioner: provisioner, directory: resolver, lockFactory: lockFactory, issuer: strings.TrimRight(issuer, "/"), now: time.Now}
}

// caller is what the service knows about the authenticated user.
type caller struct {
	userID  string
	admin   bool
	creator bool
	// self is the PlatformServiceAccount the caller is, or nil for a human.
	self *PlatformServiceAccount
	// bindings decide which gateways the caller can access (PLAT-PSA-19).
	bindings []rbac.BindingSummary
}

// gatewayFilter is the caller's view of the account user's gateways
// (PLAT-PSA-19).
func (c caller) gatewayFilter(accountUserID string, soleOwner bool) AccountGatewayFilter {
	return AccountGatewayFilter{
		AccountUserID: accountUserID, CallerUserID: c.userID,
		CallerReadsAll: rbac.CanReadEveryGateway(c.bindings), SoleOwner: soleOwner,
	}
}

func (s *service) caller(ctx context.Context, userID string) (caller, *APIError) {
	if userID == "" {
		return caller{}, forbiddenProblem()
	}
	summaries, err := s.bindings.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return caller{}, internalProblem()
	}
	c := caller{userID: userID, bindings: summaries}
	for _, binding := range summaries {
		switch binding.RoleName {
		case "platform:admin":
			c.admin = true
		case "gateway:creator":
			c.creator = true
		}
	}
	self, err := s.dao.FindByUserID(ctx, userID)
	if err != nil {
		return caller{}, internalProblem()
	}
	c.self = self
	return c, nil
}

// visible loads an account the caller may read: an owner, a platform admin, or
// the account itself. Anything else is reported as not found (PLAT-PSA-06).
func (s *service) visible(ctx context.Context, c caller, id string) (*PlatformServiceAccount, bool, *APIError) {
	account, err := s.dao.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, notFoundProblem()
	}
	if err != nil {
		return nil, false, internalProblem()
	}
	if c.self != nil && c.self.ID == account.ID {
		return account, false, nil
	}
	if c.admin {
		return account, true, nil
	}
	owner, err := s.dao.IsOwner(ctx, account.ID, c.userID)
	if err != nil {
		return nil, false, internalProblem()
	}
	if !owner {
		return nil, false, notFoundProblem()
	}
	return account, true, nil
}

// manageable is visible plus the right to change the account. The account
// itself may read its record but never manage it.
func (s *service) manageable(ctx context.Context, userID, id string) (*PlatformServiceAccount, *APIError) {
	account, _, problem := s.manageableBy(ctx, userID, id)
	return account, problem
}

// manageableBy is manageable that also returns the caller.
func (s *service) manageableBy(ctx context.Context, userID, id string) (*PlatformServiceAccount, caller, *APIError) {
	c, problem := s.caller(ctx, userID)
	if problem != nil {
		return nil, caller{}, problem
	}
	account, canManage, problem := s.visible(ctx, c, id)
	if problem != nil {
		return nil, caller{}, problem
	}
	if !canManage {
		return nil, caller{}, &APIError{Status: http.StatusForbidden, Code: "service_account_cannot_manage_itself", Message: "A service account cannot manage itself"}
	}
	return account, c, nil
}

func (s *service) lock(ctx context.Context, id string) (func(), *APIError) {
	owner, err := s.lockFactory.NewAdvisoryLock(ctx, id, lockType)
	if err != nil {
		return nil, internalProblem()
	}
	return func() { s.lockFactory.Unlock(ctx, owner) }, nil
}

func (s *service) provisionerReady() *APIError {
	if s.provisioner == nil || !s.provisioner.Configured() {
		return &APIError{Status: http.StatusServiceUnavailable, Code: "keycloak_unavailable", Message: "Service-account provisioning is unavailable"}
	}
	if s.issuer == "" {
		return &APIError{Status: http.StatusServiceUnavailable, Code: "issuer_unconfigured", Message: "The API server has no OIDC issuer configured"}
	}
	return nil
}

func (s *service) Create(ctx context.Context, userID string, input CreateInput) (*SecretResult, *APIError) {
	c, problem := s.caller(ctx, userID)
	if problem != nil {
		return nil, problem
	}
	if c.self != nil {
		return nil, &APIError{Status: http.StatusForbidden, Code: "service_account_cannot_create_service_accounts", Message: "A service account cannot create service accounts"}
	}
	if !c.admin && !c.creator {
		return nil, forbiddenProblem()
	}
	if problem = validateName(&input.Name); problem != nil {
		return nil, problem
	}
	if problem = normalizeOptional(&input.Description, &input.CostCenter); problem != nil {
		return nil, problem
	}
	if problem = s.provisionerReady(); problem != nil {
		return nil, problem
	}
	if duplicate, err := s.dao.NameExists(ctx, input.Name, ""); err != nil {
		return nil, internalProblem()
	} else if duplicate {
		return nil, nameExistsProblem()
	}

	account := &PlatformServiceAccount{
		Name: input.Name, Description: input.Description, CostCenter: input.CostCenter,
		Status: StatusProvisioning, CreatedByUserID: &userID,
	}
	account.ID = api.NewID()
	account.KeycloakClientID = "hs-psa-" + account.ID
	if err := s.dao.Create(ctx, account); err != nil {
		if duplicate, _ := s.dao.NameExists(ctx, input.Name, account.ID); duplicate {
			return nil, nameExistsProblem()
		}
		return nil, internalProblem()
	}

	provisioned, err := s.provisioner.Provision(ctx, ProvisioningSpec{
		ClientID: account.KeycloakClientID, DisplayName: account.Name, ServiceAccountID: account.ID,
		CreatorUserID: userID, ExpectedIssuer: s.issuer, AccessTokenLifetimeSeconds: AccessTokenLifetimeSeconds,
	})
	if err != nil {
		slog.WarnContext(ctx, "Keycloak platform service-account provisioning failed", "service_account_id", account.ID, "error", err)
		// The provisioner removes its own partial objects. Drop the record so
		// the name is free again; if that fails, reconciliation reclaims it.
		s.abandon(ctx, account, "keycloak_provisioning_failed")
		return nil, &APIError{Status: http.StatusServiceUnavailable, Code: "keycloak_provisioning_failed", Message: "Keycloak could not provision and verify the service account"}
	}

	// From here a usable client exists. Any failure must remove it, because the
	// secret is never returned for a record that was not saved (PLAT-PSA-03).
	account.KeycloakClientUUID = provisioned.ClientUUID
	account.Subject = provisioned.Subject
	if err := s.finishCreate(ctx, account, provisioned.Username, userID); err != nil {
		slog.ErrorContext(ctx, "platform service-account record could not be completed", "service_account_id", account.ID, "error", err)
		if deleteErr := s.provisioner.Delete(ctx, provisioned.ClientUUID, account.ID); deleteErr != nil {
			slog.ErrorContext(ctx, "platform service-account client cleanup failed", "service_account_id", account.ID, "error", deleteErr)
			// Leave the record in provisioning with the client UUID so
			// reconciliation deletes the client.
			reason := "create_incomplete"
			account.LastError = &reason
			_ = s.dao.Update(ctx, account)
		} else {
			s.abandon(ctx, account, "create_incomplete")
		}
		return nil, internalProblem()
	}
	return &SecretResult{Account: account, Credential: Credential{Connection: s.ConnectionFor(account), ClientSecret: provisioned.ClientSecret}}, nil
}

// finishCreate creates the account user, makes the creator the first owner,
// and marks the record ready.
func (s *service) finishCreate(ctx context.Context, account *PlatformServiceAccount, username, creatorUserID string) error {
	if username == "" {
		return errors.New("provisioner returned no service-account username")
	}
	displayName := account.Name
	accountUserID, err := s.users.UpsertByUsername(ctx, username, nil, &displayName)
	if err != nil {
		return fmt.Errorf("create account user: %w", err)
	}
	if _, full, err := s.dao.AddOwner(ctx, account.ID, creatorUserID, MaxOwners); err != nil {
		return fmt.Errorf("add first owner: %w", err)
	} else if full {
		return errors.New("add first owner: the new account already has the maximum number of owners")
	}
	now := s.now().UTC()
	account.UserID = &accountUserID
	account.SecretGeneratedAt = &now
	account.Status = StatusReady
	account.LastError = nil
	if err := s.dao.Update(ctx, account); err != nil {
		return fmt.Errorf("save account: %w", err)
	}
	return nil
}

func (s *service) abandon(ctx context.Context, account *PlatformServiceAccount, reason string) {
	account.Status = StatusError
	account.LastError = &reason
	if err := s.dao.Update(ctx, account); err != nil {
		slog.ErrorContext(ctx, "platform service-account record could not be marked failed", "service_account_id", account.ID, "error", err)
		return
	}
	if err := s.dao.SoftDelete(ctx, account); err != nil {
		slog.ErrorContext(ctx, "platform service-account record could not be removed", "service_account_id", account.ID, "error", err)
	}
}

func (s *service) List(ctx context.Context, userID string, options ListOptions) ([]PlatformServiceAccount, int64, *APIError) {
	c, problem := s.caller(ctx, userID)
	if problem != nil {
		return nil, 0, problem
	}
	if !c.admin {
		options.VisibleToUserID = c.userID
	}
	accounts, total, err := s.dao.List(ctx, options)
	if err != nil {
		return nil, 0, internalProblem()
	}
	if err := s.attachOwners(ctx, accounts); err != nil {
		return nil, 0, internalProblem()
	}
	if err := s.attachFederation(ctx, accounts); err != nil {
		return nil, 0, internalProblem()
	}
	return accounts, total, nil
}

// attachOwners loads the owners of every account on a page in one query, so
// the query count does not grow with the page size (PLAT-PSA-20). Every
// account gets a non-nil Owners slice with at most MaxOwners owners: an
// account with more owners from before the maximum shows its first ones, and
// the owners list returns all of them.
func (s *service) attachOwners(ctx context.Context, accounts []PlatformServiceAccount) error {
	ids := make([]string, 0, len(accounts))
	for i := range accounts {
		ids = append(ids, accounts[i].ID)
	}
	owners, err := s.dao.FirstOwners(ctx, MaxOwners, ids...)
	if err != nil {
		return err
	}
	byAccount := make(map[string][]Owner, len(accounts))
	for _, owner := range owners {
		byAccount[owner.ServiceAccountID] = append(byAccount[owner.ServiceAccountID], owner)
	}
	for i := range accounts {
		accounts[i].Owners = byAccount[accounts[i].ID]
		if accounts[i].Owners == nil {
			accounts[i].Owners = []Owner{}
		}
	}
	return nil
}

// attachFederation loads the federated credentials and the repository URL of
// every account on a page, with one query each, so the query count does not
// grow with the page size (PLAT-PSA-24, STD-API-01). Every account gets a
// non-nil FederatedCredentials slice; RepositoryURL stays nil when the
// account has no repository or the repository no longer exists.
func (s *service) attachFederation(ctx context.Context, accounts []PlatformServiceAccount) error {
	accountIDs := make([]string, 0, len(accounts))
	var repositoryIDs []string
	for i := range accounts {
		accountIDs = append(accountIDs, accounts[i].ID)
		if accounts[i].IsImported() {
			repositoryIDs = append(repositoryIDs, *accounts[i].RepositoryID)
		}
	}
	credentials, err := s.dao.FederatedCredentials(ctx, accountIDs...)
	if err != nil {
		return err
	}
	urls := map[string]string{}
	if len(repositoryIDs) > 0 {
		if urls, err = s.dao.RepositoryURLs(ctx, repositoryIDs...); err != nil {
			return err
		}
	}
	for i := range accounts {
		accounts[i].FederatedCredentials = credentials[accounts[i].ID]
		if accounts[i].FederatedCredentials == nil {
			accounts[i].FederatedCredentials = []FederatedCredential{}
		}
		accounts[i].RepositoryURL = nil
		if accounts[i].IsImported() {
			if url, found := urls[*accounts[i].RepositoryID]; found {
				accounts[i].RepositoryURL = &url
			}
		}
	}
	return nil
}

func (s *service) Get(ctx context.Context, userID, id string) (*PlatformServiceAccount, *APIError) {
	c, problem := s.caller(ctx, userID)
	if problem != nil {
		return nil, problem
	}
	account, _, problem := s.visible(ctx, c, id)
	if problem != nil {
		return nil, problem
	}
	// The single-account response carries the same owners as a list item
	// (PLAT-PSA-20).
	page := []PlatformServiceAccount{*account}
	if err := s.attachOwners(ctx, page); err != nil {
		return nil, internalProblem()
	}
	if err := s.attachFederation(ctx, page); err != nil {
		return nil, internalProblem()
	}
	return &page[0], nil
}

func (s *service) Update(ctx context.Context, userID, id string, input UpdateInput) (*PlatformServiceAccount, *APIError) {
	if _, _, problem := s.manageableREST(ctx, userID, id); problem != nil {
		return nil, problem
	}
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return nil, problem
	}
	defer unlock()
	account, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, notFoundProblem()
	}
	if account.IsImported() {
		return nil, managedByRepositoryProblem()
	}
	if input.Name != nil {
		if problem := validateName(input.Name); problem != nil {
			return nil, problem
		}
		if duplicate, err := s.dao.NameExists(ctx, *input.Name, account.ID); err != nil {
			return nil, internalProblem()
		} else if duplicate {
			return nil, nameExistsProblem()
		}
		account.Name = *input.Name
	}
	if problem := normalizeOptional(&input.Description, &input.CostCenter); problem != nil {
		return nil, problem
	}
	if input.Description != nil {
		account.Description = emptyToNil(input.Description)
	}
	if input.CostCenter != nil {
		account.CostCenter = emptyToNil(input.CostCenter)
	}
	if err := s.dao.Update(ctx, account); err != nil {
		if duplicate, _ := s.dao.NameExists(ctx, account.Name, account.ID); duplicate {
			return nil, nameExistsProblem()
		}
		return nil, internalProblem()
	}
	return account, nil
}

func (s *service) RegenerateSecret(ctx context.Context, userID, id string) (*SecretResult, *APIError) {
	account, problem := s.manageable(ctx, userID, id)
	if problem != nil {
		return nil, problem
	}
	// An imported account has no client secret: refuse before any Keycloak
	// call (PLAT-PSA-04).
	if account.IsImported() {
		return nil, federationOnlyProblem()
	}
	if problem := s.provisionerReady(); problem != nil {
		return nil, problem
	}
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return nil, problem
	}
	defer unlock()
	account, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, notFoundProblem()
	}
	if account.IsImported() {
		return nil, federationOnlyProblem()
	}
	if account.Status != StatusReady && account.Status != StatusDisabled {
		return nil, notMutableProblem()
	}
	secret, err := s.provisioner.RegenerateSecret(ctx, account.KeycloakClientUUID, account.ID)
	if err != nil {
		slog.WarnContext(ctx, "Keycloak platform service-account secret regeneration failed", "service_account_id", account.ID, "error", err)
		return nil, &APIError{Status: http.StatusServiceUnavailable, Code: "keycloak_unavailable", Message: "Keycloak could not regenerate the client secret"}
	}
	now := s.now().UTC()
	account.SecretGeneratedAt = &now
	if err := s.dao.Update(ctx, account); err != nil {
		// The new secret is already active in Keycloak. Returning it is the only
		// way the owner can keep using the account; the timestamp is cosmetic.
		slog.ErrorContext(ctx, "platform service-account secret timestamp could not be saved", "service_account_id", account.ID, "error", err)
	}
	return &SecretResult{Account: account, Credential: Credential{Connection: s.ConnectionFor(account), ClientSecret: secret}}, nil
}

func (s *service) SetEnabled(ctx context.Context, userID, id string, enabled bool) (*PlatformServiceAccount, bool, *APIError) {
	if _, problem := s.manageable(ctx, userID, id); problem != nil {
		return nil, false, problem
	}
	if problem := s.provisionerReady(); problem != nil {
		return nil, false, problem
	}
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return nil, false, problem
	}
	defer unlock()
	account, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, false, notFoundProblem()
	}
	switch account.Status {
	case StatusReady, StatusDisabled, StatusDegraded:
	default:
		return nil, false, notMutableProblem()
	}
	// Persist the request before calling Keycloak, so reconciliation can
	// finish it if this call fails (PLAT-PSA-12).
	// A change of disabled_at is a new generation (PLAT-PSA-29).
	if enabled && account.DisabledAt != nil {
		account.DisabledAt = nil
		account.Generation++
	} else if !enabled && account.DisabledAt == nil {
		now := s.now().UTC()
		account.DisabledAt = &now
		account.Generation++
	}
	account.Status = StatusDegraded
	if err := s.dao.Update(ctx, account); err != nil {
		return nil, false, internalProblem()
	}
	complete := true
	if err := s.converge(ctx, account); err != nil {
		slog.WarnContext(ctx, "Keycloak platform service-account enable state is pending", "service_account_id", account.ID, "enabled", enabled, "error", err)
		complete = false
	}
	// The response is an account representation, so it carries the
	// federated credentials and repository of an imported account too.
	// The Keycloak change may already be made, so a failed read must not
	// fail the request and roll back the recorded state.
	page := []PlatformServiceAccount{*account}
	if err := s.attachFederation(ctx, page); err != nil {
		slog.ErrorContext(ctx, "federated credentials of a platform service account could not be read", "service_account_id", account.ID, "error", err)
		return account, complete, nil
	}
	return &page[0], complete, nil
}

// converge makes the Keycloak client match DisabledAt and records the result.
func (s *service) converge(ctx context.Context, account *PlatformServiceAccount) error {
	enabled := account.DisabledAt == nil
	if err := s.provisioner.SetEnabled(ctx, account.KeycloakClientUUID, account.ID, enabled); err != nil {
		reason := "keycloak_state_pending"
		account.LastError = &reason
		if saveErr := s.dao.Update(ctx, account); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		return err
	}
	account.Status = StatusReady
	if !enabled {
		account.Status = StatusDisabled
	}
	account.LastError = nil
	return s.dao.Update(ctx, account)
}

func (s *service) Delete(ctx context.Context, userID, id string) (*PlatformServiceAccount, bool, *APIError) {
	_, c, problem := s.manageableREST(ctx, userID, id)
	if problem != nil {
		return nil, false, problem
	}
	if problem := s.provisionerReady(); problem != nil {
		return nil, false, problem
	}
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return nil, false, problem
	}
	defer unlock()
	account, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, false, notFoundProblem()
	}
	if account.IsImported() {
		return nil, false, managedByRepositoryProblem()
	}
	if account.Status != StatusDeleting && account.UserID != nil {
		filter := c.gatewayFilter(*account.UserID, true)
		_, hidden, err := s.dao.CountAccountGateways(ctx, filter)
		if err != nil {
			return nil, false, internalProblem()
		}
		// The refusal is decided from the listed IDs and the hidden count, so
		// its body never contradicts itself.
		blocking, err := s.dao.ListAccountGateways(ctx, filter, 0, 0)
		if err != nil {
			return nil, false, internalProblem()
		}
		if len(blocking) > 0 || hidden > 0 {
			return nil, false, soleGatewayOwnerProblem(blocking, hidden)
		}
	}
	if account.Status != StatusDeleting {
		// The move to deleting is a new generation (PLAT-PSA-29).
		account.Generation++
	}
	account.Status = StatusDeleting
	if err := s.dao.Update(ctx, account); err != nil {
		return nil, false, internalProblem()
	}
	if err := s.finishDelete(ctx, account); err != nil {
		slog.WarnContext(ctx, "platform service-account deletion is pending", "service_account_id", account.ID, "error", err)
		return account, false, nil
	}
	return account, true, nil
}

// finishDelete is idempotent: disable the client, remove every RoleBinding of
// the account user, delete the client, then soft-delete the record. The
// account user record is kept for audit and past billing (PLAT-PSA-13).
func (s *service) finishDelete(ctx context.Context, account *PlatformServiceAccount) error {
	fail := func(step string, err error) error {
		reason := "delete_pending_" + step
		account.LastError = &reason
		if saveErr := s.dao.Update(ctx, account); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		return err
	}
	if err := s.provisioner.SetEnabled(ctx, account.KeycloakClientUUID, account.ID, false); err != nil && !errors.Is(err, ErrProvisionerNotFound) {
		return fail("disable", err)
	}
	if account.UserID != nil {
		if err := s.removeBindings(ctx, *account.UserID); err != nil {
			return fail("bindings", err)
		}
	}
	if err := s.provisioner.Delete(ctx, account.KeycloakClientUUID, account.ID); err != nil && !errors.Is(err, ErrProvisionerNotFound) {
		return fail("client", err)
	}
	if err := s.dao.SoftDelete(ctx, account); err != nil {
		return fail("record", err)
	}
	return nil
}

// removeBindings removes every RoleBinding of the account user: its access on
// each gateway, then the global roles that came from its token.
func (s *service) removeBindings(ctx context.Context, accountUserID string) error {
	summaries, err := s.bindings.FindBindingsByUserID(ctx, accountUserID)
	if err != nil {
		return fmt.Errorf("list role bindings: %w", err)
	}
	revoked := map[string]bool{}
	for _, summary := range summaries {
		if summary.GatewayID == nil || revoked[*summary.GatewayID] {
			continue
		}
		revoked[*summary.GatewayID] = true
		if _, svcErr := s.bindings.RevokeGatewayAccess(ctx, accountUserID, *summary.GatewayID); svcErr != nil {
			return fmt.Errorf("revoke access on gateway %s: %w", *summary.GatewayID, svcErr)
		}
	}
	if err := s.bindings.SyncJWTRoles(ctx, accountUserID, nil); err != nil {
		return fmt.Errorf("remove global roles: %w", err)
	}
	remaining, err := s.bindings.FindBindingsByUserID(ctx, accountUserID)
	if err != nil {
		return fmt.Errorf("verify role bindings: %w", err)
	}
	if len(remaining) > 0 {
		return fmt.Errorf("%d role bindings of the account user could not be removed", len(remaining))
	}
	return nil
}

func (s *service) Owners(ctx context.Context, userID, id string) ([]Owner, *APIError) {
	if _, problem := s.manageable(ctx, userID, id); problem != nil {
		return nil, problem
	}
	owners, err := s.dao.Owners(ctx, id)
	if err != nil {
		return nil, internalProblem()
	}
	return owners, nil
}

func (s *service) Gateways(ctx context.Context, userID, id string, options GatewayListOptions) (*GatewayPage, *APIError) {
	c, problem := s.caller(ctx, userID)
	if problem != nil {
		return nil, problem
	}
	account, _, problem := s.visible(ctx, c, id)
	if problem != nil {
		return nil, problem
	}
	page := &GatewayPage{Items: []AccountGateway{}}
	if account.UserID == nil {
		return page, nil
	}
	// The database applies the visibility split and the filter before it
	// counts and pages (STD-API-03).
	filter := c.gatewayFilter(*account.UserID, options.SoleOwner)
	visible, hidden, err := s.dao.CountAccountGateways(ctx, filter)
	if err != nil {
		return nil, internalProblem()
	}
	page.Total, page.HiddenCount = visible, hidden
	// Compare page numbers, not offsets, so a huge page cannot overflow.
	if visible == 0 || int64(options.Page-1) > (visible-1)/int64(options.Size) {
		return page, nil
	}
	items, err := s.dao.ListAccountGateways(ctx, filter, (options.Page-1)*options.Size, options.Size)
	if err != nil {
		return nil, internalProblem()
	}
	page.Items = items
	return page, nil
}

func (s *service) AddOwner(ctx context.Context, userID, id, ownerUserID string) (*Owner, *APIError) {
	if _, _, problem := s.manageableREST(ctx, userID, id); problem != nil {
		return nil, problem
	}
	if _, svcErr := s.users.Get(ctx, ownerUserID); svcErr != nil {
		if svcErr.HttpCode == http.StatusNotFound {
			return nil, validationProblem("The user does not exist")
		}
		return nil, internalProblem()
	}
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return nil, problem
	}
	defer unlock()
	owner, _, problem := s.addHumanOwner(ctx, id, ownerUserID)
	return owner, problem
}

// AddOwnerByUsername follows the steps of a gateway grant: reject an account
// user, resolve the username in the realm directory, check the owner maximum,
// create the user record when needed, then add the owner (PLAT-PSA-22). The
// checks run before the first write, and the owner maximum is checked again
// under the account lock. A refusal at that second check comes after the
// upsert; the 409 rolls back the request transaction, so a rejected request
// changes no user record and no owner.
func (s *service) AddOwnerByUsername(ctx context.Context, userID, id, username string) (*Owner, bool, *APIError) {
	if _, _, problem := s.manageableREST(ctx, userID, id); problem != nil {
		return nil, false, problem
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, false, validationProblem("username is required")
	}
	// The realm directory holds no service-account users, so the account
	// user check runs first; otherwise the lookup would answer 404 for it
	// (PLAT-PSA-05).
	if rbac.IsPlatformServiceAccountUsername(username) {
		return nil, false, serviceAccountOwnerProblem()
	}
	if accountUser, err := s.dao.IsAccountUsername(ctx, username); err != nil {
		slog.ErrorContext(ctx, "account username lookup failed", "service_account_id", id, "error", err)
		return nil, false, internalProblem()
	} else if accountUser {
		return nil, false, serviceAccountOwnerProblem()
	}
	person, found, err := s.directory.Resolve(ctx, username)
	if err != nil {
		slog.WarnContext(ctx, "identity directory lookup for a new owner failed", "service_account_id", id, "error", err)
		return nil, false, directoryUnavailableProblem()
	}
	if !found {
		return nil, false, &APIError{Status: http.StatusNotFound, Code: "user_not_found", Message: fmt.Sprintf("User %q does not exist in the identity directory; the person must exist in the realm to become an owner", username)}
	}
	// A full account refuses a new person before a user record is written
	// (PLAT-PSA-05).
	if problem := s.ownerLimitReached(ctx, id, person.Username); problem != nil {
		return nil, false, problem
	}
	// The same upsert keyed on username that a gateway grant uses
	// (GTW-ACC-04). It never touches an account user record: those were
	// rejected above.
	ownerUserID, err := s.users.UpsertByUsername(ctx, strings.ToLower(person.Username), optional(person.Email), optional(person.Name))
	if err != nil {
		slog.ErrorContext(ctx, "owner user record could not be provisioned", "service_account_id", id, "error", err)
		return nil, false, internalProblem()
	}
	// The account lock is taken after the upsert, which may take the user
	// profile lock: the request authorizer takes that lock first too, so the
	// two locks are always taken in the same order. The add re-checks the
	// maximum under the account lock; when a concurrent add filled the last
	// place, the 409 rolls back the request transaction with the upsert.
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return nil, false, problem
	}
	defer unlock()
	return s.addHumanOwner(ctx, id, ownerUserID)
}

// ownerLimitReached refuses a person who is not yet an owner of a full
// account. An existing owner passes, so re-adding one changes nothing. It is
// an early check without the lock; dao.AddOwner enforces the maximum.
func (s *service) ownerLimitReached(ctx context.Context, id, username string) *APIError {
	count, err := s.dao.CountOwners(ctx, id)
	if err != nil {
		slog.ErrorContext(ctx, "owner count failed", "service_account_id", id, "error", err)
		return internalProblem()
	}
	if count < MaxOwners {
		return nil
	}
	if owner, err := s.dao.IsOwnerUsername(ctx, id, username); err != nil {
		slog.ErrorContext(ctx, "owner lookup by username failed", "service_account_id", id, "error", err)
		return internalProblem()
	} else if owner {
		return nil
	}
	return ownerLimitProblem()
}

// addHumanOwner adds ownerUserID as an owner unless it is an account user or
// the account is at the owner maximum, and returns the owner with its user
// details. The caller holds the account lock.
func (s *service) addHumanOwner(ctx context.Context, id, ownerUserID string) (*Owner, bool, *APIError) {
	// Owners are humans. A service account that owned accounts could keep
	// itself or others alive with no person responsible (PLAT-PSA-05).
	if other, err := s.dao.FindByUserID(ctx, ownerUserID); err != nil {
		return nil, false, internalProblem()
	} else if other != nil {
		return nil, false, serviceAccountOwnerProblem()
	}
	added, full, err := s.dao.AddOwner(ctx, id, ownerUserID, MaxOwners)
	if err != nil {
		return nil, false, internalProblem()
	}
	if full {
		return nil, false, ownerLimitProblem()
	}
	owners, err := s.dao.Owners(ctx, id)
	if err != nil {
		return nil, false, internalProblem()
	}
	for i := range owners {
		if owners[i].UserID == ownerUserID {
			return &owners[i], added, nil
		}
	}
	return nil, false, internalProblem()
}

func (s *service) SearchOwnerDirectory(ctx context.Context, userID, id, query string) ([]directory.User, *APIError) {
	// The "manage owners" rule: owners and platform:admin. The account itself
	// gets 403 and anyone who cannot see the account gets 404. Gateway roles
	// grant nothing here (PLAT-PSA-21).
	if _, problem := s.manageable(ctx, userID, id); problem != nil {
		return nil, problem
	}
	candidates, err := directory.Search(ctx, s.directory, query)
	if err != nil {
		slog.WarnContext(ctx, "owner directory search failed", "service_account_id", id, "error", err)
		return nil, directoryUnavailableProblem()
	}
	return candidates, nil
}

func (s *service) RemoveOwner(ctx context.Context, userID, id, ownerUserID string) *APIError {
	if _, _, problem := s.manageableREST(ctx, userID, id); problem != nil {
		return problem
	}
	// Under READ COMMITTED, two removals of different owners could both see
	// two owners in the one-statement check; the account lock serializes them
	// so the account always keeps an owner (PLAT-PSA-05).
	unlock, problem := s.lock(ctx, id)
	if problem != nil {
		return problem
	}
	defer unlock()
	removed, lastOwner, err := s.dao.RemoveOwner(ctx, id, ownerUserID)
	if err != nil {
		return internalProblem()
	}
	if lastOwner {
		return &APIError{Status: http.StatusConflict, Code: "service_account_last_owner", Message: "The service account must keep at least one owner"}
	}
	if !removed {
		return &APIError{Status: http.StatusNotFound, Code: "not_found", Message: "The user is not an owner of this service account"}
	}
	return nil
}

func (s *service) AccountForUser(ctx context.Context, userID string) (*PlatformServiceAccount, error) {
	return s.dao.FindByUserID(ctx, userID)
}

func (s *service) ConnectionFor(account *PlatformServiceAccount) Connection {
	return Connection{
		Issuer: s.issuer, TokenEndpoint: s.issuer + "/protocol/openid-connect/token",
		GrantType: "client_credentials", ClientID: account.KeycloakClientID,
		ManagementScope: ManagementScope, AccessTokenLifetimeSeconds: AccessTokenLifetimeSeconds,
	}
}

// ReconcileOnce finishes work that a request could not: pending enable or
// disable, pending deletes, and creates that were interrupted.
func (s *service) ReconcileOnce(ctx context.Context) error {
	if s.provisioner == nil || !s.provisioner.Configured() {
		return nil
	}
	accounts, err := s.dao.ListUnconverged(ctx, s.now().Add(-provisioningReclaimAfter), reconcileScanLimit)
	if err != nil {
		return fmt.Errorf("list unconverged platform service accounts: %w", err)
	}
	var failures []error
	for i := range accounts {
		if err := s.reconcileOne(ctx, accounts[i].ID); err != nil {
			failures = append(failures, fmt.Errorf("platform service account %s: %w", accounts[i].ID, err))
		}
	}
	return errors.Join(failures...)
}

func (s *service) reconcileOne(ctx context.Context, id string) error {
	owner, err := s.lockFactory.NewAdvisoryLock(ctx, id, lockType)
	if err != nil {
		return err
	}
	defer s.lockFactory.Unlock(ctx, owner)
	// Re-read under the lock: a request may have finished the work.
	account, err := s.dao.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch account.Status {
	case StatusDegraded:
		return s.converge(ctx, account)
	case StatusDeleting:
		return s.finishDelete(ctx, account)
	case StatusProvisioning:
		if account.CreatedAt.After(s.now().Add(-provisioningReclaimAfter)) {
			return nil
		}
		// The secret of an interrupted create was never delivered, so the
		// client is useless. Remove it and the record.
		if err := s.provisioner.Delete(ctx, account.KeycloakClientUUID, account.ID); err != nil && !errors.Is(err, ErrProvisionerNotFound) {
			return err
		}
		reason := "create_interrupted"
		account.Status = StatusError
		account.LastError = &reason
		if err := s.dao.Update(ctx, account); err != nil {
			return err
		}
		return s.dao.SoftDelete(ctx, account)
	}
	return nil
}

func validateName(name *string) *APIError {
	*name = strings.TrimSpace(*name)
	if *name == "" || len(*name) > 128 {
		return validationProblem("name must contain 1 to 128 characters")
	}
	return nil
}

// normalizeOptional validates the optional text fields. On create an empty
// value is stored as absent; on update the caller maps empty to "clear".
func normalizeOptional(description, costCenter **string) *APIError {
	if *description != nil && len(**description) > 1024 {
		return validationProblem("description must not exceed 1024 characters")
	}
	if *costCenter != nil && **costCenter != "" && !costCenterPattern.MatchString(**costCenter) {
		return validationProblem("cost_center must contain 1 to 64 characters and only letters, digits, '.', '_' and '-'")
	}
	return nil
}

func emptyToNil(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return value
}

func validationProblem(message string) *APIError {
	return &APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message}
}

func notFoundProblem() *APIError {
	return &APIError{Status: http.StatusNotFound, Code: "not_found", Message: "The platform service account was not found"}
}

func forbiddenProblem() *APIError {
	return &APIError{Status: http.StatusForbidden, Code: "forbidden", Message: "The caller may not perform this operation"}
}

func nameExistsProblem() *APIError {
	return &APIError{Status: http.StatusConflict, Code: "service_account_name_exists", Message: "A platform service account already uses this name"}
}

// soleGatewayOwnerProblem is the deletion refusal (PLAT-PSA-13). It names
// only the gateways the caller can access, in gateway_ids and in the reason,
// and counts the others.
func soleGatewayOwnerProblem(visible []AccountGateway, hidden int64) *APIError {
	ids := make([]string, 0, len(visible))
	for _, gateway := range visible {
		ids = append(ids, gateway.ID)
	}
	sort.Strings(ids)
	var reason strings.Builder
	reason.WriteString("The service account is the only owner of ")
	hiddenGateways := fmt.Sprintf("%d gateways that you cannot access", hidden)
	if hidden == 1 {
		hiddenGateways = "1 gateway that you cannot access"
	}
	switch {
	case len(ids) > 0 && hidden > 0:
		fmt.Fprintf(&reason, "these gateways: %s, and of %s", strings.Join(ids, ", "), strings.Replace(hiddenGateways, " gateway", " other gateway", 1))
	case len(ids) > 0:
		fmt.Fprintf(&reason, "these gateways: %s", strings.Join(ids, ", "))
	default:
		reason.WriteString(hiddenGateways)
	}
	reason.WriteString(". Add another owner to each gateway, or delete the gateway, then try again")
	return &APIError{
		Status: http.StatusConflict, Code: "service_account_sole_gateway_owner", Message: reason.String(),
		Fields: map[string]any{"gateway_ids": ids, "hidden_count": hidden},
	}
}

// ownerLimitProblem is the refusal of a new owner for a full account
// (PLAT-PSA-05).
func ownerLimitProblem() *APIError {
	return &APIError{Status: http.StatusConflict, Code: "service_account_owner_limit", Message: fmt.Sprintf("A service account can have at most %d owners; remove an owner before you add another", MaxOwners)}
}

func serviceAccountOwnerProblem() *APIError {
	return validationProblem("A service account cannot be an owner")
}

func directoryUnavailableProblem() *APIError {
	return &APIError{Status: http.StatusServiceUnavailable, Code: "directory_unavailable", Message: "The identity directory is not available"}
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func notMutableProblem() *APIError {
	return &APIError{Status: http.StatusConflict, Code: "service_account_not_mutable", Message: "The service account is not in a state that allows this operation"}
}

// federatedCredentialsImportOnlyProblem refuses a REST create or PATCH whose
// body names federated_credentials (PLAT-PSA-24).
func federatedCredentialsImportOnlyProblem() *APIError {
	return &APIError{Status: http.StatusForbidden, Code: "federated_credentials_import_only", Message: "Federated credentials can be set only by the .hypershell declaration of the account's repository"}
}

// managedByRepositoryProblem refuses a REST change of an imported account
// (PLAT-PSA-23).
func managedByRepositoryProblem() *APIError {
	return &APIError{Status: http.StatusConflict, Code: "service_account_managed_by_repository", Message: "The service account is managed by the .hypershell declaration of its repository; change the declaration instead"}
}

// federationOnlyProblem refuses a secret regeneration of an imported account,
// which has no client secret (PLAT-PSA-04).
func federationOnlyProblem() *APIError {
	return &APIError{Status: http.StatusConflict, Code: "service_account_federation_only", Message: "The service account authenticates only with federated credentials and has no client secret"}
}

// manageableREST is manageable that also refuses an imported account with
// 409 service_account_managed_by_repository, after the authorization
// (PLAT-PSA-23).
func (s *service) manageableREST(ctx context.Context, userID, id string) (*PlatformServiceAccount, caller, *APIError) {
	account, c, problem := s.manageableBy(ctx, userID, id)
	if problem != nil {
		return nil, caller{}, problem
	}
	if account.IsImported() {
		return nil, caller{}, managedByRepositoryProblem()
	}
	return account, c, nil
}

func internalProblem() *APIError {
	return &APIError{Status: http.StatusInternalServerError, Code: "internal_error", Message: "The request could not be completed"}
}
