package gateways

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/pkg/extsearch"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/config"
	trexdao "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/dao"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

// gatewayCreatorJoin joins the created_by value of each gateway as
// gateway_creators, so sort and search use the same rule as the responses
// (PLAT-DATA-36). gateway_creators.username is the username of a human creator
// or the current PlatformServiceAccount name.
var gatewayCreatorJoin = `LEFT JOIN (
	SELECT gateway_creators_source.*, NULL::timestamptz AS deleted_at
	FROM (` + roleBindings.GatewayCreatorsSQL + `) gateway_creators_source
) gateway_creators ON gateway_creators.gateway_id = gateways.id`

type gatewayListDao struct {
	trexdao.GenericDao
	gatewayCreatorJoined bool
	// ctx carries the request's serviceCountScope for the
	// exposed_service_count order.
	ctx                context.Context
	serviceCountJoined bool
}

func newGatewayListService(sessionFactory *db.SessionFactory) services.GenericService {
	// created_by and exposed_service_count are not gateways columns: OrderBy
	// below maps them to the creator join and the service count join. The
	// generic list service only accepts sorting by the model's real columns, so
	// register them as extra sortable names for this Kind.
	if err := services.RegisterOrderByFields("Gateway", "created_by", exposedServiceCountField); err != nil {
		slog.Error("Could not register gateway orderBy fields; sorting by created_by and exposed_service_count will be rejected", "error", err)
	}

	// Wrap with the shared search-column validator so an unknown search column is a
	// clean 400 before it reaches SQL, never a transaction-poisoning 500 /
	// SQLSTATE 25P02. Gateways use a bespoke list DAO (the creator join) rather
	// than the shared generic.Service, so the validation must be applied here too
	// (issue #871).
	var sessions db.SessionFactory = serviceCountSessions{base: sessionFactory}
	return extsearch.NewValidatingService(services.NewGenericService(&gatewayListDao{
		GenericDao: trexdao.NewGenericDao(&sessions),
	}))
}

// serviceCountSessions opens the sessions of the gateway list DAO. When the
// request orders the list by exposed_service_count, the session selects each
// gateway's count from the gateway_service_counts join next to the gateway
// columns. The page order and the page counts then come from one statement,
// so each page is in the order of the counts it shows (OSG-SVCX-16). The
// generic DAO does not expose its query, so the select is set when the
// session opens; COUNT replaces it with count(*) and Fetch reads it.
type serviceCountSessions struct {
	base *db.SessionFactory
}

var _ db.SessionFactory = serviceCountSessions{}

func (f serviceCountSessions) New(ctx context.Context) *gorm.DB {
	session := (*f.base).New(ctx)
	if serviceCountScopeFrom(ctx).ordered {
		session = session.Clauses(clause.Select{Expression: clause.Expr{
			SQL: "gateways.*, gateway_service_counts.exposed_service_count AS " + listedServiceCountColumn,
		}})
	}
	return session
}

func (f serviceCountSessions) Init(cfg *config.DatabaseConfig) { (*f.base).Init(cfg) }
func (f serviceCountSessions) DirectDB() *sql.DB               { return (*f.base).DirectDB() }
func (f serviceCountSessions) CheckConnection() error          { return (*f.base).CheckConnection() }
func (f serviceCountSessions) Close() error                    { return (*f.base).Close() }
func (f serviceCountSessions) ResetDB()                        { (*f.base).ResetDB() }
func (f serviceCountSessions) NewListener(ctx context.Context, channel string, callback func(id string)) {
	(*f.base).NewListener(ctx, channel, callback)
}

// gatewayPageRow is one row of a list ordered by exposed_service_count: the
// gateway and its count, NULL when the caller has no count for it.
type gatewayPageRow struct {
	Gateway
	ListedExposedServiceCount *int64 `gorm:"column:listed_exposed_service_count"`
}

// Fetch reads one page. Ordered by exposed_service_count, it reads each
// gateway's count from the same statement and stores the page counts in the
// request's serviceCountScope (OSG-SVCX-16).
func (d *gatewayListDao) Fetch(offset int, limit int, resourceList interface{}) error {
	scope := serviceCountScopeFrom(d.ctx)
	if !scope.ordered {
		return d.GenericDao.Fetch(offset, limit, resourceList)
	}
	// The selected count needs the join even if no order term added it.
	d.joinServiceCounts()
	list, ok := resourceList.(*[]Gateway)
	if !ok {
		return fmt.Errorf("gateway list page has type %T, want *[]Gateway", resourceList)
	}
	var rows []gatewayPageRow
	if err := d.GenericDao.Fetch(offset, limit, &rows); err != nil {
		return err
	}
	gateways := make([]Gateway, 0, len(rows))
	counts := make(map[string]int32, len(rows))
	for _, row := range rows {
		gateways = append(gateways, row.Gateway)
		if row.ListedExposedServiceCount != nil {
			counts[row.ID] = int32(*row.ListedExposedServiceCount)
		}
	}
	*list = gateways
	if scope.page != nil {
		scope.page.read = true
		scope.page.counts = counts
	}
	return nil
}

// joinServiceCounts joins the request's gateway_service_counts once.
func (d *gatewayListDao) joinServiceCounts() {
	if d.serviceCountJoined {
		return
	}
	d.serviceCountJoined = true
	d.GenericDao.Joins(serviceCountScopeFrom(d.ctx).countJoinSQL())
}

func (d *gatewayListDao) GetInstanceDao(ctx context.Context, model interface{}) trexdao.GenericDao {
	return &gatewayListDao{
		GenericDao:           d.GenericDao.GetInstanceDao(ctx, model),
		gatewayCreatorJoined: false,
		ctx:                  ctx,
	}
}

func (d *gatewayListDao) GetTableRelation(fieldName string) (trexdao.TableRelation, bool) {
	if !strings.EqualFold(fieldName, "gateway_creators") {
		return d.GenericDao.GetTableRelation(fieldName)
	}

	d.Joins(gatewayCreatorJoin)
	return trexdao.TableRelation{
		TableName:         "gateways",
		ColumnName:        "id",
		ForeignTableName:  "gateway_creators",
		ForeignColumnName: "gateway_id",
	}, true
}

func (d *gatewayListDao) Joins(sql string) {
	if strings.Contains(sql, "gateway_creators ON") {
		if d.gatewayCreatorJoined {
			return
		}
		d.gatewayCreatorJoined = true
	}
	d.GenericDao.Joins(sql)
}

// Group keeps the service count columns valid in ORDER BY when a search on a
// related table groups the rows by gateway.
func (d *gatewayListDao) Group(sql string) {
	if d.serviceCountJoined {
		sql += ",gateway_service_counts.count_missing,gateway_service_counts.exposed_service_count"
	}
	d.GenericDao.Group(sql)
}

func (d *gatewayListDao) OrderBy(orderBy string) {
	field, direction, found := strings.Cut(orderBy, " ")
	if !found || (direction != "asc" && direction != "desc") {
		d.GenericDao.OrderBy(orderBy)
		return
	}
	switch strings.TrimPrefix(field, "gateways.") {
	case "created_by":
		d.Joins(gatewayCreatorJoin)
		d.GenericDao.OrderBy("gateway_creators.username " + direction)
		d.GenericDao.OrderBy("gateways.id asc")
	case exposedServiceCountField:
		// Gateways without a count for the caller come last in both
		// directions; the handler appends the gateway ID tiebreak after every
		// requested term (OSG-SVCX-16, SEC-RBAC-40).
		d.joinServiceCounts()
		d.GenericDao.OrderBy("gateway_service_counts.count_missing asc")
		d.GenericDao.OrderBy("gateway_service_counts.exposed_service_count " + direction)
	default:
		d.GenericDao.OrderBy(orderBy)
	}
}
