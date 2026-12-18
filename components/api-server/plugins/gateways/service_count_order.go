package gateways

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
)

// exposedServiceCountField is the gateway list orderBy name of the
// server-computed exposed_service_count (OSG-SVCX-16). It is not a gateways
// column: the list DAO maps it to the gateway_service_counts join.
const exposedServiceCountField = "exposed_service_count"

// listedServiceCountColumn is the result column that carries each listed
// gateway's exposed_service_count when the list is ordered by it.
const listedServiceCountColumn = "listed_exposed_service_count"

// serviceCountScope is one evaluation of exposed_service_count for one
// request: the gateways whose count the caller may receive (SEC-RBAC-40), the
// clusters with service exposure, and the request time that freshness and
// expiry are measured against.
type serviceCountScope struct {
	// all is true when the caller may receive every gateway's count (RBAC is
	// not enforced). Otherwise only gatewayIDs are counted.
	all        bool
	gatewayIDs []string
	clusterIDs []string
	now        time.Time
	// ordered is true when the list is ordered by exposed_service_count. The
	// list statement then selects each gateway's count from the join that
	// orders it, and stores the page counts in page, so the order and the
	// counts on the page come from one evaluation (OSG-SVCX-16).
	ordered bool
	page    *pageServiceCounts
}

// pageServiceCounts receives the counts of one list page from the statement
// that ordered the page by exposed_service_count. A gateway without a count
// for the caller has no entry.
type pageServiceCounts struct {
	read   bool
	counts map[string]int32
}

// ordersByServiceCount reports whether a list orderBy has an
// exposed_service_count term.
func ordersByServiceCount(orderBy []string) bool {
	for _, term := range orderBy {
		field, _, _ := strings.Cut(strings.TrimSpace(term), " ")
		if strings.TrimPrefix(field, "gateways.") == exposedServiceCountField {
			return true
		}
	}
	return false
}

type serviceCountScopeKey struct{}

func withServiceCountScope(ctx context.Context, scope serviceCountScope) context.Context {
	return context.WithValue(ctx, serviceCountScopeKey{}, scope)
}

// serviceCountScopeFrom returns the request's scope. Without one, no count is
// visible, so an exposed_service_count sort orders every gateway as unknown
// and discloses nothing.
func serviceCountScopeFrom(ctx context.Context) serviceCountScope {
	if ctx != nil {
		if scope, ok := ctx.Value(serviceCountScopeKey{}).(serviceCountScope); ok {
			return scope
		}
	}
	return serviceCountScope{now: time.Now()}
}

// newServiceCountScope builds the scope of one request from the caller's
// service-management decision, read once from the environment and the clock.
func (h gatewayHandler) newServiceCountScope(manageable []string) serviceCountScope {
	return serviceCountScope{
		all:        !h.enforceRBAC,
		gatewayIDs: manageable,
		clusterIDs: serviceClusterIDs(),
		now:        time.Now(),
	}
}

// manageableGatewayIDs lists the gateways the bindings grant service
// management on (gateway:owner or gateway:admin, SEC-RBAC-40).
func manageableGatewayIDs(bindings []rbac.BindingSummary) []string {
	ids := make([]string, 0, len(bindings))
	for _, b := range bindings {
		if serviceManagerBinding(b) {
			ids = append(ids, *b.GatewayID)
		}
	}
	return ids
}

// allowed reports whether the caller may receive the count of gateway id.
func (s serviceCountScope) allowed(id string) bool {
	if s.all {
		return true
	}
	for _, candidate := range s.gatewayIDs {
		if candidate == id {
			return true
		}
	}
	return false
}

// countSQL returns the exposed_service_count of the gateways row alias g, or
// NULL when the count is omitted for the caller. It mirrors exposureState and
// fresh: a managed gateway on a service exposure cluster whose services the
// caller manages, with no pending exposure change, counts 0 while its exposure
// is disabled, and its unexpired services while exposure is enabled or legacy
// routed and its controller reported a connected inventory that is fresh by
// its last full report or fleet lease heartbeat (inventorySeen). A gateway
// without an inventory row has no count. Every value is a quoted literal
// because the list DAO can add only parameterless joins.
func (s serviceCountScope) countSQL(g string) string {
	guard := []string{
		g + ".workspace_mode = 'managed'",
		g + ".cluster_id IN (" + quotedList(s.clusterIDs) + ")",
		"NOT (" + g + ".service_discovery_enabled IS NOT NULL AND " + g + ".observed_service_exposure_generation < " + g + ".service_exposure_generation)",
	}
	if !s.all {
		guard = append(guard, g+".id IN ("+quotedList(s.gatewayIDs)+")")
	}
	cutoff := pq.QuoteLiteral(s.now.Add(-heartbeatTTL).UTC().Format(time.RFC3339Nano)) + "::timestamptz"
	live := "(SELECT count(*) FROM jsonb_array_elements(" + jsonArray("s.items") + ") AS live(item) WHERE (live.item->>'expires_unix')::bigint > " + strconv.FormatInt(s.now.Unix(), 10) + ")"
	return "CASE WHEN " + strings.Join(guard, " AND ") + " THEN (SELECT CASE" +
		" WHEN " + g + ".service_exposure_state = 'disabled' THEN 0" +
		" WHEN " + g + ".service_exposure_state IN ('enabled', '" + exposureLegacyRouting + "') AND s.connected AND " + inventorySeenFor(g, "s") + " >= " + cutoff + " THEN " + live +
		" END FROM gateway_services s WHERE s.gateway_id = " + g + ".id) END"
}

// quotedList is a SQL list of quoted literals. An empty list is NULL, which
// matches nothing in an IN list.
func quotedList(values []string) string {
	if len(values) == 0 {
		return "NULL"
	}
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = pq.QuoteLiteral(v)
	}
	return strings.Join(quoted, ",")
}

// countJoinSQL joins, as gateway_service_counts, each gateway that has a count
// for the caller. count_missing is 0 on every joined row, so a gateway without
// a count has NULL there and sorts after every counted gateway when the DAO
// orders count_missing ascending, in both directions of the count
// (OSG-SVCX-16, SEC-RBAC-40). The count is computed in the data store over the
// complete filtered collection, before pagination (STD-API-03).
func (s serviceCountScope) countJoinSQL() string {
	return `LEFT JOIN (
	SELECT counted.gateway_id, counted.exposed_service_count, 0 AS count_missing
	FROM (SELECT sc.id AS gateway_id, ` + s.countSQL("sc") + ` AS exposed_service_count
		FROM gateways sc WHERE sc.deleted_at IS NULL) counted
	WHERE counted.exposed_service_count IS NOT NULL
) gateway_service_counts ON gateway_service_counts.gateway_id = gateways.id`
}
