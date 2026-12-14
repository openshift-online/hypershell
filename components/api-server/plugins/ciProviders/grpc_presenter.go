package ciProviders

import (
	"fmt"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ciProviderToProto renders a CIProvider for gRPC, including the control-plane
// conditions (PLAT-DATA-24). A stored conditions value that does not parse is an
// error.
func ciProviderToProto(p *CIProvider) (*pb.CIProvider, error) {
	conditions, err := decodeConditions(p.Conditions)
	if err != nil {
		return nil, fmt.Errorf("present CIProvider %s: %w", p.ID, err)
	}
	out := &pb.CIProvider{
		Metadata: &pb.ObjectReference{
			Id:        p.ID,
			CreatedAt: timestamppb.New(p.CreatedAt),
			UpdatedAt: timestamppb.New(p.UpdatedAt),
			Kind:      "CIProvider",
			Href:      "/api/hypershell/ext/ci_providers/" + p.ID,
		},
		Name:           p.Name,
		Forge:          p.Forge,
		Issuer:         p.Issuer,
		JwksUrl:        p.JwksUrl,
		Audience:       p.Audience,
		IdpAlias:       p.IdpAlias,
		StatusIdpAlias: p.StatusIdpAlias,
	}
	for _, c := range conditions {
		out.Conditions = append(out.Conditions, conditionToProto(c))
	}
	return out, nil
}

func conditionToProto(c Condition) *pb.CIProviderCondition {
	out := &pb.CIProviderCondition{
		Type:    c.Type,
		Status:  c.Status,
		Reason:  c.Reason,
		Message: c.Message,
	}
	if !c.LastTransitionTime.IsZero() {
		out.LastTransitionTime = timestamppb.New(c.LastTransitionTime)
	}
	return out
}

// conditionsFromProto converts written conditions. last_transition_time is not
// taken from the writer: the API server sets it when the status changes.
func conditionsFromProto(in []*pb.CIProviderCondition) []Condition {
	out := make([]Condition, 0, len(in))
	for _, c := range in {
		if c == nil {
			continue
		}
		out = append(out, Condition{
			Type:    c.GetType(),
			Status:  c.GetStatus(),
			Reason:  c.GetReason(),
			Message: c.GetMessage(),
		})
	}
	return out
}
