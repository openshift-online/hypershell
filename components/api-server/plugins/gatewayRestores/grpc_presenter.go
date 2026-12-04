package gatewayRestores

import (
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func gatewayRestoreToProto(d *GatewayRestore) *pb.GatewayRestore {
	return &pb.GatewayRestore{
		Metadata: &pb.ObjectReference{
			Id:        d.ID,
			CreatedAt: timestamppb.New(d.CreatedAt),
			UpdatedAt: timestamppb.New(d.UpdatedAt),
			Kind:      "GatewayRestore",
			Href:      "/api/hypershell/v1/gateway_restores/" + d.ID,
		},
		BackupId:                d.BackupId,
		TargetCluster:           d.TargetCluster,
		ClusterId:               d.ClusterId,
		GatewayId:               d.GatewayId,
		CreatedBy:               d.CreatedBy,
		Phase:                   d.Phase,
		Message:                 d.Message,
		Checks:                  d.Checks,
		ProviderSecretsRestored: d.ProviderSecretsRestored,
		StartedAt: func() *timestamppb.Timestamp {
			if d.StartedAt != nil {
				return timestamppb.New(*d.StartedAt)
			}
			return nil
		}(),
		CompletedAt: func() *timestamppb.Timestamp {
			if d.CompletedAt != nil {
				return timestamppb.New(*d.CompletedAt)
			}
			return nil
		}(),
	}
}

// gatewayRestorePatchFromProto turns a gRPC update request into the model patch the service applies.
func gatewayRestorePatchFromProto(req *pb.UpdateGatewayRestoreRequest) *GatewayRestorePatchRequest {
	patch := &GatewayRestorePatchRequest{}
	patch.BackupId = req.BackupId
	patch.TargetCluster = req.TargetCluster
	patch.ClusterId = req.ClusterId
	patch.GatewayId = req.GatewayId
	patch.CreatedBy = req.CreatedBy
	patch.Phase = req.Phase
	patch.Message = req.Message
	patch.Checks = req.Checks
	patch.ProviderSecretsRestored = req.ProviderSecretsRestored
	if req.StartedAt != nil {
		v := req.StartedAt.AsTime()
		patch.StartedAt = &v
	}
	if req.CompletedAt != nil {
		v := req.CompletedAt.AsTime()
		patch.CompletedAt = &v
	}
	return patch
}
