package gatewayRestores

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/util"
	"time"
)

func ConvertGatewayRestore(gatewayRestore openapi.GatewayRestore) *GatewayRestore {
	c := &GatewayRestore{
		Meta: api.Meta{
			ID: util.NilToEmptyString(gatewayRestore.Id),
		},
	}
	c.BackupId = gatewayRestore.BackupId
	c.TargetCluster = gatewayRestore.TargetCluster
	c.ClusterId = gatewayRestore.ClusterId
	c.GatewayId = gatewayRestore.GatewayId
	c.CreatedBy = gatewayRestore.CreatedBy
	c.Phase = gatewayRestore.Phase
	c.Message = gatewayRestore.Message
	c.Checks = gatewayRestore.Checks
	c.ProviderSecretsRestored = gatewayRestore.ProviderSecretsRestored
	c.StartedAt = gatewayRestore.StartedAt
	c.CompletedAt = gatewayRestore.CompletedAt

	if gatewayRestore.CreatedAt != nil {
		c.CreatedAt = *gatewayRestore.CreatedAt
		c.UpdatedAt = *gatewayRestore.UpdatedAt
	}

	return c
}

func PresentGatewayRestore(gatewayRestore *GatewayRestore) openapi.GatewayRestore {
	reference := presenters.PresentReference(gatewayRestore.ID, gatewayRestore)
	return openapi.GatewayRestore{
		Id:                      reference.Id,
		Kind:                    reference.Kind,
		Href:                    reference.Href,
		CreatedAt:               openapi.PtrTime(gatewayRestore.CreatedAt),
		UpdatedAt:               openapi.PtrTime(gatewayRestore.UpdatedAt),
		BackupId:                gatewayRestore.BackupId,
		TargetCluster:           gatewayRestore.TargetCluster,
		ClusterId:               gatewayRestore.ClusterId,
		GatewayId:               gatewayRestore.GatewayId,
		CreatedBy:               gatewayRestore.CreatedBy,
		Phase:                   gatewayRestore.Phase,
		Message:                 gatewayRestore.Message,
		Checks:                  gatewayRestore.Checks,
		ProviderSecretsRestored: gatewayRestore.ProviderSecretsRestored,
		StartedAt:               gatewayRestore.StartedAt,
		CompletedAt:             gatewayRestore.CompletedAt,
	}
}

// ConvertGatewayRestorePatch turns a REST patch body into the model patch the service applies.
func ConvertGatewayRestorePatch(patch openapi.GatewayRestorePatchRequest) *GatewayRestorePatchRequest {
	c := &GatewayRestorePatchRequest{}
	c.BackupId = patch.BackupId
	c.TargetCluster = patch.TargetCluster
	c.ClusterId = patch.ClusterId
	c.GatewayId = patch.GatewayId
	c.CreatedBy = patch.CreatedBy
	c.Phase = patch.Phase
	c.Message = patch.Message
	c.Checks = patch.Checks
	c.ProviderSecretsRestored = patch.ProviderSecretsRestored
	c.StartedAt = patch.StartedAt
	c.CompletedAt = patch.CompletedAt
	return c
}
