package platformServiceAccounts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dberr"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

// ImportErrorDomain is the google.rpc.ErrorInfo domain of an import write
// refusal (PLAT-PSA-28).
const ImportErrorDomain = "hypershell.platform-service-accounts"

// Reason codes of the import write path. The import writes the same codes to
// the Repository status (PLAT-PSA-27).
const (
	ReasonInvalidManifest       = "invalid_manifest"
	ReasonForeignRepository     = "foreign_repository"
	ReasonInvalidOwner          = "invalid_owner"
	ReasonNameTaken             = "name_taken"
	ReasonRepositoryNotVerified = "repository_not_verified"
	ReasonInvalidContent        = "invalid_content"
	ReasonPruneRefused          = "prune_refused"
)

var federatedCredentialNamePattern = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// importError is a refusal of the import write path: a gRPC code, an optional
// reason, and a message that names the account and the failing item. It never
// carries a secret or a token.
type importError struct {
	code    codes.Code
	reason  string
	message string
}

func (e *importError) Error() string { return e.message }

// GRPCStatus lets status.FromError and the gRPC server send the refusal with
// its ErrorInfo detail.
func (e *importError) GRPCStatus() *status.Status {
	st := status.New(e.code, e.message)
	if e.reason == "" {
		return st
	}
	withDetails, err := st.WithDetails(&errdetails.ErrorInfo{Domain: ImportErrorDomain, Reason: e.reason})
	if err != nil {
		return st
	}
	return withDetails
}

func refuse(code codes.Code, reason, format string, args ...any) *importError {
	return &importError{code: code, reason: reason, message: fmt.Sprintf(format, args...)}
}

func importUnavailable(message string) *importError {
	return &importError{code: codes.Unavailable, message: message}
}

func importInternal() *importError {
	return &importError{code: codes.Internal, message: "the request could not be completed"}
}

func importNotFound() *importError {
	return &importError{code: codes.NotFound, message: "the platform service account was not found"}
}

// importDeclaration is the declared state of an imported account
// (PLAT-PSA-26, PLAT-PSA-28).
type importDeclaration struct {
	Name                 string
	Description          *string
	CostCenter           *string
	Owners               []string
	FederatedCredentials []FederatedCredential
	// SourcePath is the source_path of the import request (PLAT-DATA-11,
	// "Source path"); nil when the request carries none.
	SourcePath *string
}

// importService is the import write path (PLAT-PSA-28). It reuses the account
// service for provisioning, locks, owner checks, deletion, and disabling.
type importService struct {
	svc  *service
	data importDao
}

func newImportService(svc Service) (*importService, error) {
	concrete, ok := svc.(*service)
	if !ok || concrete == nil {
		return nil, errors.New("platform service-account service is not available")
	}
	dao, ok := concrete.dao.(*sqlDao)
	if !ok || dao == nil {
		return nil, errors.New("platform service-account store is not SQL backed")
	}
	return &importService{svc: concrete, data: importDao{sessionFactory: dao.sessionFactory, events: dao.events}}, nil
}

// repositoryFor is step 1: the metadata names an existing Repository. The
// interceptor already checked this; the handler checks it again so it never
// trusts an unauthenticated path.
func (s *importService) repositoryFor(ctx context.Context) (*importRepository, *importError) {
	repositoryID := rbac.ImportRepositoryIDFromContext(ctx)
	if repositoryID == "" {
		return nil, &importError{code: codes.PermissionDenied, message: "forbidden"}
	}
	repo, err := s.data.repository(ctx, repositoryID)
	if err != nil {
		slog.ErrorContext(ctx, "import repository lookup failed", "repository_id", repositoryID, "error", err)
		return nil, importUnavailable("repository lookup failed; cannot verify the reconciled repository")
	}
	if repo == nil {
		return nil, &importError{code: codes.PermissionDenied, message: "forbidden"}
	}
	return repo, nil
}

// ownedAccount loads an account of the Repository for update, delete, or
// disable: unknown or deleted is NotFound, and another Repository's or a
// REST-created account is PermissionDenied name_taken.
func (s *importService) ownedAccount(ctx context.Context, repo *importRepository, id string) (*PlatformServiceAccount, *importError) {
	if strings.TrimSpace(id) == "" {
		return nil, importNotFound()
	}
	account, err := s.svc.dao.Get(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, importNotFound()
	}
	if err != nil {
		return nil, importInternal()
	}
	if account.RepositoryID == nil || *account.RepositoryID != repo.ID {
		return nil, refuse(codes.PermissionDenied, ReasonNameTaken, "platform service account %q is not imported by this repository", account.Name)
	}
	return account, nil
}

func (s *importService) withDetails(ctx context.Context, account *PlatformServiceAccount) (*PlatformServiceAccount, *importError) {
	page := []PlatformServiceAccount{*account}
	if err := s.data.attach(ctx, s.svc.dao, page); err != nil {
		slog.ErrorContext(ctx, "imported account details could not be loaded", "service_account_id", account.ID, "error", err)
		return nil, importInternal()
	}
	return &page[0], nil
}

// reload returns the stored account with its details, so a response shows
// the timestamps as stored.
func (s *importService) reload(ctx context.Context, id string) (*PlatformServiceAccount, *importError) {
	account, err := s.svc.dao.Get(ctx, id)
	if err != nil {
		return nil, importInternal()
	}
	return s.withDetails(ctx, account)
}

// List returns one page of the Repository's accounts.
func (s *importService) List(ctx context.Context, page, size int) ([]PlatformServiceAccount, int64, *importError) {
	repo, problem := s.repositoryFor(ctx)
	if problem != nil {
		return nil, 0, problem
	}
	accounts, total, err := s.data.listByRepository(ctx, repo.ID, (page-1)*size, size)
	if err != nil {
		slog.ErrorContext(ctx, "imported account list failed", "repository_id", repo.ID, "error", err)
		return nil, 0, importInternal()
	}
	if err := s.data.attach(ctx, s.svc.dao, accounts); err != nil {
		slog.ErrorContext(ctx, "imported account details could not be loaded", "repository_id", repo.ID, "error", err)
		return nil, 0, importInternal()
	}
	return accounts, total, nil
}

// Get returns an account of the Repository; any other account is NotFound.
func (s *importService) Get(ctx context.Context, id string) (*PlatformServiceAccount, *importError) {
	repo, problem := s.repositoryFor(ctx)
	if problem != nil {
		return nil, problem
	}
	account, problem := s.ownedAccount(ctx, repo, id)
	if problem != nil {
		if problem.code == codes.PermissionDenied {
			return nil, importNotFound()
		}
		return nil, problem
	}
	return s.withDetails(ctx, account)
}

// checkDeclaration runs steps 3 to 6 of PLAT-PSA-28 on the declaration. It
// is pure so the order of checks can be tested without a database.
// importAllowed is the computed import status of the Repository, and forges
// maps each existing CIProvider ID to its forge.
func checkDeclaration(create bool, decl *importDeclaration, repo *importRepository, importAllowed bool, forges map[string]string) *importError {
	account := decl.Name
	// Step 3: import allowed (PLAT-DATA-38, PLAT-DATA-44).
	if !importAllowed {
		return refuse(codes.FailedPrecondition, ReasonRepositoryNotVerified,
			"platform service account %q: the import of this repository is not allowed until it is verified, or another registration of the repository holds the import", account)
	}
	// Step 4: manifest shape (PLAT-PSA-26).
	if create && strings.TrimSpace(decl.Name) == "" {
		return refuse(codes.InvalidArgument, ReasonInvalidManifest, "platform service account name is required")
	}
	if len(decl.Owners) < 1 || len(decl.Owners) > MaxOwners {
		return refuse(codes.InvalidArgument, ReasonInvalidManifest,
			"platform service account %q: owners must list 1 to %d usernames", account, MaxOwners)
	}
	seenOwners := make(map[string]bool, len(decl.Owners))
	for i, owner := range decl.Owners {
		owner = strings.TrimSpace(owner)
		decl.Owners[i] = owner
		if owner == "" {
			return refuse(codes.InvalidArgument, ReasonInvalidManifest,
				"platform service account %q: owners must not contain an empty username", account)
		}
		lower := strings.ToLower(owner)
		if seenOwners[lower] {
			return refuse(codes.InvalidArgument, ReasonInvalidManifest,
				"platform service account %q: owner %q is listed more than once", account, owner)
		}
		seenOwners[lower] = true
	}
	// Step 5: field validation (PLAT-PSA-14, PLAT-PSA-24, PLAT-DATA-25).
	if create && len(decl.Name) > 128 {
		return refuse(codes.InvalidArgument, ReasonInvalidContent,
			"platform service account %q: name must contain 1 to 128 characters", account)
	}
	if problem := normalizeOptional(&decl.Description, &decl.CostCenter); problem != nil {
		return refuse(codes.InvalidArgument, ReasonInvalidContent, "platform service account %q: %s", account, problem.Message)
	}
	decl.Description = emptyToNil(decl.Description)
	decl.CostCenter = emptyToNil(decl.CostCenter)
	if len(decl.FederatedCredentials) < 1 || len(decl.FederatedCredentials) > maxFederatedCredentials {
		return refuse(codes.InvalidArgument, ReasonInvalidContent,
			"platform service account %q: federated_credentials must have 1 to %d entries", account, maxFederatedCredentials)
	}
	seenCredentials := make(map[string]bool, len(decl.FederatedCredentials))
	for _, credential := range decl.FederatedCredentials {
		if !federatedCredentialNamePattern.MatchString(credential.Name) {
			return refuse(codes.InvalidArgument, ReasonInvalidContent,
				"platform service account %q: federated credential name %q must have 1 to 63 lowercase letters, digits, or '-', start with a letter, and end with a letter or digit", account, credential.Name)
		}
		if seenCredentials[credential.Name] {
			return refuse(codes.InvalidArgument, ReasonInvalidContent,
				"platform service account %q: federated credential %q is listed more than once", account, credential.Name)
		}
		seenCredentials[credential.Name] = true
		forge, ok := forges[credential.CIProviderID]
		if !ok {
			return refuse(codes.InvalidArgument, ReasonInvalidContent,
				"platform service account %q: federated credential %q references a CI provider that does not exist", account, credential.Name)
		}
		if err := cisubject.Validate(forge, subjectOf(credential)); err != nil {
			return refuse(codes.InvalidArgument, subjectReason(err),
				"platform service account %q: federated credential %q: %s", account, credential.Name, err.Error())
		}
	}
	// Step 6: self-trust (PLAT-PSA-27, refusal 2).
	path := ""
	if normalized, err := repourl.Normalize(repo.URL); err == nil {
		path = repourl.Path(normalized)
	}
	for _, credential := range decl.FederatedCredentials {
		forge := strings.ToLower(forges[credential.CIProviderID])
		trusted := credential.SubjectRepository
		if forge == cisubject.ForgeGitLab {
			trusted = credential.SubjectProjectPath
		}
		if path == "" || forge != strings.ToLower(repo.Provider) || trusted == nil || !strings.EqualFold(*trusted, path) {
			return refuse(codes.PermissionDenied, ReasonForeignRepository,
				"platform service account %q: federated credential %q does not trust this repository", account, credential.Name)
		}
	}
	return nil
}

// subjectReason is the reason code of a subject validation failure
// (PLAT-PSA-28, step 5): the code PLAT-DATA-25 names for the failure, or
// invalid_content for every other failure.
func subjectReason(err error) string {
	if code := cisubject.Code(err); code != cisubject.CodeInvalid {
		return code
	}
	return ReasonInvalidContent
}

func subjectOf(c FederatedCredential) cisubject.Subject {
	return cisubject.Subject{
		Repository: c.SubjectRepository, ProjectPath: c.SubjectProjectPath, Ref: c.SubjectRef,
		Environment: c.SubjectEnvironment, WorkflowRef: c.SubjectWorkflowRef, RefProtected: c.SubjectRefProtected,
		Events: c.SubjectEvents,
	}
}

// validate runs steps 3 to 6 with the data they need.
func (s *importService) validate(ctx context.Context, create bool, decl *importDeclaration, repo *importRepository) *importError {
	allowed, err := s.data.importAllowed(ctx, repo.ID)
	if err != nil {
		slog.ErrorContext(ctx, "repository import status lookup failed", "repository_id", repo.ID, "error", err)
		return importInternal()
	}
	ids := make([]string, 0, len(decl.FederatedCredentials))
	for _, credential := range decl.FederatedCredentials {
		ids = append(ids, credential.CIProviderID)
	}
	forges, err := s.data.providerForges(ctx, ids)
	if err != nil {
		slog.ErrorContext(ctx, "CI provider lookup failed", "repository_id", repo.ID, "error", err)
		return importInternal()
	}
	return checkDeclaration(create, decl, repo, allowed, forges)
}

// resolvedOwner is a username that passed PLAT-PSA-22 steps 1 and 2.
type resolvedOwner struct {
	username string
	name     *string
	email    *string
}

// resolveOwners is step 7 before any write: PLAT-PSA-22 steps 1 and 2 for
// every username. No user record is created here.
func (s *importService) resolveOwners(ctx context.Context, account string, usernames []string) ([]resolvedOwner, *importError) {
	resolved := make([]resolvedOwner, 0, len(usernames))
	for _, username := range usernames {
		if rbac.IsPlatformServiceAccountUsername(username) {
			return nil, refuse(codes.InvalidArgument, ReasonInvalidOwner, "platform service account %q: owner %q is a service account", account, username)
		}
		accountUser, err := s.svc.dao.IsAccountUsername(ctx, username)
		if err != nil {
			slog.ErrorContext(ctx, "account username lookup failed", "error", err)
			return nil, importInternal()
		}
		if accountUser {
			return nil, refuse(codes.InvalidArgument, ReasonInvalidOwner, "platform service account %q: owner %q is a service account", account, username)
		}
		person, found, err := s.svc.directory.Resolve(ctx, username)
		if err != nil {
			slog.WarnContext(ctx, "identity directory lookup for an imported owner failed", "error", err)
			return nil, importUnavailable("the identity directory is not available")
		}
		if !found {
			return nil, refuse(codes.InvalidArgument, ReasonInvalidOwner,
				"platform service account %q: owner %q does not exist in the identity directory", account, username)
		}
		resolved = append(resolved, resolvedOwner{username: strings.ToLower(person.Username), name: optional(person.Name), email: optional(person.Email)})
	}
	return resolved, nil
}

// ownerUserIDs is PLAT-PSA-22 step 4 for every resolved owner.
func (s *importService) ownerUserIDs(ctx context.Context, owners []resolvedOwner) ([]string, *importError) {
	ids := make([]string, 0, len(owners))
	seen := map[string]bool{}
	for _, owner := range owners {
		userID, err := s.svc.users.UpsertByUsername(ctx, owner.username, owner.email, owner.name)
		if err != nil {
			slog.ErrorContext(ctx, "owner user record could not be provisioned", "error", err)
			return nil, importInternal()
		}
		if other, err := s.svc.dao.FindByUserID(ctx, userID); err != nil {
			return nil, importInternal()
		} else if other != nil {
			return nil, refuse(codes.InvalidArgument, ReasonInvalidOwner, "owner %q is a service account", owner.username)
		}
		if !seen[userID] {
			seen[userID] = true
			ids = append(ids, userID)
		}
	}
	return ids, nil
}

// Create creates an imported account (PLAT-PSA-28).
func (s *importService) Create(ctx context.Context, decl importDeclaration) (*PlatformServiceAccount, *importError) {
	repo, problem := s.repositoryFor(ctx)
	if problem != nil {
		return nil, problem
	}
	// PLAT-DATA-11 source path: validated before anything is written.
	sourcePath, problem := importSourcePath(ctx, decl.SourcePath, nil)
	if problem != nil {
		return nil, problem
	}
	decl.Name = strings.TrimSpace(decl.Name)
	// Step 2: no adoption.
	if decl.Name != "" {
		if taken, err := s.svc.dao.NameExists(ctx, decl.Name, ""); err != nil {
			return nil, importInternal()
		} else if taken {
			return nil, refuse(codes.AlreadyExists, ReasonNameTaken, "platform service account %q already exists", decl.Name)
		}
	}
	if problem := s.validate(ctx, true, &decl, repo); problem != nil {
		return nil, problem
	}
	owners, problem := s.resolveOwners(ctx, decl.Name, decl.Owners)
	if problem != nil {
		return nil, problem
	}
	if apiProblem := s.svc.provisionerReady(); apiProblem != nil {
		return nil, importUnavailable(apiProblem.Message)
	}

	repositoryID := repo.ID
	account := &PlatformServiceAccount{
		Name: decl.Name, Description: decl.Description, CostCenter: decl.CostCenter,
		Status: StatusProvisioning, RepositoryID: &repositoryID,
		// PLAT-DATA-11 source commit, from the import metadata only.
		SourceCommitSha: rbac.ImportSourceCommit(ctx, nil),
		SourcePath:      sourcePath,
	}
	account.ID = api.NewID()
	account.KeycloakClientID = "hs-psa-" + account.ID
	if err := s.svc.dao.Create(ctx, account); err != nil {
		// A failed insert aborts the request transaction, so the name
		// conflict is read from the SQLSTATE, not from a second query.
		if dberr.IsUniqueViolation(err) {
			return nil, refuse(codes.AlreadyExists, ReasonNameTaken, "platform service account %q already exists", decl.Name)
		}
		return nil, importInternal()
	}
	provisioned, err := s.svc.provisioner.Provision(ctx, ProvisioningSpec{
		ClientID: account.KeycloakClientID, DisplayName: account.Name, ServiceAccountID: account.ID,
		ExpectedIssuer: s.svc.issuer, AccessTokenLifetimeSeconds: AccessTokenLifetimeSeconds, Imported: true,
	})
	if err != nil {
		slog.WarnContext(ctx, "Keycloak imported platform service-account provisioning failed", "service_account_id", account.ID, "error", err)
		s.svc.abandon(ctx, account, "keycloak_provisioning_failed")
		return nil, importUnavailable(fmt.Sprintf("platform service account %q: Keycloak could not provision the service account", account.Name))
	}
	account.KeycloakClientUUID = provisioned.ClientUUID
	account.Subject = provisioned.Subject
	// An imported account has no client secret (PLAT-PSA-23). A provisioner
	// that still returns one is refused, and the secret is dropped unread.
	if provisioned.ClientSecret != "" {
		provisioned.ClientSecret = ""
		slog.ErrorContext(ctx, "the provisioner returned a client secret for an imported account; removing the client", "service_account_id", account.ID)
		s.cleanupCreate(ctx, account, "imported_client_has_secret")
		return nil, importUnavailable(fmt.Sprintf("platform service account %q: the provisioner does not yet support imported accounts", account.Name))
	}
	if problem := s.finishImportedCreate(ctx, account, provisioned.Username, owners, decl.FederatedCredentials); problem != nil {
		s.cleanupCreate(ctx, account, "create_incomplete")
		return nil, problem
	}
	return s.settled(ctx, account)
}

// settled returns the account after a Keycloak change has been made. A
// failed read must not fail the request: an error would roll back the
// request transaction and lose the record of the Keycloak change, so the
// in-memory account is returned instead, as the REST enable and disable do.
func (s *importService) settled(ctx context.Context, account *PlatformServiceAccount) (*PlatformServiceAccount, *importError) {
	stored, err := s.svc.dao.Get(ctx, account.ID)
	if err != nil {
		slog.ErrorContext(ctx, "imported account could not be reloaded", "service_account_id", account.ID, "error", err)
		stored = account
	}
	page := []PlatformServiceAccount{*stored}
	if err := s.data.attach(ctx, s.svc.dao, page); err != nil {
		slog.ErrorContext(ctx, "imported account details could not be loaded", "service_account_id", account.ID, "error", err)
		return stored, nil
	}
	return &page[0], nil
}

// cleanupCreate removes the Keycloak client and the record of a create that
// cannot complete, as the REST create does.
func (s *importService) cleanupCreate(ctx context.Context, account *PlatformServiceAccount, reason string) {
	if err := s.svc.provisioner.Delete(ctx, account.KeycloakClientUUID, account.ID); err != nil {
		slog.ErrorContext(ctx, "imported platform service-account client cleanup failed", "service_account_id", account.ID, "error", err)
		// Keep the record in provisioning with the client UUID so
		// reconciliation deletes the client.
		account.LastError = &reason
		if err := s.svc.dao.Update(ctx, account); err != nil {
			slog.ErrorContext(ctx, "imported platform service-account cleanup state could not be recorded", "service_account_id", account.ID, "error", err)
		}
		return
	}
	s.svc.abandon(ctx, account, reason)
}

func (s *importService) finishImportedCreate(ctx context.Context, account *PlatformServiceAccount, username string, owners []resolvedOwner, credentials []FederatedCredential) *importError {
	if username == "" {
		slog.ErrorContext(ctx, "provisioner returned no service-account username", "service_account_id", account.ID)
		return importInternal()
	}
	displayName := account.Name
	accountUserID, err := s.svc.users.UpsertByUsername(ctx, username, nil, &displayName)
	if err != nil {
		slog.ErrorContext(ctx, "account user could not be created", "service_account_id", account.ID, "error", err)
		return importInternal()
	}
	ownerIDs, problem := s.ownerUserIDs(ctx, owners)
	if problem != nil {
		return problem
	}
	account.UserID = &accountUserID
	if err := s.data.completeCreate(ctx, account, ownerIDs, credentials); err != nil {
		slog.ErrorContext(ctx, "imported account could not be saved", "service_account_id", account.ID, "error", err)
		return importInternal()
	}
	account.Status = StatusReady
	account.SecretGeneratedAt = nil
	account.LastError = nil
	return nil
}

// Update replaces the declared fields of an account of the Repository.
func (s *importService) Update(ctx context.Context, id string, decl importDeclaration) (*PlatformServiceAccount, *importError) {
	repo, problem := s.repositoryFor(ctx)
	if problem != nil {
		return nil, problem
	}
	account, problem := s.ownedAccount(ctx, repo, id)
	if problem != nil {
		return nil, problem
	}
	decl.Name = account.Name
	// PLAT-DATA-11 source path: validated before anything is written.
	if _, problem := importSourcePath(ctx, decl.SourcePath, account.SourcePath); problem != nil {
		return nil, problem
	}
	if problem := s.validate(ctx, false, &decl, repo); problem != nil {
		return nil, problem
	}
	owners, problem := s.resolveOwners(ctx, account.Name, decl.Owners)
	if problem != nil {
		return nil, problem
	}
	unlock, apiProblem := s.svc.lock(ctx, account.ID)
	if apiProblem != nil {
		return nil, importInternal()
	}
	defer unlock()
	account, problem = s.ownedAccount(ctx, repo, id)
	if problem != nil {
		return nil, problem
	}
	// An account that is being deleted must not get its federated
	// credentials back: refuse the update, as Disable does.
	if account.Status == StatusDeleting {
		return nil, &importError{code: codes.FailedPrecondition, message: fmt.Sprintf("platform service account %q is being deleted", account.Name)}
	}
	current, problem := s.withDetails(ctx, account)
	if problem != nil {
		return nil, problem
	}
	// PLAT-DATA-11 source commit and source path: an import write stores its
	// metadata commit (nil for a legacy import) and the path of its request.
	// They are not declared fields, so they are kept out of declarationEqual
	// and a change of them alone does not increment the generation
	// (PLAT-PSA-29).
	commit := rbac.ImportSourceCommit(ctx, account.SourceCommitSha)
	sourcePath, problem := importSourcePath(ctx, decl.SourcePath, account.SourcePath)
	if problem != nil {
		return nil, problem
	}
	if declarationEqual(current, decl, owners) {
		if equalOptional(account.SourceCommitSha, commit) && equalOptional(account.SourcePath, sourcePath) {
			return current, nil
		}
		if err := s.data.setSource(ctx, account, commit, sourcePath); err != nil {
			slog.ErrorContext(ctx, "imported account source commit and path could not be updated", "service_account_id", account.ID, "error", err)
			return nil, importInternal()
		}
		return s.reload(ctx, account.ID)
	}
	ownerIDs, problem := s.ownerUserIDs(ctx, owners)
	if problem != nil {
		return nil, problem
	}
	account.Description = decl.Description
	account.CostCenter = decl.CostCenter
	account.SourceCommitSha = commit
	account.SourcePath = sourcePath
	if err := s.data.replaceDeclared(ctx, account, ownerIDs, decl.FederatedCredentials); err != nil {
		slog.ErrorContext(ctx, "imported account could not be updated", "service_account_id", account.ID, "error", err)
		return nil, importInternal()
	}
	return s.reload(ctx, account.ID)
}

// declarationEqual reports whether the stored account already has the
// declared state, so an unchanged update writes nothing.
func declarationEqual(current *PlatformServiceAccount, decl importDeclaration, owners []resolvedOwner) bool {
	if !equalOptional(current.Description, decl.Description) || !equalOptional(current.CostCenter, decl.CostCenter) {
		return false
	}
	have := make([]string, 0, len(current.Owners))
	for _, owner := range current.Owners {
		have = append(have, strings.ToLower(owner.Username))
	}
	want := make([]string, 0, len(owners))
	for _, owner := range owners {
		want = append(want, owner.username)
	}
	sort.Strings(have)
	sort.Strings(want)
	if strings.Join(have, "\n") != strings.Join(want, "\n") {
		return false
	}
	if len(current.FederatedCredentials) != len(decl.FederatedCredentials) {
		return false
	}
	byName := make(map[string]FederatedCredential, len(current.FederatedCredentials))
	for _, credential := range current.FederatedCredentials {
		byName[credential.Name] = credential
	}
	for _, credential := range decl.FederatedCredentials {
		// Subject.Equal compares the event lists as sets, so the same
		// events in another order change nothing (PLAT-PSA-24.06).
		stored, ok := byName[credential.Name]
		if !ok || stored.CIProviderID != credential.CIProviderID ||
			!subjectOf(stored).Equal(subjectOf(credential)) {
			return false
		}
	}
	return true
}

// importSourcePath is rbac.ImportSourcePath as an importError: an invalid
// source_path is InvalidArgument (PLAT-DATA-11, "Source path").
func importSourcePath(ctx context.Context, requested, current *string) (*string, *importError) {
	path, err := rbac.ImportSourcePath(ctx, requested, current)
	if err != nil {
		return nil, &importError{code: status.Code(err), message: status.Convert(err).Message()}
	}
	return path, nil
}

func equalOptional(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Delete deletes an account of the Repository under PLAT-PSA-13.
func (s *importService) Delete(ctx context.Context, id string) *importError {
	repo, problem := s.repositoryFor(ctx)
	if problem != nil {
		return problem
	}
	if _, problem := s.ownedAccount(ctx, repo, id); problem != nil {
		return problem
	}
	if apiProblem := s.svc.provisionerReady(); apiProblem != nil {
		return importUnavailable(apiProblem.Message)
	}
	unlock, apiProblem := s.svc.lock(ctx, id)
	if apiProblem != nil {
		return importInternal()
	}
	defer unlock()
	account, problem := s.ownedAccount(ctx, repo, id)
	if problem != nil {
		return problem
	}
	if account.Status != StatusDeleting && account.UserID != nil {
		// The import identity sees every gateway, so every solely owned
		// gateway blocks the delete (PLAT-PSA-13).
		filter := AccountGatewayFilter{AccountUserID: *account.UserID, CallerReadsAll: true, SoleOwner: true}
		blocking, err := s.svc.dao.ListAccountGateways(ctx, filter, 0, 0)
		if err != nil {
			return importInternal()
		}
		if len(blocking) > 0 {
			ids := make([]string, 0, len(blocking))
			for _, gateway := range blocking {
				ids = append(ids, gateway.ID)
			}
			sort.Strings(ids)
			return refuse(codes.FailedPrecondition, ReasonPruneRefused,
				"platform service account %q is the only owner of these gateways: %s", account.Name, strings.Join(ids, ", "))
		}
	}
	if err := s.data.markDeleting(ctx, account); err != nil {
		slog.ErrorContext(ctx, "imported account could not be marked deleting", "service_account_id", account.ID, "error", err)
		return importInternal()
	}
	if err := s.svc.finishDelete(ctx, account); err != nil {
		// Reconciliation finishes the deletion (PLAT-PSA-13).
		slog.WarnContext(ctx, "imported platform service-account deletion is pending", "service_account_id", account.ID, "error", err)
	}
	return nil
}

// Disable disables an account of the Repository after a refused prune
// (PLAT-PSA-27), under PLAT-PSA-12. Disabling a disabled account changes
// nothing.
func (s *importService) Disable(ctx context.Context, id string) (*PlatformServiceAccount, *importError) {
	repo, problem := s.repositoryFor(ctx)
	if problem != nil {
		return nil, problem
	}
	if _, problem := s.ownedAccount(ctx, repo, id); problem != nil {
		return nil, problem
	}
	if apiProblem := s.svc.provisionerReady(); apiProblem != nil {
		return nil, importUnavailable(apiProblem.Message)
	}
	unlock, apiProblem := s.svc.lock(ctx, id)
	if apiProblem != nil {
		return nil, importInternal()
	}
	defer unlock()
	account, problem := s.ownedAccount(ctx, repo, id)
	if problem != nil {
		return nil, problem
	}
	switch account.Status {
	case StatusReady, StatusDisabled, StatusDegraded:
	default:
		return nil, &importError{code: codes.FailedPrecondition, message: fmt.Sprintf("platform service account %q is not in a state that allows this operation", account.Name)}
	}
	if account.DisabledAt != nil && account.Status == StatusDisabled {
		return s.withDetails(ctx, account)
	}
	if account.DisabledAt == nil {
		now := s.svc.now().UTC()
		account.DisabledAt = &now
		// A change of disabled_at is a new generation (PLAT-PSA-29).
		account.Generation++
	}
	// Persist the request before calling Keycloak, so reconciliation can
	// finish it if this call fails (PLAT-PSA-12).
	account.Status = StatusDegraded
	if err := s.svc.dao.Update(ctx, account); err != nil {
		return nil, importInternal()
	}
	if err := s.svc.converge(ctx, account); err != nil {
		slog.WarnContext(ctx, "Keycloak imported platform service-account disable is pending", "service_account_id", account.ID, "error", err)
	}
	return s.settled(ctx, account)
}
