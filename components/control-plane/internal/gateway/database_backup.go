package gateway

import (
	"context"
	"database/sql"
	"fmt"
)

// GatewayDatabaseRole returns the PostgreSQL role (and database) name of a
// gateway, gw_<gatewayID>. Objects in the gateway database are owned by it.
func GatewayDatabaseRole(gatewayID string) string { return gatewayDBName(gatewayID) }

// OpenGatewayDatabase opens a short-lived admin connection to the gateway's own
// database gw_<gatewayID> (not the admin maintenance database), for the gateway
// backup and restore (specs/platform/gateway-backup-restore.spec.md, GTW-BKP-05,
// GTW-BKP-11). The admin credentials are re-read from the mounted Secret on every
// call. The pool is pinned to one connection. The returned release func is
// non-nil on every return path.
func OpenGatewayDatabase(ctx context.Context, cfg DatabaseConfig, gatewayID string) (*sql.DB, func(), error) {
	noop := func() {}
	if gatewayID == "" {
		return nil, noop, fmt.Errorf("gateway ID is required to open its database")
	}
	creds, err := readAdminCredentials(cfg.AdminCredentialsDir)
	if err != nil {
		return nil, noop, fmt.Errorf("read admin credentials: %w", err)
	}
	tenant := *creds
	tenant.dbname = gatewayDBName(gatewayID)
	db, release, err := openAdminConn(ctx, &tenant)
	if err != nil {
		return nil, noop, wrapAdminConnError(err)
	}
	return db, release, nil
}

// GatewayDatabaseExists reports whether database gw_<gatewayID> exists on the
// gateway database server (a restore leftover check, GTW-BKP-10 step 6).
func GatewayDatabaseExists(ctx context.Context, cfg DatabaseConfig, gatewayID string) (bool, error) {
	if gatewayID == "" {
		return false, fmt.Errorf("gateway ID is required to check its database")
	}
	creds, err := readAdminCredentials(cfg.AdminCredentialsDir)
	if err != nil {
		return false, fmt.Errorf("read admin credentials: %w", err)
	}
	db, release, err := openAdminConn(ctx, creds)
	if err != nil {
		return false, wrapAdminConnError(err)
	}
	defer release()
	var exists bool
	if err := db.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", gatewayDBName(gatewayID),
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("check database existence for gateway %s: %s", gatewayID, redactDriverError(err))
	}
	return exists, nil
}
