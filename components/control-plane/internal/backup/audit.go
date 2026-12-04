package backup

import (
	"context"
	"log/slog"
	"strings"
)

// AuditFields are the attributes of one audit event (GTW-BKP-16). They never
// carry secret material: Outcome is the record's human-readable message.
type AuditFields struct {
	ID        string
	GatewayID string
	ClusterID string
	CreatedBy string
	Outcome   string
}

// AuditBackup emits gateway_backup.<phase>.
func AuditBackup(ctx context.Context, phase string, f AuditFields) {
	audit(ctx, "gateway_backup."+strings.ToLower(phase), "backup_id", f, nil)
}

// AuditRestore emits gateway_restore.<phase>.
func AuditRestore(ctx context.Context, phase string, f AuditFields) {
	audit(ctx, "gateway_restore."+strings.ToLower(phase), "restore_id", f, nil)
}

// AuditAgent emits gateway_backup_agent.<mode> with the agent's entry count.
func AuditAgent(ctx context.Context, mode string, f AuditFields, entryCount int64) {
	audit(ctx, "gateway_backup_agent."+strings.ToLower(mode), "record_id", f, []any{"entry_count", entryCount})
}

func audit(ctx context.Context, event, idKey string, f AuditFields, extra []any) {
	attrs := []any{
		"event", event,
		idKey, f.ID,
		"gateway_id", f.GatewayID,
		"cluster_id", f.ClusterID,
		"created_by", f.CreatedBy,
		"outcome", f.Outcome,
	}
	attrs = append(attrs, extra...)
	slog.InfoContext(ctx, event, attrs...)
}
