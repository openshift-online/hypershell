package forgeid

import (
	"context"
	"database/sql/driver"
	"fmt"
	"log/slog"

	"github.com/openshift-online/hypershell/components/api-server/pkg/cisubject"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// backfillTables are the stored matcher tables and the live-row filter of
// each. A federated credential has no soft delete.
var backfillTables = []struct {
	kind, table, live string
}{
	{"CITrust", "ci_trusts", "m.deleted_at IS NULL"},
	{"FederatedCredential", "platform_service_account_federated_credentials", "TRUE"},
}

// SQLBackfillStore is the BackfillStore of the API server database.
type SQLBackfillStore struct {
	sessionFactory *db.SessionFactory
}

var _ BackfillStore = (*SQLBackfillStore)(nil)

// NewSQLBackfillStore returns the store. sessionFactory is a pointer so the
// store can be built before the database is initialized.
func NewSQLBackfillStore(sessionFactory *db.SessionFactory) *SQLBackfillStore {
	return &SQLBackfillStore{sessionFactory: sessionFactory}
}

// backfillLockKey is the PostgreSQL advisory lock key of the backfill run.
const backfillLockKey int64 = 0x48535f464f524745 // "HS_FORGE"

var _ BackfillLocker = (*SQLBackfillStore)(nil)

// TryLock takes the session advisory lock of the backfill on one pinned
// connection without waiting, so only one API server replica runs the
// backfill at a time.
func (s *SQLBackfillStore) TryLock(ctx context.Context) (func(), bool, error) {
	sqlDB, err := (*s.sessionFactory).New(ctx).DB()
	if err != nil {
		return nil, false, fmt.Errorf("opening the database handle: %w", err)
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("opening a database connection: %w", err)
	}
	var locked bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", backfillLockKey).Scan(&locked); err != nil {
		_ = conn.Close()
		return nil, false, fmt.Errorf("taking the backfill advisory lock: %w", err)
	}
	if !locked {
		if err := conn.Close(); err != nil {
			return nil, false, fmt.Errorf("closing the database connection: %w", err)
		}
		return nil, false, nil
	}
	unlock := func() {
		if _, err := conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", backfillLockKey); err != nil {
			slog.WarnContext(ctx, "forge identity backfill: releasing the advisory lock failed; the connection is discarded", "error", err)
			// A pooled connection must not keep the lock: discarding the
			// connection ends its session and releases the lock.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
		if err := conn.Close(); err != nil {
			slog.WarnContext(ctx, "forge identity backfill: closing the lock connection failed", "error", err)
		}
	}
	return unlock, true, nil
}

// Ready reports whether the database session factory is initialized.
func (s *SQLBackfillStore) Ready() bool {
	return s.sessionFactory != nil && *s.sessionFactory != nil
}

type backfillScan struct {
	ID                  string  `gorm:"column:id"`
	CIProviderID        string  `gorm:"column:ci_provider_id"`
	Forge               string  `gorm:"column:forge"`
	Issuer              string  `gorm:"column:issuer"`
	SubjectRepository   *string `gorm:"column:subject_repository"`
	SubjectProjectPath  *string `gorm:"column:subject_project_path"`
	SubjectRef          *string `gorm:"column:subject_ref"`
	SubjectEnvironment  *string `gorm:"column:subject_environment"`
	SubjectWorkflowRef  *string `gorm:"column:subject_workflow_ref"`
	SubjectRefProtected *bool   `gorm:"column:subject_ref_protected"`
}

// MissingIDs returns the live github and gitlab matchers whose subject_ids is
// NULL or empty.
func (s *SQLBackfillStore) MissingIDs(ctx context.Context) ([]BackfillRow, error) {
	var rows []BackfillRow
	for _, t := range backfillTables {
		var scanned []backfillScan
		err := (*s.sessionFactory).New(ctx).Raw(`
			SELECT m.id, m.ci_provider_id, p.forge, p.issuer,
			       m.subject_repository, m.subject_project_path, m.subject_ref,
			       m.subject_environment, m.subject_workflow_ref, m.subject_ref_protected
			FROM ` + t.table + ` m
			JOIN ci_providers p ON p.id = m.ci_provider_id AND p.deleted_at IS NULL
			WHERE ` + t.live + `
			  AND (m.subject_ids IS NULL OR m.subject_ids = '{}'::jsonb)
			  AND lower(p.forge) IN ('github', 'gitlab')
			ORDER BY m.id`).Scan(&scanned).Error
		if err != nil {
			return nil, fmt.Errorf("listing %s without subject_ids: %w", t.table, err)
		}
		for _, r := range scanned {
			rows = append(rows, BackfillRow{
				Kind: t.kind, ID: r.ID, CIProviderID: r.CIProviderID, Forge: r.Forge, Issuer: r.Issuer,
				Subject: cisubject.Subject{
					Repository: r.SubjectRepository, ProjectPath: r.SubjectProjectPath, Ref: r.SubjectRef,
					Environment: r.SubjectEnvironment, WorkflowRef: r.SubjectWorkflowRef, RefProtected: r.SubjectRefProtected,
				},
			})
		}
	}
	return rows, nil
}

// RecordIDs writes ids when the row still has no IDs and the provider and the
// name keys that the IDs were resolved for.
func (s *SQLBackfillStore) RecordIDs(ctx context.Context, row BackfillRow, ids cisubject.IDs) error {
	table := ""
	for _, t := range backfillTables {
		if t.kind == row.Kind {
			table = t.table
		}
	}
	if table == "" {
		return fmt.Errorf("unknown matcher kind %q", row.Kind)
	}
	value, err := ids.Value()
	if err != nil {
		return err
	}
	return (*s.sessionFactory).New(ctx).Exec(`
		UPDATE `+table+` SET subject_ids = ?::jsonb
		WHERE id = ? AND ci_provider_id = ?
		  AND (subject_ids IS NULL OR subject_ids = '{}'::jsonb)
		  AND subject_repository IS NOT DISTINCT FROM ?
		  AND subject_project_path IS NOT DISTINCT FROM ?`,
		value, row.ID, row.CIProviderID, row.Subject.Repository, row.Subject.ProjectPath).Error
}
