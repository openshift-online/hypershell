package gateways

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The last full report and the last positive fleet heartbeat both count.
// A heartbeat never changes a service's expiry or authorizes an access change.
const inventorySeen = `GREATEST(s.seen, (SELECT (l.pulses ->> g.id)::timestamptz FROM gateway_service_leases l WHERE l.cluster_id = g.cluster_id))`

// inventorySeenFor is inventorySeen for the gateways row alias g and the
// gateway_services row alias s.
func inventorySeenFor(g, s string) string {
	return "GREATEST(" + s + ".seen, (SELECT (l.pulses ->> " + g + ".id)::timestamptz FROM gateway_service_leases l WHERE l.cluster_id = " + g + ".cluster_id))"
}

const currentInventory = `gateway_id = ? AND connected AND EXISTS (SELECT 1 FROM gateways g
 WHERE g.id = gateway_services.gateway_id AND g.deleted_at IS NULL AND g.workspace_mode = 'managed'
 AND g.service_discovery_enabled IS NOT FALSE AND GREATEST(gateway_services.seen,
 (SELECT (l.pulses ->> g.id)::timestamptz FROM gateway_service_leases l WHERE l.cluster_id = g.cluster_id)) > ?)`

func leaseRevision(nonce string, generation int64, enabled *bool, routing *string) string {
	if nonce == "" {
		return ""
	}
	mode := "unset"
	if enabled != nil {
		mode = fmt.Sprint(*enabled)
	}
	return fmt.Sprintf("%s/%d/%s/%s", nonce, generation, mode, derefString(routing))
}

// SyncServiceLeases validates one bounded set in one read. Neither the RBAC
// layer nor this query performs a lookup per namespace. A concurrent policy
// change is equivalent to one immediately after a full report. The controller
// measures its authorization deadline from the start of the RPC.
func (h *gatewayGRPCHandler) SyncServiceLeases(ctx context.Context, req *pb.SyncServiceLeasesRequest) (*pb.SyncServiceLeasesResponse, error) {
	if !serviceClusterEnabled(req.GetClusterId()) {
		return nil, status.Error(codes.FailedPrecondition, "service exposure is unavailable on this cluster")
	}
	if len(req.Leases) == 0 || len(req.Leases) > 256 {
		return nil, status.Error(codes.InvalidArgument, "invalid service lease count")
	}
	wanted := map[string]string{}
	names := make([]string, 0, len(req.Leases))
	for _, lease := range req.Leases {
		ns := lease.GetNamespace()
		if ns == "" || len(ns) > 63 || lease.GetRevision() == "" || len(lease.Revision) > 160 || wanted[ns] != "" {
			return nil, status.Error(codes.InvalidArgument, "invalid service lease")
		}
		wanted[ns] = lease.Revision
		names = append(names, ns)
	}
	var rows []struct {
		ID, Namespace, Nonce string
		Generation           int64
		Enabled              *bool
		Routing              *string
		Connected            bool
		Seen                 time.Time
	}
	now := time.Now().UTC()
	db := (*h.inventory.factory).New(ctx)
	err := db.Raw(`SELECT g.id, g.namespace, s.lease_nonce AS nonce, g.service_exposure_generation AS generation,
 g.service_discovery_enabled AS enabled, g.gateway_service_routing AS routing, s.connected, `+inventorySeen+` AS seen
 FROM gateways g JOIN gateway_services s ON s.gateway_id=g.id
 WHERE g.deleted_at IS NULL AND g.cluster_id=? AND g.workspace_mode='managed'
 AND g.namespace=ANY(?) AND s.snapshot_id='' AND s.lease_nonce<>''
 AND (s.lease_until IS NULL OR s.lease_until>?)`, req.ClusterId, pq.Array(names), now).Scan(&rows).Error
	if err != nil {
		return nil, status.Error(codes.Unavailable, "service lease lookup failed")
	}
	reply := &pb.SyncServiceLeasesResponse{}
	pulses := map[string]time.Time{}
	for _, row := range rows {
		if wanted[row.Namespace] != leaseRevision(row.Nonce, row.Generation, row.Enabled, row.Routing) || (row.Connected && now.Sub(row.Seen) >= heartbeatTTL) {
			continue
		}
		reply.Renewed = append(reply.Renewed, row.Namespace)
		if row.Connected && now.Sub(row.Seen) >= 4*time.Second {
			pulses[row.ID] = now
		}
	}
	if len(pulses) > 0 {
		data, err := json.Marshal(pulses)
		if err != nil {
			return nil, status.Error(codes.Internal, "service lease encoding failed")
		}
		// One shared freshness row per cluster. Retain current sibling batches
		// and prune old entries, including removed gateways, on every write.
		err = db.Exec(`INSERT INTO gateway_service_leases AS l(cluster_id,pulses) VALUES (?,?::jsonb)
  ON CONFLICT(cluster_id) DO UPDATE SET pulses=COALESCE((SELECT jsonb_object_agg(key,value)
  FROM jsonb_each_text(l.pulses) WHERE value::timestamptz > ?),'{}'::jsonb) || EXCLUDED.pulses`, req.ClusterId, string(data), now.Add(-heartbeatTTL)).Error
		if err != nil {
			return nil, status.Error(codes.Unavailable, "service lease renewal failed")
		}
	}
	return reply, nil
}
