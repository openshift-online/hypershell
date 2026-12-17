package gateways

import (
	"encoding/json"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func gatewayToProto(d *Gateway) *pb.Gateway {
	gw := &pb.Gateway{
		Metadata: &pb.ObjectReference{
			Id:          d.ID,
			CreatedAt:   timestamppb.New(d.CreatedAt),
			UpdatedAt:   timestamppb.New(d.UpdatedAt),
			Kind:        "Gateway",
			Href:        "/api/hypershell/v1/gateways/" + d.ID,
			Traceparent: d.Traceparent,
			Tracestate:  d.Tracestate,
		},
		Name:                              d.Name,
		ClusterId:                         d.ClusterId,
		Namespace:                         d.Namespace,
		ExternalDns:                       d.ExternalDns,
		TlsMode:                           d.TlsMode,
		ServiceType:                       d.ServiceType,
		Status:                            d.Status,
		Phase:                             d.Phase,
		Image:                             d.Image,
		SupervisorImage:                   d.SupervisorImage,
		AdditionalCaBundle:                d.AdditionalCABundle,
		RouteAddress:                      d.RouteAddress,
		ConsoleAddress:                    d.ConsoleAddress,
		GatewayVersion:                    d.GatewayVersion,
		DeployedBundle:                    d.DeployedBundle,
		ServiceDiscoveryEnabled:           d.ServiceDiscoveryEnabled,
		ServiceExposureGeneration:         d.ServiceExposureGeneration,
		ObservedServiceExposureGeneration: d.ObservedServiceExposureGeneration,
		ServiceExposureState:              d.exposureState(),
		ServiceExposureReason:             d.serviceExposureReason(),
		TargetBundle:                      d.TargetBundle,
		GatewayServiceRouting:             d.GatewayServiceRouting,
		ServiceRoutingCutoverPhase:        derefString(d.ServiceRoutingCutoverPhase),
		ServiceRoutingCutoverReason:       derefString(d.ServiceRoutingCutoverReason),
		Oidc:                              d.Oidc,
		Route:                             d.Route,
		DedicatedRoute:                    d.DedicatedRoute,
		CredentialDriver:                  d.CredentialDriver,
		WorkspaceMode:                     d.WorkspaceMode,
		RepositoryId:                      d.RepositoryId,
		SourceCommitSha:                   d.SourceCommitSha,
		Generation:                        d.Generation,
		ObservedGeneration:                &d.ObservedGeneration,
		SourcePath:                        d.SourcePath,
		ActiveSandboxCount: func() *int32 {
			if d.ActiveSandboxCount != nil {
				v := int32(*d.ActiveSandboxCount)
				return &v
			}
			return nil
		}(),
	}

	if d.ServerDnsNames != nil {
		var names []string
		if err := json.Unmarshal([]byte(*d.ServerDnsNames), &names); err == nil {
			gw.ServerDnsNames = names
		}
	}

	if d.ProvisioningConditions != nil {
		var conditions []struct {
			Type            string `json:"type"`
			ConditionStatus string `json:"condition_status"`
			Message         string `json:"message"`
		}
		if err := json.Unmarshal([]byte(*d.ProvisioningConditions), &conditions); err != nil {
			slog.Warn("failed to unmarshal provisioning_conditions", "gateway_id", d.ID, "error", err)
		} else {
			for _, c := range conditions {
				gw.ProvisioningConditions = append(gw.ProvisioningConditions, &pb.ProvisioningCondition{
					Type:            c.Type,
					ConditionStatus: conditionStatusToProto(c.ConditionStatus),
					Message:         c.Message,
				})
			}
		}
	}

	return gw
}

func conditionStatusToProto(s string) pb.ProvisioningConditionStatus {
	switch s {
	case "Pending":
		return pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING
	case "InProgress":
		return pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_IN_PROGRESS
	case "Complete":
		return pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE
	case "Failed":
		return pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_FAILED
	default:
		return pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_UNSPECIFIED
	}
}

func conditionStatusFromProto(s pb.ProvisioningConditionStatus) string {
	switch s {
	case pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_PENDING:
		return "Pending"
	case pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_IN_PROGRESS:
		return "InProgress"
	case pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_COMPLETE:
		return "Complete"
	case pb.ProvisioningConditionStatus_PROVISIONING_CONDITION_STATUS_FAILED:
		return "Failed"
	default:
		slog.Warn("unknown ProvisioningConditionStatus enum value", "status", int32(s))
		return "Pending"
	}
}

// Absence of the rollout scope must not stall normal reconciliation.
func (g *Gateway) serviceExposureReason() string {
	if !serviceClusterEnabled(g.ClusterId) {
		return "cluster_not_enabled"
	}
	return derefString(g.ServiceExposureReason)
}
