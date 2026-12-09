package gatewayBackups

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

func gatewayBackupToProto(b *GatewayBackup) *pb.GatewayBackup {
	out := &pb.GatewayBackup{
		Metadata: &pb.ObjectReference{
			Id:        b.ID,
			CreatedAt: timestamppb.New(b.CreatedAt),
			UpdatedAt: timestamppb.New(b.UpdatedAt),
			Kind:      "GatewayBackup",
			Href:      "/api/hypershell/v1/gateway_backups/" + b.ID,
		},
		GatewayId:   b.GatewayID,
		GatewayName: b.GatewayName,
		ClusterId:   b.ClusterID,
		CreatedBy:   b.CreatedBy,
		Phase:       b.Phase,
		Message:     b.Message,
	}
	if b.Manifest != nil {
		out.ManifestJson = *b.Manifest
	}
	if b.StartedAt != nil {
		out.StartedAt = timestamppb.New(*b.StartedAt)
	}
	if b.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(*b.CompletedAt)
	}
	return out
}
