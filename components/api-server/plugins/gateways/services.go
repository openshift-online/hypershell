package gateways

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gorilla/mux"
	"github.com/lib/pq"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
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
	SnapshotID           string
	Staged               string
}
type serviceItem struct {
	ID        string `json:"id"`
	GatewayID string `json:"gateway_id"`
	Gateway   string `json:"gateway"`
	Host      string `json:"host"`
	Workspace string `json:"workspace"`
	Sandbox   string `json:"sandbox"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Version   string `json:"version"`
	Access    string `json:"access"`
	Expires   int64  `json:"expires_unix"`
	Applied   bool   `json:"applied"`
	// LegacyURL is the gateway-mediated URL of the service while the
	// gateway's routing record is legacy (OSG-SVXT-01).
	LegacyURL string `json:"legacy_url,omitempty"`
}

const (
	heartbeatTTL       = 15 * time.Second
	maxSnapshotPages   = 100
	maxServicesPerPage = 2000
	defaultServicePage = 20
	maxServicePage     = 100
)

// exposureStates is the OSG-SVCX-02 vocabulary.
var exposureStates = map[string]bool{
	"not_evaluated": true, "enabling": true, "enabled": true, "disabling": true,
	"disabled": true, "unavailable": true, "unsupported": true, "ineligible": true,
	// A legacy managed gateway keeps its gateway-mediated routes (OSG-SVXT-01).
	exposureLegacyRouting: true,
}

var (
	serviceHost = regexp.MustCompile(`^[a-z2-7]{16}(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	reasonCode  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

func boolPtrEq(a, b *bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// A shared hub can roll out service exposure before all spokes have a
// compatible controller. Both unset and empty lists exclude every cluster.
const serviceClustersEnv = "HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS"

func serviceClusterIDs() []string {
	raw := os.Getenv(serviceClustersEnv)
	ids := []string{}
	for _, id := range strings.Split(raw, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func serviceClusterEnabled(id string) bool {
	return slices.Contains(serviceClusterIDs(), id)
}

func (g *Gateway) supportsServices() bool {
	return g.WorkspaceMode != nil && *g.WorkspaceMode == "managed" && serviceClusterEnabled(g.ClusterId)
}

// exposurePending reports an exposure change the controller has not yet
// acknowledged (OSG-SVCX-02).
func (g *Gateway) exposurePending() bool {
	return g.ObservedServiceExposureGeneration < g.ServiceExposureGeneration
}

// exposureState derives the presented OSG-SVCX-02 state from the stored
// setting, the pending marker and the controller observation.
func (g *Gateway) exposureState() string {
	if !serviceClusterEnabled(g.ClusterId) {
		return "unavailable"
	}
	if !g.supportsServices() {
		return "ineligible"
	}
	if g.ServiceDiscoveryEnabled != nil && g.exposurePending() {
		if *g.ServiceDiscoveryEnabled {
			return "enabling"
		}
		return "disabling"
	}
	if g.ServiceExposureState != nil && exposureStates[*g.ServiceExposureState] {
		return *g.ServiceExposureState
	}
	if g.ServiceDiscoveryEnabled == nil {
		return "not_evaluated"
	}
	if *g.ServiceDiscoveryEnabled {
		return "enabling"
	}
	return "disabling"
}

// SyncServices records one page of the controller's inventory snapshot and
// its exposure observation for one gateway, and returns the desired setting
// and access policies (OSG-SVCX-07). It never changes generation or the
// stored exposure setting.
func (h *gatewayGRPCHandler) SyncServices(ctx context.Context, req *pb.SyncServicesRequest) (*pb.SyncServicesResponse, error) {
	pages := req.GetPageCount()
	if pages == 0 {
		pages = 1
	}
	if req.GetNamespace() == "" || len(req.Services) > maxServicesPerPage || len(req.MissingListeners) > maxServicesPerPage ||
		pages > maxSnapshotPages || req.GetPageIndex() < 0 || req.GetPageIndex() >= pages || len(req.GetSnapshotId()) > 64 ||
		(pages > 1 && req.GetSnapshotId() == "") ||
		(req.GetExposureState() != "" && !exposureStates[req.GetExposureState()]) ||
		(req.GetExposureReason() != "" && !reasonCode.MatchString(req.GetExposureReason())) {
		return nil, status.Error(codes.InvalidArgument, "invalid service snapshot")
	}
	var reply pb.SyncServicesResponse
	err := (*h.inventory.factory).New(ctx).Transaction(func(tx *gorm.DB) error {
		var gw Gateway
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("namespace = ?", req.Namespace).Take(&gw).Error; err != nil {
			return err
		}
		if !serviceClusterEnabled(gw.ClusterId) {
			return status.Error(codes.FailedPrecondition, "service exposure is unavailable on this cluster")
		}
		if !gw.supportsServices() {
			return tx.Table("gateways").Where("id = ?", gw.ID).Updates(map[string]any{"service_exposure_state": "ineligible", "service_exposure_reason": "workspace_mode_not_managed"}).Error
		}
		reply.ServiceDiscoveryEnabled = gw.ServiceDiscoveryEnabled
		reply.ServiceExposureGeneration = gw.ServiceExposureGeneration
		observation := map[string]any{}
		if s := req.GetExposureState(); s != "" && (s != derefString(gw.ServiceExposureState) || req.GetExposureReason() != derefString(gw.ServiceExposureReason)) {
			observation["service_exposure_state"] = s
			observation["service_exposure_reason"] = req.GetExposureReason()
		}
		// Monotonic latch: never backwards and never past the desired value.
		if o := req.GetObservedExposureGeneration(); o > gw.ObservedServiceExposureGeneration && o <= gw.ServiceExposureGeneration {
			observation["observed_service_exposure_generation"] = o
		}
		if len(observation) > 0 {
			if err := tx.Table("gateways").Where("id = ?", gw.ID).Updates(observation).Error; err != nil {
				return err
			}
		}
		// Routes exist only when the owners want exposure, or when no choice
		// is recorded and the controller activated it after the OSG-SVCX-04
		// evaluation.
		wanted := (gw.ServiceDiscoveryEnabled != nil && *gw.ServiceDiscoveryEnabled) ||
			(gw.ServiceDiscoveryEnabled == nil && (req.GetExposureState() == "enabled" || req.GetExposureState() == exposureLegacyRouting))
		// A legacy gateway reports its gateway-mediated URLs and gets no
		// application routes (OSG-SVXT-01).
		legacy := derefString(gw.GatewayServiceRouting) == serviceRoutingLegacy
		active := wanted && req.Connected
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
		staged := []serviceItem{}
		if req.GetPageIndex() > 0 {
			if row.SnapshotID != snapshotCursor(req, pages, req.GetPageIndex(), gw.ServiceExposureGeneration) {
				return errSnapshotRestart
			}
			if err := json.Unmarshal([]byte(row.Staged), &staged); err != nil {
				return err
			}
		}
		seen := map[string]bool{}
		for _, v := range staged {
			seen[v.Host] = true
		}
		if active {
			for _, r := range req.Services {
				if r == nil || len(r.Host) > 253 || !serviceHost.MatchString(r.Host) || !strings.HasSuffix(r.Host, "."+req.Domain) || r.Version == "" || len(r.Version) > maxServiceFieldLength || seen[r.Host] || !validLegacyURL(r.GetLegacyUrl()) || !validServiceFields(r) {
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
				protocol := r.Protocol
				if protocol == "" {
					protocol = "http"
				}
				staged = append(staged, serviceItem{ID: strings.SplitN(r.Host, ".", 2)[0], GatewayID: gw.ID, Gateway: gw.Name, Host: r.Host, Workspace: r.Workspace, Sandbox: r.Sandbox, Name: r.Name, Protocol: protocol, Version: r.Version, Access: mode, Expires: r.ExpiresUnix, Applied: r.PublicAccess == public, LegacyURL: r.GetLegacyUrl()})
				if !legacy {
					reply.Services = append(reply.Services, &pb.SandboxService{Host: r.Host, Version: r.Version, PublicAccess: public, Protocol: protocol})
				}
			}
		}
		if req.GetPageIndex() == pages-1 && pages > 1 {
			// A policy change may have landed between the pages of this
			// upload (a non-final page keeps the inventory connected). The
			// access of every staged item is decided again from the
			// policies stored now, so a revoked public grant is never
			// written back (OSG-SVCX-14).
			// Earlier page replies may contain a decision that has since been
			// revoked. Never issue a renewable revision for those replies.
			if stagedPolicyChanged(staged, policies) {
				return errSnapshotRestart
			}
		}
		data, err := json.Marshal(staged)
		if err != nil {
			return err
		}
		update := map[string]any{"snapshot_id": ""}
		if req.GetPageIndex() == pages-1 {
			// The snapshot is complete: replace the inventory atomically.
			update["seen"] = now
			update["items"] = string(data)
			if !active && len(policies) > 0 {
				// Losing authoritative state revokes every public grant
				// (OSG-SVCX-14); a reconnect restores sign-in, never public
				// access. Record the revocation so it is auditable.
				slog.InfoContext(ctx, "Revoked public service access grants: inventory not active", "gateway_id", gw.ID, "grants", len(policies), "connected", req.Connected, "exposure_wanted", wanted)
			}
			update["staged"] = "[]"
			update["connected"] = active
			missing, action, err := syncRestarts(row, req, active, &reply, now)
			if err != nil {
				return err
			}
			update["supervisors"] = missing
			update["restart"] = action
			var current restart
			if err := json.Unmarshal([]byte(action), &current); err != nil {
				return err
			}
			update["lease_until"] = nil
			if !current.pending() {
				nonce := rand.Text()
				update["lease_nonce"] = nonce
				reply.LeaseRevision = leaseRevision(nonce, gw.ServiceExposureGeneration, gw.ServiceDiscoveryEnabled, gw.GatewayServiceRouting)
				if current.State != "" {
					update["lease_until"] = time.Unix(current.At, 0).Add(time.Minute)
				}
			}
		} else {
			// A non-final page leaves the last complete snapshot and its
			// connected flag in place, so a multi-page upload does not show
			// the gateway unavailable or refuse policy changes meanwhile.
			update["snapshot_id"] = snapshotCursor(req, pages, req.GetPageIndex()+1, gw.ServiceExposureGeneration)
			update["staged"] = string(data)
		}
		return tx.Table("gateway_services").Where("gateway_id = ?", gw.ID).Updates(update).Error
	})
	if errors.Is(err, errSnapshotRestart) {
		return nil, status.Error(codes.Aborted, "service snapshot superseded; restart from page 0")
	}
	if status.Code(err) == codes.InvalidArgument || status.Code(err) == codes.FailedPrecondition {
		// Invalid input is a permanent failure the controller must not retry.
		return nil, err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, status.Error(codes.NotFound, "gateway not found")
	}
	if err != nil {
		slog.ErrorContext(ctx, "Service inventory sync failed", "namespace", req.GetNamespace(), "error", err)
		return nil, status.Error(codes.Unavailable, "service inventory sync failed")
	}
	return &reply, nil
}

var errSnapshotRestart = errors.New("snapshot superseded")

// maxServiceFieldLength bounds the reported workspace, sandbox and service
// names and the route version, like a Kubernetes object name (OSG-SVCX-07).
const maxServiceFieldLength = 253

// serviceProtocols is the reported protocol allowlist (OSG-SVCX-10). An empty
// value means http; native gRPC is outside the supported set.
var serviceProtocols = map[string]bool{"": true, "http": true, "https": true, "http2": true, "websocket": true}

// validServiceFields reports whether the names and protocol of one reported
// service are bounded, printable text from the allowlist.
func validServiceFields(r *pb.SandboxService) bool {
	if !serviceProtocols[r.GetProtocol()] {
		return false
	}
	for _, v := range []string{r.GetWorkspace(), r.GetSandbox(), r.GetName()} {
		if len(v) > maxServiceFieldLength || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return false
		}
	}
	return true
}

// serviceError writes a rejected change with a stable reason code and a
// message that says how to recover (OSG-SVCX-16).
func serviceError(w http.ResponseWriter, code int, reason, message string) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"kind": "Error", "code": reason, "reason": message})
}

type inventoryRecord struct {
	ClusterID          string
	ID, Name           string
	Mode               *string
	Enabled            *bool
	State              *string
	Reason             *string
	ExposureGeneration int64
	ObservedGeneration int64
	Restart            string
	Seen               *time.Time
	Connected          *bool
	// Routing record, cutover and deployed configuration (OSG-SVXT-01, 02).
	Routing                   *string
	CutoverPhase              *string
	CutoverReason             *string
	GatewayObservedGeneration int64
	DeployedBundle            *string
	// Live is the number of unexpired services, set only by serviceCounts.
	Live int64
}

func (rec inventoryRecord) gateway() Gateway {
	return Gateway{ClusterId: rec.ClusterID, WorkspaceMode: rec.Mode, ServiceDiscoveryEnabled: rec.Enabled, ServiceExposureState: rec.State, ServiceExposureReason: rec.Reason, ServiceExposureGeneration: rec.ExposureGeneration, ObservedServiceExposureGeneration: rec.ObservedGeneration}
}

// fresh reports a heartbeat inside the TTL from a connected controller.
func (rec inventoryRecord) fresh() bool {
	return rec.Seen != nil && time.Since(*rec.Seen) <= heartbeatTTL && rec.Connected != nil && *rec.Connected
}

const inventorySelect = "g.id, g.name, g.cluster_id, g.workspace_mode AS mode, g.service_discovery_enabled AS enabled, g.service_exposure_state AS state, g.service_exposure_reason AS reason, g.service_exposure_generation AS exposure_generation, g.observed_service_exposure_generation AS observed_generation, " + inventorySeen + " AS seen, s.connected, COALESCE(s.restart,'{}') AS restart, g.gateway_service_routing AS routing, g.service_routing_cutover_phase AS cutover_phase, g.service_routing_cutover_reason AS cutover_reason, g.observed_generation AS gateway_observed_generation, g.deployed_bundle"

func (h *gatewayHandler) services(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bindings := h.callerBindings(ctx)
	id := mux.Vars(r)["id"]
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if id != "" && !h.canManageServices(bindings, id) {
		// SEC-RBAC-40: hide the gateway from a caller who cannot read it; a
		// caller who can read it but not manage services gets 403.
		if !rbac.CanReadGateway(bindings, id) {
			serviceError(w, http.StatusNotFound, "gateway_not_found", "The gateway does not exist.")
			return
		}
		serviceError(w, http.StatusForbidden, "service_management_forbidden", "Managing services requires gateway:owner or gateway:admin on this gateway.")
		return
	}
	conn := (*h.inventory.factory).New(ctx)
	if id == "" {
		h.listServices(w, r, conn, bindings)
		return
	}
	var rec inventoryRecord
	err := conn.Table("gateways g").Select(inventorySelect).Joins("LEFT JOIN gateway_services s ON g.id = s.gateway_id").Where("g.deleted_at IS NULL AND g.id = ?", id).Take(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		serviceError(w, http.StatusNotFound, "gateway_not_found", "The gateway does not exist.")
		return
	}
	if err != nil {
		serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be read. Retry later.")
		return
	}
	if !serviceClusterEnabled(rec.ClusterID) {
		serviceError(w, http.StatusServiceUnavailable, "unavailable", "Service exposure is unavailable on this cluster.")
		return
	}
	if mode := rec.Mode; mode == nil || *mode != "managed" {
		serviceError(w, http.StatusConflict, "ineligible", "Service exposure needs workspace_mode managed. Create a managed gateway to expose services.")
		return
	}
	switch r.Method {
	case http.MethodPost:
		if strings.HasSuffix(r.URL.Path, "/services/cutover") {
			requestCutover(w, r, conn, id)
			return
		}
		requestRestart(w, r, conn, id)
		return
	case http.MethodPatch:
		changePolicy(w, r, conn, id, mux.Vars(r)["service_id"])
		return
	}
	if serviceID := mux.Vars(r)["service_id"]; serviceID != "" {
		item, err := findService(conn, id, serviceID)
		if err != nil {
			slog.ErrorContext(ctx, "Read sandbox service failed", "gateway_id", id, "error", err)
			serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be read. Retry later.")
			return
		}
		if item == nil {
			serviceError(w, http.StatusNotFound, "service_not_found", "The service is not in the current inventory. Refresh the inventory.")
			return
		}
		_ = json.NewEncoder(w).Encode(item)
		return
	}
	query, svcErr := parseServiceQuery(r, false)
	if svcErr != nil {
		serviceError(w, http.StatusBadRequest, "invalid_parameter", svcErr.Reason)
		return
	}
	g := rec.gateway()
	state := g.exposureState()
	reason := derefString(g.ServiceExposureReason)
	if (state == "enabled" || state == exposureLegacyRouting) && !rec.fresh() {
		state, reason = "unavailable", "controller_disconnected"
	}
	page, total, err := pageServices(conn, "g.id = ?", []any{id}, query)
	if err != nil {
		slog.ErrorContext(ctx, "Read sandbox services failed", "gateway_id", id, "error", err)
		serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be read. Retry later.")
		return
	}
	result := struct {
		ExposureEnabled *bool          `json:"exposure_enabled"`
		State           string         `json:"state"`
		Reason          string         `json:"reason,omitempty"`
		Pending         bool           `json:"pending"`
		Missing         []supervisor   `json:"missing_listeners,omitempty"`
		MissingTotal    int64          `json:"missing_listeners_total,omitempty"`
		Restart         *restart       `json:"restart,omitempty"`
		Page            int            `json:"page"`
		Size            int            `json:"size"`
		Total           int64          `json:"total"`
		Items           []serviceItem  `json:"items"`
		Cutover         *cutoverReview `json:"cutover,omitempty"`
	}{ExposureEnabled: rec.Enabled, State: state, Reason: reason, Pending: g.exposurePending(), Page: query.Page, Size: len(page), Total: total, Items: page}
	if rec.hasCutoverReview() {
		input, err := loadReviewInput(conn, rec)
		if err != nil {
			slog.ErrorContext(ctx, "Read cutover review failed", "gateway_id", id, "error", err)
			serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be read. Retry later.")
			return
		}
		review := rec.cutoverReview(input)
		result.Cutover = &review
	}
	if state == "enabled" || state == exposureLegacyRouting {
		// At most maxListedSupervisors sandboxes, in name order; the total
		// counts all of them (STD-API-01, OSG-SVCX-17).
		missing, missingTotal, err := missingListeners(conn, id)
		var action restart
		if err == nil {
			err = json.Unmarshal([]byte(rec.Restart), &action)
		}
		if err != nil {
			slog.ErrorContext(ctx, "Read sandbox restart state failed", "gateway_id", id, "error", err)
			serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be read. Retry later.")
			return
		}
		result.Missing = missing
		if missingTotal > int64(len(missing)) {
			result.MissingTotal = missingTotal
		}
		if action.State != "" {
			// Internal operation IDs never leave the API server.
			action.Operation = ""
			result.Restart = &action
		}
	}
	_ = json.NewEncoder(w).Encode(result)
}

// listServices pages services across the caller's authorized gateways.
// Authorization, search, ordering, counting and paging run in one query;
// authorization applies before the others (OSG-SVCX-16, STD-API-02).
func (h *gatewayHandler) listServices(w http.ResponseWriter, r *http.Request, conn *gorm.DB, bindings []rbac.BindingSummary) {
	query, svcErr := parseServiceQuery(r, true)
	if svcErr != nil {
		serviceError(w, http.StatusBadRequest, "invalid_parameter", svcErr.Reason)
		return
	}
	scope, scopeArgs := "TRUE", []any(nil)
	if h.enforceRBAC {
		ids := []string{}
		for _, b := range bindings {
			if serviceManagerBinding(b) {
				ids = append(ids, *b.GatewayID)
			}
		}
		if len(ids) == 0 {
			_ = json.NewEncoder(w).Encode(map[string]any{"kind": "SandboxServiceList", "page": query.Page, "size": 0, "total": 0, "items": []serviceItem{}})
			return
		}
		scope, scopeArgs = "g.id = ANY(?::text[])", []any{pq.Array(ids)}
	}
	scope += " AND g.cluster_id = ANY(?::text[])"
	scopeArgs = append(scopeArgs, pq.Array(serviceClusterIDs()))
	page, total, err := pageServices(conn, scope, scopeArgs, query)
	if err != nil {
		slog.ErrorContext(r.Context(), "List sandbox services failed", "error", err)
		serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be read. Retry later.")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"kind": "SandboxServiceList", "page": query.Page, "size": len(page), "total": total, "items": page})
}

// changePolicy stores the desired access policy for the reviewed service
// version and returns 202 with the service, whose access and applied fields
// report the desired policy and whether it is applied (OSG-SVCX-14, 16).
func changePolicy(w http.ResponseWriter, r *http.Request, conn *gorm.DB, id, serviceID string) {
	var change struct {
		Version string `json:"version"`
		Access  string `json:"access"`
		Confirm bool   `json:"confirm"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&change) != nil || dec.Decode(new(any)) != io.EOF || change.Version == "" || (change.Access != "authenticated" && change.Access != "public") {
		serviceError(w, http.StatusBadRequest, "invalid_policy", "Send version and access authenticated or public.")
		return
	}
	if change.Access == "public" && !change.Confirm {
		serviceError(w, http.StatusBadRequest, "confirmation_required", "Application-managed authentication lets anyone with the URL reach the service, which checks credentials itself. Resend with confirm true.")
		return
	}
	var result serviceItem
	err := conn.Transaction(func(tx *gorm.DB) error {
		var row snapshot
		if err := tx.Table("gateway_services").Clauses(clause.Locking{Strength: "UPDATE"}).Where(currentInventory, id, time.Now().Add(-heartbeatTTL)).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errInventoryUnavailable
			}
			return err
		}
		var items []serviceItem
		if err := json.Unmarshal([]byte(row.Items), &items); err != nil {
			return err
		}
		for i, v := range items {
			if v.ID != serviceID || v.Expires <= time.Now().Unix() {
				continue
			}
			if v.Version != change.Version {
				return errStaleVersion
			}
			// A page can report a newer applied mode before the whole
			// snapshot commits. Keep the committed identity and grant, but
			// compare the new policy against that latest observation.
			if row.SnapshotID != "" {
				var staged []serviceItem
				if err := json.Unmarshal([]byte(row.Staged), &staged); err != nil {
					return err
				}
				for _, observed := range staged {
					if observed.Host == v.Host && observed.Version == v.Version {
						v.Applied = switchPolicy(observed, v.Access).Applied
						break
					}
				}
			}
			items[i] = switchPolicy(v, change.Access)
			result = items[i]
			b, err := json.Marshal(items)
			if err != nil {
				return err
			}
			return tx.Table("gateway_services").Where("gateway_id = ?", id).Update("items", string(b)).Error
		}
		return gorm.ErrRecordNotFound
	})
	switch {
	case errors.Is(err, errStaleVersion):
		serviceError(w, http.StatusConflict, "stale_version", "The service installation changed after you loaded it. Refresh the inventory and review the new version.")
	case errors.Is(err, errInventoryUnavailable):
		serviceError(w, http.StatusConflict, "inventory_unavailable", "Service exposure is not enabled or the controller is disconnected. Retry when the gateway reports services.")
	case errors.Is(err, gorm.ErrRecordNotFound):
		serviceError(w, http.StatusNotFound, "service_not_found", "The service is not in the current inventory. Refresh the inventory.")
	case err != nil:
		slog.ErrorContext(r.Context(), "Store sandbox service policy failed", "gateway_id", id, "error", err)
		serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The service inventory could not be updated. Retry later.")
	default:
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(result)
	}
}

// switchPolicy sets the desired access of one stored item. applied compares
// the new desired policy with the access the controller last reported, which
// is recovered from the stored access and applied flag, so switching back
// before the controller applied the first change reports applied (OSG-SVCX-14).
func switchPolicy(v serviceItem, access string) serviceItem {
	if v.Access == access {
		return v
	}
	reported := (v.Access == "public") == v.Applied
	v.Access = access
	v.Applied = reported == (access == "public")
	return v
}

// Earlier page replies must still match the owner's current grants.
func stagedPolicyChanged(staged []serviceItem, policies map[string]string) bool {
	for _, v := range staged {
		if (v.Access == "public") != (policies[v.Host] == v.Version) {
			return true
		}
	}
	return false
}

var (
	errStaleVersion         = errors.New("stale version")
	errInventoryUnavailable = errors.New("inventory unavailable")
)

// serviceCounts fetches counts only for the authorized gateways on one list
// page, in one query. A missing or stale row is unknown, not zero.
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
	// The live services are counted in the data store, with the same
	// conditions as the collection (STD-API-03).
	var rows []inventoryRecord
	countSQL := "SELECT " + inventorySelect + ", (SELECT count(*) FROM jsonb_array_elements(" + jsonArray("s.items") + ") AS live(item) WHERE (live.item->>'expires_unix')::bigint > ?) AS live" +
		" FROM gateways g JOIN gateway_services s ON g.id = s.gateway_id WHERE g.deleted_at IS NULL AND g.id = ANY(?::text[])"
	if err := (*s.factory).New(ctx).Raw(countSQL, time.Now().Unix(), pq.Array(ids)).Scan(&rows).Error; err != nil {
		// Counts are optional list data; the list still renders without them.
		slog.WarnContext(ctx, "Read exposed service counts failed", "error", err)
		return nil
	}
	counts := make(map[string]int32, len(rows))
	for _, row := range rows {
		gw := row.gateway()
		state := gw.exposureState()
		switch {
		case state == "disabled":
			counts[row.ID] = 0
		case (state == "enabled" || state == exposureLegacyRouting) && row.fresh():
			counts[row.ID] = int32(row.Live)
		}
	}
	return counts
}

// A staged page cannot be skipped, replayed or mixed with a later policy.
func snapshotCursor(req *pb.SyncServicesRequest, pages, index int32, generation int64) string {
	return req.GetSnapshotId() + ":" + strconv.Itoa(int(pages)) + ":" + strconv.Itoa(int(index)) + ":" + strconv.FormatInt(generation, 10)
}
