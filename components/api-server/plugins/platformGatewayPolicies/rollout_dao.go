package platformGatewayPolicies

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// GatewayNameScope is the set of gateways whose names the caller may read
// (SEC-RBAC-30): every gateway, or the gateways the caller holds a binding on.
type GatewayNameScope struct {
	All bool
	IDs []string
}

// visibleExpr returns a SQL boolean over the gateways alias g that is true when
// the caller may read the gateway's name, and its bound arguments.
func (s GatewayNameScope) visibleExpr() (string, []interface{}) {
	if s.All {
		return "TRUE", nil
	}
	if len(s.IDs) == 0 {
		return "FALSE", nil
	}
	return "g.id = ANY(?::text[])", []interface{}{pq.Array(s.IDs)}
}

// targetedExpr is a SQL boolean over the policies alias p and gateways alias g
// that is true when p's target selects g (PLAT-PGP-01): not excluded, and
// either all gateways or listed.
const targetedExpr = `NOT (COALESCE(p.target::jsonb->'exclude', '[]'::jsonb) @> jsonb_build_array(g.id))
	AND (COALESCE((p.target::jsonb->>'all')::boolean, false)
		OR COALESCE(p.target::jsonb->'gateway_ids', '[]'::jsonb) @> jsonb_build_array(g.id))`

// sqlBuilder accumulates SQL text and its bound arguments in order.
type sqlBuilder struct {
	b    strings.Builder
	args []interface{}
}

func (s *sqlBuilder) add(text string, args ...interface{}) {
	s.b.WriteString(text)
	s.args = append(s.args, args...)
}

// ReplaceWithRollout saves the policy and, in the same transaction, deletes
// the rollout entries of every gateway the new target no longer selects
// (PLAT-PGP-22.04).
func (d *sqlDao) ReplaceWithRollout(ctx context.Context, p *PlatformGatewayPolicy, target Target) (*PlatformGatewayPolicy, error) {
	g2 := (*d.sessionFactory).New(ctx)
	err := g2.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Save(p).Error; err != nil {
			return err
		}
		return pruneRolloutToTarget(tx, p.ID, target)
	})
	if err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return p, nil
}

func pruneRolloutToTarget(tx *gorm.DB, policyID string, target Target) error {
	exclude := target.Exclude
	if exclude == nil {
		exclude = []string{}
	}
	var res *gorm.DB
	if target.All {
		if len(exclude) == 0 {
			return nil
		}
		res = tx.Exec(`DELETE FROM platform_gateway_policy_gateway_status WHERE policy_id = ? AND gateway_id = ANY(?::text[])`,
			policyID, pq.Array(exclude))
	} else {
		ids := target.GatewayIDs
		if ids == nil {
			ids = []string{}
		}
		res = tx.Exec(`DELETE FROM platform_gateway_policy_gateway_status
			WHERE policy_id = ? AND (gateway_id <> ALL(?::text[]) OR gateway_id = ANY(?::text[]))`,
			policyID, pq.Array(ids), pq.Array(exclude))
	}
	if res.Error != nil {
		return fmt.Errorf("delete rollout entries of untargeted gateways: %w", res.Error)
	}
	return nil
}

// DeleteWithRollout deletes the policy and all of its rollout entries in one
// transaction (PLAT-PGP-22, PLAT-DATA-35).
func (d *sqlDao) DeleteWithRollout(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	err := g2.Transaction(func(tx *gorm.DB) error {
		// Soft-delete first: the row lock waits for any status write-back that
		// holds the policy row FOR SHARE, so the entries it committed are seen
		// and deleted below, and a later write-back finds the policy deleted.
		if err := tx.Omit(clause.Associations).Delete(&PlatformGatewayPolicy{Meta: api.Meta{ID: id}}).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM platform_gateway_policy_gateway_status WHERE policy_id = ?`, id).Error; err != nil {
			return fmt.Errorf("delete rollout entries of policy %s: %w", id, err)
		}
		return nil
	})
	if err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

// UpsertRollout applies written rollout entries as update-or-insert
// (PLAT-PGP-22). An entry is stored only when its gateway is live and the live
// policy targets it; other entries are skipped without failing the rest. The
// policy and gateway rows are locked for share so a concurrent target change,
// policy delete, or gateway delete (GTW-DEL-11) is applied first and its
// pruning is not undone: the locking re-checks deleted_at and the target on the
// committed row. An entry whose content is unchanged
// leaves the row, including updated_at, unchanged. removed deletes entries.
// The policy record is never written. It returns the gateway ids it skipped.
func (d *sqlDao) UpsertRollout(ctx context.Context, policyID string, entries []GatewayStatus, removed []string) ([]string, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var skipped []string
	err := g2.Transaction(func(tx *gorm.DB) error {
		for _, e := range entries {
			names := e.NonCompliantSandboxes
			if names == nil {
				names = []string{}
			}
			count := e.NonCompliantSandboxCount
			if int(count) < len(names) {
				count = int32(len(names))
			}
			if len(names) > maxNonCompliantSandboxNames {
				names = names[:maxNonCompliantSandboxNames]
			}
			res := tx.Exec(`
				INSERT INTO platform_gateway_policy_gateway_status AS t
					(policy_id, gateway_id, condition, revision, applied_revision, effective_mode, message,
					 non_compliant_sandbox_count, non_compliant_sandboxes, observed_at, updated_at)
				SELECT p.id, g.id, ?, ?, ?, ?, ?, ?, ?::text[], ?, now()
				FROM platform_gateway_policies p
				JOIN gateways g ON g.id = ? AND g.deleted_at IS NULL
				WHERE p.id = ? AND p.deleted_at IS NULL AND `+targetedExpr+`
				FOR SHARE OF p, g
				ON CONFLICT (policy_id, gateway_id) DO UPDATE SET
					condition = EXCLUDED.condition,
					revision = EXCLUDED.revision,
					applied_revision = EXCLUDED.applied_revision,
					effective_mode = EXCLUDED.effective_mode,
					message = EXCLUDED.message,
					non_compliant_sandbox_count = EXCLUDED.non_compliant_sandbox_count,
					non_compliant_sandboxes = EXCLUDED.non_compliant_sandboxes,
					observed_at = EXCLUDED.observed_at,
					updated_at = EXCLUDED.updated_at
				WHERE (t.condition, t.revision, t.applied_revision, t.effective_mode, t.message,
						t.non_compliant_sandbox_count, t.non_compliant_sandboxes)
					IS DISTINCT FROM
					(EXCLUDED.condition, EXCLUDED.revision, EXCLUDED.applied_revision, EXCLUDED.effective_mode, EXCLUDED.message,
						EXCLUDED.non_compliant_sandbox_count, EXCLUDED.non_compliant_sandboxes)`,
				e.Condition, e.Revision, e.AppliedRevision, e.EffectiveMode, e.Message,
				count, pq.Array(names), e.ObservedAt, e.GatewayID, policyID)
			if res.Error != nil {
				return fmt.Errorf("upsert rollout entry for gateway %s: %w", e.GatewayID, res.Error)
			}
			if res.RowsAffected == 0 {
				// Either unchanged, or the gateway is not live or not targeted.
				var n int64
				if err := tx.Table(rolloutTable).Where("policy_id = ? AND gateway_id = ?", policyID, e.GatewayID).Count(&n).Error; err != nil {
					return fmt.Errorf("check rollout entry for gateway %s: %w", e.GatewayID, err)
				}
				if n == 0 {
					skipped = append(skipped, e.GatewayID)
				}
			}
		}
		if len(removed) > 0 {
			if err := tx.Exec(`DELETE FROM platform_gateway_policy_gateway_status WHERE policy_id = ? AND gateway_id = ANY(?::text[])`,
				policyID, pq.Array(removed)).Error; err != nil {
				return fmt.Errorf("delete removed rollout entries: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return skipped, nil
}

// RolloutCounts returns, per policy id, the rollout counts over live gateways
// with one grouped query (PLAT-PGP-22, STD-API-03).
func (d *sqlDao) RolloutCounts(ctx context.Context, policyIDs []string) (map[string]RolloutCounts, error) {
	out := make(map[string]RolloutCounts, len(policyIDs))
	if len(policyIDs) == 0 {
		return out, nil
	}
	g2 := (*d.sessionFactory).New(ctx)
	var rows []struct {
		PolicyID  string
		Condition string
		N         int64
	}
	if err := g2.Raw(`
		SELECT s.policy_id, s.condition, count(*) AS n
		FROM platform_gateway_policy_gateway_status s
		JOIN gateways g ON g.id = s.gateway_id AND g.deleted_at IS NULL
		WHERE s.policy_id = ANY(?::text[])
		GROUP BY s.policy_id, s.condition`, pq.Array(policyIDs)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		c := out[r.PolicyID]
		switch r.Condition {
		case ConditionApplied:
			c.Applied = int32(r.N)
		case ConditionPending:
			c.Pending = int32(r.N)
		case ConditionUnsupported:
			c.Unsupported = int32(r.N)
		}
		out[r.PolicyID] = c
	}
	return out, nil
}

// GatewayRollout returns the rollout entries of one gateway keyed by policy id
// (PLAT-PGP-19).
func (d *sqlDao) GatewayRollout(ctx context.Context, gatewayID string) (map[string]GatewayStatus, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var rows []struct {
		PolicyID  string
		Condition string
		Revision  string
	}
	if err := g2.Raw(`SELECT policy_id, condition, revision FROM platform_gateway_policy_gateway_status WHERE gateway_id = ?`, gatewayID).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]GatewayStatus, len(rows))
	for _, r := range rows {
		out[r.PolicyID] = GatewayStatus{GatewayID: gatewayID, Condition: r.Condition, Revision: r.Revision}
	}
	return out, nil
}

type rolloutRow struct {
	GatewayID                string
	GatewayName              *string
	Condition                string
	Revision                 string
	AppliedRevision          string
	EffectiveMode            string
	Message                  string
	NonCompliantSandboxCount int32
	NonCompliantJSON         string
	WouldRejectN             int64
	ObservedAt               *time.Time
	UpdatedAt                *time.Time
}

// rolloutSearchClause renders validated search terms over the gateways
// sub-collection. A term on gateway_name matches only rows whose name the
// caller may read (STD-API-02).
func rolloutSearchClause(sb *sqlBuilder, node *searchNode, scope GatewayNameScope) error {
	if node == nil {
		return nil
	}
	sb.add(" AND (")
	if err := renderRolloutSearch(sb, node, scope); err != nil {
		return err
	}
	sb.add(")")
	return nil
}

func renderRolloutSearch(sb *sqlBuilder, node *searchNode, scope GatewayNameScope) error {
	if node.Term != nil {
		return renderRolloutTerm(sb, *node.Term, scope)
	}
	switch node.Op {
	case "group":
		if len(node.Children) != 1 {
			return fmt.Errorf("malformed search group")
		}
		sb.add("(")
		if err := renderRolloutSearch(sb, node.Children[0], scope); err != nil {
			return err
		}
		sb.add(")")
		return nil
	case "and", "or":
		for i, c := range node.Children {
			if i > 0 {
				sb.add(" " + strings.ToUpper(node.Op) + " ")
			}
			sb.add("(")
			if err := renderRolloutSearch(sb, c, scope); err != nil {
				return err
			}
			sb.add(")")
		}
		return nil
	default:
		return fmt.Errorf("unsupported search operator %q", node.Op)
	}
}

func renderRolloutTerm(sb *sqlBuilder, t searchTerm, scope GatewayNameScope) error {
	{
		col := ""
		switch t.Field {
		case "gateway_id":
			col = "s.gateway_id"
		case "condition":
			col = "s.condition"
		case "gateway_name":
			col = "g.name"
		default:
			return fmt.Errorf("search field %q is not searchable", t.Field)
		}
		sb.add("(")
		if t.Field == "gateway_name" {
			vis, args := scope.visibleExpr()
			sb.add(vis+" AND ", args...)
		}
		switch t.Op {
		case "=":
			sb.add(col+" = ?", t.Values[0])
		case "!=":
			sb.add(col+" <> ?", t.Values[0])
		case "like":
			sb.add(col+" LIKE ?", t.Values[0])
		case "ilike":
			sb.add(col+" ILIKE ?", t.Values[0])
		case "in":
			sb.add(col+" = ANY(?::text[])", pq.Array(t.Values))
		case "not in":
			sb.add(col+" <> ALL(?::text[])", pq.Array(t.Values))
		default:
			return fmt.Errorf("unsupported search operator %q", t.Op)
		}
		sb.add(")")
	}
	return nil
}

// ListRollout returns one page of a policy's rollout entries over live
// gateways and the number of matching entries (PLAT-PGP-23). The gateway name
// is joined in the same query and returned only when scope allows; a sort on
// the name places omitted names after the others, ordered by gateway id.
func (d *sqlDao) ListRollout(ctx context.Context, policyID, policyName string, since time.Time, q subCollectionQuery, scope GatewayNameScope) ([]GatewayStatus, int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	vis, visArgs := scope.visibleExpr()

	var where sqlBuilder
	where.add(` FROM platform_gateway_policy_gateway_status s
		JOIN gateways g ON g.id = s.gateway_id AND g.deleted_at IS NULL`)
	var filter sqlBuilder
	filter.add(" WHERE s.policy_id = ?", policyID)
	if err := rolloutSearchClause(&filter, q.Search, scope); err != nil {
		return nil, 0, err
	}

	var total int64
	countSQL := "SELECT count(*)" + where.b.String() + filter.b.String()
	if err := g2.Raw(countSQL, append(append([]interface{}{}, where.args...), filter.args...)...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}

	var sb sqlBuilder
	sb.add(`SELECT s.gateway_id, CASE WHEN `+vis+` THEN g.name END AS gateway_name,
		s.condition, s.revision, s.applied_revision, s.effective_mode, s.message,
		s.non_compliant_sandbox_count, array_to_json(s.non_compliant_sandboxes)::text AS non_compliant_json,
		COALESCE(wr.n, 0) AS would_reject_n, s.observed_at, s.updated_at`, visArgs...)
	sb.add(where.b.String(), where.args...)
	sb.add(` LEFT JOIN (
			SELECT f.gateway_id, count(*) AS n FROM policy_audit_findings f
			WHERE f.policy_names @> ?::text[] AND f.outcome = ? AND f.occurred_at >= ?
			GROUP BY f.gateway_id
		) wr ON wr.gateway_id = s.gateway_id`, pq.Array([]string{policyName}), OutcomeWouldReject, since)
	sb.add(filter.b.String(), filter.args...)
	sb.add(" ORDER BY ")
	for _, t := range q.OrderBy {
		dir := " ASC"
		if t.Desc {
			dir = " DESC"
		}
		switch t.Field {
		case "gateway_name":
			sb.add("(CASE WHEN "+vis+" THEN 0 ELSE 1 END) ASC, ", visArgs...)
			sb.add("(CASE WHEN "+vis+" THEN g.name END)"+dir+", ", visArgs...)
		case "gateway_id":
			sb.add("s.gateway_id" + dir + ", ")
		case "condition":
			sb.add("s.condition" + dir + ", ")
		case "would_reject_24h":
			sb.add("COALESCE(wr.n, 0)" + dir + ", ")
		case "updated_at":
			sb.add("s.updated_at" + dir + ", ")
		default:
			return nil, 0, fmt.Errorf("orderBy field %q is not sortable", t.Field)
		}
	}
	sb.add("s.gateway_id ASC LIMIT ? OFFSET ?", q.Size, q.Offset())

	var rows []rolloutRow
	if err := g2.Raw(sb.b.String(), sb.args...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]GatewayStatus, 0, len(rows))
	for _, r := range rows {
		item := GatewayStatus{
			GatewayID:                r.GatewayID,
			GatewayName:              r.GatewayName,
			Condition:                r.Condition,
			Revision:                 r.Revision,
			AppliedRevision:          r.AppliedRevision,
			EffectiveMode:            r.EffectiveMode,
			Message:                  r.Message,
			NonCompliantSandboxCount: r.NonCompliantSandboxCount,
			WouldReject24h:           int32(r.WouldRejectN),
			ObservedAt:               r.ObservedAt,
			UpdatedAt:                r.UpdatedAt,
		}
		if r.NonCompliantJSON != "" {
			if err := json.Unmarshal([]byte(r.NonCompliantJSON), &item.NonCompliantSandboxes); err != nil {
				return nil, 0, fmt.Errorf("decode non-compliant sandboxes of gateway %s: %w", r.GatewayID, err)
			}
		}
		out = append(out, item)
	}
	return out, total, nil
}

// ImpactScope is the set of policies an enforcement impact summary covers
// (PLAT-PGP-24): every policy id in scope, and the names of those whose
// effective mode is audit.
type ImpactScope struct {
	PolicyIDs   []string
	AuditNames  []string
	Since       time.Time
	GatewayName GatewayNameScope
}

// ImpactGateway is one entry of top_gateways.
type ImpactGateway struct {
	GatewayID      string
	GatewayName    *string
	WouldReject24h int32
	Condition      string
	Message        string
}

// EnforcementImpact is the server-computed summary of PLAT-PGP-24.
type EnforcementImpact struct {
	Gateways            int32
	AffectedGateways    int32
	PendingGateways     int32
	UnsupportedGateways int32
	WouldReject24h      int32
	WouldAddDefaults24h int32
	TopGateways         []ImpactGateway
}

// maxImpactTopGateways bounds top_gateways (PLAT-PGP-24).
const maxImpactTopGateways = 10

// EnforcementImpact computes the impact summary over live gateways with three
// aggregate queries (PLAT-PGP-24, STD-API-03).
func (d *sqlDao) EnforcementImpact(ctx context.Context, s ImpactScope) (EnforcementImpact, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var out EnforcementImpact
	ids := s.PolicyIDs
	if ids == nil {
		ids = []string{}
	}
	names := s.AuditNames
	if names == nil {
		names = []string{}
	}

	var rollout struct {
		Gateways    int64
		Pending     int64
		Unsupported int64
	}
	if err := g2.Raw(`
		SELECT count(DISTINCT s.gateway_id) AS gateways,
			count(DISTINCT s.gateway_id) FILTER (WHERE s.condition = 'Pending') AS pending,
			count(DISTINCT s.gateway_id) FILTER (WHERE s.condition = 'Unsupported') AS unsupported
		FROM platform_gateway_policy_gateway_status s
		JOIN gateways g ON g.id = s.gateway_id AND g.deleted_at IS NULL
		WHERE s.policy_id = ANY(?::text[])`, pq.Array(ids)).Scan(&rollout).Error; err != nil {
		return out, fmt.Errorf("count rollout impact: %w", err)
	}
	out.Gateways = int32(rollout.Gateways)
	out.PendingGateways = int32(rollout.Pending)
	out.UnsupportedGateways = int32(rollout.Unsupported)

	var findings struct {
		WouldReject      int64
		WouldAddDefaults int64
		Affected         int64
	}
	if err := g2.Raw(`
		SELECT count(*) FILTER (WHERE f.outcome = ?) AS would_reject,
			count(*) FILTER (WHERE f.outcome = ?) AS would_add_defaults,
			count(DISTINCT f.gateway_id) FILTER (WHERE f.outcome = ?) AS affected
		FROM policy_audit_findings f
		JOIN gateways g ON g.id = f.gateway_id AND g.deleted_at IS NULL
		WHERE f.policy_names && ?::text[] AND f.occurred_at >= ?`,
		OutcomeWouldReject, OutcomeWouldAddDefaults, OutcomeWouldReject, pq.Array(names), s.Since).Scan(&findings).Error; err != nil {
		return out, fmt.Errorf("count finding impact: %w", err)
	}
	out.WouldReject24h = int32(findings.WouldReject)
	out.WouldAddDefaults24h = int32(findings.WouldAddDefaults)
	out.AffectedGateways = int32(findings.Affected)

	vis, visArgs := s.GatewayName.visibleExpr()
	var sb sqlBuilder
	sb.add(`
		WITH wr AS (
			SELECT f.gateway_id, count(*) AS n FROM policy_audit_findings f
			WHERE f.policy_names && ?::text[] AND f.outcome = ? AND f.occurred_at >= ?
			GROUP BY f.gateway_id
		), st AS (
			SELECT s.gateway_id,
				max(CASE s.condition WHEN 'Unsupported' THEN 3 WHEN 'Pending' THEN 2 WHEN 'Applied' THEN 1 ELSE 0 END) AS sev,
				max(CASE WHEN s.condition = 'Unsupported' THEN s.message END) AS unsupported_message
			FROM platform_gateway_policy_gateway_status s
			WHERE s.policy_id = ANY(?::text[])
			GROUP BY s.gateway_id
		), ids AS (
			SELECT gateway_id FROM wr
			UNION
			SELECT gateway_id FROM st WHERE sev >= 2
		)`, pq.Array(names), OutcomeWouldReject, s.Since, pq.Array(ids))
	sb.add(`
		SELECT g.id AS gateway_id, CASE WHEN `+vis+` THEN g.name END AS gateway_name,
			COALESCE(wr.n, 0) AS would_reject_n, COALESCE(st.sev, 0) AS sev,
			COALESCE(st.unsupported_message, '') AS unsupported_message
		FROM ids
		JOIN gateways g ON g.id = ids.gateway_id AND g.deleted_at IS NULL
		LEFT JOIN wr ON wr.gateway_id = g.id
		LEFT JOIN st ON st.gateway_id = g.id
		ORDER BY COALESCE(wr.n, 0) DESC, g.id ASC
		LIMIT ?`, append(visArgs, maxImpactTopGateways)...)
	var rows []struct {
		GatewayID          string
		GatewayName        *string
		WouldRejectN       int64
		Sev                int
		UnsupportedMessage string
	}
	if err := g2.Raw(sb.b.String(), sb.args...).Scan(&rows).Error; err != nil {
		return out, fmt.Errorf("list top impacted gateways: %w", err)
	}
	out.TopGateways = make([]ImpactGateway, 0, len(rows))
	for _, r := range rows {
		item := ImpactGateway{GatewayID: r.GatewayID, GatewayName: r.GatewayName, WouldReject24h: int32(r.WouldRejectN)}
		switch r.Sev {
		case 3:
			item.Condition = ConditionUnsupported
			item.Message = r.UnsupportedMessage
		case 2:
			item.Condition = ConditionPending
		case 1:
			item.Condition = ConditionApplied
		}
		out.TopGateways = append(out.TopGateways, item)
	}
	return out, nil
}

// GatewayNames returns the names of the given live gateways that scope allows
// the caller to read, keyed by id (SEC-RBAC-30).
func (d *sqlDao) GatewayNames(ctx context.Context, ids []string, scope GatewayNameScope) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	vis, visArgs := scope.visibleExpr()
	g2 := (*d.sessionFactory).New(ctx)
	var rows []struct {
		ID   string
		Name string
	}
	args := append([]interface{}{pq.Array(ids)}, visArgs...)
	if err := g2.Raw(`SELECT g.id, g.name FROM gateways g WHERE g.id = ANY(?::text[]) AND g.deleted_at IS NULL AND `+vis, args...).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}
