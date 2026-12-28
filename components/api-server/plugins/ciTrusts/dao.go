package ciTrusts

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type CITrustDao interface {
	Get(ctx context.Context, id string) (*CITrust, error)
	Create(ctx context.Context, ciTrust *CITrust) (*CITrust, error)
	Replace(ctx context.Context, ciTrust *CITrust) (*CITrust, error)
	Delete(ctx context.Context, id string) error
	FindByIDs(ctx context.Context, ids []string) (CITrustList, error)
	All(ctx context.Context) (CITrustList, error)
	// CIProviderForge returns the forge of the referenced live CIProvider
	// (found=false when none has that id). Subject validation is discriminated by
	// it (PLAT-DATA-25).
	CIProviderForge(ctx context.Context, ciProviderID string) (forge string, found bool, err error)
	GatewayExists(ctx context.Context, gatewayID string) (bool, error)
	// GatewayRepositoryID returns the repository_id ownership mark of the referenced
	// gateway (found=false when no live gateway has that id). It backs the imported
	// CITrust tenancy gate (SEC-RBAC-26): an import may author a CITrust only on a
	// gateway owned by the same reconciled Repository.
	GatewayRepositoryID(ctx context.Context, gatewayID string) (repositoryID *string, found bool, err error)
	// VerifiedRepositoryID returns the id of the live Verified Repository of
	// provider whose repository path equals path, compared ASCII
	// case-insensitively (PLAT-DATA-42, "Repository lookup"). It returns ""
	// when there is none.
	VerifiedRepositoryID(ctx context.Context, provider, path string) (string, error)
	// SetRegisteredRepository stores the result of the repository lookup.
	SetRegisteredRepository(ctx context.Context, id, repositoryID string) error
	// RepositoryStates returns the verification state of each live Repository
	// among ids. A deleted or unknown id is absent from the map.
	RepositoryStates(ctx context.Context, ids []string) (map[string]string, error)
	// ProviderOptions returns at most limit live CIProviders ordered by name
	// ascending, with only the fields of the CI trust options, and the number
	// of live CIProviders (PLAT-CITR-27).
	ProviderOptions(ctx context.Context, limit int) ([]ProviderOption, int64, error)
	RevocationDao
}

// ProviderOption is the part of a CIProvider that the CI trust options show
// (PLAT-CITR-27): never the issuer, JWKS URL, audience, or alias settings.
type ProviderOption struct {
	ID    string
	Name  string
	Forge string
	Ready bool
}

var _ CITrustDao = &sqlCITrustDao{}

type sqlCITrustDao struct {
	sessionFactory *db.SessionFactory
}

func NewCITrustDao(sessionFactory *db.SessionFactory) CITrustDao {
	return &sqlCITrustDao{sessionFactory: sessionFactory}
}

func (d *sqlCITrustDao) Get(ctx context.Context, id string) (*CITrust, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item CITrust
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlCITrustDao) Create(ctx context.Context, ciTrust *CITrust) (*CITrust, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(ciTrust).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return ciTrust, nil
}

func (d *sqlCITrustDao) Replace(ctx context.Context, ciTrust *CITrust) (*CITrust, error) {
	g2 := (*d.sessionFactory).New(ctx)
	// registered_repository_id is written only by SetRegisteredRepository and
	// the link on verification (PLAT-DATA-42), so an update that loaded the row
	// before a concurrent link does not clear the link.
	if err := g2.Omit(clause.Associations, "registered_repository_id").Save(ciTrust).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return ciTrust, nil
}

func (d *sqlCITrustDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&CITrust{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlCITrustDao) FindByIDs(ctx context.Context, ids []string) (CITrustList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := CITrustList{}
	if err := g2.Where("id in (?)", ids).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlCITrustDao) All(ctx context.Context) (CITrustList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := CITrustList{}
	if err := g2.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlCITrustDao) CIProviderForge(ctx context.Context, ciProviderID string) (string, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var forges []string
	if err := g2.Table("ci_providers").
		Where("id = ? AND deleted_at IS NULL", ciProviderID).
		Limit(1).
		Pluck("forge", &forges).Error; err != nil {
		return "", false, err
	}
	if len(forges) == 0 {
		return "", false, nil
	}
	return forges[0], true, nil
}

func (d *sqlCITrustDao) GatewayExists(ctx context.Context, gatewayID string) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	if err := g2.Table("gateways").
		Where("id = ? AND deleted_at IS NULL", gatewayID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (d *sqlCITrustDao) GatewayRepositoryID(ctx context.Context, gatewayID string) (*string, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var row struct {
		RepositoryID *string `gorm:"column:repository_id"`
	}
	// Take returns ErrRecordNotFound when no live gateway has that id; the caller
	// treats a missing gateway as "not owned" and refuses the import write.
	if err := g2.Table("gateways").
		Select("repository_id").
		Where("id = ? AND deleted_at IS NULL", gatewayID).
		Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return row.RepositoryID, true, nil
}

// VerifiedRepositoryID first takes the repository url lock in the caller's
// transaction, the lock that a move to Verified takes before it links the
// unlinked trusts of its repository (PLAT-DATA-42). Thus a trust written at
// the same time as a verification is either found by that link or finds the
// Verified registration here; it never stays unlinked.
func (d *sqlCITrustDao) VerifiedRepositoryID(ctx context.Context, provider, path string) (string, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Exec("SELECT pg_advisory_xact_lock(?)", repoverify.URLLockKey).Error; err != nil {
		return "", fmt.Errorf("take the repository url lock: %w", err)
	}
	var rows []struct {
		ID  string
		URL string `gorm:"column:url"`
	}
	if err := g2.Table("repositories").
		Select("id, url").
		Where("deleted_at IS NULL AND verification_state = ? AND lower(provider) = lower(?)", repoverify.StateVerified, provider).
		Order("id").
		Scan(&rows).Error; err != nil {
		return "", err
	}
	want := repoverify.LowerASCII(path)
	for _, row := range rows {
		if want != "" && repoverify.LowerASCII(repoverify.RepositoryPath(row.URL)) == want {
			return row.ID, nil
		}
	}
	return "", nil
}

func (d *sqlCITrustDao) RepositoryStates(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	g2 := (*d.sessionFactory).New(ctx)
	var rows []struct {
		ID                string
		VerificationState string
	}
	if err := g2.Table("repositories").
		Select("id, verification_state").
		Where("deleted_at IS NULL AND id IN ?", ids).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.VerificationState
	}
	return out, nil
}

func (d *sqlCITrustDao) SetRegisteredRepository(ctx context.Context, id, repositoryID string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Table("ci_trusts").Where("id = ?", id).
		Update("registered_repository_id", repositoryID).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlCITrustDao) ProviderOptions(ctx context.Context, limit int) ([]ProviderOption, int64, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var total int64
	if err := g2.Table("ci_providers").Where("deleted_at IS NULL").Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("counting CI providers: %w", err)
	}
	var rows []struct {
		ID             string
		Name           string
		Forge          string
		StatusIdpAlias *string
	}
	if err := (*d.sessionFactory).New(ctx).Table("ci_providers").
		Select("id, name, forge, status_idp_alias").
		Where("deleted_at IS NULL").
		Order("name ASC, id ASC").
		Limit(limit).
		Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("listing CI providers: %w", err)
	}
	out := make([]ProviderOption, 0, len(rows))
	for _, r := range rows {
		out = append(out, ProviderOption{
			ID: r.ID, Name: r.Name, Forge: r.Forge,
			Ready: r.StatusIdpAlias != nil && *r.StatusIdpAlias != "",
		})
	}
	return out, total, nil
}

// RevocationSource is what a delete reads to record the revocation context of
// a CITrust tombstone (PLAT-CITR-29). The Gateway is read unscoped, because the
// cascade of a Gateway delete deletes its CITrusts after the Gateway row.
type RevocationSource struct {
	GatewayFound bool
	ClusterID    string
	Oidc         *string
	ForgeFound   bool
	Forge        string
	IdpAlias     string
}

// PendingRevocationCount is the number of revocation-pending tombstones of one
// revocation cluster (PLAT-CITR-29, "Signal").
type PendingRevocationCount struct {
	ClusterID string
	Count     int64
}

// RevocationDao is the tombstone part of the CITrust DAO (PLAT-CITR-29). It is
// a separate interface so test fakes of CITrustDao that do not exercise the
// delete path stay small.
type RevocationDao interface {
	// GetUnscoped returns the row even when it is a tombstone.
	GetUnscoped(ctx context.Context, id string) (*CITrust, error)
	// RevocationSource reads the referenced Gateway (unscoped) and CIProvider
	// (unscoped).
	RevocationSource(ctx context.Context, gatewayID, ciProviderID string) (RevocationSource, error)
	// MarkRevocation records the revocation context on the tombstone of id.
	MarkRevocation(ctx context.Context, id string, rc RevocationContext) error
	// FinalizeRevocation marks the pending tombstone of id finalized and
	// reports whether a row changed.
	FinalizeRevocation(ctx context.Context, id string) (bool, error)
	// ListPendingRevocations returns the revocation-pending tombstones of
	// clusterID, ordered by id, and their total.
	ListPendingRevocations(ctx context.Context, clusterID string, offset, limit int) (CITrustList, int64, error)
	// CountPendingRevocations returns the number of pending tombstones by
	// revocation cluster.
	CountPendingRevocations(ctx context.Context) ([]PendingRevocationCount, error)
	// GatewayTrustIDs returns the ids of the live CITrusts on gatewayID.
	GatewayTrustIDs(ctx context.Context, gatewayID string) ([]string, error)
	// TombstoneTrustsOfDeletedGateways runs TombstoneTrustsOfDeletedGatewaysSQL
	// and returns the number of CITrusts it tombstoned.
	TombstoneTrustsOfDeletedGateways(ctx context.Context) (int64, error)
}

var _ RevocationDao = &sqlCITrustDao{}

func (d *sqlCITrustDao) GetUnscoped(ctx context.Context, id string) (*CITrust, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item CITrust
	if err := g2.Unscoped().Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlCITrustDao) RevocationSource(ctx context.Context, gatewayID, ciProviderID string) (RevocationSource, error) {
	var out RevocationSource
	var gws []struct {
		ClusterID string  `gorm:"column:cluster_id"`
		Oidc      *string `gorm:"column:oidc"`
	}
	if err := (*d.sessionFactory).New(ctx).Table("gateways").
		Select("cluster_id, oidc::text AS oidc").
		Where("id = ?", gatewayID).
		Limit(1).
		Scan(&gws).Error; err != nil {
		return out, fmt.Errorf("read gateway %s: %w", gatewayID, err)
	}
	if len(gws) == 1 {
		out.GatewayFound = true
		out.ClusterID = gws[0].ClusterID
		out.Oidc = gws[0].Oidc
	}
	var provs []struct {
		Forge          string  `gorm:"column:forge"`
		StatusIdpAlias *string `gorm:"column:status_idp_alias"`
	}
	if err := (*d.sessionFactory).New(ctx).Table("ci_providers").
		Select("forge, status_idp_alias").
		Where("id = ?", ciProviderID).
		Limit(1).
		Scan(&provs).Error; err != nil {
		return out, fmt.Errorf("read CI provider %s: %w", ciProviderID, err)
	}
	if len(provs) == 1 {
		out.ForgeFound = true
		out.Forge = provs[0].Forge
		if provs[0].StatusIdpAlias != nil {
			out.IdpAlias = *provs[0].StatusIdpAlias
		}
	}
	return out, nil
}

func (d *sqlCITrustDao) MarkRevocation(ctx context.Context, id string, rc RevocationContext) error {
	g2 := (*d.sessionFactory).New(ctx)
	res := g2.Unscoped().Table("ci_trusts").
		Where("id = ? AND deleted_at IS NOT NULL", id).
		Updates(map[string]any{
			"revocation_state":             rc.State,
			"revocation_cluster_id":        rc.ClusterID,
			"revocation_gateway_client_id": rc.GatewayClientID,
			"revocation_forge":             rc.Forge,
			"revocation_idp_alias":         rc.IdpAlias,
		})
	if res.Error != nil {
		db.MarkForRollback(ctx, res.Error)
		return res.Error
	}
	if res.RowsAffected != 1 {
		err := fmt.Errorf("record the revocation context of CITrust %s: %d rows changed", id, res.RowsAffected)
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlCITrustDao) FinalizeRevocation(ctx context.Context, id string) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	res := g2.Unscoped().Table("ci_trusts").
		Where("id = ? AND deleted_at IS NOT NULL AND revocation_state = ?", id, RevocationStatePending).
		Update("revocation_state", RevocationStateFinalized)
	if res.Error != nil {
		db.MarkForRollback(ctx, res.Error)
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (d *sqlCITrustDao) ListPendingRevocations(ctx context.Context, clusterID string, offset, limit int) (CITrustList, int64, error) {
	scope := func() *gorm.DB {
		return (*d.sessionFactory).New(ctx).Unscoped().Model(&CITrust{}).
			Where("deleted_at IS NOT NULL AND revocation_state = ? AND revocation_cluster_id = ?", RevocationStatePending, clusterID)
	}
	var total int64
	if err := scope().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count pending CITrust revocations: %w", err)
	}
	items := CITrustList{}
	if err := scope().Order("id ASC").Offset(offset).Limit(limit).Find(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("list pending CITrust revocations: %w", err)
	}
	return items, total, nil
}

func (d *sqlCITrustDao) CountPendingRevocations(ctx context.Context) ([]PendingRevocationCount, error) {
	var rows []PendingRevocationCount
	if err := (*d.sessionFactory).New(ctx).Table("ci_trusts").
		Select("revocation_cluster_id AS cluster_id, count(*) AS count").
		Where("deleted_at IS NOT NULL AND revocation_state = ?", RevocationStatePending).
		Group("revocation_cluster_id").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("count pending CITrust revocations: %w", err)
	}
	return rows, nil
}

func (d *sqlCITrustDao) GatewayTrustIDs(ctx context.Context, gatewayID string) ([]string, error) {
	var ids []string
	if err := (*d.sessionFactory).New(ctx).Table("ci_trusts").
		Where("gateway_id = ? AND deleted_at IS NULL", gatewayID).
		Order("id ASC").
		Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("list CITrusts of gateway %s: %w", gatewayID, err)
	}
	return ids, nil
}

func (d *sqlCITrustDao) TombstoneTrustsOfDeletedGateways(ctx context.Context) (int64, error) {
	res := (*d.sessionFactory).New(ctx).Exec(TombstoneTrustsOfDeletedGatewaysSQL)
	if res.Error != nil {
		return 0, fmt.Errorf("tombstone the CITrusts of deleted gateways: %w", res.Error)
	}
	return res.RowsAffected, nil
}
