package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// ObservationApply decides the outcome of an observation report for the
// current stored registration (PLAT-DATA-40). others holds every other
// non-deleted registration, read in the same transaction. It returns the
// registration to store, or nil to write nothing, and an error to refuse the
// report with no change.
type ObservationApply func(current *Repository, others []*Repository) (*Repository, error)

// ObservationResult is what an applied observation report changed.
type ObservationResult struct {
	Repository *Repository
	// Changed is true when the report wrote the registration.
	Changed bool
	// Superseded holds the ids of the Pending registrations of the same
	// repository that the move to Verified made Superseded (PLAT-DATA-38).
	Superseded []string
}

type RepositoryDao interface {
	Get(ctx context.Context, id string) (*Repository, error)
	Create(ctx context.Context, repository *Repository) (*Repository, error)
	Replace(ctx context.Context, repository *Repository) (*Repository, error)
	Delete(ctx context.Context, id string) error
	FindByIDs(ctx context.Context, ids []string) (RepositoryList, error)
	All(ctx context.Context) (RepositoryList, error)
	// VisibleIDs returns the ids of the live Repositories that are visible
	// to the user username without platform:admin: the user is the
	// registrant or one element of owners, both compared exactly
	// (PLAT-DATA-41, "Visible registrations"). An empty username sees none.
	VisibleIDs(ctx context.Context, username string) ([]string, error)
	// SecretSourceExists reports whether a live SecretSource with the given id exists.
	SecretSourceExists(ctx context.Context, secretSourceID string) (bool, error)
	// ReferencingAgentRuntimes returns the id and name of each live
	// AgentRuntime that references the given repository via repository_id,
	// in ascending order of name.
	ReferencingAgentRuntimes(ctx context.Context, repositoryID string) ([]NamedResource, error)
	// ImportedResources returns every live resource that a delete of the
	// repository removes (PLAT-DATA-46): its repository_id names the
	// repository, of each importable Kind other than AgentRuntime.
	ImportedResources(ctx context.Context, repositoryID string) ([]ImportedResource, error)
	// SoleGatewayOwners returns each imported PlatformServiceAccount of the
	// repository that is the only gateway:owner of one or more gateways, with
	// the number of those gateways, in ascending order of name (PLAT-PSA-13).
	SoleGatewayOwners(ctx context.Context, repositoryID string) ([]SoleOwnerAccount, error)
	// RegisteredCITrustCount counts the live CITrusts that the repository did
	// not import and whose registered_repository_id names it.
	RegisteredCITrustCount(ctx context.Context, repositoryID string) (int64, error)
	// DeleteImpactSummary is what a delete of the repository removes, and
	// what would refuse it, for a read: counts, and at most refusalListLimit
	// names of each list, so the read does not grow with the number of
	// imported resources (PLAT-DATA-46, "What a delete removes"). Resources
	// is nil.
	DeleteImpactSummary(ctx context.Context, repositoryID string) (*DeleteImpact, error)
	// LockForDelete takes the import lock of the repository exclusively in
	// the transaction of ctx, until it ends (PLAT-DATA-46, "Import writes").
	// It does not wait: when another delete holds the lock it returns
	// errDeleteInProgress.
	LockForDelete(ctx context.Context, id string) error
	// GetForUpdate is Get with a row lock held until the transaction ends.
	GetForUpdate(ctx context.Context, id string) (*Repository, error)
	// LockForImportWrite takes the import lock of the repository shared in
	// the transaction of ctx, until it ends, so the write waits for a delete
	// that runs and a delete waits for the write.
	LockForImportWrite(ctx context.Context, id string) error
	// CreateWithUniqueURL inserts repository unless a live Verified Repository
	// names the same repository (PLAT-DATA-10, "Unique among Verified
	// registrations"); on a match it returns ErrURLConflict and writes nothing.
	// repository.Url must already be normalized (repourl.Normalize).
	CreateWithUniqueURL(ctx context.Context, repository *Repository) (*Repository, error)
	// UpdateSecretSource sets only secret_source_id of the live Repository id
	// (PLAT-DATA-10, "Writable after create"). A missing Repository returns
	// gorm.ErrRecordNotFound.
	UpdateSecretSource(ctx context.Context, id, secretSourceID string) (*Repository, error)
	// UpdateStatus sets only the status column of the live Repository id and
	// returns the stored record. It writes no other column and runs no url
	// uniqueness check (SEC-RBAC-38, "Repository status write"). A missing
	// Repository returns gorm.ErrRecordNotFound.
	UpdateStatus(ctx context.Context, id string, status *string) (*Repository, error)
	// Registrations returns every live Repository as a repoverify.Registration.
	Registrations(ctx context.Context) ([]repoverify.Registration, error)
	// VerificationContext returns the mode, the enforcement start, and the time.
	VerificationContext(ctx context.Context) (repoverify.Context, error)
	// RequestVerification sets verification_requested_at to now unless it is
	// less than interval before now, in one statement (PLAT-DATA-43). accepted
	// is false, and nothing changes, when the last request is too recent.
	RequestVerification(ctx context.Context, id string, now time.Time, interval time.Duration) (repo *Repository, accepted bool, err error)
	// ApplyObservation runs apply and its write in one transaction under the
	// repository url lock, so a move to Verified, the uniqueness check, the
	// moves of the other Pending registrations to Superseded, and the CITrust
	// link of PLAT-DATA-42 are one atomic step (PLAT-DATA-38).
	ApplyObservation(ctx context.Context, id string, apply ObservationApply) (ObservationResult, error)
	// ExpirePending stores Expired for each Pending registration whose expiry
	// passed (PLAT-DATA-38, "Expiry") and returns the ids that it changed. Each
	// row commits in its own transaction together with emit for it, so a
	// failed event leaves the row Pending for the next sweep.
	ExpirePending(ctx context.Context, c repoverify.Context, emit func(context.Context, string) error) ([]string, error)
	// BackfillChallenges gives each live registration with no challenge its
	// own challenge and, when it has no state, the state Pending. Each row
	// commits in its own transaction together with emit for it.
	BackfillChallenges(ctx context.Context, emit func(context.Context, string) error) ([]string, error)
}

// ErrURLConflict reports that a live Verified Repository already names the
// same repository (PLAT-DATA-10, "Unique among Verified registrations").
var ErrURLConflict = errors.New("repository url conflict")

// ErrPendingLimit reports that the registrant already holds PendingLimit
// Pending registrations in the mode enforce (PLAT-DATA-38, "Pending limit").
var ErrPendingLimit = errors.New("repository pending limit")

// repositoryURLLockKey is the fixed transaction-scoped advisory lock key that
// serializes every Repository uniqueness check with its write, so two
// concurrent creates or verifications cannot give two Verified registrations
// of one repository. A CITrust write takes it before its repository lookup.
const repositoryURLLockKey = repoverify.URLLockKey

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

func (d *sqlRepositoryDao) updateColumn(ctx context.Context, id, column string, value interface{}) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	result := g2.Model(&Repository{}).Where("id = ?", id).Update(column, value)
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

func (d *sqlRepositoryDao) UpdateStatus(ctx context.Context, id string, status *string) (*Repository, error) {
	return d.updateColumn(ctx, id, "status", status)
}

func (d *sqlRepositoryDao) UpdateSecretSource(ctx context.Context, id, secretSourceID string) (*Repository, error) {
	return d.updateColumn(ctx, id, "secret_source_id", secretSourceID)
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

func (d *sqlRepositoryDao) VisibleIDs(ctx context.Context, username string) ([]string, error) {
	if username == "" {
		return []string{}, nil
	}
	// owners is stored as the JSON array that json.Marshal writes
	// (ApplyObservation). The LIKE on the JSON string of the username only
	// narrows the candidates in the database; the exact element match is
	// done below on the parsed list, so the owner "bobby" never matches the
	// user "bob", and a value that the LIKE pattern misses cannot be an owner.
	encoded, err := json.Marshal(username)
	if err != nil {
		return nil, fmt.Errorf("encode username: %w", err)
	}
	g2 := (*d.sessionFactory).New(ctx)
	var rows []Repository
	if err := g2.Select("id", "registrant", "owners").
		Where("registrant = ? OR owners LIKE ? ESCAPE '\\'", username, "%"+escapeLike(string(encoded))+"%").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for i := range rows {
		if visibleWithoutAdmin(username, &rows[i]) {
			ids = append(ids, rows[i].ID)
		}
	}
	return ids, nil
}

// escapeLike escapes the LIKE wildcards and the escape character of s.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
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

func (d *sqlRepositoryDao) Registrations(ctx context.Context) ([]repoverify.Registration, error) {
	return repoverify.LoadRegistrations(ctx, (*d.sessionFactory).New(ctx))
}

// ensureEnforcementStart stores the enforcement start before a transaction
// takes the url lock, so the detached store of repoverify.LoadContext never
// needs a second connection while the lock is held.
func (d *sqlRepositoryDao) ensureEnforcementStart(ctx context.Context) error {
	if !repoverify.Current().Enforce() {
		return nil
	}
	if _, err := repoverify.EnsureEnforcementStart(ctx, *d.sessionFactory); err != nil {
		return fmt.Errorf("store the enforcement start: %w", err)
	}
	return nil
}

func (d *sqlRepositoryDao) VerificationContext(ctx context.Context) (repoverify.Context, error) {
	return repoverify.LoadContext(ctx, (*d.sessionFactory).New(ctx), *d.sessionFactory)
}

// verifiedConflict reports whether a live Verified Repository other than
// candidate names the same repository as candidate (PLAT-DATA-10).
func verifiedConflict(candidate *Repository, others []*Repository) bool {
	reg := registrationOf(candidate)
	for _, o := range others {
		if o.ID == candidate.ID || o.VerificationState != repoverify.StateVerified {
			continue
		}
		if repoverify.SameRepository(reg, registrationOf(o)) {
			return true
		}
	}
	return false
}

// CreateWithUniqueURL runs the uniqueness check and the write in one
// transaction under the repository url advisory lock (PLAT-DATA-10). Stored and
// new values are compared through repourl.Key, so a record stored before
// normalization also counts.
func (d *sqlRepositoryDao) CreateWithUniqueURL(ctx context.Context, repository *Repository) (*Repository, error) {
	g2 := (*d.sessionFactory).New(ctx)
	if err := d.ensureEnforcementStart(ctx); err != nil {
		return nil, err
	}
	err := g2.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", repositoryURLLockKey).Error; err != nil {
			return err
		}
		var verified []*Repository
		if err := tx.Where("verification_state = ?", repoverify.StateVerified).Find(&verified).Error; err != nil {
			return err
		}
		if verifiedConflict(repository, verified) {
			return ErrURLConflict
		}
		// The service checks the pending limit first; this check under the
		// lock keeps parallel creates of one registrant within the limit.
		if repository.Registrant != "" && repoverify.Current().Enforce() {
			vc, err := repoverify.LoadContext(ctx, tx, *d.sessionFactory)
			if err != nil {
				return fmt.Errorf("load the verification context: %w", err)
			}
			var held []*Repository
			if err := tx.Where("registrant = ? AND verification_state = ?", repository.Registrant, repoverify.StatePending).
				Find(&held).Error; err != nil {
				return fmt.Errorf("count pending registrations: %w", err)
			}
			n := 0
			for _, r := range held {
				if repoverify.EffectiveState(registrationOf(r), vc) == repoverify.StatePending {
					n++
				}
			}
			if n >= repoverify.PendingLimit {
				return ErrPendingLimit
			}
		}
		return tx.Omit(clause.Associations).Create(repository).Error
	})
	if err != nil {
		if !errors.Is(err, ErrURLConflict) && !errors.Is(err, ErrPendingLimit) {
			db.MarkForRollback(ctx, err)
		}
		return nil, err
	}
	return repository, nil
}

func (d *sqlRepositoryDao) RequestVerification(ctx context.Context, id string, now time.Time, interval time.Duration) (*Repository, bool, error) {
	g2 := (*d.sessionFactory).New(ctx)
	result := g2.Model(&Repository{}).
		Where("id = ? AND (verification_requested_at IS NULL OR verification_requested_at <= ?)", id, now.Add(-interval)).
		Update("verification_requested_at", now)
	if result.Error != nil {
		db.MarkForRollback(ctx, result.Error)
		return nil, false, result.Error
	}
	var item Repository
	if err := g2.Take(&item, "id = ?", id).Error; err != nil {
		return nil, false, err
	}
	return &item, result.RowsAffected > 0, nil
}

// verificationColumns are the columns that an observation report writes.
var verificationColumns = []string{
	"verification_state", "verification_reason", "owners", "forge_repository_id",
	"forge_owner_id", "forge_full_name", "forge_default_branch", "verified_at",
	"verified_commit_sha", "pull_request_number", "pull_request_url", "pull_request_title",
	"pull_request_author", "last_checked_at", "last_check_reason", "last_check_message",
	"verification_request_answered_at", "updated_at",
}

func (d *sqlRepositoryDao) ApplyObservation(ctx context.Context, id string, apply ObservationApply) (ObservationResult, error) {
	var out ObservationResult
	g2 := (*d.sessionFactory).New(ctx)
	if err := d.ensureEnforcementStart(ctx); err != nil {
		return out, err
	}
	err := g2.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", repositoryURLLockKey).Error; err != nil {
			return err
		}
		var current Repository
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current, "id = ?", id).Error; err != nil {
			return err
		}
		var others []*Repository
		if err := tx.Where("id <> ?", id).Find(&others).Error; err != nil {
			return err
		}
		next, err := apply(&current, others)
		if err != nil {
			return err
		}
		if next == nil {
			out.Repository = &current
			return nil
		}
		next.UpdatedAt = time.Now().UTC()
		if err := tx.Model(&Repository{}).Where("id = ?", id).Select(verificationColumns).Updates(next).Error; err != nil {
			return err
		}
		out.Changed = true
		if next.VerificationState == repoverify.StateVerified && current.VerificationState != repoverify.StateVerified {
			reg := registrationOf(next)
			// A Pending registration past its pending_expires_at is Expired, a
			// closed state, also before the sweep stores it: it is not
			// superseded (PLAT-DATA-38, "Expiry").
			vc, err := repoverify.LoadContext(ctx, tx, *d.sessionFactory)
			if err != nil {
				return fmt.Errorf("load the verification context: %w", err)
			}
			for _, o := range others {
				if repoverify.EffectiveState(registrationOf(o), vc) != repoverify.StatePending ||
					!repoverify.SameRepository(reg, registrationOf(o)) {
					continue
				}
				if err := tx.Model(&Repository{}).Where("id = ?", o.ID).Updates(map[string]interface{}{
					"verification_state": repoverify.StateSuperseded, "verification_reason": repoverify.ReasonSuperseded,
					"pull_request_number": nil, "pull_request_url": nil,
					"pull_request_title": nil, "pull_request_author": nil,
				}).Error; err != nil {
					return err
				}
				out.Superseded = append(out.Superseded, o.ID)
			}
			if err := linkCITrusts(tx, next); err != nil {
				return err
			}
		}
		var stored Repository
		if err := tx.Take(&stored, "id = ?", id).Error; err != nil {
			return err
		}
		out.Repository = &stored
		return nil
	})
	if err != nil {
		return ObservationResult{}, err
	}
	return out, nil
}

// linkCITrusts sets registered_repository_id to repo for each live CITrust
// with an empty registered_repository_id that the CITrust repository lookup
// would find for repo (PLAT-DATA-42, "Link on verification").
func linkCITrusts(tx *gorm.DB, repo *Repository) error {
	path := repoverify.LowerASCII(repoverify.RepositoryPath(repo.Url))
	if path == "" {
		return nil
	}
	return tx.Exec(`UPDATE ci_trusts t SET registered_repository_id = ?, updated_at = now()
		FROM ci_providers p
		WHERE t.deleted_at IS NULL AND t.registered_repository_id = '' AND p.id = t.ci_provider_id
		  AND lower(p.forge) = lower(?)
		  AND ((lower(p.forge) IN ('github', 'forgejo') AND lower(COALESCE(t.subject_repository, '')) = ?)
		    OR (lower(p.forge) = 'gitlab' AND lower(COALESCE(t.subject_project_path, '')) = ?))`,
		repo.ID, repo.Provider, path, path).Error
}

func (d *sqlRepositoryDao) ExpirePending(ctx context.Context, c repoverify.Context, emit func(context.Context, string) error) ([]string, error) {
	if c.Mode != repoverify.ModeEnforce {
		return nil, nil
	}
	var pending []*Repository
	if err := (*d.sessionFactory).New(ctx).Where("verification_state = ?", repoverify.StatePending).
		Order("created_at, id").Find(&pending).Error; err != nil {
		return nil, fmt.Errorf("list pending repositories: %w", err)
	}
	var expired []string
	var errs []error
	for _, r := range pending {
		if repoverify.EffectiveState(registrationOf(r), c) != repoverify.StateExpired {
			continue
		}
		changed, err := d.expireOne(ctx, r.ID, emit)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if changed {
			expired = append(expired, r.ID)
		}
	}
	return expired, errors.Join(errs...)
}

// detachedTimeout bounds a write that runs in its own transaction, detached
// from any request transaction in the caller's context.
const detachedTimeout = 10 * time.Second

// writeWithEvent runs write for the registration id and, when it changed a
// row, emits the update event of id, in one transaction of its own. A failed
// event rolls the write back, so the next pass tries the row again; a request
// transaction in ctx that rolls back (a refused report) does not discard the
// stored write. what names the write in errors.
func (d *sqlRepositoryDao) writeWithEvent(ctx context.Context, id, what string, write func(*gorm.DB) *gorm.DB, emit func(context.Context, string) error) (changed bool, err error) {
	// A fresh context carries no request transaction and no request TxResult;
	// ctx still bounds the wait.
	detached, cancel := context.WithTimeout(context.Background(), detachedTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	txCtx, err := db.NewContext(detached, *d.sessionFactory)
	if err != nil {
		return false, fmt.Errorf("open the %s transaction of repository %s: %w", what, id, err)
	}
	defer func() {
		if err != nil {
			db.MarkForRollback(txCtx, err)
		}
		if resolveErr := db.ResolveErr(txCtx); resolveErr != nil && err == nil {
			changed, err = false, fmt.Errorf("commit the %s of repository %s: %w", what, id, resolveErr)
		}
	}()
	result := write((*d.sessionFactory).New(txCtx))
	if result.Error != nil {
		return false, fmt.Errorf("%s of repository %s: %w", what, id, result.Error)
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	if err := emit(txCtx, id); err != nil {
		return false, fmt.Errorf("emit the %s event of repository %s: %w", what, id, err)
	}
	return true, nil
}

// expireOne stores Expired for the Pending registration id and emits its
// update event in one transaction of its own (PLAT-DATA-38.09).
func (d *sqlRepositoryDao) expireOne(ctx context.Context, id string, emit func(context.Context, string) error) (bool, error) {
	return d.writeWithEvent(ctx, id, "expiry", func(g2 *gorm.DB) *gorm.DB {
		return g2.Model(&Repository{}).
			Where("id = ? AND verification_state = ? AND deleted_at IS NULL", id, repoverify.StatePending).
			Updates(map[string]interface{}{
				"verification_state": repoverify.StateExpired, "verification_reason": repoverify.ReasonExpired,
				"pull_request_number": nil, "pull_request_url": nil,
				"pull_request_title": nil, "pull_request_author": nil,
			})
	}, emit)
}

// BackfillChallenges gives every live registration with no challenge its own
// challenge, and the state Pending when it has none, and emits its update
// event in the same transaction. Such a row is written by an API server from
// before the verification migration during a rolling upgrade (PLAT-DATT-01.04).
// It returns the ids that it changed; a failure of one row does not stop the
// others.
func (d *sqlRepositoryDao) BackfillChallenges(ctx context.Context, emit func(context.Context, string) error) ([]string, error) {
	var ids []string
	if err := (*d.sessionFactory).New(ctx).
		Raw("SELECT id FROM repositories WHERE challenge = '' AND deleted_at IS NULL ORDER BY created_at, id").
		Scan(&ids).Error; err != nil {
		return nil, fmt.Errorf("list repositories with no challenge: %w", err)
	}
	var changed []string
	var errs []error
	for _, id := range ids {
		challenge, err := repoverify.NewChallenge()
		if err != nil {
			return changed, errors.Join(append(errs, err)...)
		}
		ok, err := d.writeWithEvent(ctx, id, "challenge backfill", func(g2 *gorm.DB) *gorm.DB {
			return g2.Exec(`UPDATE repositories SET challenge = ?,
				verification_state = CASE WHEN verification_state = '' THEN ? ELSE verification_state END,
				verification_reason = CASE WHEN verification_state = '' THEN ? ELSE verification_reason END
				WHERE id = ? AND challenge = '' AND deleted_at IS NULL`,
				challenge, repoverify.StatePending, repoverify.ReasonAwaitingProof, id)
		}, emit)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if ok {
			changed = append(changed, id)
		}
	}
	return changed, errors.Join(errs...)
}

// registrationOf is the repoverify view of a stored Repository.
func registrationOf(r *Repository) repoverify.Registration {
	return repoverify.Registration{
		ID: r.ID, CreatedAt: r.CreatedAt, URL: r.Url, Provider: r.Provider,
		Registrant: r.Registrant, OwnerCount: len(repoverify.ParseOwners(r.Owners)),
		State: r.VerificationState, Reason: r.VerificationReason,
		ForgeRepositoryID: r.ForgeRepositoryID, ForgeFullName: r.ForgeFullName, VerifiedAt: r.VerifiedAt,
	}
}
