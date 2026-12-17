package platformServiceAccounts

import (
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// accountToProto presents an account on the import write path. It has no
// client secret and no connection object (PLAT-PSA-28).
func accountToProto(account *PlatformServiceAccount) *pb.PlatformServiceAccount {
	if account == nil {
		return nil
	}
	out := &pb.PlatformServiceAccount{
		Id: account.ID, Name: account.Name, Description: account.Description, CostCenter: account.CostCenter,
		Status: account.Status, RepositoryId: account.RepositoryID,
		SourceCommitSha:      account.SourceCommitSha,
		SourcePath:           account.SourcePath,
		Owners:               make([]string, 0, len(account.Owners)),
		FederatedCredentials: make([]*pb.PlatformServiceAccountFederatedCredential, 0, len(account.FederatedCredentials)),
		DisabledAt:           timestampOf(account.DisabledAt),
		CreatedAt:            timestamppb.New(account.CreatedAt),
		UpdatedAt:            timestamppb.New(account.UpdatedAt),
	}
	for _, owner := range account.Owners {
		out.Owners = append(out.Owners, owner.Username)
	}
	for _, credential := range account.FederatedCredentials {
		out.FederatedCredentials = append(out.FederatedCredentials, &pb.PlatformServiceAccountFederatedCredential{
			Name: credential.Name, CiProviderId: credential.CIProviderID,
			SubjectRepository: credential.SubjectRepository, SubjectProjectPath: credential.SubjectProjectPath,
			SubjectRef: credential.SubjectRef, SubjectEnvironment: credential.SubjectEnvironment,
			SubjectWorkflowRef: credential.SubjectWorkflowRef, SubjectRefProtected: credential.SubjectRefProtected,
			SubjectEvents: eventsToProto(credential.SubjectEvents),
		})
	}
	return out
}

// eventsToProto presents a stored event list, sorted (PLAT-DATA-25). A nil
// list is not set and stays a nil message.
func eventsToProto(events *[]string) *pb.CISubjectEvents {
	normalized := cisubject.NormalizeEventsPtr(events)
	if normalized == nil {
		return nil
	}
	return &pb.CISubjectEvents{Names: *normalized}
}

// eventsFromProto reads a declared event list with its presence: a nil
// message is not set, and a message with no names is a set, empty list,
// which validation refuses (PLAT-DATA-25). The list is sorted, the stored
// form.
func eventsFromProto(events *pb.CISubjectEvents) *[]string {
	if events == nil {
		return nil
	}
	names := events.GetNames()
	if names == nil {
		names = []string{}
	}
	return cisubject.NormalizeEventsPtr(&names)
}

func timestampOf(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamppb.New(*value)
}

// credentialsFromProto converts the declared federated credentials.
func credentialsFromProto(in []*pb.PlatformServiceAccountFederatedCredential) []FederatedCredential {
	out := make([]FederatedCredential, 0, len(in))
	for _, credential := range in {
		if credential == nil {
			continue
		}
		out = append(out, FederatedCredential{
			Name: credential.GetName(), CIProviderID: credential.GetCiProviderId(),
			SubjectRepository: credential.SubjectRepository, SubjectProjectPath: credential.SubjectProjectPath,
			SubjectRef: credential.SubjectRef, SubjectEnvironment: credential.SubjectEnvironment,
			SubjectWorkflowRef: credential.SubjectWorkflowRef, SubjectRefProtected: credential.SubjectRefProtected,
			SubjectEvents: eventsFromProto(credential.GetSubjectEvents()),
		})
	}
	return out
}
