package gateways

import (
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func reactivationMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

var roleCheckQuery = regexp.QuoteMeta(`SELECT count(*) FROM roles WHERE id = $1 AND deleted_at IS NULL AND name IN ($2,$3,$4)`)

// Verifies: SEC-RBAC-38.03
// A restore may bind only gateway roles: a role_id that resolves to any other
// role, such as platform:admin, is refused before anything is written.
func TestCheckRestoredRolesRefusesNonGatewayRoles(t *testing.T) {
	db, mock := reactivationMockDB(t)
	mock.ExpectQuery(roleCheckQuery).
		WithArgs("role-owner", "gateway:owner", "gateway:admin", "gateway:viewer").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(roleCheckQuery).
		WithArgs("role-platform-admin", "gateway:owner", "gateway:admin", "gateway:viewer").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	err := checkRestoredRoles(db, []ReactivatedRoleBinding{
		{ID: "rb-1", RoleID: "role-owner", Scope: "gateway", UserID: "u1", GatewayID: "gw-1"},
		{ID: "rb-2", RoleID: "role-platform-admin", Scope: "gateway", UserID: "u1", GatewayID: "gw-1"},
	})
	if !errors.Is(err, ErrRestoredBindingRefused) {
		t.Fatalf("err = %v, want ErrRestoredBindingRefused", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// A binding ID whose row exists with another gateway, role, or user is refused,
// never overwritten or duplicated.
func TestRestoreRoleBindingRefusesAForeignID(t *testing.T) {
	db, mock := reactivationMockDB(t)
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE role_bindings SET deleted_at = NULL`)).
		WithArgs("rb-1", "gw-1", "role-owner", "u1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM role_bindings WHERE id = $1`)).
		WithArgs("rb-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	_, err := restoreRoleBinding(db, "gw-1", ReactivatedRoleBinding{ID: "rb-1", RoleID: "role-owner", Scope: "gateway", UserID: "u1", GatewayID: "gw-1"})
	if !errors.Is(err, ErrRestoredBindingRefused) {
		t.Fatalf("err = %v, want ErrRestoredBindingRefused", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// A binding whose row is gone undeletes the gateway's soft-deleted row with the
// same role and user rather than inserting a new one.
func TestRestoreRoleBindingPrefersTheGatewaysDeletedRow(t *testing.T) {
	db, mock := reactivationMockDB(t)
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE role_bindings SET deleted_at = NULL`)).
		WithArgs("rb-1", "gw-1", "role-owner", "u1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM role_bindings WHERE id = $1`)).
		WithArgs("rb-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM role_bindings`)).
		WithArgs("gw-1", "role-owner", "u1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("rb-old"))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE role_bindings SET deleted_at = NULL, updated_at = now() WHERE id = $1`)).
		WithArgs("rb-old").
		WillReturnResult(sqlmock.NewResult(0, 1))

	id, err := restoreRoleBinding(db, "gw-1", ReactivatedRoleBinding{ID: "rb-1", RoleID: "role-owner", Scope: "gateway", UserID: "u1", GatewayID: "gw-1"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "rb-old" {
		t.Fatalf("restored id = %q, want rb-old", id)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
