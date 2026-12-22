package gateways

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type GatewayDao interface {
	Get(ctx context.Context, id string) (*Gateway, error)
	GetUnscoped(ctx context.Context, id string) (*Gateway, error)
	Create(ctx context.Context, gateway *Gateway) (*Gateway, error)
	Replace(ctx context.Context, gateway *Gateway) (*Gateway, error)
	Delete(ctx context.Context, id string) error
	FindByIDs(ctx context.Context, ids []string) (GatewayList, error)
	All(ctx context.Context) (GatewayList, error)
	// FindUnplaced returns live gateways that are late-bound but not yet placed:
	// they carry a persisted placement selector and have an empty cluster_id. The
	// API server re-resolves these when a matching ManagedCluster appears
	// (data-model.spec.md, "Gateway Placement and Late Binding").
	FindUnplaced(ctx context.Context) (GatewayList, error)
	// ClusterIDByNamespace returns the cluster_id of the live gateway in
	// namespace, or gorm.ErrRecordNotFound when no live gateway backs it.
	ClusterIDByNamespace(ctx context.Context, namespace string) (string, error)

	// AdjustActiveSandboxCount atomically applies delta to the
	// active_sandbox_count of the live gateway in the given namespace, flooring
	// the result at zero and treating a NULL count as zero, and returns the
	// resulting count (zero when no live gateway backs the namespace). When the
	// stored value actually changes it also emits the Gateway update Event in the
	// SAME transaction as the count mutation (transactional outbox), so a
	// committed change always has its notification and a rolled-back one never
	// emits.
	AdjustActiveSandboxCount(ctx context.Context, namespace string, delta int) (count int, err error)

	// SetActiveSandboxCount atomically sets the active_sandbox_count of the live
	// gateway in the given namespace to an absolute value, floored at zero. Its
	// return and event-emission contract matches AdjustActiveSandboxCount.
	SetActiveSandboxCount(ctx context.Context, namespace string, count int) (resulting int, err error)

	// SetGatewayVersion atomically sets the runtime version of the live gateway.
	// It emits an update event only when the stored value changes.
	SetGatewayVersion(ctx context.Context, id, version string) (resulting string, err error)

	CountByPhase(ctx context.Context) (map[string]int64, error)

	// CountByClusterAndPhase returns live gateway counts grouped by the Name of
	// the ManagedCluster each gateway's cluster_id resolves to and by phase. A
	// gateway whose cluster_id does not resolve to a live managed cluster is
	// reported under managedClusterUnknown, so the sum across clusters always
	// equals the fleet total. It powers the per-managed-cluster (spoke)
	// attribution of hypershell_gateways_total (gateway-managed-cluster-attribution.spec.md).
	CountByClusterAndPhase(ctx context.Context) ([]ClusterPhaseCount, error)

	// SumActiveSandboxCountByCluster returns the sum of active_sandbox_count
	// across live gateways grouped by resolved ManagedCluster Name (NULL counts
	// treated as zero, unresolved references under managedClusterUnknown). It
	// powers the per-managed-cluster attribution of
	// hypershell_gateways_active_sandboxes_total and keeps the Gateway namespace
	// available for authorized usage-dashboard scoping.
	SumActiveSandboxCountByCluster(ctx context.Context) ([]ClusterSandboxCount, error)
}

// managedClusterUnknown is the bucket for gateways whose cluster_id does not
// resolve to a live ManagedCluster (soft-deleted or unknown), so per-spoke
// attribution never silently drops a gateway.
const managedClusterUnknown = "unknown"

// ClusterPhaseCount is one managed cluster's gateway count in one phase.
// ClusterName is the resolved ManagedCluster.Name (== the GitOps spoke name) or
// managedClusterUnknown when the reference does not resolve.
type ClusterPhaseCount struct {
	ClusterName string
	Phase       string
	Count       int64
}

// ClusterSandboxCount is one managed cluster and Gateway namespace's
// active-sandbox sum.
type ClusterSandboxCount struct {
	ClusterName string
	Namespace   string
	Count       int64
}

// sandboxCountRow captures the gateway identity and count returned by the
// atomic sandbox-count updates.
type sandboxCountRow struct {
	ID                 string
	ActiveSandboxCount *int
}

type gatewayVersionRow struct {
	ID             string
	GatewayVersion *string
}

var _ GatewayDao = &sqlGatewayDao{}

type sqlGatewayDao struct {
	sessionFactory *db.SessionFactory
}

func NewGatewayDao(sessionFactory *db.SessionFactory) GatewayDao {
	return &sqlGatewayDao{sessionFactory: sessionFactory}
}

func (d *sqlGatewayDao) Get(ctx context.Context, id string) (*Gateway, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var gateway Gateway
	if err := g2.Take(&gateway, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &gateway, nil
}

func (d *sqlGatewayDao) ClusterIDByNamespace(ctx context.Context, namespace string) (string, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var gateway Gateway
	if err := g2.Select("id", "cluster_id").Take(&gateway, "namespace = ?", namespace).Error; err != nil {
		return "", err
	}
	return gateway.ClusterId, nil
}

func (d *sqlGatewayDao) GetUnscoped(ctx context.Context, id string) (*Gateway, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var gateway Gateway
	if err := g2.Unscoped().Take(&gateway, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &gateway, nil
}

func (d *sqlGatewayDao) Create(ctx context.Context, gateway *Gateway) (*Gateway, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(gateway).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return gateway, nil
}

type initialServicePlacementKey struct{}

func (d *sqlGatewayDao) Replace(ctx context.Context, gateway *Gateway) (*Gateway, error) {
	g2 := (*d.sessionFactory).New(ctx)
	// Omit fields that have dedicated reconciliation writers. Saving these
	// values here could overwrite a concurrent observation with stale data.
	// Exposure observations have a dedicated writer (SyncServices).
	// The exposure generation is advanced only in SQL below.
	omit := []string{clause.Associations, "ActiveSandboxCount", "GatewayVersion", "ObservedServiceExposureGeneration", "ServiceExposureState", "ServiceExposureReason", "ServiceExposureGeneration"}
	// The routing record and the cutover have dedicated writers
	// (changeServiceRouting, ReportServiceRouting, the cutover request).
	omit = append(omit, serviceRoutingColumns...)
	if ctx.Value(serviceManagerKey{}) != true {
		// Only the owner/admin exposure PATCH writes the setting, so a
		// concurrent write from a stale read cannot revert it.
		omit = append(omit, "ServiceDiscoveryEnabled")
	}
	// A delete can commit after the service read the row. Save falls back
	// to an upsert on zero matches, which clears deleted_at on a tombstone.
	// Use only a scoped update, including zero values for cleared fields.
	omit = append(omit, "ID", "CreatedAt", "DeletedAt")
	write := g2.Model(&Gateway{}).Where("id = ?", gateway.ID).Select("*").Omit(omit...).Updates(gateway)
	if write.Error != nil {
		db.MarkForRollback(ctx, write.Error)
		return nil, write.Error
	}
	if write.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	if ctx.Value(initialServicePlacementKey{}) == true {
		result := g2.Exec(`UPDATE gateways SET service_discovery_enabled = true,
 service_exposure_generation = 1, gateway_service_routing = 'disabled'
 WHERE id = ? AND cluster_id = ? AND service_discovery_enabled IS NULL
 AND service_exposure_generation = 0 AND gateway_service_routing IS NULL`, gateway.ID, gateway.ClusterId)
		if result.Error != nil {
			db.MarkForRollback(ctx, result.Error)
			return nil, result.Error
		}
		if result.RowsAffected == 1 {
			enabled, routing := true, serviceRoutingDisabled
			gateway.ServiceDiscoveryEnabled, gateway.GatewayServiceRouting = &enabled, &routing
			gateway.ServiceExposureGeneration = 1
		}
	}
	if ctx.Value(serviceManagerKey{}) != true || ctx.Value(exposureChangedKey{}) != true {
		return gateway, nil
	}
	// Advance the exposure generation atomically so concurrent changes are
	// each counted (OSG-SVCX-03).
	if err := g2.Raw("UPDATE gateways SET service_exposure_generation = service_exposure_generation + 1 WHERE id = ? RETURNING service_exposure_generation", gateway.ID).Scan(&gateway.ServiceExposureGeneration).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	// Revoke grants in the same transaction when exposure turns off, even if
	// it is turned back on before the next controller heartbeat. A restart
	// that may already have stopped its sandbox (restarting, starting or
	// verifying) keeps its operation ID and reviewed version so the controller
	// still starts the sandbox it stopped (OSG-SVCX-17.03). Only an
	// undispatched (queued) or finished restart is dropped.
	if gateway.ServiceDiscoveryEnabled != nil && !*gateway.ServiceDiscoveryEnabled {
		if err := g2.Exec(disableExposureSQL, gateway.ID).Error; err != nil {
			db.MarkForRollback(ctx, err)
			return nil, err
		}
		// Opting out ends gateway-mediated routing and a cutover that has not
		// started switching, in the same write (OSG-SVXT-04).
		if err := optOutServiceRouting(g2, gateway.ID); err != nil {
			db.MarkForRollback(ctx, err)
			return nil, err
		}
		var stored Gateway
		if err := g2.Select("gateway_service_routing", "service_routing_cutover_phase", "service_routing_cutover_reason").Where("id = ?", gateway.ID).Take(&stored).Error; err != nil {
			db.MarkForRollback(ctx, err)
			return nil, fmt.Errorf("read service routing of gateway %s: %w", gateway.ID, err)
		}
		gateway.GatewayServiceRouting = stored.GatewayServiceRouting
		gateway.ServiceRoutingCutoverPhase = stored.ServiceRoutingCutoverPhase
		gateway.ServiceRoutingCutoverReason = stored.ServiceRoutingCutoverReason
	}
	return gateway, nil
}

// disableExposureSQL revokes the inventory and public grants of one gateway
// and keeps only a restart whose stop may already have been dispatched.
const disableExposureSQL = `UPDATE gateway_services SET items='[]', supervisors='[]', connected=false,
 restart = CASE WHEN restart::jsonb->>'state' IN ('restarting','starting','verifying') THEN restart ELSE '{}' END
 WHERE gateway_id=?`

// Delete soft-deletes the gateway row and, in the same transaction, deletes
// the gateway's platform gateway policy rollout entries from every policy
// (GTW-DEL-11, PLAT-DATA-35): the foreign key acts only on a hard delete, and
// a rollout entry SHALL NOT outlive its gateway. The rollout table is addressed
// with raw SQL so this plugin does not import the policies plugin.
func (d *sqlGatewayDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	err := g2.Transaction(func(tx *gorm.DB) error {
		// Soft-delete first: the row lock waits for any status write-back that
		// holds the gateway row FOR SHARE, so the entries it committed are seen
		// and deleted below, and a later write-back finds the gateway deleted.
		if err := tx.Omit(clause.Associations).Delete(&Gateway{Meta: api.Meta{ID: id}}).Error; err != nil {
			return err
		}
		// A binary that does not link the policies plugin (some test binaries)
		// has no rollout table and therefore no entries to delete.
		var hasRollout bool
		if err := tx.Raw(`SELECT to_regclass('platform_gateway_policy_gateway_status') IS NOT NULL`).Scan(&hasRollout).Error; err != nil {
			return fmt.Errorf("check policy rollout table: %w", err)
		}
		if !hasRollout {
			return nil
		}
		if err := tx.Exec(`DELETE FROM platform_gateway_policy_gateway_status WHERE gateway_id = ?`, id).Error; err != nil {
			return fmt.Errorf("delete policy rollout entries of gateway %s: %w", id, err)
		}
		return nil
	})
	if err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlGatewayDao) FindByIDs(ctx context.Context, ids []string) (GatewayList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	gateways := GatewayList{}
	if err := g2.Where("id in (?)", ids).Find(&gateways).Error; err != nil {
		return nil, err
	}
	return gateways, nil
}

func (d *sqlGatewayDao) All(ctx context.Context) (GatewayList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	gateways := GatewayList{}
	if err := g2.Find(&gateways).Error; err != nil {
		return nil, err
	}
	return gateways, nil
}

func (d *sqlGatewayDao) FindUnplaced(ctx context.Context) (GatewayList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	gateways := GatewayList{}
	if err := g2.Where("(cluster_id = '' OR cluster_id IS NULL) AND placement IS NOT NULL").Find(&gateways).Error; err != nil {
		return nil, err
	}
	return gateways, nil
}

func (d *sqlGatewayDao) AdjustActiveSandboxCount(ctx context.Context, namespace string, delta int) (int, error) {
	// A single UPDATE ... RETURNING is atomic at the row level, so concurrent
	// deltas serialize on the row lock and never lose an increment. GREATEST/
	// COALESCE floor the result at zero and treat an unset (NULL) count as zero.
	// The IS DISTINCT FROM guard skips the write (and thus the returned row) when
	// the value would not change - e.g. a decrement already at zero - so no
	// redundant event is emitted.
	const stmt = `
UPDATE gateways
SET active_sandbox_count = GREATEST(0, COALESCE(active_sandbox_count, 0) + ?)
WHERE namespace = ? AND deleted_at IS NULL
  AND active_sandbox_count IS DISTINCT FROM GREATEST(0, COALESCE(active_sandbox_count, 0) + ?)
RETURNING id, active_sandbox_count`
	return d.execSandboxCount(ctx, namespace, stmt, delta, namespace, delta)
}

func (d *sqlGatewayDao) SetActiveSandboxCount(ctx context.Context, namespace string, count int) (int, error) {
	const stmt = `
UPDATE gateways
SET active_sandbox_count = GREATEST(0, ?)
WHERE namespace = ? AND deleted_at IS NULL
  AND active_sandbox_count IS DISTINCT FROM GREATEST(0, ?)
RETURNING id, active_sandbox_count`
	return d.execSandboxCount(ctx, namespace, stmt, count, namespace, count)
}

func (d *sqlGatewayDao) SetGatewayVersion(ctx context.Context, id, version string) (string, error) {
	g2 := (*d.sessionFactory).New(ctx)

	var resulting string
	txErr := g2.Transaction(func(tx *gorm.DB) error {
		var row gatewayVersionRow
		if err := tx.Raw(`
UPDATE gateways
SET gateway_version = ?, updated_at = NOW()
WHERE id = ? AND deleted_at IS NULL
  AND gateway_version IS DISTINCT FROM ?
RETURNING id, gateway_version`, version, id, version).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID != "" {
			resulting = derefString(row.GatewayVersion)
			return emitGatewayEventTx(tx, row.ID)
		}

		var current gatewayVersionRow
		if err := tx.Raw(
			`SELECT id, gateway_version FROM gateways WHERE id = ? AND deleted_at IS NULL`,
			id,
		).Scan(&current).Error; err != nil {
			return err
		}
		if current.ID == "" {
			return gorm.ErrRecordNotFound
		}
		resulting = derefString(current.GatewayVersion)
		return nil
	})
	if txErr != nil {
		db.MarkForRollback(ctx, txErr)
		return "", txErr
	}
	return resulting, nil
}

// execSandboxCount runs a guarded sandbox-count UPDATE ... RETURNING inside a
// single transaction. When the UPDATE changes the stored value it emits the
// Gateway update Event in that same transaction (transactional outbox), so the
// count mutation and its notification commit atomically - the framework's
// EventBroker fans the event out to gRPC watchers. When no row is updated
// (either the guard excluded an unchanged value or no live gateway backs the
// namespace) it falls back to a read to report the current stored value and
// emits nothing, because nothing changed.
func (d *sqlGatewayDao) execSandboxCount(ctx context.Context, namespace, stmt string, args ...interface{}) (int, error) {
	g2 := (*d.sessionFactory).New(ctx)

	var count int
	txErr := g2.Transaction(func(tx *gorm.DB) error {
		var row sandboxCountRow
		if err := tx.Raw(stmt, args...).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID != "" {
			count = derefCount(row.ActiveSandboxCount)
			return emitGatewayEventTx(tx, row.ID)
		}

		// No row updated: either the guard excluded an unchanged value or the
		// namespace has no live gateway. Resolve the current value without
		// mutating anything, and emit no event.
		var current sandboxCountRow
		if err := tx.Raw(
			`SELECT id, active_sandbox_count FROM gateways WHERE namespace = ? AND deleted_at IS NULL`,
			namespace,
		).Scan(&current).Error; err != nil {
			return err
		}
		count = derefCount(current.ActiveSandboxCount)
		return nil
	})
	if txErr != nil {
		db.MarkForRollback(ctx, txErr)
		return 0, txErr
	}
	return count, nil
}

// emitGatewayEventTx inserts a Gateway update Event and fires its pg_notify
// within the given transaction, mirroring the framework EventDao.Create but
// bound to tx so the event and the state change that produced it commit
// atomically. The events table plus NOTIFY is the outbox the EventBroker
// consumes; Postgres buffers pg_notify until commit, so a rolled-back
// transaction emits nothing.
func emitGatewayEventTx(tx *gorm.DB, gatewayID string) error {
	event := &api.Event{
		Source:    "Gateways",
		SourceID:  gatewayID,
		EventType: api.UpdateEventType,
	}
	if err := tx.Omit(clause.Associations).Create(event).Error; err != nil {
		return err
	}
	return tx.Exec("select pg_notify('events', ?)", event.ID).Error
}

func derefCount(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (d *sqlGatewayDao) CountByPhase(ctx context.Context) (map[string]int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	type row struct {
		Phase string
		Count int64
	}
	var rows []row
	if err := g2.Model(&Gateway{}).Select("phase, count(*) as count").Group("phase").Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(rows))
	for _, r := range rows {
		counts[r.Phase] = r.Count
	}
	return counts, nil
}

// gatewayClusterJoin LEFT JOINs the managed_clusters registry so a gateway's
// cluster_id resolves to the ManagedCluster.Name. Only live managed clusters
// match (deleted_at IS NULL); unmatched rows yield a NULL name that the callers
// COALESCE to managedClusterUnknown. Model(&Gateway{}) already scopes the
// gateways side to live rows, so this stays a single per-scrape query (name
// resolution bounded by the number of managed clusters, not gateways).
const gatewayClusterJoin = "LEFT JOIN managed_clusters mc ON mc.id = gateways.cluster_id AND mc.deleted_at IS NULL"

func (d *sqlGatewayDao) CountByClusterAndPhase(ctx context.Context) ([]ClusterPhaseCount, error) {
	g2 := (*d.sessionFactory).New(ctx)
	out := make([]ClusterPhaseCount, 0)
	if err := g2.Model(&Gateway{}).
		Select("COALESCE(mc.name, '" + managedClusterUnknown + "') as cluster_name, gateways.phase as phase, count(*) as count").
		Joins(gatewayClusterJoin).
		Group("cluster_name, gateways.phase").
		Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (d *sqlGatewayDao) SumActiveSandboxCountByCluster(ctx context.Context) ([]ClusterSandboxCount, error) {
	g2 := (*d.sessionFactory).New(ctx)
	out := make([]ClusterSandboxCount, 0)
	if err := g2.Model(&Gateway{}).
		Select("COALESCE(mc.name, '" + managedClusterUnknown + "') as cluster_name, gateways.namespace as namespace, COALESCE(SUM(COALESCE(gateways.active_sandbox_count, 0)), 0) as count").
		Joins(gatewayClusterJoin).
		Group("cluster_name, gateways.namespace").
		Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}
