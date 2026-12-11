package ciProviders

import (
	"context"
	"database/sql/driver"
	stderrors "errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

// mockSessionFactory hands out sessions on a sqlmock connection, so the SQL
// that the DAO sends can be checked without a database.
type mockSessionFactory struct {
	db.SessionFactory
	g2 *gorm.DB
}

func (f mockSessionFactory) New(ctx context.Context) *gorm.DB {
	return f.g2.Session(&gorm.Session{Context: ctx})
}

// recordingMatcher accepts every statement in order and records its SQL.
type recordingMatcher struct {
	mu  sync.Mutex
	sql []string
}

func (m *recordingMatcher) Match(_, actual string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sql = append(m.sql, actual)
	return nil
}

func mockDao(t *testing.T, matcher sqlmock.QueryMatcher) (CIProviderDao, sqlmock.Sqlmock) {
	t.Helper()
	conn, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	g2, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var factory db.SessionFactory = mockSessionFactory{g2: g2}
	return NewCIProviderDao(&factory), mock
}

var providerColumns = []string{"id", "created_at", "updated_at", "deleted_at", "name", "forge", "issuer", "jwks_url", "audience", "idp_alias", "status_idp_alias", "conditions"}

func providerRow(conditions string) *sqlmock.Rows {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	return sqlmock.NewRows(providerColumns).AddRow("prov-1", now, now, nil, "github", "github",
		"https://issuer.example", "https://example.test/jwks", "hypershell", "patched-alias", "github-actions", conditions)
}

// anyTime matches the updated_at argument.
type anyTime struct{}

func (anyTime) Match(v driver.Value) bool {
	_, ok := v.(time.Time)
	return ok
}

// The status write reads the row FOR UPDATE and writes only the columns it
// changes, in one transaction, so it cannot undo a concurrent PATCH of
// idp_alias and two status writers serialize on the row lock.
// Verifies: PLAT-DATA-24
func TestUpdateLockedLocksTheRowAndWritesOnlyTheChangedColumns(t *testing.T) {
	dao, mock := mockDao(t, sqlmock.QueryMatcherEqual)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT * FROM "ci_providers" WHERE id = $1 AND "ci_providers"."deleted_at" IS NULL LIMIT $2 FOR UPDATE`).
		WithArgs("prov-1", 1).WillReturnRows(providerRow("[]"))
	mock.ExpectExec(`UPDATE "ci_providers" SET "conditions"=$1,"updated_at"=$2 WHERE id = $3 AND "ci_providers"."deleted_at" IS NULL`).
		WithArgs(`[{"type":"A"}]`, anyTime{}, "prov-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	item, changed, err := dao.UpdateLocked(context.Background(), "prov-1", func(current *CIProvider) (map[string]interface{}, error) {
		if current.IdpAlias != "patched-alias" {
			t.Errorf("apply saw idp_alias %q, want the stored value", current.IdpAlias)
		}
		current.Conditions = `[{"type":"A"}]`
		return map[string]interface{}{"conditions": current.Conditions}, nil
	})
	if err != nil || !changed {
		t.Fatalf("UpdateLocked = changed %t, err %v; want a change", changed, err)
	}
	if item.Conditions != `[{"type":"A"}]` || item.IdpAlias != "patched-alias" {
		t.Fatalf("item = %+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// A status write that changes nothing makes no UPDATE, and an error from
// apply rolls the transaction back.
// Verifies: PLAT-DATA-24
func TestUpdateLockedWritesNothingWithoutAChange(t *testing.T) {
	t.Run("no change", func(t *testing.T) {
		dao, mock := mockDao(t, sqlmock.QueryMatcherRegexp)
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(`FOR UPDATE`)).WillReturnRows(providerRow("[]"))
		mock.ExpectCommit()
		_, changed, err := dao.UpdateLocked(context.Background(), "prov-1", func(*CIProvider) (map[string]interface{}, error) {
			return map[string]interface{}{}, nil
		})
		if err != nil || changed {
			t.Fatalf("UpdateLocked = changed %t, err %v; want no change", changed, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("apply error", func(t *testing.T) {
		dao, mock := mockDao(t, sqlmock.QueryMatcherRegexp)
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(`FOR UPDATE`)).WillReturnRows(providerRow("[]"))
		mock.ExpectRollback()
		boom := stderrors.New("boom")
		_, changed, err := dao.UpdateLocked(context.Background(), "prov-1", func(*CIProvider) (map[string]interface{}, error) {
			return nil, boom
		})
		if !stderrors.Is(err, boom) || changed {
			t.Fatalf("UpdateLocked = changed %t, err %v; want the apply error", changed, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("not found", func(t *testing.T) {
		dao, mock := mockDao(t, sqlmock.QueryMatcherRegexp)
		mock.ExpectBegin()
		mock.ExpectQuery(regexp.QuoteMeta(`FOR UPDATE`)).WillReturnRows(sqlmock.NewRows(providerColumns))
		mock.ExpectRollback()
		_, _, err := dao.UpdateLocked(context.Background(), "prov-1", func(*CIProvider) (map[string]interface{}, error) {
			t.Error("apply called for a missing row")
			return nil, nil
		})
		if !stderrors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("err = %v, want ErrRecordNotFound", err)
		}
	})
}

// Replace (the REST PATCH write) never writes the status columns, so a PATCH
// built from a row read before a status write cannot restore a stale status.
// Verifies: PLAT-DATA-24
func TestReplaceDoesNotWriteStatusColumns(t *testing.T) {
	matcher := &recordingMatcher{}
	dao, mock := mockDao(t, matcher)
	mock.ExpectBegin()
	mock.ExpectExec("update").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	stale := "stale-alias"
	provider := &CIProvider{Meta: api.Meta{ID: "prov-1"}, Name: "github", Forge: "github", Issuer: "https://issuer.example",
		JwksUrl: "https://example.test/jwks", Audience: "hypershell", IdpAlias: "patched-alias",
		StatusIdpAlias: &stale, Conditions: `[{"type":"Stale"}]`}
	if _, err := dao.Replace(context.Background(), provider); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	var update string
	for _, statement := range matcher.sql {
		if strings.HasPrefix(statement, "UPDATE") {
			update = statement
		}
	}
	if update == "" {
		t.Fatalf("no UPDATE sent; statements: %v", matcher.sql)
	}
	if !strings.Contains(update, `"idp_alias"=`) || !strings.Contains(update, `"jwks_url"=`) {
		t.Fatalf("UPDATE %q does not write the spec columns", update)
	}
	if strings.Contains(update, `"conditions"`) || strings.Contains(update, `"status_idp_alias"`) {
		t.Fatalf("UPDATE %q writes a status column", update)
	}
}
