package ciTrusts

import (
	"context"
	stderrors "errors"
	"net/http"

	"gorm.io/gorm"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dberr"
	"github.com/openshift-online/hypershell/components/api-server/pkg/forgeid"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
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
}

// NewCITrustService returns the CITrust service. resolver resolves the
// immutable forge IDs of a subject (PLAT-DATA-25); it must not be nil.
func NewCITrustService(dao CITrustDao, events services.EventService, resolver forgeid.Resolver) CITrustService {
	return &sqlCITrustService{dao: dao, events: events, resolver: resolver}
}

var _ CITrustService = &sqlCITrustService{}

type sqlCITrustService struct {
	dao      CITrustDao
	events   services.EventService
	resolver forgeid.Resolver
}

func (s *sqlCITrustService) Get(ctx context.Context, id string) (*CITrust, *errors.ServiceError) {
	item, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("CITrust", "id", id, err)
	}
	return item, nil
}

func (s *sqlCITrustService) validate(ctx context.Context, ciTrust *CITrust) (ciProvider, *errors.ServiceError) {
	if ciTrust.CIProviderID == "" {
		return ciProvider{}, errors.Validation("ci_provider_id is required")
	}
	if ciTrust.GatewayID == "" {
		return ciProvider{}, errors.Validation("gateway_id is required")
	}
	if ciTrust.Role == "" {
		return ciProvider{}, errors.Validation("role is required")
	}
	provider, svcErr := s.validateSubject(ctx, ciTrust)
	if svcErr != nil {
		return ciProvider{}, svcErr
	}
	exists, err := s.dao.GatewayExists(ctx, ciTrust.GatewayID)
	if err != nil {
		return ciProvider{}, errors.GeneralError("unable to validate gateway_id: %s", err)
	}
	if !exists {
		return ciProvider{}, errors.Validation("gateway_id %q does not reference an existing Gateway", ciTrust.GatewayID)
	}
	return provider, nil
}

// ciProvider is what a CITrust write needs of its referenced CIProvider.
type ciProvider struct {
	forge  string
	issuer string
}

// validateSubject checks the trust's subject against the forge of its referenced
// CIProvider (PLAT-DATA-25 "Subject validation"). It runs before every create and
// update write, so a rejected write changes nothing. The message names the
// offending key and never echoes a credential.
func (s *sqlCITrustService) validateSubject(ctx context.Context, ciTrust *CITrust) (ciProvider, *errors.ServiceError) {
	forge, issuer, found, err := s.dao.CIProviderForge(ctx, ciTrust.CIProviderID)
	if err != nil {
		return ciProvider{}, errors.GeneralError("unable to validate ci_provider_id: %s", err)
	}
	if !found {
		return ciProvider{}, errors.Validation("ci_provider_id %q does not reference an existing CIProvider", ciTrust.CIProviderID)
	}
	if err := cisubject.Validate(forge, ciTrust.Subject()); err != nil {
		return ciProvider{}, errors.Validation("%s", err.Error())
	}
	return ciProvider{forge: forge, issuer: issuer}, nil
}

// resolveSubjectIDs records the immutable forge IDs of the trust's subject
// (PLAT-DATA-25 "Immutable forge identity"). The IDs come only from the
// forge: any value the caller sent is replaced. A refusal is a 400 naming the
// subject key, and an outage a 503, so a rejected write stores nothing.
func (s *sqlCITrustService) resolveSubjectIDs(ctx context.Context, provider ciProvider, ciTrust *CITrust) *errors.ServiceError {
	if s.resolver == nil {
		return errors.GeneralError("the forge identity resolver is not configured")
	}
	ids, err := s.resolver.Resolve(ctx, provider.forge, provider.issuer, ciTrust.Subject())
	if err != nil {
		return ForgeErrorToServiceError(err)
	}
	ciTrust.SubjectIDs = ids
	return nil
}

// ForgeErrorToServiceError maps a forge identity lookup error to the write
// rejection of PLAT-DATA-25: 400 naming the subject key when the forge refused
// the subject, 503 when the forge could not answer.
func ForgeErrorToServiceError(err error) *errors.ServiceError {
	var notFound *forgeid.NotFoundError
	if stderrors.As(err, &notFound) {
		return errors.Validation("%s", notFound.Error())
	}
	return &errors.ServiceError{
		Code:     errors.ErrorGeneral,
		Reason:   "forge identity lookup unavailable: " + err.Error(),
		HttpCode: http.StatusServiceUnavailable,
	}
}

// storedForUpdate loads the stored trust of an update and reports whether the
// update changes its subject or ci_provider_id, the inputs of PLAT-DATA-25
// subject validation and forge identity. A trust that is not stored yet counts
// as changed, so it is validated.
func (s *sqlCITrustService) storedForUpdate(ctx context.Context, ciTrust *CITrust) (*CITrust, bool, *errors.ServiceError) {
	current, err := s.dao.Get(ctx, ciTrust.ID)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, true, nil
		}
		return nil, false, errors.GeneralError("unable to load CITrust: %s", err)
	}
	return current, current.CIProviderID != ciTrust.CIProviderID || !current.Subject().Equal(ciTrust.Subject()), nil
}

func (s *sqlCITrustService) Create(ctx context.Context, ciTrust *CITrust) (*CITrust, *errors.ServiceError) {
	provider, svcErr := s.validate(ctx, ciTrust)
	if svcErr != nil {
		return nil, svcErr
	}
	if svcErr := s.resolveSubjectIDs(ctx, provider, ciTrust); svcErr != nil {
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
	return item, nil
}

func (s *sqlCITrustService) Replace(ctx context.Context, ciTrust *CITrust) (*CITrust, *errors.ServiceError) {
	// Validate the merged result of the update (PLAT-DATA-25) before writing,
	// but only when the update changes the subject or ci_provider_id. A write
	// that leaves both alone (the control plane's status-only write, or a PATCH
	// of role) is not a subject write, so a row stored before subject
	// validation stays writable and can be corrected or have its status set.
	//
	// An update that changes the matcher re-resolves the immutable forge IDs and
	// clears the realized status, so the trust is not Ready until the control
	// plane realizes the new matcher (PLAT-DATA-25, PLAT-CITR-06). Any other
	// update keeps the recorded IDs and makes no forge call.
	current, changed, svcErr := s.storedForUpdate(ctx, ciTrust)
	if svcErr != nil {
		return nil, svcErr
	}
	if changed {
		provider, svcErr := s.validateSubject(ctx, ciTrust)
		if svcErr != nil {
			return nil, svcErr
		}
		if svcErr := s.resolveSubjectIDs(ctx, provider, ciTrust); svcErr != nil {
			return nil, svcErr
		}
		if current != nil {
			ciTrust.StatusExchangeEndpoint = nil
			ciTrust.StatusWorkspace = nil
			ciTrust.StatusWorkflowHint = nil
		}
	} else if current != nil {
		ciTrust.SubjectIDs = current.SubjectIDs
	}
	item, err := s.dao.Replace(ctx, ciTrust)
	if err != nil {
		if svcErr := conflictForDuplicateName(err, ciTrust.Name); svcErr != nil {
			return nil, svcErr
		}
		return nil, errors.GeneralError("unable to update CITrust: %s", err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    ciTrustEventSource,
		SourceID:  item.ID,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return nil, services.HandleUpdateError("CITrust", evErr)
	}
	return item, nil
}

func (s *sqlCITrustService) Delete(ctx context.Context, id string) *errors.ServiceError {
	if err := s.dao.Delete(ctx, id); err != nil {
		return errors.GeneralError("unable to delete CITrust: %s", err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    ciTrustEventSource,
		SourceID:  id,
		EventType: api.DeleteEventType,
	}); evErr != nil {
		return services.HandleDeleteError("CITrust", evErr)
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
