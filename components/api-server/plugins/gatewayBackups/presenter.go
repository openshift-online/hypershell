package gatewayBackups

import (
	"encoding/json"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api/presenters"
)

// PresentGatewayBackup renders a GatewayBackup for the REST API.
func PresentGatewayBackup(b *GatewayBackup) openapi.GatewayBackup {
	reference := presenters.PresentReference(b.ID, b)
	out := openapi.GatewayBackup{
		Id:          reference.Id,
		Kind:        reference.Kind,
		Href:        reference.Href,
		CreatedAt:   openapi.PtrTime(b.CreatedAt),
		UpdatedAt:   openapi.PtrTime(b.UpdatedAt),
		GatewayId:   b.GatewayID,
		GatewayName: openapi.PtrString(b.GatewayName),
		ClusterId:   openapi.PtrString(b.ClusterID),
		CreatedBy:   openapi.PtrString(b.CreatedBy),
		Phase:       openapi.PtrString(b.Phase),
		Message:     openapi.PtrString(b.Message),
		StartedAt:   b.StartedAt,
		CompletedAt: b.CompletedAt,
	}
	if b.Manifest != nil && *b.Manifest != "" {
		var manifest openapi.GatewayBackupManifest
		if err := json.Unmarshal([]byte(*b.Manifest), &manifest); err == nil {
			out.Manifest = &manifest
		}
	}
	return out
}
