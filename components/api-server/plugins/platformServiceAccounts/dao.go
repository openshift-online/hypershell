package platformServiceAccounts

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ListOptions struct {
	Page       int
	Size       int
	Status     string
	Search     string
	CostCenter string
	Sort       string
	Order      string
	// VisibleToUserID limits the list to accounts the user owns or is. Empty
	// means no limit (platform:admin).
	VisibleToUserID string
}

type Dao interface {
	NameExists(ctx context.Context, name, exceptID string) (bool, error)
	Create(ctx context.Context, account *PlatformServiceAccount) error
	Update(ctx context.Context, account *PlatformServiceAccount) error
	Get(ctx context.Context, id string) (*PlatformServiceAccount, error)
	FindByUserID(ctx context.Context, userID string) (*PlatformServiceAccount, error)
	List(ctx context.Context, options ListOptions) ([]PlatformServiceAccount, int64, error)
	ListUnconverged(ctx context.Context, provisioningBefore time.Time, limit int) ([]PlatformServiceAccount, error)
	SoftDelete(ctx context.Context, account *PlatformServiceAccount) error
	// CountAccountGateways counts the gateways of an account user that match
	// the filter, split into those the caller can access and the others
	// (PLAT-PSA-19). The deletion refusal (PLAT-PSA-13) uses the same query,
	// so both use one sole-owner and one visibility rule.
	CountAccountGateways(ctx context.Context, filter AccountGatewayFilter) (visible int64, hidden int64, err error)
	// ListAccountGateways returns the matching gateways the caller can access,
	// ordered by name and then ID. A limit of 0 returns every such gateway.
	ListAccountGateways(ctx context.Context, filter AccountGatewayFilter, offset, limit int) ([]AccountGateway, error)

	IsOwner(ctx context.Context, accountID, userID string) (bool, error)
	// Owners returns the owners of the accounts with the details of their
	// user records, in one query, ordered by account, then created_at and
	// user ID (PLAT-PSA-20).
	Owners(ctx context.Context, accountIDs ...string) ([]Owner, error)
	// FirstOwners is Owners with at most perAccount owners for each account:
	// the first ones in owner order. The account representation uses it, so
	// its owners array never exceeds the owner maximum (PLAT-PSA-20).
	FirstOwners(ctx context.Context, perAccount int, accountIDs ...string) ([]Owner, error)
	// CountOwners returns the number of owners of the account.
	CountOwners(ctx context.Context, accountID string) (int64, error)
	// IsOwnerUsername reports whether the user with this username
	// (case-insensitive) owns the account.
	IsOwnerUsername(ctx context.Context, accountID, username string) (bool, error)
	// AddOwner adds the owner when the account has fewer than maxOwners
	// owners. added is false when the user already was an owner; nothing
	// changes then, even at the maximum. full is true when the add was refused
	// because the account is at the maximum (PLAT-PSA-05). The check and the
	// insert are one statement; callers hold the account lock so that two
	// concurrent adds cannot both pass the check.
	AddOwner(ctx context.Context, accountID, userID string, maxOwners int) (added bool, full bool, err error)
	// IsAccountUsername reports whether username is the username of the
	// account user of any PlatformServiceAccount, including a deleted one
	// (PLAT-PSA-05, PLAT-PSA-22).
	IsAccountUsername(ctx context.Context, username string) (bool, error)
	// RemoveOwner deletes the owner unless it is the last one. removed is false
	// with a nil error when the user was not an owner; lastOwner is true when
	// the removal was refused.
	RemoveOwner(ctx context.Context, accountID, userID string) (removed bool, lastOwner bool, err error)
	// FederatedCredentials returns the federated credentials of the accounts
	// keyed by account ID, each ordered by name, in one query (PLAT-PSA-24).
	FederatedCredentials(ctx context.Context, accountIDs ...string) (map[string][]FederatedCredential, error)
	// RepositoryURLs returns the url of each non-deleted Repository among
	// repositoryIDs, keyed by ID, in one query (PLAT-PSA-24).
	RepositoryURLs(ctx context.Context, repositoryIDs ...string) (map[string]string, error)
}

type sqlDao struct {
	sessionFactory *db.SessionFactory
	// events receives a change event of each imported account write, for
	// WatchImportedPlatformServiceAccounts (PLAT-PSA-29). Nil publishes
	// nothing.
	events EventPublisher
}

func NewDao(factory *db.SessionFactory) Dao { return &sqlDao{sessionFactory: factory} }

// NewDaoWithEvents is NewDao that records a change event of each imported
// account write (PLAT-PSA-29).
func NewDaoWithEvents(factory *db.SessionFactory, events EventPublisher) Dao {
	return &sqlDao{sessionFactory: factory, events: events}
}

func (d *sqlDao) session(ctx context.Context) *gorm.DB { return (*d.sessionFactory).New(ctx) }

func (d *sqlDao) NameExists(ctx context.Context, name, exceptID string) (bool, error) {
	var count int64
	query := d.session(ctx).Model(&PlatformServiceAccount{}).Where("lower(name) = lower(?)", name)
	if exceptID != "" {
		query = query.Where("id <> ?", exceptID)
	}
	err := query.Count(&count).Error
	return count > 0, err
}

func (d *sqlDao) Create(ctx context.Context, account *PlatformServiceAccount) error {
	if account.Generation < 1 {
		account.Generation = 1
	}
	if account.Conditions == nil {
		account.Conditions = Conditions{}
	}
	if err := d.session(ctx).Omit(clause.Associations).Create(account).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return publishImported(ctx, d.events, account, api.CreateEventType)
}

// Update saves the record except its conditions, which only
// ReportPlatformServiceAccountIdentity writes (PLAT-PSA-29). A caller that
// changes a declared field, disabled_at, or the status to deleting
// increments Generation first.
func (d *sqlDao) Update(ctx context.Context, account *PlatformServiceAccount) error {
	if err := d.session(ctx).Omit(clause.Associations, "conditions").Save(account).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return publishImported(ctx, d.events, account, api.UpdateEventType)
}

func (d *sqlDao) Get(ctx context.Context, id string) (*PlatformServiceAccount, error) {
	var account PlatformServiceAccount
	if err := d.session(ctx).Where("id = ?", id).Take(&account).Error; err != nil {
		return nil, err
	}
	return &account, nil
}

// FindByUserID returns the account whose account user is userID, or nil when
// the user is not a PlatformServiceAccount.
func (d *sqlDao) FindByUserID(ctx context.Context, userID string) (*PlatformServiceAccount, error) {
	if userID == "" {
		return nil, nil
	}
	var account PlatformServiceAccount
	err := d.session(ctx).Where("user_id = ?", userID).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func (d *sqlDao) List(ctx context.Context, options ListOptions) ([]PlatformServiceAccount, int64, error) {
	query := d.session(ctx).Model(&PlatformServiceAccount{})
	// The visibility filter is applied before paging and totals (PLAT-PSA-06).
	if options.VisibleToUserID != "" {
		query = query.Where("(user_id = ? OR id IN (SELECT service_account_id FROM platform_service_account_owners WHERE user_id = ?))",
			options.VisibleToUserID, options.VisibleToUserID)
	}
	if options.Status != "" {
		query = query.Where("status = ?", options.Status)
	}
	if options.CostCenter != "" {
		query = query.Where("cost_center = ?", options.CostCenter)
	}
	if options.Search != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(options.Search)
		pattern := "%" + escaped + "%"
		query = query.Where(`(name ILIKE ? ESCAPE '\' OR keycloak_client_id ILIKE ? ESCAPE '\' OR subject ILIKE ? ESCAPE '\')`, pattern, pattern, pattern)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	sortColumn := map[string]string{"name": "name", "status": "status", "created_at": "created_at"}[options.Sort]
	if sortColumn == "" {
		sortColumn = "created_at"
	}
	direction := "DESC"
	if options.Order == "asc" {
		direction = "ASC"
	}
	var accounts []PlatformServiceAccount
	offset := (options.Page - 1) * options.Size
	if err := query.Order(sortColumn + " " + direction).Order("id " + direction).Offset(offset).Limit(options.Size).Find(&accounts).Error; err != nil {
		return nil, 0, err
	}
	return accounts, total, nil
}

// ListUnconverged returns accounts whose Keycloak state may not match the
// record: pending enable/disable, pending delete, and creates that were
// interrupted before provisioningBefore.
func (d *sqlDao) ListUnconverged(ctx context.Context, provisioningBefore time.Time, limit int) ([]PlatformServiceAccount, error) {
	var accounts []PlatformServiceAccount
	err := d.session(ctx).
		Where("status IN ? OR (status = ? AND created_at < ?)", []string{StatusDegraded, StatusDeleting}, StatusProvisioning, provisioningBefore).
		Order("updated_at ASC").Limit(limit).Find(&accounts).Error
	return accounts, err
}

func (d *sqlDao) SoftDelete(ctx context.Context, account *PlatformServiceAccount) error {
	if err := d.session(ctx).Delete(account).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return publishImported(ctx, d.events, account, api.DeleteEventType)
}

// AccountGateway is one gateway on which an account user holds a role.
type AccountGateway struct {
	ID   string
	Name string
	// Role is the highest per-gateway role in the gateway access list
	// vocabulary: owner, admin, or user (GTW-ACC-03).
	Role string
	// SoleOwner is true when the account user holds gateway:owner and no other
	// live user does.
	SoleOwner bool
}

// AccountGatewayFilter selects the gateways of one account user as one caller
// sees them (PLAT-PSA-19).
type AccountGatewayFilter struct {
	AccountUserID string
	CallerUserID  string
	// CallerReadsAll is true when the caller may read every gateway
	// (rbac.CanReadEveryGateway). Otherwise a gateway is visible when the
	// caller holds a per-gateway role on it.
	CallerReadsAll bool
	// SoleOwner keeps only gateways that the account user solely owns.
	SoleOwner bool
}

// SoleGatewayOwnerCondition is the SQL condition that no live user other than
// accountUserID holds gateway:owner on gateway gatewayID: the account user is
// the only owner of that gateway (PLAT-PSA-13). gatewayID and accountUserID are
// SQL expressions, a column or a named parameter, never caller input. The import
// delete of an account and the delete of a Repository (PLAT-DATA-46) share it.
func SoleGatewayOwnerCondition(gatewayID, accountUserID string) string {
	return `NOT EXISTS (
			SELECT 1
			FROM role_bindings o
			JOIN roles r2 ON r2.id = o.role_id AND r2.name = 'gateway:owner'
			JOIN users u ON u.id = o.user_id AND u.deleted_at IS NULL
			WHERE o.gateway_id = ` + gatewayID + ` AND o.user_id <> ` + accountUserID + ` AND o.deleted_at IS NULL
		)`
}

// accountGatewaysSQL lists each live gateway on which the account user holds a
// live per-gateway role once, with the highest role, the sole-owner flag, and
// whether the caller can access it. The visibility test is the per-gateway
// part of the gateway read rule (rbac.isGatewayAuthorized for GET).
var accountGatewaysSQL = `WITH account_gateways AS (
	SELECT g.id, g.name,
		CASE MAX(CASE r.name WHEN 'gateway:owner' THEN 3 WHEN 'gateway:admin' THEN 2 ELSE 1 END)
			WHEN 3 THEN 'owner' WHEN 2 THEN 'admin' ELSE 'user' END AS role,
		BOOL_OR(r.name = 'gateway:owner') AND ` + SoleGatewayOwnerCondition("g.id", "@account") + ` AS sole_owner,
		(@reads_all OR EXISTS (
			SELECT 1
			FROM role_bindings cb
			JOIN roles cr ON cr.id = cb.role_id AND cr.name IN ('gateway:owner', 'gateway:admin', 'gateway:viewer')
			WHERE cb.user_id = @caller AND cb.gateway_id = g.id AND cb.scope = 'gateway' AND cb.deleted_at IS NULL
		)) AS visible
	FROM role_bindings rb
	JOIN roles r ON r.id = rb.role_id AND r.name IN ('gateway:owner', 'gateway:admin', 'gateway:viewer')
	JOIN gateways g ON g.id = rb.gateway_id AND g.deleted_at IS NULL
	WHERE rb.user_id = @account AND rb.deleted_at IS NULL
	GROUP BY g.id, g.name
)
`

func accountGatewayArgs(filter AccountGatewayFilter) map[string]any {
	return map[string]any{
		"account": filter.AccountUserID, "caller": filter.CallerUserID,
		"reads_all": filter.CallerReadsAll, "sole_owner": filter.SoleOwner,
	}
}

func (d *sqlDao) CountAccountGateways(ctx context.Context, filter AccountGatewayFilter) (int64, int64, error) {
	var counts struct {
		Visible int64
		Hidden  int64
	}
	err := d.session(ctx).Raw(accountGatewaysSQL+`
		SELECT COUNT(*) FILTER (WHERE visible) AS visible, COUNT(*) FILTER (WHERE NOT visible) AS hidden
		FROM account_gateways
		WHERE (NOT @sole_owner OR sole_owner)`, accountGatewayArgs(filter)).Scan(&counts).Error
	return counts.Visible, counts.Hidden, err
}

func (d *sqlDao) ListAccountGateways(ctx context.Context, filter AccountGatewayFilter, offset, limit int) ([]AccountGateway, error) {
	args := accountGatewayArgs(filter)
	query := accountGatewaysSQL + `
		SELECT id, name, role, sole_owner
		FROM account_gateways
		WHERE visible AND (NOT @sole_owner OR sole_owner)
		ORDER BY name, id`
	if limit > 0 {
		query += ` LIMIT @limit OFFSET @offset`
		args["limit"], args["offset"] = limit, offset
	}
	gateways := []AccountGateway{}
	err := d.session(ctx).Raw(query, args).Scan(&gateways).Error
	return gateways, err
}

func (d *sqlDao) IsOwner(ctx context.Context, accountID, userID string) (bool, error) {
	var count int64
	err := d.session(ctx).Model(&PlatformServiceAccountOwner{}).
		Where("service_account_id = ? AND user_id = ?", accountID, userID).Count(&count).Error
	return count > 0, err
}

func (d *sqlDao) Owners(ctx context.Context, accountIDs ...string) ([]Owner, error) {
	owners := []Owner{}
	if len(accountIDs) == 0 {
		return owners, nil
	}
	// The user join keeps an owner whose user record was removed, so the owners
	// list always matches the owner table.
	err := d.session(ctx).
		Table("platform_service_account_owners AS o").
		Joins("LEFT JOIN users u ON u.id = o.user_id").
		Select("o.service_account_id, o.user_id, COALESCE(u.username, '') AS username, u.name, u.email, o.created_at").
		Where("o.service_account_id IN ?", accountIDs).
		Order("o.service_account_id ASC").Order("o.created_at ASC").Order("o.user_id ASC").
		Scan(&owners).Error
	return owners, err
}

func (d *sqlDao) FirstOwners(ctx context.Context, perAccount int, accountIDs ...string) ([]Owner, error) {
	owners := []Owner{}
	if len(accountIDs) == 0 {
		return owners, nil
	}
	// The same rows and order as Owners, cut to the first perAccount owners
	// of each account in the database, so the response never carries more.
	err := d.session(ctx).Raw(`
		SELECT service_account_id, user_id, username, name, email, created_at
		FROM (
			SELECT o.service_account_id, o.user_id, COALESCE(u.username, '') AS username, u.name, u.email, o.created_at,
			       ROW_NUMBER() OVER (PARTITION BY o.service_account_id ORDER BY o.created_at ASC, o.user_id ASC) AS owner_rank
			FROM platform_service_account_owners o
			LEFT JOIN users u ON u.id = o.user_id
			WHERE o.service_account_id IN ?
		) ranked
		WHERE owner_rank <= ?
		ORDER BY service_account_id ASC, created_at ASC, user_id ASC`, accountIDs, perAccount).
		Scan(&owners).Error
	return owners, err
}

func (d *sqlDao) CountOwners(ctx context.Context, accountID string) (int64, error) {
	var count int64
	err := d.session(ctx).Model(&PlatformServiceAccountOwner{}).
		Where("service_account_id = ?", accountID).Count(&count).Error
	return count, err
}

func (d *sqlDao) IsOwnerUsername(ctx context.Context, accountID, username string) (bool, error) {
	var count int64
	err := d.session(ctx).Raw(`
		SELECT count(*)
		FROM platform_service_account_owners o
		JOIN users u ON u.id = o.user_id
		WHERE o.service_account_id = ? AND lower(u.username) = lower(?)`, accountID, username).Scan(&count).Error
	return count > 0, err
}

func (d *sqlDao) AddOwner(ctx context.Context, accountID, userID string, maxOwners int) (bool, bool, error) {
	// The insert happens only below the maximum. An existing owner conflicts
	// on the primary key and is left unchanged.
	result := d.session(ctx).Exec(`
		INSERT INTO platform_service_account_owners (service_account_id, user_id, created_at)
		SELECT CAST(? AS text), CAST(? AS text), CAST(? AS timestamptz)
		WHERE (SELECT count(*) FROM platform_service_account_owners WHERE service_account_id = ?) < ?
		ON CONFLICT DO NOTHING`,
		accountID, userID, time.Now().UTC(), accountID, maxOwners)
	if result.Error != nil {
		db.MarkForRollback(ctx, result.Error)
		return false, false, result.Error
	}
	if result.RowsAffected > 0 {
		return true, false, nil
	}
	isOwner, err := d.IsOwner(ctx, accountID, userID)
	if err != nil {
		return false, false, err
	}
	return false, !isOwner, nil
}

func (d *sqlDao) IsAccountUsername(ctx context.Context, username string) (bool, error) {
	var count int64
	// Raw SQL so that the account user of a deleted account also counts.
	err := d.session(ctx).Raw(`
		SELECT count(*)
		FROM platform_service_accounts psa
		JOIN users u ON u.id = psa.user_id
		WHERE lower(u.username) = lower(?)`, username).Scan(&count).Error
	return count > 0, err
}

func (d *sqlDao) RemoveOwner(ctx context.Context, accountID, userID string) (bool, bool, error) {
	// The count check and the delete are one statement. Callers also hold the
	// account lock: under READ COMMITTED, two removals of different owners
	// could otherwise both see two owners and leave the account with none.
	result := d.session(ctx).Exec(`
		DELETE FROM platform_service_account_owners
		WHERE service_account_id = ? AND user_id = ?
		  AND (SELECT count(*) FROM platform_service_account_owners WHERE service_account_id = ?) > 1`,
		accountID, userID, accountID)
	if result.Error != nil {
		db.MarkForRollback(ctx, result.Error)
		return false, false, result.Error
	}
	if result.RowsAffected > 0 {
		return true, false, nil
	}
	isOwner, err := d.IsOwner(ctx, accountID, userID)
	if err != nil {
		return false, false, err
	}
	return false, isOwner, nil
}

func (d *sqlDao) FederatedCredentials(ctx context.Context, accountIDs ...string) (map[string][]FederatedCredential, error) {
	return loadFederatedCredentials(d.session(ctx), accountIDs...)
}

func (d *sqlDao) RepositoryURLs(ctx context.Context, repositoryIDs ...string) (map[string]string, error) {
	return loadRepositoryURLs(d.session(ctx), repositoryIDs...)
}
