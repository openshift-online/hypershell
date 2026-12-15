package repositories

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

func (s *sqlRepositoryService) LockForImportWrite(ctx context.Context, id string) error {
	return s.dao.LockForImportWrite(ctx, id)
}

func (s *sqlRepositoryService) DeleteImpact(ctx context.Context, id string) (*DeleteImpact, *errors.ServiceError) {
	impact, err := s.dao.DeleteImpactSummary(ctx, id)
	if err != nil {
		return nil, errors.GeneralError("Unable to read what a delete of repository %s removes: %s", id, err)
	}
	return impact, nil
}

func (s *sqlRepositoryService) deleteImpact(ctx context.Context, id string) (*DeleteImpact, error) {
	runtimes, err := s.dao.ReferencingAgentRuntimes(ctx, id)
	if err != nil {
		return nil, err
	}
	soleOwners, err := s.dao.SoleGatewayOwners(ctx, id)
	if err != nil {
		return nil, err
	}
	resources, err := s.dao.ImportedResources(ctx, id)
	if err != nil {
		return nil, err
	}
	registered, err := s.dao.RegisteredCITrustCount(ctx, id)
	if err != nil {
		return nil, err
	}
	return NewDeleteImpact(resources, runtimes, soleOwners, registered), nil
}

// deleteRemovalBudget bounds the removal of all the imported resources of one
// delete. A removal can include Keycloak and gateway service-account cleanup,
// so the budget is longer than a typical request timeout; when it runs out the
// delete stops with the 503 of an incomplete delete, and a repeated delete
// continues from the resources not removed yet.
const deleteRemovalBudget = 2 * time.Minute

// Delete deletes Repository id with no caller check; see DeleteAs.
func (s *sqlRepositoryService) Delete(ctx context.Context, id string) *errors.ServiceError {
	return s.DeleteAs(ctx, id, nil)
}

// DeleteAs deletes Repository id and every resource that it imported
// (PLAT-DATA-46). It holds the import lock of the Repository for the whole
// delete, so no import write for it commits meanwhile, and re-reads the
// Repository under that lock with a row lock; authorize, when set, checks the
// caller against that read (404 when the Repository is gone, the error of
// authorize, for example 403, when the caller may no longer delete it). It
// checks the refusals before it changes anything (409), removes each imported
// resource with the delete of its Kind in removal order, stops at the first
// removal that fails or is pending, or when deleteRemovalBudget runs out (503,
// the Repository and the resources not removed yet are kept), and deletes the
// Repository record last, with its delete event.
//
// Known limitation: the request transaction is committed by the framework
// TransactionMiddleware after the handler writes its response, as for every
// REST write, so a 204 can reach the client before the commit; a commit that
// then fails leaves the Repository in place and a repeated delete completes
// it. Running the delete in a transaction of its own is not possible here: it
// would wait on the row lock that the request transaction holds.
func (s *sqlRepositoryService) DeleteAs(ctx context.Context, id string, authorize func(*Repository) *errors.ServiceError) *errors.ServiceError {
	if err := s.dao.LockForDelete(ctx, id); err != nil {
		if stderrors.Is(err, errDeleteInProgress) {
			// A second delete does not wait for the first, so it holds no
			// connection for the whole removal (PLAT-DATA-46, "Incomplete
			// delete").
			return httpError(http.StatusServiceUnavailable, "%sthe registration is busy: another delete or an import of it is in progress. Delete the registration again in a moment if it still exists.",
				deleteIncompleteReasonPrefix)
		}
		return errors.GeneralError("Unable to lock repository %s for its delete: %s", id, err)
	}
	repo, err := s.dao.GetForUpdate(ctx, id)
	if err != nil {
		return services.HandleGetError("Repository", "id", id, err)
	}
	if authorize != nil {
		if svcErr := authorize(repo); svcErr != nil {
			return svcErr
		}
	}
	impact, err := s.deleteImpact(ctx, id)
	if err != nil {
		return errors.GeneralError("Unable to read what a delete of repository %s removes: %s", id, err)
	}
	if refusal := impact.Refusal(repo.Name); refusal != "" {
		return errors.Conflict("%s%s", inUseReasonPrefix, refusal)
	}
	removalCtx, cancel := context.WithTimeout(ctx, deleteRemovalBudget)
	defer cancel()
	for _, r := range impact.Resources {
		if svcErr := s.removeImported(removalCtx, id, r); svcErr != nil {
			return svcErr
		}
	}
	if err := s.dao.Delete(ctx, id); err != nil {
		return errors.GeneralError("Unable to delete repository: %s", err)
	}
	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    repositoryEventSource,
		SourceID:  id,
		EventType: api.DeleteEventType,
	}); evErr != nil {
		return services.HandleDeleteError("Repository", evErr)
	}
	return nil
}

// keptSuffix ends the reason of an incomplete delete (PLAT-DATA-46,
// "Incomplete delete").
const keptSuffix = " The registration and the imported resources that were not removed are kept; delete the registration again to continue."

// removeImported removes r, or returns the 503 of an incomplete delete. The
// reason names the Kind and the name of r and holds no internal detail: the
// handler sends it as is, and the error is logged.
func (s *sqlRepositoryService) removeImported(ctx context.Context, repositoryID string, r ImportedResource) *errors.ServiceError {
	if s.remover == nil {
		slog.ErrorContext(ctx, "repository delete has no remover for imported resources",
			"repository_id", repositoryID, "kind", r.Kind, "resource_id", r.ID)
		return httpError(http.StatusServiceUnavailable, "%s%s %s could not be removed: the removal of imported resources is not available.%s",
			deleteIncompleteReasonPrefix, r.Kind, r.Name, keptSuffix)
	}
	if ctx.Err() != nil {
		slog.WarnContext(ctx, "repository delete stopped: the removal budget ran out",
			"repository_id", repositoryID, "kind", r.Kind, "resource_id", r.ID, "budget", deleteRemovalBudget)
		return httpError(http.StatusServiceUnavailable, "%sthe delete ran out of time before %s %s could be removed.%s",
			deleteIncompleteReasonPrefix, r.Kind, r.Name, keptSuffix)
	}
	err := s.remover.Remove(ctx, repositoryID, r)
	if err == nil {
		return nil
	}
	if stderrors.Is(err, errRemovalPending) {
		slog.WarnContext(ctx, "repository delete stopped: removal of an imported resource is pending",
			"repository_id", repositoryID, "kind", r.Kind, "resource_id", r.ID)
		return httpError(http.StatusServiceUnavailable, "%sthe removal of %s %s is pending.%s",
			deleteIncompleteReasonPrefix, r.Kind, r.Name, keptSuffix)
	}
	slog.ErrorContext(ctx, "repository delete stopped: removal of an imported resource failed",
		"repository_id", repositoryID, "kind", r.Kind, "resource_id", r.ID, "error", err)
	return httpError(http.StatusServiceUnavailable, "%s%s %s could not be removed.%s",
		deleteIncompleteReasonPrefix, r.Kind, r.Name, keptSuffix)
}
