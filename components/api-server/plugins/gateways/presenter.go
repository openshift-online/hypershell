package gateways

import (
	"encoding/json"
	"log/slog"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
)

// ConvertGateway maps a user create request to a Gateway model. The create contract is
// restricted to the user-writable allowlist -- name, plus placement/cluster_id resolved
// by the handler before persistence, the create-only dedicated_route request, and the
// create-only workspace_mode operator opt-in (PLAT-DATA-23 / OSG-OPWS-01). Every other
// gateway field is platform-managed and set only by the control plane, so none is copied
// here. The workspace_mode value is validated and entitlement-gated downstream (the
// operator authorizer and the service funnel).
func ConvertGateway(gateway openapi.GatewayCreateRequest) *Gateway {
	// additional_ca_bundle is the one workload-relevant field on the create
	// allowlist besides name/placement/dedicated_route/workspace_mode
	// (PLAT-DATA-23): user-authored trust material, validated by the handler
	// before persistence. The property is nullable: an explicit null and an
	// omitted field both resolve to no user trust.
	return &Gateway{Name: gateway.Name, DedicatedRoute: gateway.DedicatedRoute, WorkspaceMode: gateway.WorkspaceMode, AdditionalCABundle: gateway.AdditionalCaBundle.Get()}
}

// PresentGateway converts a Gateway model to its REST representation.
// creator carries the read-time created_by fields (PLAT-DATA-36).
func PresentGateway(gateway *Gateway, creator rbac.GatewayCreator, canDelete bool, canEdit, canManageServices bool) openapi.Gateway {
	reference := presenters.PresentReference(gateway.ID, gateway)
	g := openapi.Gateway{
		CanManageServices:                 openapi.PtrBool(canManageServices && gateway.supportsServices()),
		CanDelete:                         openapi.PtrBool(canDelete),
		CanEdit:                           openapi.PtrBool(canEdit),
		Id:                                reference.Id,
		Kind:                              reference.Kind,
		Href:                              reference.Href,
		CreatedAt:                         openapi.PtrTime(gateway.CreatedAt),
		UpdatedAt:                         openapi.PtrTime(gateway.UpdatedAt),
		Name:                              gateway.Name,
		ClusterId:                         gateway.ClusterId,
		Namespace:                         gateway.Namespace,
		ExternalDns:                       gateway.ExternalDns,
		TlsMode:                           gateway.TlsMode,
		ServiceType:                       gateway.ServiceType,
		Status:                            gateway.Status,
		Phase:                             gateway.Phase,
		Image:                             gateway.Image,
		SupervisorImage:                   gateway.SupervisorImage,
		RouteAddress:                      gateway.RouteAddress,
		ConsoleAddress:                    gateway.ConsoleAddress,
		GatewayVersion:                    gateway.GatewayVersion,
		DeployedBundle:                    gateway.DeployedBundle,
		ServiceDiscoveryEnabled:           *openapi.NewNullableBool(gateway.ServiceDiscoveryEnabled),
		ServiceExposureGeneration:         openapi.PtrInt64(gateway.ServiceExposureGeneration),
		ObservedServiceExposureGeneration: openapi.PtrInt64(gateway.ObservedServiceExposureGeneration),
		ServiceExposureState:              openapi.PtrString(gateway.exposureState()),
		ServiceExposureReason:             gateway.ServiceExposureReason,
		TargetBundle:                      gateway.TargetBundle,
		GatewayServiceRouting:             *openapi.NewNullableString(gateway.GatewayServiceRouting),
		ServiceRoutingCutoverPhase:        gateway.ServiceRoutingCutoverPhase,
		ServiceRoutingCutoverReason:       gateway.ServiceRoutingCutoverReason,
		ServiceRoutingCutoverRequestedBy:  gateway.ServiceRoutingCutoverRequestedBy,
		ServiceRoutingCutoverRequestedAt:  gateway.ServiceRoutingCutoverRequestedAt,
		Oidc:                              gateway.Oidc,
		Route:                             gateway.Route,
		DedicatedRoute:                    gateway.DedicatedRoute,
		CredentialDriver:                  gateway.CredentialDriver,
		WorkspaceMode:                     gateway.WorkspaceMode,
		RepositoryId:                      gateway.RepositoryId,
		SourceCommitSha:                   *openapi.NewNullableString(gateway.SourceCommitSha),
		Generation:                        &gateway.Generation,
		ObservedGeneration:                &gateway.ObservedGeneration,
		SourcePath:                        *openapi.NewNullableString(gateway.SourcePath),
		ActiveSandboxCount: func() *int32 {
			if gateway.ActiveSandboxCount != nil {
				return openapi.PtrInt32(int32(*gateway.ActiveSandboxCount))
			}
			return nil
		}(),
	}

	// additional_ca_bundle is nullable on the response: a gateway without user
	// trust presents JSON null, distinguishing it from an empty-string clear.
	if gateway.AdditionalCABundle != nil {
		g.AdditionalCaBundle.Set(gateway.AdditionalCABundle)
	}

	if creator.Name != "" {
		g.CreatedBy = openapi.PtrString(creator.Name)
		if creator.ServiceAccountID != "" {
			g.CreatedByServiceAccountId = openapi.PtrString(creator.ServiceAccountID)
		}
	}

	if gateway.ServerDnsNames != nil {
		var names []string
		if err := json.Unmarshal([]byte(*gateway.ServerDnsNames), &names); err == nil {
			g.ServerDnsNames = names
		}
	}

	if gateway.ProvisioningConditions != nil {
		var conditions []struct {
			Type            string `json:"type"`
			ConditionStatus string `json:"condition_status"`
			Message         string `json:"message"`
		}
		if err := json.Unmarshal([]byte(*gateway.ProvisioningConditions), &conditions); err != nil {
			slog.Warn("failed to unmarshal provisioning_conditions", "gateway_id", gateway.ID, "error", err)
		} else {
			apiConditions := make([]openapi.GatewayAllOfProvisioningConditions, 0, len(conditions))
			for _, c := range conditions {
				apiConditions = append(apiConditions, openapi.GatewayAllOfProvisioningConditions{
					Type:            &c.Type,
					ConditionStatus: &c.ConditionStatus,
					Message:         &c.Message,
				})
			}
			g.ProvisioningConditions = apiConditions
		}
	}

	return g
}
