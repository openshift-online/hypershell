package gatewayRestores

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/plugins/serviceAccounts"
)

func gatewayRestoreToProto(r *GatewayRestore) *pb.GatewayRestore {
	out := &pb.GatewayRestore{
		Metadata: &pb.ObjectReference{
			Id:        r.ID,
			CreatedAt: timestamppb.New(r.CreatedAt),
			UpdatedAt: timestamppb.New(r.UpdatedAt),
			Kind:      "GatewayRestore",
			Href:      "/api/hypershell/v1/gateway_restores/" + r.ID,
		},
		BackupId:                r.BackupID,
		TargetCluster:           r.TargetCluster,
		ClusterId:               r.ClusterID,
		GatewayId:               r.GatewayID,
		CreatedBy:               r.CreatedBy,
		Phase:                   r.Phase,
		Message:                 r.Message,
		ProviderSecretsRestored: r.ProviderSecretsRestored,
		RebuildSandboxes:        r.RebuildSandboxes,
		CompletedSteps:          r.CompletedSteps,
		HoldsGateway:            r.HoldsGateway,
	}
	if r.CheckingStartedAt != nil {
		out.CheckingStartedAt = timestamppb.New(*r.CheckingStartedAt)
	}
	if r.Checks != nil {
		out.ChecksJson = *r.Checks
	}
	if r.Sandboxes != nil {
		out.SandboxesJson = *r.Sandboxes
	}
	if r.StartedAt != nil {
		out.StartedAt = timestamppb.New(*r.StartedAt)
	}
	if r.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(*r.CompletedAt)
	}
	return out
}

func restoredClientsToProto(clients []serviceAccounts.RestoredClient) []*pb.RestoredServiceAccount {
	out := make([]*pb.RestoredServiceAccount, len(clients))
	for i, c := range clients {
		out[i] = &pb.RestoredServiceAccount{Id: c.ID, OldSubject: c.OldSubject, NewSubject: c.NewSubject, Status: c.Status}
	}
	return out
}

func restoreOutcomesFromProto(accounts []*pb.RestoredServiceAccount) []serviceAccounts.RestoreOutcome {
	out := make([]serviceAccounts.RestoreOutcome, len(accounts))
	for i, a := range accounts {
		out[i] = serviceAccounts.RestoreOutcome{ID: a.GetId(), OldSubject: a.GetOldSubject(), NewSubject: a.GetNewSubject(), Status: a.GetStatus()}
	}
	return out
}
