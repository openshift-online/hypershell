package agentRuntimes_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/openshift-online/hypershell/components/api-server/plugins/agentRuntimes"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// fakeEventService is a no-op services.EventService for validation tests: the
// service emits a broker event on every successful create/update/delete, so the
// constructor needs an event service even though these tests do not assert on
// the emitted events.
type fakeEventService struct{}

func (f *fakeEventService) Get(ctx context.Context, id string) (*api.Event, *errors.ServiceError) {
	return &api.Event{}, nil
}
func (f *fakeEventService) Create(ctx context.Context, event *api.Event) (*api.Event, *errors.ServiceError) {
	return event, nil
}
func (f *fakeEventService) Replace(ctx context.Context, event *api.Event) (*api.Event, *errors.ServiceError) {
	return event, nil
}
func (f *fakeEventService) Delete(ctx context.Context, id string) *errors.ServiceError { return nil }
func (f *fakeEventService) All(ctx context.Context) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}
func (f *fakeEventService) FindByIDs(ctx context.Context, ids []string) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}
func (f *fakeEventService) FindUnreconciled(ctx context.Context, olderThan time.Duration) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}

func (f *fakeEventService) DeleteReconciledBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	return 0, nil
}

func (f *fakeEventService) DeleteCreatedBefore(context.Context, time.Time, int) (int64, *errors.ServiceError) {
	return 0, nil
}
func (f *fakeEventService) FindBySourceAndType(ctx context.Context, source string, eventType api.EventType) (api.EventList, *errors.ServiceError) {
	return api.EventList{}, nil
}

// fakeAgentRuntimeDao is an in-memory AgentRuntimeDao for validation tests.
type fakeAgentRuntimeDao struct {
	repositoryExists bool
	// repositoryExistsErr, when set, is returned by RepositoryExists.
	repositoryExistsErr error
	// getResult, when set, is returned by Get so a test can seed the current row;
	// nil returns an empty AgentRuntime (the default for validation tests).
	getResult *agentRuntimes.AgentRuntime
	// replaceCalls counts Replace invocations so a test can assert the status
	// write short-circuits when nothing changes.
	replaceCalls int
	// updateStatusCalls counts UpdateStatus invocations so a test can assert the
	// status write-back goes through the column-scoped path (and short-circuits
	// when nothing changes).
	updateStatusCalls int
}

func (f *fakeAgentRuntimeDao) Get(ctx context.Context, id string) (*agentRuntimes.AgentRuntime, error) {
	if f.getResult != nil {
		return f.getResult, nil
	}
	return &agentRuntimes.AgentRuntime{}, nil
}

func (f *fakeAgentRuntimeDao) GetUnscoped(ctx context.Context, id string) (*agentRuntimes.AgentRuntime, error) {
	return &agentRuntimes.AgentRuntime{}, nil
}

func (f *fakeAgentRuntimeDao) Create(ctx context.Context, ar *agentRuntimes.AgentRuntime) (*agentRuntimes.AgentRuntime, error) {
	return ar, nil
}

func (f *fakeAgentRuntimeDao) Replace(ctx context.Context, ar *agentRuntimes.AgentRuntime) (*agentRuntimes.AgentRuntime, error) {
	f.replaceCalls++
	return ar, nil
}

func (f *fakeAgentRuntimeDao) UpdateStatus(ctx context.Context, id string, status string, statusMessage *string) (*agentRuntimes.AgentRuntime, error) {
	f.updateStatusCalls++
	ar := &agentRuntimes.AgentRuntime{}
	if f.getResult != nil {
		cp := *f.getResult
		ar = &cp
	}
	s := status
	ar.Status = &s
	ar.StatusMessage = statusMessage
	return ar, nil
}

func (f *fakeAgentRuntimeDao) Delete(ctx context.Context, id string) error { return nil }

func (f *fakeAgentRuntimeDao) FindByIDs(ctx context.Context, ids []string) (agentRuntimes.AgentRuntimeList, error) {
	return agentRuntimes.AgentRuntimeList{}, nil
}

func (f *fakeAgentRuntimeDao) All(ctx context.Context) (agentRuntimes.AgentRuntimeList, error) {
	return agentRuntimes.AgentRuntimeList{}, nil
}

func (f *fakeAgentRuntimeDao) RepositoryExists(ctx context.Context, id string) (bool, error) {
	return f.repositoryExists, f.repositoryExistsErr
}

func strPtr(s string) *string { return &s }

// TestCreate_RepositoryLockedByDelete_503 pins the answer to an AgentRuntime
// write that names a Repository whose delete holds its row lock: the NOWAIT
// read fails with lock_not_available and the write answers a retryable 503
// instead of waiting for the delete (PLAT-DATA-46).
// Verifies: PLAT-DATA-46.11
func TestCreate_RepositoryLockedByDelete_503(t *testing.T) {
	dao := &fakeAgentRuntimeDao{repositoryExistsErr: &pgconn.PgError{Code: "55P03"}}
	svc := agentRuntimes.NewAgentRuntimeService(dao, &fakeEventService{}, gatewayOn("c-1"))
	ar := &agentRuntimes.AgentRuntime{
		Name:         "reviewer",
		ClusterId:    "c-1",
		GatewayId:    "g-1",
		RepositoryId: strPtr("repo-1"),
	}
	_, err := svc.Create(context.Background(), ar)
	if err == nil || err.HttpCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 while the repository is locked, got %v", err)
	}
}

// Verifies: PLAT-DATA-09.02
func TestCreate_SelectorWithoutRepository_422(t *testing.T) {
	svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{}, &fakeEventService{}, gatewayOn("c-1"))
	ar := &agentRuntimes.AgentRuntime{
		Name:      "reviewer",
		ClusterId: "c-1",
		GatewayId: "g-1",
		Selector:  []string{"agent/reviewable"},
	}
	_, err := svc.Create(context.Background(), ar)
	if err == nil || err.Code != errors.ErrorUnprocessableEntity {
		t.Fatalf("expected 422 unprocessable entity, got %v", err)
	}
	if err.HttpCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected HTTP 422, got %d", err.HttpCode)
	}
}

func TestCreate_SelectorWithRepository_OK(t *testing.T) {
	svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{repositoryExists: true}, &fakeEventService{}, gatewayOn("c-1"))
	ar := &agentRuntimes.AgentRuntime{
		Name:         "reviewer",
		ClusterId:    "c-1",
		GatewayId:    "g-1",
		RepositoryId: strPtr("repo-1"),
		Selector:     []string{"agent/reviewable", "agent/ready"},
	}
	if _, err := svc.Create(context.Background(), ar); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCreate_RepositoryDoesNotExist(t *testing.T) {
	svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{repositoryExists: false}, &fakeEventService{}, gatewayOn("c-1"))
	ar := &agentRuntimes.AgentRuntime{
		Name:         "reviewer",
		ClusterId:    "c-1",
		GatewayId:    "g-1",
		RepositoryId: strPtr("missing"),
	}
	_, err := svc.Create(context.Background(), ar)
	if err == nil || err.Code != errors.ErrorValidation {
		t.Fatalf("expected validation error for missing repository, got %v", err)
	}
}

func TestCreate_NoSelectorNoRepository_OK(t *testing.T) {
	svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{}, &fakeEventService{}, gatewayOn("c-1"))
	ar := &agentRuntimes.AgentRuntime{
		Name:      "plain",
		ClusterId: "c-1",
		GatewayId: "g-1",
	}
	if _, err := svc.Create(context.Background(), ar); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// cluster_id is optional: the scheduling cluster is derived from the referenced
// Gateway's placement, so a fully declarable agent omits it entirely.
func TestCreate_NoClusterID_OK(t *testing.T) {
	svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{}, &fakeEventService{}, gatewayOn("c-1"))
	ar := &agentRuntimes.AgentRuntime{
		Name:      "cluster-free",
		GatewayId: "g-1",
	}
	if _, err := svc.Create(context.Background(), ar); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateStatus_PersistsTransition(t *testing.T) {
	dao := &fakeAgentRuntimeDao{getResult: &agentRuntimes.AgentRuntime{Status: strPtr("Pending")}}
	svc := agentRuntimes.NewAgentRuntimeService(dao, &fakeEventService{}, gatewayOn("c-1"))

	got, err := svc.UpdateStatus(context.Background(), "ar-1", "Provisioning", nil)
	if err != nil {
		t.Fatalf("UpdateStatus returned error: %v", err)
	}
	if got.Status == nil || *got.Status != "Provisioning" {
		t.Fatalf("status = %v, want Provisioning", got.Status)
	}
	// The write-back must go through the column-scoped UpdateStatus, not a full-row
	// Replace that could clobber a concurrent spec PATCH.
	if dao.updateStatusCalls != 1 {
		t.Fatalf("updateStatusCalls = %d, want 1", dao.updateStatusCalls)
	}
	if dao.replaceCalls != 0 {
		t.Fatalf("replaceCalls = %d, want 0 (status write must not full-row Replace)", dao.replaceCalls)
	}
}

func TestUpdateStatus_SurfacesDegradedMessage(t *testing.T) {
	dao := &fakeAgentRuntimeDao{getResult: &agentRuntimes.AgentRuntime{Status: strPtr("Running")}}
	svc := agentRuntimes.NewAgentRuntimeService(dao, &fakeEventService{}, gatewayOn("c-1"))

	msg := `SecretSource "amber-key" failed to sync`
	got, err := svc.UpdateStatus(context.Background(), "ar-1", "Degraded", &msg)
	if err != nil {
		t.Fatalf("UpdateStatus returned error: %v", err)
	}
	if got.StatusMessage == nil || *got.StatusMessage != msg {
		t.Fatalf("status message = %v, want %q", got.StatusMessage, msg)
	}
}

// A reconcile that re-confirms the current status must not re-write the row (which
// would fire a self-event and risk a status write-back loop).
func TestUpdateStatus_ShortCircuitsWhenUnchanged(t *testing.T) {
	dao := &fakeAgentRuntimeDao{getResult: &agentRuntimes.AgentRuntime{Status: strPtr("Running")}}
	svc := agentRuntimes.NewAgentRuntimeService(dao, &fakeEventService{}, gatewayOn("c-1"))

	if _, err := svc.UpdateStatus(context.Background(), "ar-1", "Running", nil); err != nil {
		t.Fatalf("UpdateStatus returned error: %v", err)
	}
	if dao.updateStatusCalls != 0 {
		t.Fatalf("updateStatusCalls = %d, want 0 (no write when unchanged)", dao.updateStatusCalls)
	}
}
