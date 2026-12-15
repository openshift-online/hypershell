package gateways

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/mux"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type inventoryStore struct{ factory *db.SessionFactory }
type snapshot struct {
	Supervisors, Restart string
	GatewayID            string
	Connected            bool
	Seen                 time.Time
	Items                string
}
type serviceItem struct {
	ID        string `json:"id"`
	GatewayID string `json:"gateway_id"`
	Gateway   string `json:"gateway"`
	Host      string `json:"host"`
	Workspace string `json:"workspace"`
	Sandbox   string `json:"sandbox"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	Access    string `json:"access"`
	Expires   int64  `json:"expires_unix"`
	Applied   bool   `json:"applied"`
}

const heartbeatTTL = 15 * time.Second

func (s inventoryStore) available(ctx context.Context, id string) bool {
	var row snapshot
	return s.factory != nil && (*s.factory).New(ctx).Table("gateway_services").Where("gateway_id = ? AND seen > ?", id, time.Now().Add(-heartbeatTTL)).Take(&row).Error == nil
}

var serviceHost = regexp.MustCompile(`^[a-z2-7]{16}(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

func (h *gatewayGRPCHandler) SyncServices(ctx context.Context, req *pb.SyncServicesRequest) (*pb.SyncServicesResponse, error) {
	if req.GetNamespace() == "" || len(req.Services) > 2000 || len(req.MissingListeners) > 2000 {
		return nil, status.Error(codes.InvalidArgument, "invalid service snapshot")
	}
	var reply pb.SyncServicesResponse
	err := (*h.inventory.factory).New(ctx).Transaction(func(tx *gorm.DB) error {
		var gw Gateway
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("namespace = ?", req.Namespace).Take(&gw).Error; err != nil {
			return err
		}
		reply.Enabled = gw.supportsServices() && gw.ServiceDiscoveryEnabled
		if err := tx.Exec("INSERT INTO gateway_services (gateway_id,seen) VALUES (?,now()) ON CONFLICT DO NOTHING", gw.ID).Error; err != nil {
			return err
		}
		var row snapshot
		if err := tx.Table("gateway_services").Clauses(clause.Locking{Strength: "UPDATE"}).Where("gateway_id = ?", gw.ID).Take(&row).Error; err != nil {
			return err
		}
		now := time.Now()
		old := []serviceItem{}
		if err := json.Unmarshal([]byte(row.Items), &old); err != nil {
			return err
		}
		policies := map[string]string{}
		for _, v := range old {
			if v.Expires > now.Unix() && v.Access == "public" {
				policies[v.Host] = v.Version
			}
		}
		next := []serviceItem{}
		seen := map[string]bool{}
		if reply.Enabled && req.Connected {
			for _, r := range req.Services {
				if r == nil || len(r.Host) > 253 || !serviceHost.MatchString(r.Host) || !strings.HasSuffix(r.Host, "."+req.Domain) || r.Version == "" || seen[r.Host] {
					return status.Error(codes.InvalidArgument, "invalid service")
				}
				if r.ExpiresUnix <= now.Unix() {
					continue
				}
				seen[r.Host] = true
				public := policies[r.Host] == r.Version
				mode := "authenticated"
				if public {
					mode = "public"
				}
				next = append(next, serviceItem{ID: strings.SplitN(r.Host, ".", 2)[0], GatewayID: gw.ID, Gateway: gw.Name, Host: r.Host, Workspace: r.Workspace, Sandbox: r.Sandbox, Name: r.Name, Version: r.Version, Access: mode, Expires: r.ExpiresUnix, Applied: r.PublicAccess == public})
				reply.Services = append(reply.Services, &pb.SandboxService{Host: r.Host, Version: r.Version, PublicAccess: public})
			}
		}
		data, err := json.Marshal(next)
		if err != nil {
			return err
		}
		missing, action, err := syncRestarts(row, req, &reply, now)
		if err != nil {
			return err
		}
		return tx.Table("gateway_services").Where("gateway_id = ?", gw.ID).Updates(map[string]any{"supervisors": missing, "restart": action, "seen": now, "connected": req.Connected && reply.Enabled, "items": string(data)}).Error
	})
	if err != nil {
		return nil, status.Error(codes.Unavailable, "service inventory sync failed")
	}
	return &reply, nil
}

func (h *gatewayHandler) services(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bindings := h.callerBindings(ctx)
	id := mux.Vars(r)["id"]
	if id != "" && !h.canManageServices(bindings, id) {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	conn := (*h.inventory.factory).New(ctx)
	if r.Method == http.MethodPost {
		requestRestart(w, r, conn, id)
		return
	}
	if r.Method == http.MethodPatch {
		var change struct {
			Version string `json:"version"`
			Access  string `json:"access"`
			Confirm bool   `json:"confirm"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&change) != nil || dec.Decode(new(any)) != io.EOF || change.Version == "" || !(change.Access == "authenticated" || change.Access == "public" && change.Confirm) {
			w.WriteHeader(400)
			return
		}
		err := conn.Transaction(func(tx *gorm.DB) error {
			var row snapshot
			if err := tx.Table("gateway_services").Clauses(clause.Locking{Strength: "UPDATE"}).Where("gateway_id = ? AND connected AND seen > ? AND EXISTS (SELECT 1 FROM gateways WHERE id = ? AND deleted_at IS NULL AND workspace_mode = 'managed' AND service_discovery_enabled)", id, time.Now().Add(-heartbeatTTL), id).Take(&row).Error; err != nil {
				return err
			}
			var items []serviceItem
			if err := json.Unmarshal([]byte(row.Items), &items); err != nil {
				return err
			}
			for i, v := range items {
				if v.ID != mux.Vars(r)["service_id"] || v.Version != change.Version || v.Expires <= time.Now().Unix() {
					continue
				}
				if v.Access != change.Access {
					items[i].Access = change.Access
					items[i].Applied = false
				}
				b, err := json.Marshal(items)
				if err != nil {
					return err
				}
				return tx.Table("gateway_services").Where("gateway_id = ?", id).Update("items", string(b)).Error
			}
			return gorm.ErrRecordNotFound
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			w.WriteHeader(409)
			return
		}
		if err != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
		return
	}
	type record struct {
		Supervisors, Restart string
		Seen                 time.Time
		Connected            bool
		Items                string
		Enabled              bool
	}
	var rows []record
	query := conn.Table("gateways g").Select("g.service_discovery_enabled AS enabled, s.seen, s.connected, s.items, s.supervisors, s.restart").Joins("LEFT JOIN gateway_services s ON g.id = s.gateway_id").Where("g.deleted_at IS NULL AND g.workspace_mode = 'managed'")
	if id != "" {
		query = query.Where("g.id = ?", id)
	} else {
		query = query.Where("s.connected AND g.service_discovery_enabled")
		if h.enforceRBAC {
			var ids []string
			for _, b := range bindings {
				if serviceManagerBinding(b) {
					ids = append(ids, *b.GatewayID)
				}
			}
			query = query.Where("g.id IN ?", ids)
		}
	}
	if err := query.Scan(&rows).Error; err != nil {
		w.WriteHeader(503)
		return
	}
	if id != "" && len(rows) == 0 {
		w.WriteHeader(404)
		return
	}
	result := struct {
		State           string        `json:"state"`
		Missing         []supervisor  `json:"missing_listeners,omitempty"`
		Restart         *restart      `json:"restart,omitempty"`
		ExposureEnabled bool          `json:"exposure_enabled"`
		Items           []serviceItem `json:"items"`
	}{State: "unavailable", Items: []serviceItem{}}
	for _, row := range rows {
		result.ExposureEnabled = row.Enabled
		if time.Since(row.Seen) > heartbeatTTL {
			continue
		}
		if !row.Enabled {
			result.State = "disabled"
			continue
		}
		if !row.Connected {
			result.State = "enabling"
			continue
		}
		result.State = "enabled"
		if id != "" {
			var action restart
			if json.Unmarshal([]byte(row.Supervisors), &result.Missing) != nil || json.Unmarshal([]byte(row.Restart), &action) != nil {
				w.WriteHeader(503)
				return
			}
			if action.State != "" {
				action.Operation = ""
				result.Restart = &action
			}
		}
		var items []serviceItem
		if json.Unmarshal([]byte(row.Items), &items) != nil {
			w.WriteHeader(503)
			return
		}
		for _, item := range items {
			if item.Expires > time.Now().Unix() {
				result.Items = append(result.Items, item)
			}
		}
	}
	_ = json.NewEncoder(w).Encode(result)
}

func (g *Gateway) supportsServices() bool {
	return g.WorkspaceMode != nil && *g.WorkspaceMode == "managed"
}

// Fetch only counts for the authorized page. A missing row is unknown, not zero.
func (s inventoryStore) serviceCounts(ctx context.Context, page []Gateway, allowed func(string) bool) map[string]int32 {
	if s.factory == nil {
		return nil
	}
	var ids []string
	for i := range page {
		if page[i].supportsServices() && allowed(page[i].ID) {
			ids = append(ids, page[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	now := time.Now()
	var rows []struct {
		GatewayID string
		Total     int32
	}
	err := (*s.factory).New(ctx).Raw(`
 SELECT s.gateway_id, CASE WHEN g.service_discovery_enabled THEN
 (SELECT count(*) FROM json_array_elements(s.items::json) AS item
 WHERE (item->>'expires_unix')::bigint > ?) ELSE 0 END AS total
 FROM gateway_services s JOIN gateways g ON g.id = s.gateway_id
 WHERE s.gateway_id IN ? AND g.deleted_at IS NULL AND g.workspace_mode = 'managed'
 AND s.seen > ? AND (s.connected OR NOT g.service_discovery_enabled)`, now.Unix(), ids, now.Add(-heartbeatTTL)).Scan(&rows).Error
	if err != nil {
		return nil
	}
	counts := make(map[string]int32, len(rows))
	for _, r := range rows {
		counts[r.GatewayID] = r.Total
	}
	return counts
}
