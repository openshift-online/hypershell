package main

import (
	"context"
	"fmt"

	"github.com/openshift-online/hypershell/components/api-server/pkg/forgeid"
	pkgenv "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// startForgeIdentity checks the forge lookup settings and starts the backfill
// of stored matchers without immutable forge IDs (PLAT-DATA-25,
// PLAT-CITT-04). A missing or invalid setting fails the start, and the error
// names the setting. It is serve-only; the migrate command never calls it.
func startForgeIdentity(env *pkgenv.Env) error {
	if err := forgeid.Configure(); err != nil {
		return fmt.Errorf("forge identity settings: %w", err)
	}
	// The database is initialized after PreRunE, so the store reads the
	// session factory through its pointer and the first run waits for it.
	store := forgeid.NewSQLBackfillStore(&env.Database.SessionFactory)
	forgeid.StartBackfill(context.Background(), store, forgeid.Default(), forgeid.BackfillInterval, store.Ready)
	return nil
}
