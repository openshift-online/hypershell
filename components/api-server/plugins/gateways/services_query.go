package gateways

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/subcollection"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	"gorm.io/gorm"
)

// servicesCollection declares the sortable and searchable fields and the
// default order of the service collections (OSG-SVCX-16, STD-API-02).
var servicesCollection = subcollection.Spec{
	Sortable:       map[string]bool{"name": true, "sandbox": true, "access": true, "host": true, "gateway": true},
	Searchable:     map[string]bool{"name": true, "sandbox": true, "workspace": true, "host": true, "gateway": true},
	DefaultOrderBy: []subcollection.OrderTerm{{Field: "gateway"}, {Field: "name"}},
}

// serviceColumns maps each declared field to its SQL expression over one live
// service row. The gateway name comes from the gateway record.
var serviceColumns = map[string]string{
	"name":      "live.item->>'name'",
	"sandbox":   "live.item->>'sandbox'",
	"workspace": "live.item->>'workspace'",
	"host":      "live.item->>'host'",
	"access":    "live.item->>'access'",
	"gateway":   "g.name",
}

const (
	// maxServiceQuery keeps service collection request URLs under 2 KiB
	// (OSG-SVCX-16).
	maxServiceQuery = 2048
	// maxGatewayFilter bounds the gateway filter value of GET /services.
	maxGatewayFilter = 256
	// maxListedSupervisors bounds missing_listeners and
	// cutover.restart_required (STD-API-01, OSG-SVCX-17, OSG-SVXT-02).
	maxListedSupervisors = 100
)

// jsonArray reads a stored JSON text column as a jsonb array, or an empty
// array when the column holds no array.
func jsonArray(column string) string {
	return "(CASE WHEN jsonb_typeof(" + column + "::jsonb) = 'array' THEN " + column + "::jsonb ELSE '[]'::jsonb END)"
}

// liveServiceRows is the FROM and WHERE of the live services: unexpired
// services of a managed gateway whose exposure is enabled or legacy routed,
// with no pending exposure change and a fresh heartbeat from a connected
// controller. It mirrors exposureState and fresh, and takes the freshness
// cutoff and the current Unix time as its two parameters.
var liveServiceRows = `FROM gateways g
 JOIN gateway_services s ON s.gateway_id = g.id
 CROSS JOIN LATERAL jsonb_array_elements(` + jsonArray("s.items") + `) AS live(item)
 WHERE g.deleted_at IS NULL AND g.workspace_mode = 'managed' AND s.connected AND s.seen >= ?
 AND g.service_exposure_state IN ('enabled', 'legacy_routing')
 AND NOT (g.service_discovery_enabled IS NOT NULL AND g.observed_service_exposure_generation < g.service_exposure_generation)
 AND (live.item->>'expires_unix')::bigint > ?`

func liveServiceArgs() []any {
	now := time.Now()
	return []any{now.Add(-heartbeatTTL), now.Unix()}
}

// serviceQuery is a validated service collection request.
type serviceQuery struct {
	subcollection.Query
	gateway string
}

// parseServiceQuery validates page, size, orderBy and search (STD-API-02)
// and, on GET /services, the gateway filter. Every rejection names the
// parameter.
func parseServiceQuery(r *http.Request, fleet bool) (serviceQuery, *errors.ServiceError) {
	if len(r.URL.RawQuery) > maxServiceQuery {
		return serviceQuery{}, errors.Validation("the query string must stay under 2 KiB; shorten search")
	}
	values := r.URL.Query()
	q, svcErr := subcollection.Parse(values, servicesCollection)
	if svcErr != nil {
		return serviceQuery{}, svcErr
	}
	out := serviceQuery{Query: q}
	if fleet {
		out.gateway = strings.TrimSpace(values.Get("gateway"))
		if len(out.gateway) > maxGatewayFilter {
			return serviceQuery{}, errors.Validation("gateway must be a gateway name or ID of at most %d characters", maxGatewayFilter)
		}
	}
	return out, nil
}

// pageServices returns one page of live services and the number of matching
// services. scope is the authorization condition; it applies before search,
// counts and paging (OSG-SVCX-16).
func pageServices(conn *gorm.DB, scope string, scopeArgs []any, q serviceQuery) ([]serviceItem, int64, error) {
	where, whereArgs, err := subcollection.WhereSQL(q.Search, serviceColumns)
	if err != nil {
		return nil, 0, err
	}
	cond := liveServiceRows + " AND (" + scope + ") AND (" + where + ")"
	args := append(liveServiceArgs(), scopeArgs...)
	args = append(args, whereArgs...)
	if q.gateway != "" {
		cond += " AND (g.name = ? OR g.id = ?)"
		args = append(args, q.gateway, q.gateway)
	}
	order := make([]string, 0, len(q.OrderBy)+2)
	for _, t := range q.OrderBy {
		dir := " ASC"
		if t.Desc {
			dir = " DESC"
		}
		order = append(order, serviceColumns[t.Field]+` COLLATE "C"`+dir)
	}
	// The gateway and service IDs make the order stable.
	order = append(order, "g.id ASC", `live.item->>'id' COLLATE "C" ASC`)
	var rows []serviceRow
	err = conn.Raw("SELECT g.id AS gateway_id, g.name AS gateway, COALESCE(g.gateway_service_routing, '') AS routing, live.item::text AS item, count(*) OVER () AS total "+
		cond+" ORDER BY "+strings.Join(order, ", ")+" LIMIT ? OFFSET ?", append(args, q.Size, q.Offset())...).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].Total
	} else if q.Page > 1 {
		// A page past the end still reports the number of matches.
		if err := conn.Raw("SELECT count(*) "+cond, args...).Scan(&total).Error; err != nil {
			return nil, 0, err
		}
	}
	items, err := decodeServiceRows(rows)
	return items, total, err
}

// findService returns one live service of a gateway, or nil.
func findService(conn *gorm.DB, gatewayID, serviceID string) (*serviceItem, error) {
	var rows []serviceRow
	err := conn.Raw("SELECT g.id AS gateway_id, g.name AS gateway, COALESCE(g.gateway_service_routing, '') AS routing, live.item::text AS item "+
		liveServiceRows+" AND g.id = ? AND live.item->>'id' = ? LIMIT 1", append(liveServiceArgs(), gatewayID, serviceID)...).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	items, err := decodeServiceRows(rows)
	if err != nil {
		return nil, err
	}
	return &items[0], nil
}

type serviceRow struct {
	GatewayID string
	Gateway   string
	Routing   string
	Item      string
	Total     int64
}

// decodeServiceRows decodes at most one page of rows. legacy_url leaves the
// API only while the routing record is legacy (OSG-SVXT-01).
func decodeServiceRows(rows []serviceRow) ([]serviceItem, error) {
	items := make([]serviceItem, 0, len(rows))
	for _, row := range rows {
		var item serviceItem
		if err := json.Unmarshal([]byte(row.Item), &item); err != nil {
			return nil, fmt.Errorf("decode service of gateway %s: %w", row.GatewayID, err)
		}
		item.GatewayID, item.Gateway = row.GatewayID, row.Gateway
		if row.Routing != serviceRoutingLegacy {
			item.LegacyURL = ""
		}
		items = append(items, item)
	}
	return items, nil
}

// missingListeners returns the first maxListedSupervisors sandboxes, by
// name, whose supervisor lacks the application listener, and their number.
func missingListeners(conn *gorm.DB, gatewayID string) ([]supervisor, int64, error) {
	var rows []struct {
		Item  string
		Total int64
	}
	err := conn.Raw("SELECT m.item::text AS item, count(*) OVER () AS total FROM gateway_services s CROSS JOIN LATERAL jsonb_array_elements("+
		jsonArray("s.supervisors")+`) AS m(item) WHERE s.gateway_id = ? ORDER BY m.item->>'sandbox' COLLATE "C", m.item->>'version' COLLATE "C" LIMIT ?`,
		gatewayID, maxListedSupervisors).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	out := make([]supervisor, 0, len(rows))
	var total int64
	for _, row := range rows {
		var s supervisor
		if err := json.Unmarshal([]byte(row.Item), &s); err != nil {
			return nil, 0, fmt.Errorf("decode supervisor of gateway %s: %w", gatewayID, err)
		}
		out = append(out, s)
		total = row.Total
	}
	return out, total, nil
}

// reviewInput is what the cutover review reads from the inventory, computed
// in the data store: the number of live services, a digest of the reviewed
// rows, and the bounded list of sandboxes that need a restart.
type reviewInput struct {
	Affected     int64
	Digest       string
	Restart      []string
	RestartTotal int64
}

// reviewRowSeparator and reviewFieldSeparator join the digested rows; text
// cannot hold NUL.
const (
	reviewRowSeparator   = "\x1e"
	reviewFieldSeparator = "\x1f"
)

// digestReviewRows is the Go form of the SQL review digest: the hex SHA-256
// of the rows in byte order, joined by reviewRowSeparator.
func digestReviewRows(rows []string) string {
	if len(rows) == 0 {
		return ""
	}
	sorted := append([]string(nil), rows...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, reviewRowSeparator)))
	return hex.EncodeToString(sum[:])
}

// loadReviewInput reads the cutover review input of one gateway. The services
// are the live services; the supervisors count only from a fresh inventory.
func loadReviewInput(conn *gorm.DB, rec inventoryRecord) (reviewInput, error) {
	var in reviewInput
	fresh := rec.fresh()
	digestSQL := `WITH r AS (
 SELECT 's' || chr(31) || COALESCE(live.item->>'id', '') || chr(31) || COALESCE(live.item->>'version', '') || chr(31) ||
  CASE WHEN g.gateway_service_routing = 'legacy' THEN COALESCE(live.item->>'legacy_url', '') ELSE '' END AS row, true AS svc
 ` + liveServiceRows + ` AND g.id = ?
 UNION ALL
 SELECT 'm' || chr(31) || COALESCE(m.item->>'sandbox', '') || chr(31) || COALESCE(m.item->>'version', ''), false
 FROM gateway_services s CROSS JOIN LATERAL jsonb_array_elements(` + jsonArray("s.supervisors") + `) AS m(item)
 WHERE s.gateway_id = ? AND ?
)
SELECT count(*) FILTER (WHERE svc) AS affected,
 COALESCE(encode(sha256(convert_to(string_agg(row, chr(30) ORDER BY row COLLATE "C"), 'UTF8')), 'hex'), '') AS digest FROM r`
	args := append(liveServiceArgs(), rec.ID, rec.ID, fresh)
	if err := conn.Raw(digestSQL, args...).Scan(&in).Error; err != nil {
		return in, fmt.Errorf("digest inventory of gateway %s: %w", rec.ID, err)
	}
	if fresh {
		missing, total, err := missingListeners(conn, rec.ID)
		if err != nil {
			return in, err
		}
		for _, s := range missing {
			in.Restart = append(in.Restart, s.Sandbox)
		}
		in.RestartTotal = total
	}
	return in, nil
}
