package gateways

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"encoding/json"
)

// Transitional routing record of a managed gateway (OSG-SVXT-01) and the
// phases of the explicit cutover (OSG-SVXT-02).
const (
	serviceRoutingLegacy   = "legacy"
	serviceRoutingDisabled = "disabled"

	cutoverRequested = "requested"
	cutoverBlocked   = "blocked"
	cutoverSwitching = "switching"
	cutoverCompleted = "completed"

	// Stable cutover reason codes (OSG-SVXT-02).
	reasonCutoverAvailable   = "cutover_available"
	reasonRoutingNotLegacy   = "service_routing_not_legacy"
	reasonExposureDisabled   = "service_exposure_disabled"
	reasonInventoryStale     = "inventory_stale"
	reasonCutoverInProgress  = "cutover_in_progress"
	reasonCutoverReviewStale = "cutover_review_stale"
	exposureLegacyRouting    = "legacy_routing"
)

// errServiceRoutingOneWay rejects a change of the routing record outside the
// one-way transitions.
var errServiceRoutingOneWay = errors.New("gateway_service_routing changes only from absent to legacy or disabled, or from legacy to disabled")

// serviceRoutingChangeAllowed is the single rule for the routing record
// (OSG-SVXT-01): absent to legacy, absent to disabled, legacy to disabled, or
// no change. Nothing returns to absent and nothing leaves disabled.
func serviceRoutingChangeAllowed(from *string, to string) bool {
	if to != serviceRoutingLegacy && to != serviceRoutingDisabled {
		return false
	}
	if from == nil || *from == to {
		return true
	}
	return *from == serviceRoutingLegacy && to == serviceRoutingDisabled
}

// preserveServiceRouting keeps the stored record and cutover on every write
// through the Replace funnel. No caller of that funnel can change them: the
// REST PATCH body rejects them, the gRPC update and import messages carry
// none, and a status replacement built from a stale read cannot restore an
// old value. The DAO also omits the columns from the row save.
func preserveServiceRouting(current, incoming *Gateway) {
	incoming.GatewayServiceRouting = current.GatewayServiceRouting
	incoming.ServiceRoutingCutoverPhase = current.ServiceRoutingCutoverPhase
	incoming.ServiceRoutingCutoverReason = current.ServiceRoutingCutoverReason
	incoming.ServiceRoutingCutoverRequestedBy = current.ServiceRoutingCutoverRequestedBy
	incoming.ServiceRoutingCutoverRequestedAt = current.ServiceRoutingCutoverRequestedAt
}

// serviceRoutingColumns are the struct fields the row save never writes.
var serviceRoutingColumns = []string{"GatewayServiceRouting", "ServiceRoutingCutoverPhase", "ServiceRoutingCutoverReason", "ServiceRoutingCutoverRequestedBy", "ServiceRoutingCutoverRequestedAt"}

// changeServiceRouting is the one writer of the routing record. The caller
// holds the row lock on gw (lockGatewayForRouting, or the Replace funnel's
// advisory lock plus the row lock below). It applies the record change and
// the extra columns in one UPDATE, or none of them.
func changeServiceRouting(tx *gorm.DB, gw *Gateway, to string, extra map[string]any) error {
	if !serviceRoutingChangeAllowed(gw.GatewayServiceRouting, to) {
		return errServiceRoutingOneWay
	}
	updates := map[string]any{}
	for k, v := range extra {
		updates[k] = v
	}
	if gw.GatewayServiceRouting == nil || *gw.GatewayServiceRouting != to {
		updates["gateway_service_routing"] = to
	}
	if len(updates) == 0 {
		return nil
	}
	if err := tx.Table("gateways").Where("id = ?", gw.ID).Updates(updates).Error; err != nil {
		if isCheckViolation(err) {
			return errServiceRoutingOneWay
		}
		return fmt.Errorf("store service routing of gateway %s: %w", gw.ID, err)
	}
	value := to
	gw.GatewayServiceRouting = &value
	return nil
}

// isCheckViolation reports the database's one-way trigger or value check.
func isCheckViolation(err error) bool {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return pqErr.Code == "23514"
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23514"
	}
	return strings.Contains(err.Error(), "gateway_service_routing cannot change")
}

// optOutServiceRouting applies OSG-SVXT-04 in the write that stores
// service_discovery_enabled=false: a legacy record becomes disabled, and a
// cutover that is requested or blocked ends. The Replace funnel holds the
// gateway's advisory lock; the row lock here orders it with the other writers.
func optOutServiceRouting(tx *gorm.DB, id string) error {
	var gw Gateway
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "gateway_service_routing", "service_routing_cutover_phase").Where("id = ?", id).Take(&gw).Error; err != nil {
		return fmt.Errorf("lock gateway %s for opt-out: %w", id, err)
	}
	extra := map[string]any{}
	if p := derefString(gw.ServiceRoutingCutoverPhase); p == cutoverRequested || p == cutoverBlocked {
		extra["service_routing_cutover_phase"] = nil
		extra["service_routing_cutover_reason"] = nil
	}
	if derefString(gw.GatewayServiceRouting) == serviceRoutingLegacy {
		return changeServiceRouting(tx, &gw, serviceRoutingDisabled, extra)
	}
	if len(extra) == 0 {
		return nil
	}
	if err := tx.Table("gateways").Where("id = ?", id).Updates(extra).Error; err != nil {
		return fmt.Errorf("end cutover of gateway %s: %w", id, err)
	}
	return nil
}

// advisoryKey matches the framework's advisory lock key derivation, so the
// routing writers take the same per-gateway lock that guards generation in
// the Replace funnel.
func advisoryKey(s string) int32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int32(h.Sum32())
}

// lockGatewayForRouting takes the gateway's advisory lock (the generation
// lock of the Replace funnel) and its row lock inside tx, then reads the row.
// Exactly one of id and namespace is set.
func lockGatewayForRouting(tx *gorm.DB, id, namespace string) (*Gateway, error) {
	if id == "" {
		var row struct{ ID string }
		if err := tx.Table("gateways").Select("id").Where("namespace = ? AND deleted_at IS NULL", namespace).Take(&row).Error; err != nil {
			return nil, fmt.Errorf("lock gateway in namespace %s: %w", namespace, err)
		}
		id = row.ID
	}
	if err := tx.Exec("SELECT pg_advisory_xact_lock(?, ?)", advisoryKey(id), advisoryKey(string(gatewaysLockType))).Error; err != nil {
		return nil, fmt.Errorf("lock gateway %s: %w", id, err)
	}
	var gw Gateway
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&gw).Error; err != nil {
		return nil, fmt.Errorf("lock gateway %s: %w", id, err)
	}
	return &gw, nil
}

var (
	cutoverReportPhases = map[string]bool{cutoverBlocked: true, cutoverSwitching: true, cutoverCompleted: true}
	errCutoverPhase     = errors.New("cutover phase transition not allowed")
	errNotManaged       = errors.New("service routing applies only to managed gateways")
)

// cutoverPhaseAllowed lists the controller's phase transitions
// (OSG-SVXT-02). A repeat of the stored phase is accepted so a retried
// report after a lost reply is idempotent; switching to switching carries a
// new stall reason.
func cutoverPhaseAllowed(from, to string) bool {
	switch {
	case from == to:
		return from != ""
	case from == cutoverRequested:
		return to == cutoverSwitching || to == cutoverBlocked
	case from == cutoverSwitching:
		return to == cutoverCompleted
	}
	return false
}

// ReportServiceRouting records the controller's observation of a managed
// gateway's gateway-mediated routing and the progress of its cutover
// (OSG-SVXT-01, OSG-SVXT-02). Authorization binds it to the caller's
// cluster (SEC-RBAC-40). It never changes generation.
func (h *gatewayGRPCHandler) ReportServiceRouting(ctx context.Context, req *pb.ReportServiceRoutingRequest) (*pb.ReportServiceRoutingResponse, error) {
	routing, phase, reason := req.GetGatewayServiceRouting(), req.GetCutoverPhase(), req.GetCutoverReason()
	if req.GetNamespace() == "" ||
		(routing != "" && routing != serviceRoutingLegacy && routing != serviceRoutingDisabled) ||
		(phase != "" && !cutoverReportPhases[phase]) ||
		(reason != "" && (phase == "" || !reasonCode.MatchString(reason))) ||
		(req.GetExposureState() != "" && !exposureStates[req.GetExposureState()]) ||
		(req.GetExposureReason() != "" && (req.GetExposureState() == "" || !reasonCode.MatchString(req.GetExposureReason()))) {
		return nil, status.Error(codes.InvalidArgument, "invalid service routing report")
	}
	var reply pb.ReportServiceRoutingResponse
	err := (*h.inventory.factory).New(ctx).Transaction(func(tx *gorm.DB) error {
		gw, err := lockGatewayForRouting(tx, "", req.GetNamespace())
		if err != nil {
			return err
		}
		if !gw.supportsServices() {
			return errNotManaged
		}
		extra := map[string]any{}
		to := derefString(gw.GatewayServiceRouting)
		if routing != "" {
			to = routing
			// A legacy observation on an opted-out gateway turns the routing
			// off (OSG-SVXT-01, OSG-SVXT-04).
			if to == serviceRoutingLegacy && gw.ServiceDiscoveryEnabled != nil && !*gw.ServiceDiscoveryEnabled {
				to = serviceRoutingDisabled
			}
		}
		if phase != "" {
			from := derefString(gw.ServiceRoutingCutoverPhase)
			if !cutoverPhaseAllowed(from, phase) {
				return errCutoverPhase
			}
			if phase == cutoverSwitching {
				// The record is disabled in the same write that enters
				// switching, before the controller changes the gateway.
				to = serviceRoutingDisabled
			}
			extra["service_routing_cutover_phase"] = phase
			extra["service_routing_cutover_reason"] = nilIfEmpty(reason)
		}
		if s := req.GetExposureState(); s != "" {
			extra["service_exposure_state"] = s
			extra["service_exposure_reason"] = req.GetExposureReason()
		}
		if to != "" {
			if err := changeServiceRouting(tx, gw, to, extra); err != nil {
				return err
			}
		} else if len(extra) > 0 {
			if err := tx.Table("gateways").Where("id = ?", gw.ID).Updates(extra).Error; err != nil {
				return fmt.Errorf("store service routing report of gateway %s: %w", gw.ID, err)
			}
		}
		var stored Gateway
		if err := tx.Select("id", "gateway_service_routing", "service_routing_cutover_phase", "service_routing_cutover_reason").Where("id = ?", gw.ID).Take(&stored).Error; err != nil {
			return fmt.Errorf("read service routing of gateway %s: %w", gw.ID, err)
		}
		reply.GatewayServiceRouting = stored.GatewayServiceRouting
		reply.CutoverPhase = derefString(stored.ServiceRoutingCutoverPhase)
		reply.CutoverReason = derefString(stored.ServiceRoutingCutoverReason)
		if strEq(gw.GatewayServiceRouting, stored.GatewayServiceRouting) && len(extra) == 0 {
			return nil
		}
		// Watchers render from the record and the phase (OSG-SVXT-03).
		return emitGatewayEventTx(tx, gw.ID)
	})
	switch {
	case err == nil:
		return &reply, nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return nil, status.Error(codes.NotFound, "gateway not found")
	case errors.Is(err, errNotManaged):
		return nil, status.Error(codes.FailedPrecondition, errNotManaged.Error())
	case errors.Is(err, errServiceRoutingOneWay):
		return nil, status.Error(codes.FailedPrecondition, errServiceRoutingOneWay.Error())
	case errors.Is(err, errCutoverPhase):
		return nil, status.Error(codes.FailedPrecondition, "cutover phase transition not allowed from the stored phase")
	default:
		slog.ErrorContext(ctx, "Store service routing report failed", "namespace", req.GetNamespace(), "error", err)
		return nil, status.Error(codes.Unavailable, "service routing report failed")
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// validLegacyURL bounds a controller-reported gateway-mediated URL.
func validLegacyURL(raw string) bool {
	if raw == "" {
		return true
	}
	if len(raw) > 2048 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}

// cutoverReview is the OSG-SVXT-02 review in GET /gateways/{id}/services.
type cutoverReview struct {
	Allowed          bool     `json:"allowed"`
	Reason           string   `json:"reason,omitempty"`
	Version          string   `json:"version"`
	AffectedServices int32    `json:"affected_services"`
	Phase            string   `json:"phase,omitempty"`
	CutoverReason    string   `json:"cutover_reason,omitempty"`
	RestartRequired  []string `json:"restart_required,omitempty"`
}

// hasCutoverReview reports whether the inventory carries a review: while the
// record is legacy, or once a cutover phase is set.
func (rec inventoryRecord) hasCutoverReview() bool {
	return derefString(rec.Routing) == serviceRoutingLegacy || derefString(rec.CutoverPhase) != ""
}

// cutoverReview evaluates the API-side cutover preconditions over the stored
// record and inventory. items are the live services and missing the sandboxes
// whose supervisor lacks the application listener.
func (rec inventoryRecord) cutoverReview(items []serviceItem, missing []supervisor) cutoverReview {
	review := cutoverReview{Version: rec.cutoverVersion(items, missing), AffectedServices: int32(len(items)), Phase: derefString(rec.CutoverPhase)}
	if review.Phase == cutoverBlocked || review.Phase == cutoverSwitching {
		// The controller's reason for a blocked or stalled cutover, so the
		// console and CLI show it with its recovery step (OSG-SVXT-05).
		review.CutoverReason = derefString(rec.CutoverReason)
	}
	for _, s := range missing {
		review.RestartRequired = append(review.RestartRequired, s.Sandbox)
	}
	sort.Strings(review.RestartRequired)
	switch {
	case derefString(rec.Routing) != serviceRoutingLegacy:
		review.Reason = reasonRoutingNotLegacy
	case rec.Enabled != nil && !*rec.Enabled:
		review.Reason = reasonExposureDisabled
	case review.Phase == cutoverRequested || review.Phase == cutoverSwitching:
		review.Reason = reasonCutoverInProgress
	case !rec.fresh():
		review.Reason = reasonInventoryStale
	case derefString(rec.State) != exposureLegacyRouting:
		review.Reason = reasonInventoryStale
	case derefString(rec.Reason) != reasonCutoverAvailable:
		// The controller names the first unmet precondition (OSG-SVXT-01).
		review.Reason = derefString(rec.Reason)
		if review.Reason == "" {
			review.Reason = reasonInventoryStale
		}
	default:
		review.Allowed = true
		review.Reason = reasonCutoverAvailable
	}
	return review
}

// cutoverVersion binds the routing record, the inventory snapshot (service
// IDs, versions and gateway-mediated URLs, and the supervisors that need a
// restart) and the deployed configuration (observed generation, deployed
// bundle and observed exposure generation). Lease expiry and heartbeat time
// are excluded so the version only changes when the reviewed content does.
func (rec inventoryRecord) cutoverVersion(items []serviceItem, missing []supervisor) string {
	rows := make([]string, 0, len(items)+len(missing))
	for _, s := range items {
		rows = append(rows, "s\x00"+s.ID+"\x00"+s.Version+"\x00"+s.LegacyURL)
	}
	for _, s := range missing {
		rows = append(rows, "m\x00"+s.Sandbox+"\x00"+s.Version)
	}
	sort.Strings(rows)
	h := sha256.New()
	for _, part := range append([]string{
		derefString(rec.Routing),
		strconv.FormatInt(rec.GatewayObservedGeneration, 10),
		derefString(rec.DeployedBundle),
		strconv.FormatInt(rec.ObservedGeneration, 10),
	}, rows...) {
		_, _ = io.WriteString(h, part)
		_, _ = h.Write([]byte{0x1e})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// reviewItems returns the live services and missing listeners the review
// describes.
func (rec inventoryRecord) reviewItems() ([]serviceItem, []supervisor, error) {
	items, err := rec.liveItems()
	if err != nil {
		return nil, nil, err
	}
	var missing []supervisor
	if rec.fresh() {
		if err := json.Unmarshal([]byte(rec.Supervisors), &missing); err != nil {
			return nil, nil, err
		}
	}
	return items, missing, nil
}

var errCutoverRejected = errors.New("cutover rejected")

// cutoverRejection carries the stable reason of a 409.
type cutoverRejection struct{ reason string }

func (c cutoverRejection) Error() string { return "cutover rejected: " + c.reason }
func (c cutoverRejection) Unwrap() error { return errCutoverRejected }

var cutoverRecovery = map[string]string{
	reasonRoutingNotLegacy:   "The gateway does not use gateway-mediated service routing, so there is nothing to cut over.",
	reasonExposureDisabled:   "Service exposure is turned off for this gateway. Turn it on before you request a cutover.",
	reasonInventoryStale:     "The gateway's service inventory is stale or the controller is disconnected. Retry when the gateway reports services.",
	reasonCutoverReviewStale: "The services or the deployed configuration changed after you loaded the review. Review the cutover again.",
}

// requestCutover records the confirmed cutover intent (OSG-SVXT-02). It
// advances service_exposure_generation and never generation.
func requestCutover(w http.ResponseWriter, r *http.Request, conn *gorm.DB, id string) {
	var in struct {
		Version string `json:"version"`
		Confirm bool   `json:"confirm"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !in.Confirm || in.Version == "" || len(in.Version) > 128 {
		serviceError(w, http.StatusBadRequest, "confirmation_required", "The cutover turns off every gateway-mediated URL of the gateway permanently. Send the reviewed version with confirm true.")
		return
	}
	requester := requesterName(r.Context())
	phase := cutoverRequested
	err := conn.Transaction(func(tx *gorm.DB) error {
		gw, err := lockGatewayForRouting(tx, id, "")
		if err != nil {
			return err
		}
		if p := derefString(gw.ServiceRoutingCutoverPhase); p == cutoverRequested || p == cutoverSwitching {
			// The same pending cutover confirmed again (OSG-SVXT-02.06).
			phase = p
			return nil
		}
		var rec inventoryRecord
		if err := tx.Table("gateways g").Select(inventorySelect).Joins("LEFT JOIN gateway_services s ON g.id = s.gateway_id").Where("g.id = ?", id).Take(&rec).Error; err != nil {
			return fmt.Errorf("read inventory of gateway %s: %w", id, err)
		}
		items, missing, err := rec.reviewItems()
		if err != nil {
			return fmt.Errorf("decode inventory of gateway %s: %w", id, err)
		}
		review := rec.cutoverReview(items, missing)
		switch {
		case review.Reason == reasonRoutingNotLegacy || review.Reason == reasonExposureDisabled || review.Reason == reasonInventoryStale:
			return cutoverRejection{review.Reason}
		case review.Version != in.Version:
			return cutoverRejection{reasonCutoverReviewStale}
		case !review.Allowed:
			return cutoverRejection{review.Reason}
		}
		if err := tx.Exec(`UPDATE gateways SET service_routing_cutover_phase = 'requested', service_routing_cutover_reason = NULL,
 service_routing_cutover_requested_by = ?, service_routing_cutover_requested_at = now(),
 service_exposure_generation = service_exposure_generation + 1 WHERE id = ?`, nilIfEmpty(requester), id).Error; err != nil {
			return fmt.Errorf("record cutover of gateway %s: %w", id, err)
		}
		return emitGatewayEventTx(tx, id)
	})
	var rejection cutoverRejection
	switch {
	case err == nil:
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": true, "phase": phase})
	case errors.As(err, &rejection):
		message, ok := cutoverRecovery[rejection.reason]
		if !ok {
			message = "A cutover precondition is not met. Resolve the reported reason, then review the cutover again."
		}
		serviceError(w, http.StatusConflict, rejection.reason, message)
	case errors.Is(err, gorm.ErrRecordNotFound):
		serviceError(w, http.StatusNotFound, "gateway_not_found", "The gateway does not exist.")
	default:
		slog.ErrorContext(r.Context(), "Record service routing cutover failed", "gateway_id", id, "error", err)
		serviceError(w, http.StatusServiceUnavailable, "inventory_unavailable", "The cutover could not be recorded. Retry later.")
	}
}

// requesterName names the caller for service_routing_cutover_requested_by.
func requesterName(ctx context.Context) string {
	if payload, err := auth.GetAuthPayloadFromContext(ctx); err == nil && payload != nil && payload.Username != "" {
		return payload.Username
	}
	if name := auth.GetUsernameFromContext(ctx); name != "" {
		return name
	}
	return rbac.GetUserIDFromContext(ctx)
}
