package gatewayRestores_test

import (
	"context"
	"fmt"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/plugins/gatewayRestores"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

func newGatewayRestore(id string) (*gatewayRestores.GatewayRestore, error) {
	gatewayRestoreService := gatewayRestores.Service(&environments.Environment().Services)

	gatewayRestore := &gatewayRestores.GatewayRestore{
		BackupId:                "test-backup_id",
		TargetCluster:           stringPtr("test-target_cluster"),
		ClusterId:               "test-cluster_id",
		GatewayId:               "test-gateway_id",
		CreatedBy:               "test-created_by",
		Phase:                   "test-phase",
		Message:                 "test-message",
		Checks:                  "test-checks",
		ProviderSecretsRestored: true,
		StartedAt:               timePtr(time.Now()),
		CompletedAt:             timePtr(time.Now()),
	}

	sub, err := gatewayRestoreService.Create(context.Background(), gatewayRestore)
	if err != nil {
		return nil, err
	}

	return sub, nil
}

func newGatewayRestoreList(namePrefix string, count int) ([]*gatewayRestores.GatewayRestore, error) {
	var items []*gatewayRestores.GatewayRestore
	for i := 1; i <= count; i++ {
		name := fmt.Sprintf("%s_%d", namePrefix, i)
		c, err := newGatewayRestore(name)
		if err != nil {
			return nil, err
		}
		items = append(items, c)
	}
	return items, nil
}
func stringPtr(s string) *string     { return &s }
func timePtr(t time.Time) *time.Time { return &t }
