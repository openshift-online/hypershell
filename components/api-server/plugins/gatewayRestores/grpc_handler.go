package gatewayRestores

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type gatewayRestoreGRPCHandler struct {
	pb.UnimplementedGatewayRestoreServiceServer
	service    GatewayRestoreService
	brokerFunc func() *pkgserver.EventBroker
}

func NewGatewayRestoreGRPCHandler(svc GatewayRestoreService, brokerFunc func() *pkgserver.EventBroker) pb.GatewayRestoreServiceServer {
	return &gatewayRestoreGRPCHandler{service: svc, brokerFunc: brokerFunc}
}

func (h *gatewayRestoreGRPCHandler) GetGatewayRestore(ctx context.Context, req *pb.GetGatewayRestoreRequest) (*pb.GatewayRestore, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	gatewayRestore, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return gatewayRestoreToProto(gatewayRestore), nil
}

func (h *gatewayRestoreGRPCHandler) CreateGatewayRestore(ctx context.Context, req *pb.CreateGatewayRestoreRequest) (*pb.GatewayRestore, error) {
	gatewayRestore := &GatewayRestore{
		BackupId:                req.BackupId,
		TargetCluster:           req.TargetCluster,
		ClusterId:               req.ClusterId,
		GatewayId:               req.GatewayId,
		CreatedBy:               req.CreatedBy,
		Phase:                   req.Phase,
		Message:                 req.Message,
		Checks:                  req.Checks,
		ProviderSecretsRestored: req.ProviderSecretsRestored,
		StartedAt:               req.StartedAt,
		CompletedAt:             req.CompletedAt,
	}
	result, svcErr := h.service.Create(ctx, gatewayRestore)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return gatewayRestoreToProto(result), nil
}

func (h *gatewayRestoreGRPCHandler) UpdateGatewayRestore(ctx context.Context, req *pb.UpdateGatewayRestoreRequest) (*pb.GatewayRestore, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	result, svcErr := h.service.Patch(ctx, req.Id, gatewayRestorePatchFromProto(req))
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return gatewayRestoreToProto(result), nil
}

func (h *gatewayRestoreGRPCHandler) DeleteGatewayRestore(ctx context.Context, req *pb.DeleteGatewayRestoreRequest) (*pb.DeleteGatewayRestoreResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	svcErr := h.service.Delete(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteGatewayRestoreResponse{}, nil
}

func (h *gatewayRestoreGRPCHandler) ListGatewayRestores(ctx context.Context, req *pb.ListGatewayRestoresRequest) (*pb.ListGatewayRestoresResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)

	listArgs := &services.ListArguments{
		Page: int(page),
		Size: int64(size),
	}

	gatewayRestores, paging, svcErr := h.service.List(ctx, listArgs)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	items := make([]*pb.GatewayRestore, len(gatewayRestores))
	for i, d := range gatewayRestores {
		items[i] = gatewayRestoreToProto(&d)
	}

	return &pb.ListGatewayRestoresResponse{
		Items:    items,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *gatewayRestoreGRPCHandler) WatchGatewayRestores(req *pb.WatchGatewayRestoresRequest, stream grpc.ServerStreamingServer[pb.GatewayRestoreWatchEvent]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchGatewayRestores: subscriber connected", "subscriber_id", sub.ID)

	for {
		select {
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchGatewayRestores: subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}

			if evt.Source != GatewayRestoreEventSource {
				continue
			}

			watchEvent := &pb.GatewayRestoreWatchEvent{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}

			if evt.EventType != api.DeleteEventType {
				gatewayRestore, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchGatewayRestores: failed to load gatewayRestore", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				watchEvent.GatewayRestore = gatewayRestoreToProto(gatewayRestore)
			}

			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchGatewayRestores: send error", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
