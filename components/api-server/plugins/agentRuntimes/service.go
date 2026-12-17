package agentRuntimes

import (
	"context"
	"net/http"

	"github.com/openshift-online/hypershell/components/api-server/pkg/dberr"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// agentRuntimeEventSource is the event broker Source string for AgentRuntime
// mutations. The gRPC watch handler filters the shared broker fan-out on this
// value, so it MUST match the Source written here on create/update/delete.
const agentRuntimeEventSource = "AgentRuntimes"

type AgentRuntimeService interface {
	Get(ctx context.Context, id string) (*AgentRuntime, *errors.ServiceError)
	// GetUnscoped returns an AgentRuntime including soft-deleted rows, for the
	// watch handler to resolve a deleted runtime's effective cluster.
	GetUnscoped(ctx context.Context, id string) (*AgentRuntime, *errors.ServiceError)
	Create(ctx context.Context, agentRuntime *AgentRuntime) (*AgentRuntime, *errors.ServiceError)
	Replace(ctx context.Context, agentRuntime *AgentRuntime) (*AgentRuntime, *errors.ServiceError)
	Delete(ctx context.Context, id string) *errors.ServiceError
	All(ctx context.Context) (AgentRuntimeList, *errors.ServiceError)
	FindByIDs(ctx context.Context, ids []string) (AgentRuntimeList, *errors.ServiceError)
	// UpdateStatus persists a control-plane-owned status lifecycle transition and
	// its detail message, then republishes the runtime so watchers observe it.
	UpdateStatus(ctx context.Context, id, statusValue string, statusMessage *string) (*AgentRuntime, *errors.ServiceError)
}

// NewAgentRuntimeService returns the AgentRuntime service. gatewayClusters
// returns the gateway -> cluster lookup used to check an explicit cluster_id
// against the referenced gateway; it is called per write so it follows the
// service registry. A nil provider, or one that returns nil, refuses any write
// that sets cluster_id (fail closed).
func NewAgentRuntimeService(dao AgentRuntimeDao, events services.EventService, gatewayClusters func() GatewayClusterLookup) AgentRuntimeService {
	return &sqlAgentRuntimeService{dao: dao, events: events, gatewayClusters: gatewayClusters}
}

var _ AgentRuntimeService = &sqlAgentRuntimeService{}

type sqlAgentRuntimeService struct {
	dao             AgentRuntimeDao
	events          services.EventService
	gatewayClusters func() GatewayClusterLookup
}

func (s *sqlAgentRuntimeService) Get(ctx context.Context, id string) (*AgentRuntime, *errors.ServiceError) {
	agentRuntime, err := s.dao.Get(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("AgentRuntime", "id", id, err)
	}
	return agentRuntime, nil
}

func (s *sqlAgentRuntimeService) GetUnscoped(ctx context.Context, id string) (*AgentRuntime, *errors.ServiceError) {
	agentRuntime, err := s.dao.GetUnscoped(ctx, id)
	if err != nil {
		return nil, services.HandleGetError("AgentRuntime", "id", id, err)
	}
	return agentRuntime, nil
}

// validate enforces the repository selector contract: a non-empty selector
// requires a repository_id (422), and a set repository_id must reference an
// existing Repository.
func (s *sqlAgentRuntimeService) validate(ctx context.Context, agentRuntime *AgentRuntime) *errors.ServiceError {
	hasRepository := agentRuntime.RepositoryId != nil && *agentRuntime.RepositoryId != ""
	if len(agentRuntime.Selector) > 0 && !hasRepository {
		return errors.UnprocessableEntity("selector requires repository_id to be set")
	}
	if hasRepository {
		exists, err := s.dao.RepositoryExists(ctx, *agentRuntime.RepositoryId)
		if dberr.IsLockNotAvailable(err) {
			// A delete of the Repository is running (PLAT-DATA-46): answer at
			// once with a retryable 503 instead of waiting for the delete.
			e := errors.BadRequest("repository_id %q references a Repository that is being changed or deleted; try again in a moment", *agentRuntime.RepositoryId)
			e.HttpCode = http.StatusServiceUnavailable
			return e
		}
		if err != nil {
			return errors.GeneralError("Unable to validate repository_id: %s", err)
		}
		if !exists {
			return errors.Validation("repository_id %q does not reference an existing Repository", *agentRuntime.RepositoryId)
		}
	}
	return nil
}

// validateCluster enforces that an explicit cluster_id names the cluster the
// referenced gateway is assigned to. The runtime runs where cluster_id says, and
// the caller's authority comes from managing the gateway, so a cluster_id that
// is not the gateway's own would place the runtime on a cluster the gateway
// does not grant. An empty cluster_id keeps the derived placement
// (PLAT-DATA-08). previous is the stored row on update, or nil on create: an
// update that changes neither cluster_id nor gateway_id is not re-checked, so
// a runtime whose gateway was later moved stays editable.
func (s *sqlAgentRuntimeService) validateCluster(ctx context.Context, agentRuntime, previous *AgentRuntime) *errors.ServiceError {
	if agentRuntime.ClusterId == "" {
		return nil
	}
	if previous != nil && previous.ClusterId == agentRuntime.ClusterId && previous.GatewayId == agentRuntime.GatewayId {
		return nil
	}
	var lookup GatewayClusterLookup
	if s.gatewayClusters != nil {
		lookup = s.gatewayClusters()
	}
	if lookup == nil {
		return errors.GeneralError("Unable to validate cluster_id: gateway lookup unavailable")
	}
	gatewayCluster, found, svcErr := lookup(ctx, agentRuntime.GatewayId)
	if svcErr != nil {
		return errors.GeneralError("Unable to validate cluster_id")
	}
	if !found {
		return errors.Validation("gateway_id does not reference an existing Gateway")
	}
	if gatewayCluster == "" || gatewayCluster != agentRuntime.ClusterId {
		return errors.Validation("cluster_id must be omitted or equal the cluster of the referenced gateway")
	}
	return nil
}

func (s *sqlAgentRuntimeService) Create(ctx context.Context, agentRuntime *AgentRuntime) (*AgentRuntime, *errors.ServiceError) {
	if svcErr := s.validate(ctx, agentRuntime); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := s.validateCluster(ctx, agentRuntime, nil); svcErr != nil {
		return nil, svcErr
	}
	agentRuntime, err := s.dao.Create(ctx, agentRuntime)
	if err != nil {
		return nil, errors.GeneralError("Unable to create agent runtime: %s", err)
	}

	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    agentRuntimeEventSource,
		SourceID:  agentRuntime.ID,
		EventType: api.CreateEventType,
	}); evErr != nil {
		return nil, services.HandleCreateError("AgentRuntime", evErr)
	}

	return agentRuntime, nil
}

func (s *sqlAgentRuntimeService) Replace(ctx context.Context, agentRuntime *AgentRuntime) (*AgentRuntime, *errors.ServiceError) {
	if svcErr := s.validate(ctx, agentRuntime); svcErr != nil {
		return nil, svcErr
	}
	if agentRuntime.ClusterId != "" {
		previous, getErr := s.Get(ctx, agentRuntime.ID)
		if getErr != nil {
			return nil, getErr
		}
		if svcErr := s.validateCluster(ctx, agentRuntime, previous); svcErr != nil {
			return nil, svcErr
		}
	}
	agentRuntime, err := s.dao.Replace(ctx, agentRuntime)
	if err != nil {
		return nil, errors.GeneralError("Unable to update agent runtime: %s", err)
	}

	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    agentRuntimeEventSource,
		SourceID:  agentRuntime.ID,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return nil, services.HandleUpdateError("AgentRuntime", evErr)
	}

	return agentRuntime, nil
}

// UpdateStatus writes a control-plane-owned status lifecycle transition. It does
// not re-run the create/update validation (status is server-owned, not a
// client-supplied spec change) and short-circuits when neither status nor message
// changes, so a reconcile that re-confirms the current state issues no redundant
// write and fires no self-event - the server-side guard against a status
// write-back loop. A real transition persists and emits an update event so the
// control-plane watch, console, and CLI observe the new lifecycle value.
//
// The persist goes through dao.UpdateStatus, a column-scoped UPDATE of only the
// status columns, rather than a full-row Replace. A full-row Save would re-persist
// the spec snapshot read above and silently clobber a user PATCH that landed
// between the read and the write; scoping the write to the status columns leaves a
// concurrent spec change intact.
func (s *sqlAgentRuntimeService) UpdateStatus(ctx context.Context, id, statusValue string, statusMessage *string) (*AgentRuntime, *errors.ServiceError) {
	agentRuntime, getErr := s.Get(ctx, id)
	if getErr != nil {
		return nil, getErr
	}

	if stringPtrEqual(agentRuntime.Status, &statusValue) && stringPtrEqual(agentRuntime.StatusMessage, statusMessage) {
		return agentRuntime, nil
	}

	agentRuntime, err := s.dao.UpdateStatus(ctx, id, statusValue, statusMessage)
	if err != nil {
		return nil, errors.GeneralError("Unable to update agent runtime status: %s", err)
	}

	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    agentRuntimeEventSource,
		SourceID:  agentRuntime.ID,
		EventType: api.UpdateEventType,
	}); evErr != nil {
		return nil, services.HandleUpdateError("AgentRuntime", evErr)
	}

	return agentRuntime, nil
}

// stringPtrEqual reports whether two optional strings carry the same value,
// treating nil and a pointer to "" as distinct so clearing a message is a real
// change.
func stringPtrEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *sqlAgentRuntimeService) Delete(ctx context.Context, id string) *errors.ServiceError {
	if err := s.dao.Delete(ctx, id); err != nil {
		return errors.GeneralError("Unable to delete agent runtime: %s", err)
	}

	if _, evErr := s.events.Create(ctx, &api.Event{
		Source:    agentRuntimeEventSource,
		SourceID:  id,
		EventType: api.DeleteEventType,
	}); evErr != nil {
		return services.HandleDeleteError("AgentRuntime", evErr)
	}

	return nil
}

func (s *sqlAgentRuntimeService) All(ctx context.Context) (AgentRuntimeList, *errors.ServiceError) {
	agentRuntimes, err := s.dao.All(ctx)
	if err != nil {
		return nil, errors.GeneralError("Unable to get all agent runtimes: %s", err)
	}
	return agentRuntimes, nil
}

func (s *sqlAgentRuntimeService) FindByIDs(ctx context.Context, ids []string) (AgentRuntimeList, *errors.ServiceError) {
	agentRuntimes, err := s.dao.FindByIDs(ctx, ids)
	if err != nil {
		return nil, errors.GeneralError("Unable to get agent runtimes: %s", err)
	}
	return agentRuntimes, nil
}
