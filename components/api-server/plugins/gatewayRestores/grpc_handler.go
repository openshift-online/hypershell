package gatewayRestores

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// clusterIDPattern bounds the cluster_id list filter to identifier characters
// before it is placed in a search clause.
var clusterIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// gatewayRestoreGRPCHandler serves platform:admin reads and the destination
// control plane's watch, status write-back, gateway reactivation, and
// service-account restore (SEC-RBAC-38). The RBAC interceptor scopes a control
// plane to its own cluster's restores, and the write methods to a restore in
// phase Restoring.
type gatewayRestoreGRPCHandler struct {
	pb.UnimplementedGatewayRestoreServiceServer
	service    GatewayRestoreService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewGatewayRestoreGRPCHandler(svc GatewayRestoreService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.GatewayRestoreServiceServer {
	return &gatewayRestoreGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

// toGRPC maps a service error to a gRPC status. A precondition conflict on a
// control-plane write is FailedPrecondition rather than AlreadyExists.
func toGRPC(svcErr *errors.ServiceError) error {
	if svcErr.HttpCode == http.StatusConflict {
		return status.Error(codes.FailedPrecondition, svcErr.Reason)
	}
	return grpcutil.ServiceErrorToGRPC(svcErr)
}

func (h *gatewayRestoreGRPCHandler) GetGatewayRestore(ctx context.Context, req *pb.GetGatewayRestoreRequest) (*pb.GetGatewayRestoreResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	item, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetGatewayRestoreResponse{GatewayRestore: gatewayRestoreToProto(item)}, nil
}

func (h *gatewayRestoreGRPCHandler) ListGatewayRestores(ctx context.Context, req *pb.ListGatewayRestoresRequest) (*pb.ListGatewayRestoresResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size)}
	if clusterID := req.GetClusterId(); clusterID != "" {
		if err := grpcutil.ValidateStringField("cluster_id", clusterID, false); err != nil {
			return nil, err
		}
		if !clusterIDPattern.MatchString(clusterID) {
			return nil, status.Error(codes.InvalidArgument, "cluster_id is not a cluster identifier")
		}
		listArgs.Search = fmt.Sprintf("cluster_id = '%s'", clusterID)
	}
	var items []GatewayRestore
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out := make([]*pb.GatewayRestore, len(items))
	for i := range items {
		out[i] = gatewayRestoreToProto(&items[i])
	}
	return &pb.ListGatewayRestoresResponse{Items: out, Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)}}, nil
}

func (h *gatewayRestoreGRPCHandler) UpdateGatewayRestoreStatus(ctx context.Context, req *pb.UpdateGatewayRestoreStatusRequest) (*pb.UpdateGatewayRestoreStatusResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	update := StatusUpdate{
		Phase:                   req.Phase,
		Message:                 req.Message,
		Checks:                  req.ChecksJson,
		ProviderSecretsRestored: req.ProviderSecretsRestored,
		Sandboxes:               req.SandboxesJson,
		CompletedSteps:          req.CompletedSteps,
		HoldsGateway:            req.HoldsGateway,
	}
	if req.CheckingStartedAt != nil {
		t := req.CheckingStartedAt.AsTime()
		update.CheckingStartedAt = &t
	}
	if req.StartedAt != nil {
		t := req.StartedAt.AsTime()
		update.StartedAt = &t
	}
	if req.CompletedAt != nil {
		t := req.CompletedAt.AsTime()
		update.CompletedAt = &t
	}
	updated, svcErr := h.service.UpdateStatus(ctx, req.Id, update)
	if svcErr != nil {
		return nil, toGRPC(svcErr)
	}
	return &pb.UpdateGatewayRestoreStatusResponse{GatewayRestore: gatewayRestoreToProto(updated)}, nil
}

func (h *gatewayRestoreGRPCHandler) ReactivateGateway(ctx context.Context, req *pb.ReactivateGatewayRequest) (*pb.ReactivateGatewayResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.RestoreId); err != nil {
		return nil, err
	}
	gatewayID, svcErr := h.service.ReactivateGateway(ctx, req.RestoreId, gateways.ReactivationInput{
		RecordJSON:          req.RecordJson,
		RoleBindingsJSON:    req.RoleBindingsJson,
		ServiceAccountsJSON: req.ServiceAccountsJson,
	})
	if svcErr != nil {
		return nil, toGRPC(svcErr)
	}
	return &pb.ReactivateGatewayResponse{GatewayId: gatewayID}, nil
}

func (h *gatewayRestoreGRPCHandler) RestoreServiceAccountClients(ctx context.Context, req *pb.RestoreServiceAccountClientsRequest) (*pb.RestoreServiceAccountClientsResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.RestoreId); err != nil {
		return nil, err
	}
	clients, svcErr := h.service.RestoreServiceAccountClients(ctx, req.RestoreId, req.ServiceAccountsJson)
	if svcErr != nil {
		return nil, toGRPC(svcErr)
	}
	return &pb.RestoreServiceAccountClientsResponse{ServiceAccounts: restoredClientsToProto(clients)}, nil
}

func (h *gatewayRestoreGRPCHandler) CompleteRestoredServiceAccounts(ctx context.Context, req *pb.CompleteRestoredServiceAccountsRequest) (*pb.CompleteRestoredServiceAccountsResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.RestoreId); err != nil {
		return nil, err
	}
	if svcErr := h.service.CompleteRestoredServiceAccounts(ctx, req.RestoreId, restoreOutcomesFromProto(req.ServiceAccounts)); svcErr != nil {
		return nil, toGRPC(svcErr)
	}
	return &pb.CompleteRestoredServiceAccountsResponse{}, nil
}

func (h *gatewayRestoreGRPCHandler) WatchGatewayRestores(req *pb.WatchGatewayRestoresRequest, stream grpc.ServerStreamingServer[pb.WatchGatewayRestoresResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}
	ctx := stream.Context()
	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}
	clusterFilter := req.GetClusterId()
	for {
		select {
		case <-ctx.Done():
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != GatewayRestoreEventSource {
				continue
			}
			item, svcErr := h.service.GetUnscoped(ctx, evt.SourceID)
			if svcErr != nil {
				slog.WarnContext(ctx, "WatchGatewayRestores failed to load restore", "resource_id", evt.SourceID, "error", svcErr)
				continue
			}
			if clusterFilter != "" && item.ClusterID != clusterFilter {
				continue
			}
			if err := stream.Send(&pb.WatchGatewayRestoresResponse{
				Type:           pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId:     evt.SourceID,
				GatewayRestore: gatewayRestoreToProto(item),
			}); err != nil {
				return err
			}
		}
	}
}
