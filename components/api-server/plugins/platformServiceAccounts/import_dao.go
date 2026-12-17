package platformServiceAccounts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// importRepository is what the import write path needs of the reconciled
// Repository (PLAT-PSA-27, PLAT-PSA-28).
type importRepository struct {
	ID       string `gorm:"column:id"`
	URL      string `gorm:"column:url"`
	Provider string `gorm:"column:provider"`
}

// importDao holds the queries of the import write path (PLAT-PSA-28). It
// shares the session factory of the account Dao.
type importDao struct {
	sessionFactory *db.SessionFactory
	events         EventPublisher
}

func (d importDao) session(ctx context.Context) *gorm.DB { return (*d.sessionFactory).New(ctx) }

// repository returns the non-deleted Repository, or nil when it does not
// exist.
func (d importDao) repository(ctx context.Context, id string) (*importRepository, error) {
	var repo importRepository
	err := d.session(ctx).Table("repositories").Select("id, url, provider").
		Where("id = ? AND deleted_at IS NULL", id).Take(&repo).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load repository: %w", err)
	}
	return &repo, nil
}

// importAllowed reports whether the non-deleted Repository id may import: its
// import_allowed is true and it is the import holder of its repository
// (PLAT-DATA-38, PLAT-DATA-44, PLAT-PSA-28 step 3).
func (d importDao) importAllowed(ctx context.Context, id string) (bool, error) {
	st, found, err := repoverify.StatusOf(ctx, d.session(ctx), *d.sessionFactory, id)
	if err != nil {
		return false, fmt.Errorf("compute repository verification status: %w", err)
	}
	return found && st.ImportAllowed() && st.ImportHolder, nil
}

// providerForges returns the forge of each non-deleted CIProvider among ids.
func (d importDao) providerForges(ctx context.Context, ids []string) (map[string]string, error) {
	result := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	type row struct {
		ID    string `gorm:"column:id"`
		Forge string `gorm:"column:forge"`
	}
	var rows []row
	err := d.session(ctx).Table("ci_providers").Select("id, forge").
		Where("id IN ? AND deleted_at IS NULL", ids).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load CI providers: %w", err)
	}
	for _, r := range rows {
		result[r.ID] = r.Forge
	}
	return result, nil
}

// listByRepository returns one page of the non-deleted accounts of the
// Repository, ordered by name, and their total.
func (d importDao) listByRepository(ctx context.Context, repositoryID string, offset, limit int) ([]PlatformServiceAccount, int64, error) {
	query := d.session(ctx).Model(&PlatformServiceAccount{}).Where("repository_id = ?", repositoryID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count imported accounts: %w", err)
	}
	var accounts []PlatformServiceAccount
	if err := query.Order("name, id").Offset(offset).Limit(limit).Find(&accounts).Error; err != nil {
		return nil, 0, fmt.Errorf("list imported accounts: %w", err)
	}
	return accounts, total, nil
}

// attach fills Owners (every owner; an imported account has at most
// MaxOwners) and FederatedCredentials of the accounts.
func (d importDao) attach(ctx context.Context, dao Dao, accounts []PlatformServiceAccount) error {
	ids := make([]string, 0, len(accounts))
	for i := range accounts {
		ids = append(ids, accounts[i].ID)
	}
	owners, err := dao.Owners(ctx, ids...)
	if err != nil {
		return fmt.Errorf("load owners: %w", err)
	}
	byAccount := make(map[string][]Owner, len(accounts))
	for _, owner := range owners {
		byAccount[owner.ServiceAccountID] = append(byAccount[owner.ServiceAccountID], owner)
	}
	credentials, err := loadFederatedCredentials(d.session(ctx), ids...)
	if err != nil {
		return err
	}
	for i := range accounts {
		accounts[i].Owners = byAccount[accounts[i].ID]
		if accounts[i].Owners == nil {
			accounts[i].Owners = []Owner{}
		}
		accounts[i].FederatedCredentials = credentials[accounts[i].ID]
		if accounts[i].FederatedCredentials == nil {
			accounts[i].FederatedCredentials = []FederatedCredential{}
		}
	}
	return nil
}

// completeCreate marks a provisioned imported account ready and writes its
// owner and federated credential rows in one transaction (PLAT-PSA-28).
func (d importDao) completeCreate(ctx context.Context, account *PlatformServiceAccount, ownerUserIDs []string, credentials []FederatedCredential) error {
	err := d.session(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&PlatformServiceAccount{}).Where("id = ?", account.ID).Updates(map[string]any{
			"user_id": account.UserID, "keycloak_client_uuid": account.KeycloakClientUUID,
			"subject": account.Subject, "status": StatusReady, "last_error": nil,
			"secret_generated_at": nil, "updated_at": time.Now().UTC(),
		}).Error
		if err != nil {
			return fmt.Errorf("save account: %w", err)
		}
		if err := insertOwners(tx, account.ID, ownerUserIDs); err != nil {
			return err
		}
		return insertCredentials(tx, account.ID, credentials)
	})
	if err != nil {
		return err
	}
	return publishImported(ctx, d.events, account, api.UpdateEventType)
}

// replaceDeclared replaces the declared fields, owners, and federated
// credentials of an imported account in one transaction and increments its
// generation (PLAT-PSA-29). It never writes status or disabled_at
// (PLAT-PSA-28).
func (d importDao) replaceDeclared(ctx context.Context, account *PlatformServiceAccount, ownerUserIDs []string, credentials []FederatedCredential) error {
	err := d.session(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&PlatformServiceAccount{}).Where("id = ?", account.ID).Updates(map[string]any{
			"description": account.Description, "cost_center": account.CostCenter,
			"source_commit_sha": account.SourceCommitSha, "source_path": account.SourcePath,
			"generation": gorm.Expr("generation + 1"), "updated_at": time.Now().UTC(),
		}).Error
		if err != nil {
			return fmt.Errorf("save account: %w", err)
		}
		// Kept owners keep their rows; removed owners lose them.
		removed := tx.Where("service_account_id = ?", account.ID)
		if len(ownerUserIDs) > 0 {
			removed = removed.Where("user_id NOT IN ?", ownerUserIDs)
		}
		if err := removed.Delete(&PlatformServiceAccountOwner{}).Error; err != nil {
			return fmt.Errorf("remove owners: %w", err)
		}
		if err := insertOwners(tx, account.ID, ownerUserIDs); err != nil {
			return err
		}
		if err := tx.Where("service_account_id = ?", account.ID).Delete(&FederatedCredential{}).Error; err != nil {
			return fmt.Errorf("remove federated credentials: %w", err)
		}
		return insertCredentials(tx, account.ID, credentials)
	})
	if err != nil {
		return err
	}
	account.Generation++
	return publishImported(ctx, d.events, account, api.UpdateEventType)
}

// setSource records the import source commit and source path of an imported
// account whose declared state is unchanged (PLAT-DATA-11). Neither is a
// declared field, so the generation is not incremented (PLAT-PSA-29).
func (d importDao) setSource(ctx context.Context, account *PlatformServiceAccount, commit, sourcePath *string) error {
	err := d.session(ctx).Model(&PlatformServiceAccount{}).Where("id = ?", account.ID).Updates(map[string]any{
		"source_commit_sha": commit, "source_path": sourcePath, "updated_at": time.Now().UTC(),
	}).Error
	if err != nil {
		return fmt.Errorf("save account source commit and path: %w", err)
	}
	account.SourceCommitSha = commit
	account.SourcePath = sourcePath
	return publishImported(ctx, d.events, account, api.UpdateEventType)
}

// markDeleting moves the account to deleting and deletes its federated
// credential rows in one transaction, so a deleting account trusts no CI run.
// The move to deleting increments the generation (PLAT-PSA-29); an account
// that is already deleting keeps its generation.
func (d importDao) markDeleting(ctx context.Context, account *PlatformServiceAccount) error {
	bump := account.Status != StatusDeleting
	err := d.session(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("service_account_id = ?", account.ID).Delete(&FederatedCredential{}).Error; err != nil {
			return fmt.Errorf("remove federated credentials: %w", err)
		}
		updates := map[string]any{"status": StatusDeleting, "updated_at": time.Now().UTC()}
		if bump {
			updates["generation"] = gorm.Expr("generation + 1")
		}
		if err := tx.Model(&PlatformServiceAccount{}).Where("id = ?", account.ID).Updates(updates).Error; err != nil {
			return fmt.Errorf("mark account deleting: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	account.Status = StatusDeleting
	if bump {
		account.Generation++
	}
	return publishImported(ctx, d.events, account, api.UpdateEventType)
}

func insertOwners(tx *gorm.DB, accountID string, ownerUserIDs []string) error {
	if len(ownerUserIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	rows := make([]PlatformServiceAccountOwner, 0, len(ownerUserIDs))
	for _, userID := range ownerUserIDs {
		rows = append(rows, PlatformServiceAccountOwner{ServiceAccountID: accountID, UserID: userID, CreatedAt: now})
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
		return fmt.Errorf("add owners: %w", err)
	}
	return nil
}

func insertCredentials(tx *gorm.DB, accountID string, credentials []FederatedCredential) error {
	if len(credentials) == 0 {
		return nil
	}
	rows := make([]FederatedCredential, len(credentials))
	for i := range credentials {
		rows[i] = credentials[i]
		rows[i].ID = ""
		rows[i].ServiceAccountID = accountID
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("add federated credentials: %w", err)
	}
	return nil
}
