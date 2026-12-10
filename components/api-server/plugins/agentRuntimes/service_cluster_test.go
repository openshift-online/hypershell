package agentRuntimes_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/openshift-online/hypershell/components/api-server/plugins/agentRuntimes"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// gatewayOn returns a gateway cluster lookup in which every gateway except
// "gw-missing" exists and is assigned to cluster, and "gw-unplaced" has no
// cluster yet.
func gatewayOn(cluster string) func() agentRuntimes.GatewayClusterLookup {
	return func() agentRuntimes.GatewayClusterLookup {
		return func(ctx context.Context, gatewayID string) (string, bool, *errors.ServiceError) {
			switch gatewayID {
			case "gw-missing":
				return "", false, nil
			case "gw-unplaced":
				return "", true, nil
			}
			return cluster, true, nil
		}
	}
}

func TestCreate_ClusterID(t *testing.T) {
	cases := []struct {
		name      string
		gatewayID string
		clusterID string
		lookup    func() agentRuntimes.GatewayClusterLookup
		wantCode  int
	}{
		{"omitted cluster derives from gateway", "gw-a", "", gatewayOn("cluster-a"), 0},
		{"cluster equal to gateway's", "gw-a", "cluster-a", gatewayOn("cluster-a"), 0},
		{"gateway on A, request names B", "gw-a", "cluster-b", gatewayOn("cluster-a"), http.StatusBadRequest},
		{"hub cluster named for a spoke gateway", "gw-a", "hub", gatewayOn("cluster-a"), http.StatusBadRequest},
		{"gateway not yet placed", "gw-unplaced", "cluster-a", gatewayOn("cluster-a"), http.StatusBadRequest},
		{"gateway missing", "gw-missing", "cluster-a", gatewayOn("cluster-a"), http.StatusBadRequest},
		{"no lookup fails closed", "gw-a", "cluster-a", nil, http.StatusInternalServerError},
		{"nil lookup fails closed", "gw-a", "cluster-a", func() agentRuntimes.GatewayClusterLookup { return nil }, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{}, &fakeEventService{}, tc.lookup)
			_, svcErr := svc.Create(context.Background(), &agentRuntimes.AgentRuntime{
				Name: "ar", GatewayId: tc.gatewayID, ClusterId: tc.clusterID, SandboxTemplateId: "st-1",
			})
			if tc.wantCode == 0 {
				if svcErr != nil {
					t.Fatalf("unexpected error: %v", svcErr)
				}
				return
			}
			if svcErr == nil {
				t.Fatalf("want %d, got success", tc.wantCode)
			}
			if svcErr.HttpCode != tc.wantCode {
				t.Fatalf("want %d, got %d (%s)", tc.wantCode, svcErr.HttpCode, svcErr.Reason)
			}
		})
	}
}

func TestReplace_ClusterID(t *testing.T) {
	stored := &agentRuntimes.AgentRuntime{Name: "ar", GatewayId: "gw-a", ClusterId: "cluster-a", SandboxTemplateId: "st-1"}
	stored.ID = "ar-1"

	t.Run("moving to another cluster is refused", func(t *testing.T) {
		svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{getResult: stored}, &fakeEventService{}, gatewayOn("cluster-a"))
		upd := *stored
		upd.ClusterId = "cluster-b"
		_, svcErr := svc.Replace(context.Background(), &upd)
		if svcErr == nil || svcErr.HttpCode != http.StatusBadRequest {
			t.Fatalf("want 400, got %v", svcErr)
		}
	})
	t.Run("moving to a gateway on another cluster is refused", func(t *testing.T) {
		svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{getResult: stored}, &fakeEventService{}, gatewayOn("cluster-b"))
		upd := *stored
		upd.GatewayId = "gw-b"
		_, svcErr := svc.Replace(context.Background(), &upd)
		if svcErr == nil || svcErr.HttpCode != http.StatusBadRequest {
			t.Fatalf("want 400, got %v", svcErr)
		}
	})
	t.Run("unchanged placement stays editable after the gateway moved", func(t *testing.T) {
		svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{getResult: stored}, &fakeEventService{}, gatewayOn("cluster-z"))
		upd := *stored
		cron := "*/5 * * * *"
		upd.Cron = &cron
		if _, svcErr := svc.Replace(context.Background(), &upd); svcErr != nil {
			t.Fatalf("unexpected error: %v", svcErr)
		}
	})
	t.Run("clearing cluster_id is allowed", func(t *testing.T) {
		svc := agentRuntimes.NewAgentRuntimeService(&fakeAgentRuntimeDao{getResult: stored}, &fakeEventService{}, nil)
		upd := *stored
		upd.ClusterId = ""
		if _, svcErr := svc.Replace(context.Background(), &upd); svcErr != nil {
			t.Fatalf("unexpected error: %v", svcErr)
		}
	})
}
