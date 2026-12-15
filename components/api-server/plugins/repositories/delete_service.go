package repositories

import (
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

func (s *sqlRepositoryService) LockForImportWrite(ctx context.Context, id string) error {
	return s.dao.LockForImportWrite(ctx, id)
}

func (s *sqlRepositoryService) DeleteImpact(ctx context.Context, id string) (*DeleteImpact, *errors.ServiceError) {
	impact, err := s.deleteImpact(ctx, id)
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
	return &DeleteImpact{
		Resources:          sortForRemoval(resources),
		Runtimes:           runtimes,
		SoleOwners:         soleOwners,
		RegisteredCITrusts: registered,
	}, nil
}

// Delete deletes Repository id and every resource that it imported
// (PLAT-DATA-46). It holds the import lock of the Repository for the whole
// delete, so no import write for it commits meanwhile. It checks the refusals
// before it changes anything (409), removes each imported resource with the
// delete of its Kind in removal order, stops at the first removal that fails
// or is pending (503, the Repository and the resources not removed yet are
// kept), and deletes the Repository record last, with its delete event.
func (s *sqlRepositoryService) Delete(ctx context.Context, id string) *errors.ServiceError {
	if err := s.dao.LockForDelete(ctx, id); err != nil {
		return errors.GeneralError("Unable to lock repository %s for its delete: %s", id, err)
	}
	repo, err := s.dao.Get(ctx, id)
	if err != nil {
		return services.HandleGetError("Repository", "id", id, err)
	}
	impact, err := s.deleteImpact(ctx, id)
	if err != nil {
		return errors.GeneralError("Unable to read what a delete of repository %s removes: %s", id, err)
	}
	if refusal := impact.Refusal(repo.Name); refusal != "" {
		return errors.Conflict("%s%s", inUseReasonPrefix, refusal)
	}
	for _, r := range impact.Resources {
		if svcErr := s.removeImported(ctx, id, r); svcErr != nil {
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
