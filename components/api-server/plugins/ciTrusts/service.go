package ciTrusts

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cibrokerstatus"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dberr"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// conflictForDuplicateName maps a PostgreSQL unique-violation on the name index to
// a 409 that names the conflicting field (SDLC-CONF-13, FINDING 2). name is the
// only unique index on a CITrust, so a unique violation is always a duplicate
// find-by-name key. The violation is detected by SQLSTATE 23505 through the shared
// dberr classifier, which covers BOTH driver error types - pgx (*pgconn.PgError) in
// production and lib/pq in the test session - not by substring-matching the message
// text, which is fragile against locale and wording changes (FINDING 5). It returns
// nil for any other error so the caller falls through to its generic error.
func conflictForDuplicateName(err error, name string) *errors.ServiceError {
	if dberr.IsUniqueViolation(err) {
		return errors.Conflict("a CITrust named %q already exists", name)
	}
	return nil
}

const ciTrustEventSource = "CITrusts"

// The values of repository_registration (PLAT-DATA-42).
const (
	RegistrationVerified      = "verified"
	RegistrationNotVerified   = "repository_not_verified"
	RegistrationNotRegistered = "repository_not_registered"
)

// NotRegisteredReasonPrefix starts the reason of a write that the repository
// lookup refuses in the verification mode enforce (PLAT-DATA-42).
const NotRegisteredReasonPrefix = "repository_not_registered: "

type CITrustService interface {
	Get(ctx context.Context, id string) (*CITrust, *errors.ServiceError)
	Create(ctx context.Context, ciTrust *CITrust) (*CITrust, *errors.ServiceError)
	Replace(ctx context.Context, ciTrust *CITrust) (*CITrust, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	All(ctx context.Context) (CITrustList, *errors.ServiceError)
	FindByIDs(ctx context.Context, ids []string) (CITrustList, *errors.ServiceError)
	// GatewayRepositoryID returns the ownership mark of the referenced gateway (nil
	// when the gateway is unowned, found=false when no live gateway has that id). It
	// backs the imported CITrust tenancy gate (SEC-RBAC-26).
	GatewayRepositoryID(ctx context.Context, gatewayID string) (repositoryID *string, found bool, svcErr *errors.ServiceError)
	// Annotate fills the read-time fields repository_registration and
	// enforce_would_block (PLAT-DATA-42).
	Annotate(ctx context.Context, items ...*CITrust) *errors.ServiceError
	// Options returns the CI trust options of a live gateway (PLAT-CITR-27):
	// found=false when no live gateway has that id. The caller decides
	// can_manage and allowed_roles.
	Options(ctx context.Context, gatewayID string) (opts *Options, found bool, svcErr *errors.ServiceError)
	// GetIncludingDeleted, ListPendingRevocations, FinalizeDeletion and
	// DeleteGatewayTrusts serve the durable deletion of PLAT-CITR-29.
	GetIncludingDeleted(ctx context.Context, id string) (*CITrust, *errors.ServiceError)
	ListPendingRevocations(ctx context.Context, clusterID string, offset, limit int) (CITrustList, int64, *errors.ServiceError)
	FinalizeDeletion(ctx context.Context, id string) *errors.ServiceError
	DeleteGatewayTrusts(ctx context.Context, gatewayID string) *errors.ServiceError
}

// MaxProviderOptions bounds the providers of the CI trust options
// (PLAT-CITR-27, STD-API-01).
const MaxProviderOptions = 100

// Options are the gateway-independent facts of the CI trust options.
type Options struct {
	BrokerAvailable bool
	Providers       []ProviderOption
	ProvidersTotal  int64
}

func NewCITrustService(dao CITrustDao, events services.EventService) CITrustService {
	return &sqlCITrustService{dao: dao, events: events}
}

var _ CITrustService = &sqlCITrustService{}

type sqlCITrustService struct {
	dao    CITrustDao
	events services.EventService
}

func (s *sqlCITrustService) Get(ctx context.Context, id string) (*CITrust, *errors.ServiceError) {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("CITrust", "id", id, err)
	}
	if svcErr := s.Annotate(ctx, item); svcErr != nil {
		return nil, svcErr
	}
	return item, nil
}

func (s *sqlCITrustService) validate(ctx context.Context, ciTrust *CITrust) *errors.ServiceError {
	if ciTrust.CIProviderID == "" {
		return errors.Validation("ci_provider_id is required")
	}
	if ciTrust.GatewayID == "" {
		return errors.Validation("gateway_id is required")
	}
	if ciTrust.Role == "" {
		return errors.Validation("role is required")
	}
	if svcErr := s.validateSubject(ctx, ciTrust); svcErr != nil {
		return svcErr
	}
	exists, err := s.dao.GatewayExists(ctx, ciTrust.GatewayID)
	if err != nil {
		return errors.GeneralError("unable to validate gateway_id: %s", err)
	}
	if !exists {
		return errors.Validation("gateway_id %q does not reference an existing Gateway", ciTrust.GatewayID)
	}
	return nil
}

// validateSubject checks the trust's subject against the forge of its referenced
// CIProvider (PLAT-DATA-25 "Subject validation"). It runs before every create and
// update write, so a rejected write changes nothing. The message names the
// offending key and never echoes a credential.
func (s *sqlCITrustService) validateSubject(ctx context.Context, ciTrust *CITrust) *errors.ServiceError {
	forge, found, err := s.dao.CIProviderForge(ctx, ciTrust.CIProviderID)
	if err != nil {
		return errors.GeneralError("unable to validate ci_provider_id: %s", err)
	}
	if !found {
		return errors.Validation("ci_provider_id %q does not reference an existing CIProvider", ciTrust.CIProviderID)
	}
	if err := cisubject.Validate(forge, ciTrust.Subject()); err != nil {
		return errors.Validation("%s", err.Error())
	}
	return nil
}

// subjectChanged reports whether an update changes the stored subject or
// ci_provider_id, the inputs of PLAT-DATA-25 subject validation. A trust that
// is not stored yet counts as changed, so it is validated.
func (s *sqlCITrustService) subjectChanged(ctx context.Context, ciTrust *CITrust) (*CITrust, bool, *errors.ServiceError) {
	current, err := s.dao.Get(ctx, ciTrust.ID)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, true, nil
		}
		return nil, false, errors.GeneralError("unable to load CITrust: %s", err)
	}
	return current, current.CIProviderID != ciTrust.CIProviderID || !current.Subject().Equal(ciTrust.Subject()), nil
}

// subjectRepositoryPath is the repository path that the subject names: the
// project path for the forge gitlab, the repository otherwise (PLAT-DATA-42).
func subjectRepositoryPath(forge string, ciTrust *CITrust) string {
	var path *string
	if forge == "gitlab" {
		path = ciTrust.SubjectProjectPath
	} else {
		path = ciTrust.SubjectRepository
	}
	if path == nil {
		return ""
	}
	return *path
}

// lookupRepository is the repository lookup of PLAT-DATA-42. It sets
// ciTrust.RegisteredRepositoryID to the Verified Repository that the subject
// names, or to "" when there is none. In the mode enforce, none refuses the
// write with a 400 whose reason starts with repository_not_registered.
func (s *sqlCITrustService) lookupRepository(ctx context.Context, ciTrust *CITrust) *errors.ServiceError {
	forge, found, err := s.dao.CIProviderForge(ctx, ciTrust.CIProviderID)
	if err != nil {
		return errors.GeneralError("unable to resolve ci_provider_id: %s", err)
	}
	if !found {
		return errors.Validation("ci_provider_id %q does not reference an existing CIProvider", ciTrust.CIProviderID)
	}
	path := subjectRepositoryPath(forge, ciTrust)
	repositoryID, err := s.dao.VerifiedRepositoryID(ctx, forge, path)
	if err != nil {
		return errors.GeneralError("unable to look up the registered repository: %s", err)
	}
	if repositoryID == "" && repoverify.Current().Enforce() {
		return errors.Validation("%s%s has no Verified repository registration for the provider %s", NotRegisteredReasonPrefix, path, forge)
	}
	ciTrust.RegisteredRepositoryID = repositoryID
	return nil
}

// Annotate fills the read-time fields repository_registration and
// enforce_would_block of each trust (PLAT-DATA-42).
func (s *sqlCITrustService) Annotate(ctx context.Context, items ...*CITrust) *errors.ServiceError {
	var ids []string
	for _, item := range items {
		if item != nil && item.RegisteredRepositoryID != "" {
			ids = append(ids, item.RegisteredRepositoryID)
		}
	}
	states, err := s.dao.RepositoryStates(ctx, ids)
	if err != nil {
		return errors.GeneralError("unable to resolve the registered repositories: %s", err)
	}
	for _, item := range items {
		if item == nil {
			continue
		}
		item.RepositoryRegistration = registrationOf(item.RegisteredRepositoryID, states)
		item.EnforceWouldBlock = []string{}
		if item.RepositoryRegistration != RegistrationVerified {
			item.EnforceWouldBlock = []string{item.RepositoryRegistration}
		}
	}
	return nil
}

func registrationOf(repositoryID string, states map[string]string) string {
	if repositoryID == "" {
		return RegistrationNotRegistered
	}
	state, ok := states[repositoryID]
	switch {
	case !ok:
		return RegistrationNotRegistered
	case state == repoverify.StateVerified:
		return RegistrationVerified
	default:
		return RegistrationNotVerified
	}
}

func (s *sqlCITrustService) Create(ctx context.Context, ciTrust *CITrust) (*CITrust, *errors.ServiceError) {
	if svcErr := s.validate(ctx, ciTrust); svcErr != nil {
		return nil, svcErr
	}
	// Events are stored sorted, so the same names in another order are the
	// same stored value (PLAT-DATA-25).
	ciTrust.SubjectEvents = cisubject.NormalizeEventsPtr(ciTrust.SubjectEvents)
	if svcErr := s.lookupRepository(ctx, ciTrust); svcErr != nil {
		return nil, svcErr
	}
	item, err := s.dao.Create(ctx, ciTrust)
	if err != nil {
		if svcErr := conflictForDuplicateName(err, ciTrust.Name); svcErr != nil {
			return nil, svcErr
		}
		return nil, errors.GeneralError("unable to create CITrust: %s", err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    ciTrustEventSource,
		SourceID:  item.ID,
		EventType: api.CreateEventType,
	}); evErr != nil {
		return nil, services.HandleCreateError("CITrust", evErr)
	}
	if svcErr := s.Annotate(ctx, item); svcErr != nil {
		return nil, svcErr
	}
	return item, nil
}

func (s *sqlCITrustService) Replace(ctx context.Context, ciTrust *CITrust) (*CITrust, *errors.ServiceError) {
	// Validate the merged result of the update (PLAT-DATA-25) before writing,
	// but only when the update changes the subject or ci_provider_id. A write
	// that leaves both alone (the control plane's status-only write, or a PATCH
	// of role) is not a subject write, so a row stored before subject
	// validation stays writable and can be corrected or have its status set.
	// The same condition gates the repository lookup (PLAT-DATA-42): an update
	// that changes neither keeps the stored link, and a client value of
	// registered_repository_id is ignored.
	current, changed, svcErr := s.subjectChanged(ctx, ciTrust)
	if svcErr != nil {
		return nil, svcErr
	}
	if current != nil {
		ciTrust.RegisteredRepositoryID = current.RegisteredRepositoryID
	}
	if changed {
		if svcErr := s.validateSubject(ctx, ciTrust); svcErr != nil {
			return nil, svcErr
		}
		if svcErr := s.lookupRepository(ctx, ciTrust); svcErr != nil {
			return nil, svcErr
		}
	}
	ciTrust.SubjectEvents = cisubject.NormalizeEventsPtr(ciTrust.SubjectEvents)
	item, err := s.dao.Replace(ctx, ciTrust)
	if err != nil {
		if svcErr := conflictForDuplicateName(err, ciTrust.Name); svcErr != nil {
			return nil, svcErr
		}
		return nil, errors.GeneralError("unable to update CITrust: %s", err)
	}
	if changed {
		if err := s.dao.SetRegisteredRepository(ctx, item.ID, ciTrust.RegisteredRepositoryID); err != nil {
			return nil, errors.GeneralError("unable to update CITrust: %s", err)
		}
		item.RegisteredRepositoryID = ciTrust.RegisteredRepositoryID
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    ciTrustEventSource,
		SourceID:  item.ID,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return nil, services.HandleUpdateError("CITrust", evErr)
	}
	if svcErr := s.Annotate(ctx, item); svcErr != nil {
		return nil, svcErr
	}
	return item, nil
}

// Delete soft-deletes the CITrust and makes it a revocation-pending tombstone
// with its revocation context, in the transaction of the delete event
// (ci-trust-ext-api.spec.md PLAT-CITR-29). Every delete path uses it: REST,
// the declarative import prune, and the Repository and Gateway cascades. When
// the referenced Gateway has no cluster, or the trust has no realization
// status, no control plane has reported the trust realized, so the tombstone is
// recorded finalized. When the context cannot be read, the delete fails and the
// request transaction rolls back.
func (s *sqlCITrustService) Delete(ctx context.Context, id string) *errors.ServiceError {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return services.HandleGetError("CITrust", "id", id, err)
	}
	rc, err := s.revocationContext(ctx, item)
	if err != nil {
		db.MarkForRollback(ctx, err)
		return errors.GeneralError("unable to delete CITrust %s: %s", id, err)
	}
	if err := s.dao.Delete(ctx, id); err != nil {
		return errors.GeneralError("unable to delete CITrust: %s", err)
	}
	if err := s.dao.MarkRevocation(ctx, id, rc); err != nil {
		return errors.GeneralError("unable to delete CITrust %s: %s", id, err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    ciTrustEventSource,
		SourceID:  id,
		EventType: api.DeleteEventType,
	}); evErr != nil {
		db.MarkForRollback(ctx, evErr)
		return services.HandleDeleteError("CITrust", evErr)
	}
	return nil
}

// revocationContext reads the revocation context of item as it is now
// (PLAT-CITR-29, "Tombstone").
func (s *sqlCITrustService) revocationContext(ctx context.Context, item *CITrust) (RevocationContext, error) {
	src, err := s.dao.RevocationSource(ctx, item.GatewayID, item.CIProviderID)
	if err != nil {
		return RevocationContext{}, err
	}
	if !src.GatewayFound {
		return RevocationContext{}, fmt.Errorf("read the revocation context: gateway %s not found", item.GatewayID)
	}
	if !src.ForgeFound {
		return RevocationContext{}, fmt.Errorf("read the revocation context: CI provider %s not found", item.CIProviderID)
	}
	state := RevocationStatePending
	if src.ClusterID == "" || !item.IsRealized() {
		state = RevocationStateFinalized
	}
	return RevocationContext{
		State:           state,
		ClusterID:       src.ClusterID,
		GatewayClientID: GatewayKeycloakClientID(item.GatewayID, src.Oidc),
		Forge:           src.Forge,
		IdpAlias:        src.IdpAlias,
	}, nil
}

// GatewayKeycloakClientID returns the Keycloak client id of a gateway
// (PLAT-CITR-13): the persisted oidc client_id, or the gateway id when none is
// persisted. A value that is not a JSON object with a non-empty string under the
// exact key client_id falls back to the gateway id, as
// TombstoneTrustsOfDeletedGatewaysSQL does, so a malformed value never blocks a
// delete or a Gateway cascade. The control plane checks the recorded value again
// before it uses it.
func GatewayKeycloakClientID(gatewayID string, oidc *string) string {
	if oidc == nil {
		return gatewayID
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(*oidc), &fields); err != nil {
		return gatewayID
	}
	var clientID string
	if err := json.Unmarshal(fields["client_id"], &clientID); err != nil || clientID == "" {
		return gatewayID
	}
	return clientID
}

// GetIncludingDeleted returns the CITrust even when it is a tombstone, with its
// revocation context (GetCITrust with include_deleted, PLAT-CITR-29).
func (s *sqlCITrustService) GetIncludingDeleted(ctx context.Context, id string) (*CITrust, *errors.ServiceError) {
	item, err := s.dao.GetUnscoped(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("CITrust", "id", id, err)
	}
	if !item.IsTombstone() {
		if svcErr := s.Annotate(ctx, item); svcErr != nil {
			return nil, svcErr
		}
	}
	return item, nil
}

// ListPendingRevocations returns a page of the revocation-pending tombstones of
// clusterID (ListPendingCITrustRevocations, PLAT-CITR-29).
func (s *sqlCITrustService) ListPendingRevocations(ctx context.Context, clusterID string, offset, limit int) (CITrustList, int64, *errors.ServiceError) {
	if clusterID == "" {
		return nil, 0, errors.Validation("cluster_id is required")
	}
	items, total, err := s.dao.ListPendingRevocations(ctx, clusterID, offset, limit)
	if err != nil {
		return nil, 0, errors.GeneralError("unable to list pending CITrust revocations: %s", err)
	}
	return items, total, nil
}

// FinalizeDeletion marks a revocation-pending tombstone finalized
// (FinalizeCITrustDeletion, PLAT-CITR-29). A finalized tombstone succeeds and
// changes nothing; a live CITrust is FAILED_PRECONDITION (a Conflict service
// error); an unknown id is NOT_FOUND.
func (s *sqlCITrustService) FinalizeDeletion(ctx context.Context, id string) *errors.ServiceError {
	item, err := s.dao.GetUnscoped(ctx, id)
	if err != nil {
		return services.HandleGetError("CITrust", "id", id, err)
	}
	if !item.IsTombstone() {
		return ErrFinalizeLiveCITrust(id)
	}
	if _, err := s.dao.FinalizeRevocation(ctx, id); err != nil {
		return errors.GeneralError("unable to finalize the deletion of CITrust %s: %s", id, err)
	}
	return nil
}

// ErrFinalizeLiveCITrust is the refusal to finalize a live CITrust.
func ErrFinalizeLiveCITrust(id string) *errors.ServiceError {
	return errors.Conflict("CITrust %s is not deleted", id)
}

// DeleteGatewayTrusts deletes every live CITrust of gatewayID through Delete,
// so each one becomes a revocation-pending tombstone (PLAT-CITR-05, the
// cascade of a Gateway delete). It runs in the Gateway delete transaction,
// after the Gateway row is soft-deleted.
func (s *sqlCITrustService) DeleteGatewayTrusts(ctx context.Context, gatewayID string) *errors.ServiceError {
	ids, err := s.dao.GatewayTrustIDs(ctx, gatewayID)
	if err != nil {
		return errors.GeneralError("unable to delete the CITrusts of gateway %s: %s", gatewayID, err)
	}
	for _, id := range ids {
		if svcErr := s.Delete(ctx, id); svcErr != nil {
			return svcErr
		}
	}
	return nil
}

func (s *sqlCITrustService) All(ctx context.Context) (CITrustList, *errors.ServiceError) {
	items, err := s.dao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("unable to get all CITrusts: %s", err)
	}
	return items, nil
}

func (s *sqlCITrustService) FindByIDs(ctx context.Context, ids []string) (CITrustList, *errors.ServiceError) {
	items, err := s.dao.FindByIDs(ctx, ids)
	if err != nil {
		return nil, errors.GeneralError("unable to get CITrusts: %s", err)
	}
	return items, nil
}

func (s *sqlCITrustService) GatewayRepositoryID(ctx context.Context, gatewayID string) (*string, bool, *errors.ServiceError) {
	repositoryID, found, err := s.dao.GatewayRepositoryID(ctx, gatewayID)
	if err != nil {
		return nil, false, errors.GeneralError("unable to resolve gateway ownership: %s", err)
	}
	return repositoryID, found, nil
}

func (s *sqlCITrustService) Options(ctx context.Context, gatewayID string) (*Options, bool, *errors.ServiceError) {
	exists, err := s.dao.GatewayExists(ctx, gatewayID)
	if err != nil {
		return nil, false, errors.GeneralError("unable to resolve the gateway: %s", err)
	}
	if !exists {
		return nil, false, nil
	}
	providers, total, err := s.dao.ProviderOptions(ctx, MaxProviderOptions)
	if err != nil {
		return nil, false, errors.GeneralError("unable to list the CI providers: %s", err)
	}
	// broker_available comes from the broker settings read at start, with no
	// Keycloak or Kubernetes call (PLAT-CITR-19, PLAT-CITR-27).
	return &Options{BrokerAvailable: cibrokerstatus.Available(), Providers: providers, ProvidersTotal: total}, true, nil
}
