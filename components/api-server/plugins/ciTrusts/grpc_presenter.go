package ciTrusts

import (
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func ciTrustToProto(t *CITrust) *pb.CITrust {
	out := ciTrustLiveToProto(t)
	if t.IsTombstone() {
		// Only control-plane reads return a tombstone (PLAT-CITR-29).
		out.Deleted = true
		out.RevocationState = t.RevocationState
		if out.RevocationState == nil {
			// A tombstone without a revocation state predates durable deletion
			// (or was written by an older API server during a rolling update):
			// it is finalized, so the orphan sweep removes its artifacts
			// (PLAT-CITR-29, "Tombstones from before durable deletion").
			finalized := RevocationStateFinalized
			out.RevocationState = &finalized
		}
		out.RevocationClusterId = t.RevocationClusterID
		out.RevocationGatewayClientId = t.RevocationGatewayClientID
		out.RevocationForge = t.RevocationForge
		out.RevocationIdpAlias = t.RevocationIdpAlias
	}
	return out
}

func ciTrustLiveToProto(t *CITrust) *pb.CITrust {
	return &pb.CITrust{
		Metadata: &pb.ObjectReference{
			Id:        t.ID,
			CreatedAt: timestamppb.New(t.CreatedAt),
			UpdatedAt: timestamppb.New(t.UpdatedAt),
			Kind:      "CITrust",
			Href:      "/api/hypershell/ext/ci_trusts/" + t.ID,
		},
		Name:                   t.Name,
		CiProviderId:           t.CIProviderID,
		GatewayId:              t.GatewayID,
		SubjectRepository:      t.SubjectRepository,
		SubjectProjectPath:     t.SubjectProjectPath,
		SubjectRef:             t.SubjectRef,
		SubjectEnvironment:     t.SubjectEnvironment,
		SubjectRefProtected:    t.SubjectRefProtected,
		SubjectWorkflowRef:     t.SubjectWorkflowRef,
		SubjectEvents:          eventsToProto(t.SubjectEvents),
		Role:                   t.Role,
		RepositoryId:           t.RepositoryID,
		SourceCommitSha:        t.SourceCommitSha,
		SourcePath:             t.SourcePath,
		StatusExchangeEndpoint: t.StatusExchangeEndpoint,
		StatusWorkspace:        t.StatusWorkspace,
		StatusWorkflowHint:     t.StatusWorkflowHint,
		RegisteredRepositoryId: t.RegisteredRepositoryID,
		RepositoryRegistration: t.RepositoryRegistration,
		EnforceWouldBlock:      t.EnforceWouldBlock,
	}
}

// eventsToProto presents a stored event list sorted (PLAT-DATA-25); nil (no
// list, the broker default applies) is an unset message.
func eventsToProto(events *[]string) *pb.CISubjectEvents {
	if events == nil {
		return nil
	}
	return &pb.CISubjectEvents{Names: presentEvents(events)}
}

// eventsFromProto converts a request event list. An unset message is nil (no
// list); a set message with no names is an empty list, which validation
// refuses (PLAT-DATA-25) rather than reading it as "unset".
func eventsFromProto(events *pb.CISubjectEvents) *[]string {
	if events == nil {
		return nil
	}
	names := make([]string, len(events.GetNames()))
	copy(names, events.GetNames())
	return &names
}
