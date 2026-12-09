package gatewayBackups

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
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// clusterIDPattern bounds the cluster_id list filter to identifier characters
// before it is placed in a search clause.
var clusterIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// gatewayBackupGRPCHandler serves platform:admin reads and the control plane's
// watch, status write-back, and snapshot read (SEC-RBAC-38). The RBAC
// interceptor scopes a control plane to its own cluster's records.
type gatewayBackupGRPCHandler struct {
	pb.UnimplementedGatewayBackupServiceServer
	service    GatewayBackupService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewGatewayBackupGRPCHandler(svc GatewayBackupService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.GatewayBackupServiceServer {
	return &gatewayBackupGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

// toGRPC maps a service error to a gRPC status. A precondition conflict on a
// control-plane write, such as a phase transition the backup does not allow,
// is FailedPrecondition rather than AlreadyExists.
func toGRPC(svcErr *errors.ServiceError) error {
	if svcErr.HttpCode == http.StatusConflict {
		return status.Error(codes.FailedPrecondition, svcErr.Reason)
	}
	return grpcutil.ServiceErrorToGRPC(svcErr)
}

func (h *gatewayBackupGRPCHandler) GetGatewayBackup(ctx context.Context, req *pb.GetGatewayBackupRequest) (*pb.GetGatewayBackupResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	item, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetGatewayBackupResponse{GatewayBackup: gatewayBackupToProto(item)}, nil
}

func (h *gatewayBackupGRPCHandler) ListGatewayBackups(ctx context.Context, req *pb.ListGatewayBackupsRequest) (*pb.ListGatewayBackupsResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size)}
	clusterID := req.GetClusterId()
	if clusterID != "" {
		if err := grpcutil.ValidateStringField("cluster_id", clusterID, false); err != nil {
			return nil, err
		}
		if !clusterIDPattern.MatchString(clusterID) {
			return nil, status.Error(codes.InvalidArgument, "cluster_id is not a cluster identifier")
		}
		listArgs.Search = fmt.Sprintf("cluster_id = '%s'", clusterID)
	}
	if req.GetDeletedOnly() {
		deleted, total, svcErr := h.service.ListDeleted(ctx, clusterID, int(page), int(size))
		if svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		out := make([]*pb.GatewayBackup, len(deleted))
		for i := range deleted {
			out[i] = gatewayBackupToProto(deleted[i])
		}
		return &pb.ListGatewayBackupsResponse{Items: out, Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(total)}}, nil
	}
	var items []GatewayBackup
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out := make([]*pb.GatewayBackup, len(items))
	for i := range items {
		out[i] = gatewayBackupToProto(&items[i])
	}
	return &pb.ListGatewayBackupsResponse{Items: out, Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)}}, nil
}

func (h *gatewayBackupGRPCHandler) UpdateGatewayBackupStatus(ctx context.Context, req *pb.UpdateGatewayBackupStatusRequest) (*pb.UpdateGatewayBackupStatusResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	update := StatusUpdate{Phase: req.Phase, Message: req.Message, Manifest: req.ManifestJson}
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
	return &pb.UpdateGatewayBackupStatusResponse{GatewayBackup: gatewayBackupToProto(updated)}, nil
}

func (h *gatewayBackupGRPCHandler) GetGatewayBackupSnapshot(ctx context.Context, req *pb.GetGatewayBackupSnapshotRequest) (*pb.GetGatewayBackupSnapshotResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.BackupId); err != nil {
		return nil, err
	}
	snapshot, svcErr := h.service.Snapshot(ctx, req.BackupId)
	if svcErr != nil {
		return nil, toGRPC(svcErr)
	}
	return &pb.GetGatewayBackupSnapshotResponse{
		RecordJson:          snapshot.Record,
		RoleBindingsJson:    snapshot.RoleBindings,
		ServiceAccountsJson: snapshot.ServiceAccounts,
	}, nil
}

func (h *gatewayBackupGRPCHandler) WatchGatewayBackups(req *pb.WatchGatewayBackupsRequest, stream grpc.ServerStreamingServer[pb.WatchGatewayBackupsResponse]) error {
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
			if evt.Source != GatewayBackupEventSource {
				continue
			}
			// Deleted records are loaded unscoped so the backup's controller can
			// remove the stored objects (GTW-BKP-15).
			item, svcErr := h.service.GetUnscoped(ctx, evt.SourceID)
			if svcErr != nil {
				slog.WarnContext(ctx, "WatchGatewayBackups failed to load backup", "resource_id", evt.SourceID, "error", svcErr)
				continue
			}
			if clusterFilter != "" && item.ClusterID != clusterFilter {
				continue
			}
			if err := stream.Send(&pb.WatchGatewayBackupsResponse{
				Type:          pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId:    evt.SourceID,
				GatewayBackup: gatewayBackupToProto(item),
			}); err != nil {
				return err
			}
		}
	}
}
