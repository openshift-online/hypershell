package repositories

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

type RepositoryDao interface {
	Get(ctx context.Context, id string) (*Repository, error)
	Create(ctx context.Context, repository *Repository) (*Repository, error)
	Replace(ctx context.Context, repository *Repository) (*Repository, error)
	Delete(ctx context.Context, id string) error
	FindByIDs(ctx context.Context, ids []string) (RepositoryList, error)
	All(ctx context.Context) (RepositoryList, error)
	// SecretSourceExists reports whether a live SecretSource with the given id exists.
	SecretSourceExists(ctx context.Context, secretSourceID string) (bool, error)
	// ReferencingAgentRuntimeIDs returns the ids of live AgentRuntimes that
	// reference the given repository via repository_id.
	ReferencingAgentRuntimeIDs(ctx context.Context, repositoryID string) ([]string, error)
	// CreateWithUniqueURL inserts repository unless another live Repository has
	// the same normalized url; on a match it returns ErrURLConflict and writes
	// nothing. repository.Url must already be normalized (repourl.Normalize).
	CreateWithUniqueURL(ctx context.Context, repository *Repository) (*Repository, error)
	// ReplaceWithUniqueURL saves repository unless another live Repository has
	// the same normalized url; on a match it returns ErrURLConflict and writes
	// nothing. repository.Url must already be normalized (repourl.Normalize).
	ReplaceWithUniqueURL(ctx context.Context, repository *Repository) (*Repository, error)
	// UpdateStatus sets only the status column of the live Repository id and
	// returns the stored record. It writes no other column and runs no url
	// uniqueness check (SEC-RBAC-38, "Repository status write"). A missing
	// Repository returns gorm.ErrRecordNotFound.
	UpdateStatus(ctx context.Context, id string, status *string) (*Repository, error)
}

// ErrURLConflict reports that another live Repository already has the same
// normalized url (PLAT-DATA-10, "Unique URL").
var ErrURLConflict = errors.New("repository url conflict")

// repositoryURLLockKey is the fixed transaction-scoped advisory lock key that
// serializes every Repository url uniqueness check with its write, so two
// concurrent creates cannot both store the same normalized url. The value is
// the ASCII bytes of "repourl".
const repositoryURLLockKey int64 = 0x7265706f75726c

var _ RepositoryDao = &sqlRepositoryDao{}

type sqlRepositoryDao struct {
	sessionFactory *db.SessionFactory
}

func NewRepositoryDao(sessionFactory *db.SessionFactory) RepositoryDao {
	return &sqlRepositoryDao{sessionFactory: sessionFactory}
}

func (d *sqlRepositoryDao) Get(ctx context.Context, id string) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var item Repository
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlRepositoryDao) Create(ctx context.Context, repository *Repository) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Create(repository).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return repository, nil
}

func (d *sqlRepositoryDao) Replace(ctx context.Context, repository *Repository) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Save(repository).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return nil, err
	}
	return repository, nil
}

func (d *sqlRepositoryDao) UpdateStatus(ctx context.Context, id string, status *string) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	result := g2.Model(&Repository{}).Where("id = ?", id).Update("status", status)
	if result.Error != nil {
		db.MarkForRollback(ctx, result.Error)
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var item Repository
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (d *sqlRepositoryDao) Delete(ctx context.Context, id string) error {
	g2 := (*d.sessionFactory).New(ctx)
	if err := g2.Omit(clause.Associations).Delete(&Repository{Meta: api.Meta{ID: id}}).Error; err != nil {
		db.MarkForRollback(ctx, err)
		return err
	}
	return nil
}

func (d *sqlRepositoryDao) FindByIDs(ctx context.Context, ids []string) (RepositoryList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := RepositoryList{}
	if err := g2.Where("id in (?)", ids).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlRepositoryDao) All(ctx context.Context) (RepositoryList, error) {
	g2 := (*d.sessionFactory).New(ctx)
	items := RepositoryList{}
	if err := g2.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (d *sqlRepositoryDao) SecretSourceExists(ctx context.Context, secretSourceID string) (bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var count int64
	if err := g2.Table("secret_sources").
		Where("id = ? AND deleted_at IS NULL", secretSourceID).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (d *sqlRepositoryDao) ReferencingAgentRuntimeIDs(ctx context.Context, repositoryID string) ([]string, error) {
	g2 := (*d.sessionFactory).New(ctx)
	var ids []string
	if err := g2.Table("agent_runtimes").
		Where("repository_id = ? AND deleted_at IS NULL", repositoryID).
		Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

func (d *sqlRepositoryDao) CreateWithUniqueURL(ctx context.Context, repository *Repository) (*Repository, error) {
	return d.writeWithUniqueURL(ctx, repository, func(tx *gorm.DB) error {
		return tx.Omit(clause.Associations).Create(repository).Error
	})
}

func (d *sqlRepositoryDao) ReplaceWithUniqueURL(ctx context.Context, repository *Repository) (*Repository, error) {
	return d.writeWithUniqueURL(ctx, repository, func(tx *gorm.DB) error {
		return tx.Omit(clause.Associations).Save(repository).Error
	})
}

// writeWithUniqueURL runs the url uniqueness check and write in one
// transaction under the repository url advisory lock (PLAT-DATA-10). Stored
// and new values are compared through the one function repourl.Key, so a
// record stored before normalization also counts and a value such as
// "app.git.git" cannot slip past a stored "app".
func (d *sqlRepositoryDao) writeWithUniqueURL(ctx context.Context, repository *Repository, write func(tx *gorm.DB) error) (*Repository, error) {
	key := repourl.Key(repository.Url)
	// Stored values use the same key function as the new value.
	g2 := (*d.sessionFactory).New(ctx)
	err := g2.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", repositoryURLLockKey).Error; err != nil {
			return err
		}
		var urls []string
		if err := tx.Model(&Repository{}).
			Where("id <> ?", repository.ID).
			Pluck("url", &urls).Error; err != nil {
			return err
		}
		for _, stored := range urls {
			if repourl.Key(stored) == key {
				return ErrURLConflict
			}
		}
		return write(tx)
	})
	if err != nil {
		if !errors.Is(err, ErrURLConflict) {
			db.MarkForRollback(ctx, err)
		}
		return nil, err
	}
	return repository, nil
}
