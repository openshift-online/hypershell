package ciTrusts

import (
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func mockMigrationDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	g2, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return g2, mock
}

var tableLookupSQL = regexp.QuoteMeta(`SELECT to_regclass('gateways') IS NOT NULL AND to_regclass('ci_providers') IS NOT NULL`)

// The one-time tombstone of the CITrusts of deleted Gateways runs only when the
// gateways and ci_providers tables exist. A binary that links this plugin
// without them has nothing to tombstone, and its migrations must not fail.
// Verifies: PLAT-CITR-29
func TestMigrationTombstoneTrustsOfDeletedGateways_SkipsWithoutTables(t *testing.T) {
	g2, mock := mockMigrationDB(t)
	mock.ExpectQuery(tableLookupSQL).WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(false))

	if err := migrationTombstoneTrustsOfDeletedGateways().Migrate(g2); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// Verifies: PLAT-CITR-29
func TestMigrationTombstoneTrustsOfDeletedGateways_RunsWithTables(t *testing.T) {
	g2, mock := mockMigrationDB(t)
	mock.ExpectQuery(tableLookupSQL).WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(true))
	mock.ExpectExec(regexp.QuoteMeta(TombstoneTrustsOfDeletedGatewaysSQL)).WillReturnResult(sqlmock.NewResult(0, 2))

	if err := migrationTombstoneTrustsOfDeletedGateways().Migrate(g2); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
