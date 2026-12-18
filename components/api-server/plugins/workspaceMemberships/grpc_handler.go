package workspaceMemberships

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type workspaceMembershipGRPCHandler struct {
	pb.UnimplementedWorkspaceMembershipServiceServer
	service    WorkspaceMembershipService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewWorkspaceMembershipGRPCHandler(svc WorkspaceMembershipService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.WorkspaceMembershipServiceServer {
	return &workspaceMembershipGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

func (h *workspaceMembershipGRPCHandler) GetWorkspaceMembership(ctx context.Context, req *pb.GetWorkspaceMembershipRequest) (*pb.GetWorkspaceMembershipResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	item, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetWorkspaceMembershipResponse{WorkspaceMembership: workspaceMembershipToProto(item)}, nil
}

func (h *workspaceMembershipGRPCHandler) CreateWorkspaceMembership(ctx context.Context, req *pb.CreateWorkspaceMembershipRequest) (*pb.CreateWorkspaceMembershipResponse, error) {
	if err := grpcutil.ValidateStringField("workspace_id", req.WorkspaceId, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("subject", req.Subject, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("role", req.Role, true); err != nil {
		return nil, err
	}
	item := &WorkspaceMembership{
		WorkspaceId: req.WorkspaceId,
		Subject:     req.Subject,
		Role:        req.Role,
	}
	created, svcErr := h.service.Create(ctx, item)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.CreateWorkspaceMembershipResponse{WorkspaceMembership: workspaceMembershipToProto(created)}, nil
}

func (h *workspaceMembershipGRPCHandler) UpdateWorkspaceMembership(ctx context.Context, req *pb.UpdateWorkspaceMembershipRequest) (*pb.UpdateWorkspaceMembershipResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	found, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if req.Role != nil {
		found.Role = *req.Role
	}
	updated, svcErr := h.service.Replace(ctx, found)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.UpdateWorkspaceMembershipResponse{WorkspaceMembership: workspaceMembershipToProto(updated)}, nil
}

func (h *workspaceMembershipGRPCHandler) DeleteWorkspaceMembership(ctx context.Context, req *pb.DeleteWorkspaceMembershipRequest) (*pb.DeleteWorkspaceMembershipResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	found, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if found == nil {
		return nil, status.Errorf(codes.NotFound, "workspace membership %s not found", req.Id)
	}
	if svcErr = h.service.Delete(ctx, req.Id); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteWorkspaceMembershipResponse{}, nil
}

func (h *workspaceMembershipGRPCHandler) ListWorkspaceMemberships(ctx context.Context, req *pb.ListWorkspaceMembershipsRequest) (*pb.ListWorkspaceMembershipsResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size)}

	var items []WorkspaceMembership
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	out := make([]*pb.WorkspaceMembership, len(items))
	for i := range items {
		out[i] = workspaceMembershipToProto(&items[i])
	}
	return &pb.ListWorkspaceMembershipsResponse{
		Items:    out,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *workspaceMembershipGRPCHandler) WatchWorkspaceMemberships(_ *pb.WatchWorkspaceMembershipsRequest, stream grpc.ServerStreamingServer[pb.WatchWorkspaceMembershipsResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchWorkspaceMembershipsResponse {
		return &pb.WatchWorkspaceMembershipsResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchWorkspaceMemberships subscriber connected", "subscriber_id", sub.ID)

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
				slog.DebugContext(ctx, "WatchWorkspaceMemberships heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchWorkspaceMemberships subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != workspaceMembershipEventSource {
				continue
			}

			watchEvent := &pb.WatchWorkspaceMembershipsResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}
			if evt.EventType != api.DeleteEventType {
				item, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchWorkspaceMemberships failed to load workspace membership", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				watchEvent.WorkspaceMembership = workspaceMembershipToProto(item)
			}
			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchWorkspaceMemberships send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
