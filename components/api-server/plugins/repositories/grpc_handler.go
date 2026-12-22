package repositories

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type repositoryGRPCHandler struct {
	pb.UnimplementedRepositoryServiceServer
	service    RepositoryService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewRepositoryGRPCHandler(svc RepositoryService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.RepositoryServiceServer {
	return &repositoryGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

func (h *repositoryGRPCHandler) GetRepository(ctx context.Context, req *pb.GetRepositoryRequest) (*pb.GetRepositoryResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	item, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	v, err := h.view(ctx, item)
	if err != nil {
		return nil, err
	}
	return &pb.GetRepositoryResponse{Repository: repositoryToProto(item, v)}, nil
}

func (h *repositoryGRPCHandler) CreateRepository(ctx context.Context, req *pb.CreateRepositoryRequest) (*pb.CreateRepositoryResponse, error) {
	if err := grpcutil.ValidateStringField("name", req.Name, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("url", req.Url, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("provider", req.Provider, true); err != nil {
		return nil, err
	}
	// secret_source_id is optional: a public repository is registered with no
	// credential and read anonymously. When set, the service layer FK-validates it.
	item := &Repository{
		Name:           req.Name,
		Url:            req.Url,
		Provider:       req.Provider,
		SecretSourceId: req.SecretSourceId,
		DefaultBranch:  req.DefaultBranch,
		ImportPath:     req.ImportPath,
	}
	created, svcErr := h.service.Create(ctx, item)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	v, err := h.view(ctx, created)
	if err != nil {
		return nil, err
	}
	return &pb.CreateRepositoryResponse{Repository: repositoryToProto(created, v)}, nil
}

func (h *repositoryGRPCHandler) UpdateRepository(ctx context.Context, req *pb.UpdateRepositoryRequest) (*pb.UpdateRepositoryResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	if rbac.IsRepositoryStatusOnlyUpdate(req) {
		// The import reconciler's status write (SEC-RBAC-38) changes only status:
		// no import_path default, no url validation, no url uniqueness check.
		updated, svcErr := h.service.UpdateStatus(ctx, req.Id, req.Status)
		if svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		return h.updateResponse(ctx, updated)
	}
	if req.Status != nil {
		// status is written only by the status-only write of SEC-RBAC-38.
		return nil, status.Error(codes.InvalidArgument, "status is set only by a status-only update")
	}
	// Only secret_source_id changes after create (PLAT-DATA-10).
	updated, svcErr := h.service.Patch(ctx, req.Id, RepositoryPatchRequest{
		SecretSourceId: req.SecretSourceId,
		DefaultBranch:  req.DefaultBranch,
		ImportPath:     req.ImportPath,
	})
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return h.updateResponse(ctx, updated)
}

func (h *repositoryGRPCHandler) updateResponse(ctx context.Context, r *Repository) (*pb.UpdateRepositoryResponse, error) {
	v, err := h.view(ctx, r)
	if err != nil {
		return nil, err
	}
	return &pb.UpdateRepositoryResponse{Repository: repositoryToProto(r, v)}, nil
}

// view computes the read-time fields of r.
func (h *repositoryGRPCHandler) view(ctx context.Context, r *Repository) (view, error) {
	statuses, vc, svcErr := h.service.Statuses(ctx)
	if svcErr != nil {
		return view{}, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return viewOf(r, statuses, vc), nil
}

// ReportRepositoryObservation is the observation report of PLAT-DATA-40. The
// authorizer admits only the control plane that reconciles Repository id.
func (h *repositoryGRPCHandler) ReportRepositoryObservation(ctx context.Context, req *pb.ReportRepositoryObservationRequest) (*pb.ReportRepositoryObservationResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	o := &Observation{
		ForgeRepositoryID:  req.ForgeRepositoryId,
		ForgeOwnerID:       req.ForgeOwnerId,
		ForgeFullName:      req.ForgeFullName,
		ForgeDefaultBranch: req.ForgeDefaultBranch,
		CommitSha:          req.CommitSha,
		RegistrationFile:   req.RegistrationFile,
	}
	switch req.Result {
	case pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_FOUND:
		o.Result = ResultFound
	case pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_NOT_FOUND:
		o.Result = ResultNotFound
	case pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_NOT_PUBLIC:
		o.Result = ResultNotPublic
	case pb.RepositoryObservationResult_REPOSITORY_OBSERVATION_RESULT_READ_FAILED:
		o.Result = ResultReadFailed
	}
	switch req.GetReadFailure() {
	case pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_RATE_LIMITED:
		o.ReadFailure = ReadFailureRateLimited
	case pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_SERVER_ERROR:
		o.ReadFailure = ReadFailureServerError
	case pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_TIMEOUT:
		o.ReadFailure = ReadFailureTimeout
	case pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_INVALID_RESPONSE:
		o.ReadFailure = ReadFailureInvalidResponse
	case pb.RepositoryReadFailure_REPOSITORY_READ_FAILURE_CREDENTIAL_REJECTED:
		o.ReadFailure = ReadFailureCredentialRejected
	}
	switch req.GetFailedRead() {
	case pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REPOSITORY:
		o.FailedRead = FailedReadRepository
	case pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_DEFAULT_BRANCH_COMMIT:
		o.FailedRead = FailedReadDefaultBranchCommit
	case pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_REGISTRATION_FILE:
		o.FailedRead = FailedReadRegistrationFile
	case pb.RepositoryFailedRead_REPOSITORY_FAILED_READ_NONE:
		o.FailedRead = FailedReadNone
	}
	if req.GetVerificationRequestedAt() != nil {
		if err := req.GetVerificationRequestedAt().CheckValid(); err != nil {
			return nil, status.Error(codes.InvalidArgument, "verification_requested_at is not a valid timestamp")
		}
		t := req.GetVerificationRequestedAt().AsTime()
		o.VerificationRequestedAt = &t
	}
	switch req.GetPullRequestSearch() {
	case pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_DONE:
		o.PullRequestSearch = PullRequestSearchDone
	case pb.RepositoryPullRequestSearch_REPOSITORY_PULL_REQUEST_SEARCH_SKIPPED:
		o.PullRequestSearch = PullRequestSearchSkipped
	}
	for _, c := range req.GetPullRequestCandidates() {
		o.PullRequestCandidates = append(o.PullRequestCandidates, PullRequestCandidate{
			Number:           c.GetNumber(),
			Title:            c.GetTitle(),
			Author:           c.GetAuthor(),
			HeadCommitSha:    c.GetHeadCommitSha(),
			RegistrationFile: c.GetRegistrationFile(),
		})
	}
	updated, err := h.service.ReportObservation(ctx, req.Id, o)
	if err != nil {
		return nil, err
	}
	v, err := h.view(ctx, updated)
	if err != nil {
		return nil, err
	}
	return &pb.ReportRepositoryObservationResponse{Repository: repositoryToProto(updated, v)}, nil
}

func (h *repositoryGRPCHandler) DeleteRepository(ctx context.Context, req *pb.DeleteRepositoryRequest) (*pb.DeleteRepositoryResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	if svcErr := h.service.Delete(ctx, req.Id); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteRepositoryResponse{}, nil
}

func (h *repositoryGRPCHandler) ListRepositories(ctx context.Context, req *pb.ListRepositoriesRequest) (*pb.ListRepositoriesResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size)}

	var items []Repository
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	statuses, vc, svcErr := h.service.Statuses(ctx)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out := make([]*pb.Repository, len(items))
	for i := range items {
		out[i] = repositoryToProto(&items[i], viewOf(&items[i], statuses, vc))
	}
	return &pb.ListRepositoriesResponse{
		Items:    out,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *repositoryGRPCHandler) WatchRepositories(_ *pb.WatchRepositoriesRequest, stream grpc.ServerStreamingServer[pb.WatchRepositoriesResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchRepositoriesResponse {
		return &pb.WatchRepositoriesResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchRepositories subscriber connected", "subscriber_id", sub.ID)

	// Flush the header once the subscription is live so a client can seed its
	// state with a LIST without a list-watch gap (see gateways WatchGateways).
	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchRepositories heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchRepositories subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != repositoryEventSource {
				continue
			}

			watchEvent := &pb.WatchRepositoriesResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}
			// A delete event carries only the id: the row is soft-deleted and the
			// import reconciler needs just the id to prune. A create/update loads
			// and sends the current object.
			if evt.EventType != api.DeleteEventType {
				item, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchRepositories failed to load repository", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				v, err := h.view(ctx, item)
				if err != nil {
					slog.WarnContext(ctx, "WatchRepositories failed to compute repository status", "resource_id", evt.SourceID, "error", err)
					continue
				}
				watchEvent.Repository = repositoryToProto(item, v)
			}
			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchRepositories send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
