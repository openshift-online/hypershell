package gatewayRestores

import (
	"encoding/json"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
)

// PresentGatewayRestore renders a GatewayRestore for the REST API.
func PresentGatewayRestore(r *GatewayRestore) openapi.GatewayRestore {
	reference := presenters.PresentReference(r.ID, r)
	out := openapi.GatewayRestore{
		Id:                      reference.Id,
		Kind:                    reference.Kind,
		Href:                    reference.Href,
		CreatedAt:               openapi.PtrTime(r.CreatedAt),
		UpdatedAt:               openapi.PtrTime(r.UpdatedAt),
		BackupId:                r.BackupID,
		TargetCluster:           r.TargetCluster,
		ClusterId:               openapi.PtrString(r.ClusterID),
		GatewayId:               openapi.PtrString(r.GatewayID),
		CreatedBy:               openapi.PtrString(r.CreatedBy),
		Phase:                   openapi.PtrString(r.Phase),
		Message:                 openapi.PtrString(r.Message),
		ProviderSecretsRestored: openapi.PtrBool(r.ProviderSecretsRestored),
		RebuildSandboxes:        openapi.PtrString(r.RebuildSandboxes),
		Checks:                  []openapi.GatewayRestoreCheck{},
		Sandboxes:               []openapi.GatewayRestoreSandbox{},
		StartedAt:               r.StartedAt,
		CompletedAt:             r.CompletedAt,
		CompletedSteps:          openapi.PtrInt32(r.CompletedSteps),
		CheckingStartedAt:       r.CheckingStartedAt,
		HoldsGateway:            openapi.PtrBool(r.HoldsGateway),
	}
	if r.Checks != nil && *r.Checks != "" {
		var checks []openapi.GatewayRestoreCheck
		if err := json.Unmarshal([]byte(*r.Checks), &checks); err == nil {
			out.Checks = checks
		}
	}
	if r.Sandboxes != nil && *r.Sandboxes != "" {
		var sandboxes []openapi.GatewayRestoreSandbox
		if err := json.Unmarshal([]byte(*r.Sandboxes), &sandboxes); err == nil {
			out.Sandboxes = sandboxes
		}
	}
	return out
}
