package platformGatewayPolicies

import (
	"fmt"

	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/cedar"
)

func policyToProto(p *PlatformGatewayPolicy) (*pb.PlatformGatewayPolicy, error) {
	target, err := DecodeTarget(p.Target)
	if err != nil {
		return nil, err
	}
	out := &pb.PlatformGatewayPolicy{
		Metadata: &pb.ObjectReference{
			Id:        p.ID,
			CreatedAt: timestamppb.New(p.CreatedAt),
			UpdatedAt: timestamppb.New(p.UpdatedAt),
			Kind:      "PlatformGatewayPolicy",
			Href:      "/api/hypershell/ext/platform_gateway_policies/" + p.ID,
		},
		Name:             p.Name,
		Description:      p.Description,
		Target:           &pb.PlatformGatewayPolicyTarget{All: target.All, GatewayIds: target.GatewayIDs, Exclude: target.Exclude},
		EnforcementMode:  p.EnforcementMode,
		UserMessage:      p.UserMessage,
		DocumentationUrl: p.DocumentationUrl,
		Cedar:            p.Cedar,
		BuiltIn:          p.BuiltIn,
	}
	// The policy messages carry no rollout entries (PLAT-PGP-01, PLAT-PGP-22,
	// STD-API-01): gateway_statuses is never populated in get, list, or watch.
	return out, nil
}

// settingsToProto maps the singleton for the control planes, including the
// accepted fleet defaults they apply to bundles and sidecars (PLAT-PGP-08). An
// unparsable stored value is an error, never replaced by a guess.
func settingsToProto(s *PolicySettings) (*pb.PlatformPolicySettings, error) {
	out := &pb.PlatformPolicySettings{Mode: s.Mode, DefaultsRefusal: s.DefaultsRefusal}
	if !s.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(s.UpdatedAt)
	}
	if d, ok := s.AcceptedDefaults(); ok {
		n, err := cedar.ParseDefaults(d.CPURequest, d.CPULimit, d.MemoryRequest, d.MemoryLimit)
		if err != nil {
			return nil, fmt.Errorf("stored fleet defaults are invalid: %w", err)
		}
		out.Defaults = &pb.PlatformPolicyFleetDefaults{
			CpuRequest:         d.CPURequest,
			CpuLimit:           d.CPULimit,
			MemoryRequest:      d.MemoryRequest,
			MemoryLimit:        d.MemoryLimit,
			CpuRequestMillis:   n.CPURequestMillis,
			CpuLimitMillis:     n.CPULimitMillis,
			MemoryRequestBytes: n.MemoryRequestBytes,
			MemoryLimitBytes:   n.MemoryLimitBytes,
		}
	}
	return out, nil
}
