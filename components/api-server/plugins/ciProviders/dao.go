package ciProviders

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type CIProviderDao interface {
	Get(ctx context.Context, id string) (*CIProvider, error)
	Create(ctx context.Context, ciProvider *CIProvider) (*CIProvider, error)
	Replace(ctx context.Context, ciProvider *CIProvider) (*CIProvider, error)
	// UpdateLocked reads the row FOR UPDATE in a transaction, passes it to
	// apply, and writes only the columns that apply returns. It returns the
	// row as written and whether a column was written. An error from apply is
	// returned unchanged and nothing is written.
	UpdateLocked(ctx context.Context, id string, apply func(current *CIProvider) (map[string]interface{}, error)) (*CIProvider, bool, error)
	Delete(ctx context.Context, id string) error
	FindByIDs(ctx context.Context, ids []string) (CIProviderList, error)
	All(ctx context.Context) (CIProviderList, error)
	FindByIssuer(ctx context.Context, issuer string) (*CIProvider, error)
	ReferencingCITrusts(ctx context.Context, ciProviderID string) (CITrustReferences, error)
	// ReferencingServiceAccountIDs returns the IDs of the live platform
	// service accounts that have a federated credential referencing the
	// provider (PLAT-CITR-05, PLAT-PSA-24).
	ReferencingServiceAccountIDs(ctx context.Context, ciProviderID string) ([]string, error)
}

var _ CIProviderDao = &sqlCIProviderDao{}

type sqlCIProviderDao struct {
	sessionFactory *db.SessionFactory
}

func NewCIProviderDao(sessionFactory *db.SessionFactory) CIProviderDao {
	return &sqlCIProviderDao{sessionFactory: sessionFactory}
}

func (d *sqlCIProviderDao) Get(ctx context.Context, id string) (*CIProvider, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item CIProvider
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlCIProviderDao) Create(ctx context.Context, ciProvider *CIProvider) (*CIProvider, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(ciProvider).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return ciProvider, nil
}

// statusFields are the CIProvider fields that only the control plane writes,
// through UpdateLocked. Replace never writes them, so a spec write (REST
// PATCH) cannot restore a stale status that it read before a concurrent
// status write.
var statusFields = []string{"StatusIdpAlias", "Conditions"}

func (d *sqlCIProviderDao) Replace(ctx context.Context, ciProvider *CIProvider) (*CIProvider, error) {
	g2 := (*d.sessionFactory).New(ctx)
	omit := append([]string{clause.Associations}, statusFields...)
	if err := g2.Omit(omit...).Save(ciProvider).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return ciProvider, nil
}

// UpdateLocked is the read-merge-write of the control-plane status write. The
// row lock serializes it with every other UpdateLocked of the same row, so two
// status writers cannot lose each other's condition, and the column-scoped
// UPDATE leaves every column that apply does not name (for example a
// concurrently patched idp_alias) as stored.
func (d *sqlCIProviderDao) UpdateLocked(ctx context.Context, id string, apply func(current *CIProvider) (map[string]interface{}, error)) (*CIProvider, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item CIProvider
	changed := false
	var applyErr error
	err := g2.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&item, "id = ?", id).Error; err != nil {
			return err
		}
		columns, err := apply(&item)
		if err != nil {
			applyErr = err
			return err
		}
		if len(columns) == 0 {
			return nil
		}
		// UpdateColumns runs no hooks and does not track updated_at, so the
		// timestamp is written explicitly.
		now := time.Now()
		columns["updated_at"] = now
		if err := tx.Model(&CIProvider{}).Where("id = ?", id).UpdateColumns(columns).Error; err != nil {
			return err
		}
		item.UpdatedAt = now
		changed = true
		return nil
	})
	if err != nil {
		// A refused write or a missing row is not a database failure, so it
		// does not roll back an enclosing request transaction.
		if applyErr == nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			db.MarkForRollback(ctx, err)
		}
		return nil, false, err
	}
	return &item, changed, nil
}

func (d *sqlCIProviderDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&CIProvider{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlCIProviderDao) FindByIDs(ctx context.Context, ids []string) (CIProviderList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := CIProviderList{}
	if err := g2.Where("id in (?)", ids).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlCIProviderDao) All(ctx context.Context) (CIProviderList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := CIProviderList{}
	if err := g2.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlCIProviderDao) FindByIssuer(ctx context.Context, issuer string) (*CIProvider, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item CIProvider
	if err := g2.Where("issuer = ? AND deleted_at IS NULL", issuer).Take(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// CITrustReferences are the CITrusts that block the delete of a CIProvider
// (PLAT-CITR-05): live trusts, and deleted trusts whose revocation is pending
// (PLAT-CITR-29). Each list is ordered by id.
type CITrustReferences struct {
	Live              []string
	PendingRevocation []string
}

// Empty reports whether no CITrust blocks the delete.
func (r CITrustReferences) Empty() bool {
	return len(r.Live) == 0 && len(r.PendingRevocation) == 0
}

func (d *sqlCIProviderDao) ReferencingCITrusts(ctx context.Context, ciProviderID string) (CITrustReferences, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var rows []struct {
		ID      string
		Deleted bool
	}
	if err := g2.Table("ci_trusts").
		Select("id, deleted_at IS NOT NULL AS deleted").
		// A revocation-pending tombstone blocks the delete as a live trust
		// does: its revocation reads the provider's IdP (PLAT-CITR-05,
		// PLAT-CITR-29).
		Where("ci_provider_id = ? AND (deleted_at IS NULL OR revocation_state = 'pending')", ciProviderID).
		Order("id").
		Scan(&rows).Error; err != nil {
		return CITrustReferences{}, err
	}
	var refs CITrustReferences
	for _, row := range rows {
		if row.Deleted {
			refs.PendingRevocation = append(refs.PendingRevocation, row.ID)
		} else {
			refs.Live = append(refs.Live, row.ID)
		}
	}
	return refs, nil
}

// ReferencingServiceAccountIDs reads the federated credential table of the
// platformServiceAccounts plugin by name, so this plugin does not import it.
// Every server registers that plugin, so the table always exists.
func (d *sqlCIProviderDao) ReferencingServiceAccountIDs(ctx context.Context, ciProviderID string) ([]string, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var ids []string
	if err := g2.Table("platform_service_account_federated_credentials AS fc").
		Joins("JOIN platform_service_accounts psa ON psa.id = fc.service_account_id AND psa.deleted_at IS NULL").
		Where("fc.ci_provider_id = ?", ciProviderID).
		Distinct("psa.id").
		Order("psa.id").
		Pluck("psa.id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}
