package repoverify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"gorm.io/gorm"
)

// SettingsTable holds the one row with the enforcement start (PLAT-DATA-44,
// "Enforcement start"). The repositories migration creates it.
const SettingsTable = "repository_verification_settings"

// settingsRowID is the id of the one row of SettingsTable.
const settingsRowID = "singleton"

var (
	startMu     sync.Mutex
	startCached *time.Time
)

// URLLockKey is the transaction-scoped advisory lock key of the repository
// url: every Repository uniqueness check and its write, every move to
// Verified with its CITrust link, and every CITrust repository lookup take it
// (PLAT-DATA-10, PLAT-DATA-42). The value is the ASCII bytes of "repourl".
const URLLockKey int64 = 0x7265706f75726c

// Sessions opens database sessions. *db.SessionFactory satisfies it: New
// binds the request transaction carried by ctx, if any, and a context with no
// transaction gives an autocommit session.
type Sessions interface {
	New(ctx context.Context) *gorm.DB
}

// storeTimeout bounds the detached statement that stores the enforcement start.
const storeTimeout = 10 * time.Second

// EnsureEnforcementStart stores now as the enforcement start unless a value is
// stored, in one atomic statement, and returns the stored value. Concurrent
// replicas and restarts keep the first value (PLAT-DATA-44.02).
//
// The store runs on its own autocommit session, detached from any request
// transaction in ctx: a request that rolls back cannot discard a start that
// this replica has cached. The value is cached only after it is read back
// committed.
func EnsureEnforcementStart(ctx context.Context, sessions Sessions) (time.Time, error) {
	startMu.Lock()
	defer startMu.Unlock()
	if startCached != nil {
		return *startCached, nil
	}
	// A fresh context carries no request transaction; ctx still bounds the wait.
	detached, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	db := sessions.New(detached)
	if err := db.WithContext(detached).Exec(
		"INSERT INTO "+SettingsTable+" (id, enforcement_start) VALUES (?, ?) ON CONFLICT (id) DO NOTHING",
		settingsRowID, time.Now().UTC()).Error; err != nil {
		return time.Time{}, fmt.Errorf("store the enforcement start: %w", err)
	}
	start, err := loadEnforcementStart(detached, db)
	if err != nil {
		return time.Time{}, err
	}
	if start == nil {
		return time.Time{}, errors.New("the enforcement start was not stored")
	}
	startCached = start
	return *start, nil
}

// LoadEnforcementStart returns the stored enforcement start, or nil.
func LoadEnforcementStart(ctx context.Context, db *gorm.DB) (*time.Time, error) {
	startMu.Lock()
	defer startMu.Unlock()
	if startCached != nil {
		t := *startCached
		return &t, nil
	}
	start, err := loadEnforcementStart(ctx, db)
	if err != nil {
		return nil, err
	}
	if start != nil {
		startCached = start
	}
	return start, nil
}

func loadEnforcementStart(ctx context.Context, db *gorm.DB) (*time.Time, error) {
	var rows []struct{ EnforcementStart time.Time }
	if err := db.WithContext(ctx).Raw(
		"SELECT enforcement_start FROM "+SettingsTable+" WHERE id = ?", settingsRowID).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("read the enforcement start: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	t := rows[0].EnforcementStart.UTC()
	return &t, nil
}

// ResetEnforcementStartCacheForTest forgets the cached enforcement start, for
// tests that reset the database.
func ResetEnforcementStartCacheForTest() {
	startMu.Lock()
	defer startMu.Unlock()
	startCached = nil
}

// LoadContext returns the computation context of the current settings. It
// reads on read, which may be a request transaction. In enforce, when no start
// is stored yet, it stores one through EnsureEnforcementStart on a detached
// session, so a read never runs in enforce without a committed start.
func LoadContext(ctx context.Context, read *gorm.DB, sessions Sessions) (Context, error) {
	c := Context{Mode: Current().Mode(), Now: time.Now().UTC()}
	start, err := LoadEnforcementStart(ctx, read)
	if err != nil {
		return Context{}, err
	}
	if start == nil && c.Mode == ModeEnforce {
		stored, err := EnsureEnforcementStart(ctx, sessions)
		if err != nil {
			return Context{}, err
		}
		start = &stored
	}
	c.EnforcementStart = start
	return c, nil
}

type registrationRow struct {
	ID                 string
	CreatedAt          time.Time
	URL                string `gorm:"column:url"`
	Provider           string
	Registrant         string
	Owners             string
	VerificationState  string
	VerificationReason string
	ForgeRepositoryID  string
	ForgeFullName      string
	VerifiedAt         *time.Time
}

// LoadRegistrations reads every non-deleted Repository as a Registration.
func LoadRegistrations(ctx context.Context, db *gorm.DB) ([]Registration, error) {
	var rows []registrationRow
	if err := db.WithContext(ctx).Raw(`SELECT id, created_at, url, provider,
		COALESCE(registrant, '') AS registrant, COALESCE(owners, '') AS owners,
		COALESCE(verification_state, '') AS verification_state,
		COALESCE(verification_reason, '') AS verification_reason,
		COALESCE(forge_repository_id, '') AS forge_repository_id,
		COALESCE(forge_full_name, '') AS forge_full_name, verified_at
		FROM repositories WHERE deleted_at IS NULL ORDER BY created_at, id`).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("read repositories: %w", err)
	}
	out := make([]Registration, 0, len(rows))
	for _, r := range rows {
		out = append(out, Registration{
			ID: r.ID, CreatedAt: r.CreatedAt, URL: r.URL, Provider: r.Provider,
			Registrant: r.Registrant, OwnerCount: len(ParseOwners(r.Owners)),
			State: r.VerificationState, Reason: r.VerificationReason,
			ForgeRepositoryID: r.ForgeRepositoryID, ForgeFullName: r.ForgeFullName, VerifiedAt: r.VerifiedAt,
		})
	}
	return out, nil
}

// StatusOf returns the computed status of the non-deleted Repository id.
// found is false when there is none.
func StatusOf(ctx context.Context, db *gorm.DB, sessions Sessions, id string) (Status, bool, error) {
	c, err := LoadContext(ctx, db, sessions)
	if err != nil {
		return Status{}, false, err
	}
	all, err := LoadRegistrations(ctx, db)
	if err != nil {
		return Status{}, false, err
	}
	st, ok := Compute(all, c)[id]
	return st, ok, nil
}

// ParseOwners decodes the stored owners column (a JSON array of usernames).
// An empty or unreadable value is no owner.
func ParseOwners(raw string) []string {
	if raw == "" {
		return nil
	}
	var owners []string
	if err := json.Unmarshal([]byte(raw), &owners); err != nil {
		return nil
	}
	return owners
}
