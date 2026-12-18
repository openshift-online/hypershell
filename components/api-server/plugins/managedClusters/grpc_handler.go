package managedClusters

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

type managedClusterGRPCHandler struct {
	pb.UnimplementedManagedClusterServiceServer
	service    ManagedClusterService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewManagedClusterGRPCHandler(svc ManagedClusterService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.ManagedClusterServiceServer {
	return &managedClusterGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

func (h *managedClusterGRPCHandler) GetManagedCluster(ctx context.Context, req *pb.GetManagedClusterRequest) (*pb.GetManagedClusterResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	managedCluster, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetManagedClusterResponse{ManagedCluster: managedClusterToProto(managedCluster)}, nil
}

func (h *managedClusterGRPCHandler) CreateManagedCluster(ctx context.Context, req *pb.CreateManagedClusterRequest) (*pb.CreateManagedClusterResponse, error) {
	if err := grpcutil.ValidateStringField("name", req.Name, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("kubeconfig_secret", req.KubeconfigSecret, true); err != nil {
		return nil, err
	}

	managedCluster := &ManagedCluster{
		Name:             req.Name,
		KubeconfigSecret: req.KubeconfigSecret,
		Status:           req.Status,
		ApiServerUrl:     req.ApiServerUrl,
	}
	result, svcErr := h.service.Create(ctx, managedCluster)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.CreateManagedClusterResponse{ManagedCluster: managedClusterToProto(result)}, nil
}

func (h *managedClusterGRPCHandler) UpdateManagedCluster(ctx context.Context, req *pb.UpdateManagedClusterRequest) (*pb.UpdateManagedClusterResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	if req.Name != nil {
		if err := grpcutil.ValidateStringField("name", *req.Name, false); err != nil {
			return nil, err
		}
	}
	if req.KubeconfigSecret != nil {
		if err := grpcutil.ValidateStringField("kubeconfig_secret", *req.KubeconfigSecret, false); err != nil {
			return nil, err
		}
	}
	if req.Status != nil {
		if err := grpcutil.ValidateStringField("status", *req.Status, false); err != nil {
			return nil, err
		}
	}
	if req.ApiServerUrl != nil {
		if err := grpcutil.ValidateStringField("api_server_url", *req.ApiServerUrl, false); err != nil {
			return nil, err
		}
	}

	managedCluster, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if req.Name != nil {
		managedCluster.Name = *req.Name
	}
	if req.KubeconfigSecret != nil {
		managedCluster.KubeconfigSecret = *req.KubeconfigSecret
	}
	if req.Status != nil {
		managedCluster.Status = req.Status
	}
	if req.ApiServerUrl != nil {
		managedCluster.ApiServerUrl = req.ApiServerUrl
	}
	result, svcErr := h.service.Replace(ctx, managedCluster)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.UpdateManagedClusterResponse{ManagedCluster: managedClusterToProto(result)}, nil
}

func (h *managedClusterGRPCHandler) DeleteManagedCluster(ctx context.Context, req *pb.DeleteManagedClusterRequest) (*pb.DeleteManagedClusterResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	svcErr := h.service.Delete(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteManagedClusterResponse{}, nil
}

func (h *managedClusterGRPCHandler) ListManagedClusters(ctx context.Context, req *pb.ListManagedClustersRequest) (*pb.ListManagedClustersResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)

	listArgs := &services.ListArguments{
		Page: int(page),
		Size: int64(size),
	}

	var managedClusters []ManagedCluster
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &managedClusters)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	items := make([]*pb.ManagedCluster, len(managedClusters))
	for i, d := range managedClusters {
		items[i] = managedClusterToProto(&d)
	}

	return &pb.ListManagedClustersResponse{
		Items:    items,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *managedClusterGRPCHandler) WatchManagedClusters(req *pb.WatchManagedClustersRequest, stream grpc.ServerStreamingServer[pb.WatchManagedClustersResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchManagedClustersResponse {
		return &pb.WatchManagedClustersResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchManagedClusters subscriber connected", "subscriber_id", sub.ID)

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchManagedClusters heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchManagedClusters subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}

			if evt.Source != "ManagedClusters" {
				continue
			}

			watchEvent := &pb.WatchManagedClustersResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}

			if evt.EventType != api.DeleteEventType {
				managedCluster, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchManagedClusters failed to load managedCluster", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				watchEvent.ManagedCluster = managedClusterToProto(managedCluster)
			}

			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchManagedClusters send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
