package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// TestDedicatedRouteCreatorRoleSeedIsIdempotent proves the new built-in role
// migration (2026102812000002) creates gateway:dedicated-route-creator with the
// expected built-in properties and that re-running it is a no-op: an existing row
// short-circuits, so the migration is safe on every environment, including one
// where the runtime seed already inserted the role.
//
// It lives in the internal test package to reach the unexported migration, and uses
// plain assertions because importing the shared test helper would close an import
// cycle (the helper imports this plugin). The environment and its database are
// initialized by the package TestMain.
func TestDedicatedRouteCreatorRoleSeedIsIdempotent(t *testing.T) {
	env := environments.Environment()
	if env == nil || env.Database.SessionFactory == nil {
		t.Fatal("test environment is not initialized")
	}
	session := env.Database.SessionFactory.New(context.Background())

	// The migration ran at startup, so clear the row first: that exercises the
	// create path here and the idempotent path on the second run. The delete is
	// unscoped because the unique name index counts soft-deleted rows too.
	if err := session.Unscoped().Where("name = ?", RoleGatewayDedicatedRouteCreator).Delete(&Role{}).Error; err != nil {
		t.Fatalf("clear the seeded role: %s", err)
	}

	migration := migrationAddGatewayDedicatedRouteCreatorRole()
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("first migration run: %s", err)
	}
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("second migration run must be a no-op: %s", err)
	}

	var seeded []Role
	if err := session.Where("name = ?", RoleGatewayDedicatedRouteCreator).Find(&seeded).Error; err != nil {
		t.Fatalf("read the seeded role: %s", err)
	}
	if len(seeded) != 1 {
		t.Fatalf("seeded role rows = %d, want exactly 1", len(seeded))
	}
	role := seeded[0]
	if !role.BuiltIn {
		t.Error("seeded role must be built-in")
	}
	if role.DisplayName == nil || *role.DisplayName == "" {
		t.Error("seeded role must have a display name")
	}
	if role.Description == nil ||
		!strings.Contains(*role.Description, "dedicated per-gateway route") ||
		!strings.Contains(*role.Description, "rate-limited") {
		t.Errorf("seeded role description must explain the entitlement and the rate-limit rationale, got %v", role.Description)
	}
	if role.Permissions == nil || !strings.Contains(*role.Permissions, "request_dedicated_route") {
		t.Errorf("seeded role permissions must carry the marker permission, got %v", role.Permissions)
	}

	// The runtime seed list covers the same role, so an environment that seeds
	// through SeedRoles (a fresh database) ends in the same state.
	found := false
	for _, seed := range builtInRoleSeeds {
		if seed.Name == RoleGatewayDedicatedRouteCreator {
			found = true
		}
	}
	if !found {
		t.Errorf("builtInRoleSeeds must include %s", RoleGatewayDedicatedRouteCreator)
	}

	// The entitlement is JWT-synced (assigned through the identity provider) for
	// the same reason platform:admin and gateway:creator are: its bindings are
	// reconciled from the caller's realm roles.
	if !JWTSyncedRoles[RoleGatewayDedicatedRouteCreator] {
		t.Errorf("%s must be JWT-synced", RoleGatewayDedicatedRouteCreator)
	}
}

// TestRemoveOperatorWorkspaceCreatorRole proves the removal migration deletes
// the retired gateway:operator-workspace-creator role together with its
// bindings, leaves other bindings alone, and is safe to re-run.
func TestRemoveOperatorWorkspaceCreatorRole(t *testing.T) {
	env := environments.Environment()
	if env == nil || env.Database.SessionFactory == nil {
		t.Fatal("test environment is not initialized")
	}
	session := env.Database.SessionFactory.New(context.Background())
	const retired = "gateway:operator-workspace-creator"

	// Re-create the retired role through its original seed migration, as a
	// deployment that ran it before the removal would have it.
	if err := session.Unscoped().Where("name = ?", retired).Delete(&Role{}).Error; err != nil {
		t.Fatalf("clear the retired role: %s", err)
	}
	if err := migrationAddGatewayOperatorWorkspaceCreatorRole().Migrate(session); err != nil {
		t.Fatalf("seed the retired role: %s", err)
	}
	var seeded Role
	if err := session.Where("name = ?", retired).First(&seeded).Error; err != nil {
		t.Fatalf("read the seeded role: %s", err)
	}
	var kept Role
	if err := session.Where("name = ?", RoleGatewayCreator).First(&kept).Error; err != nil {
		t.Fatalf("read %s: %s", RoleGatewayCreator, err)
	}
	retiredBinding, keptBinding := api.NewID(), api.NewID()
	for _, b := range []struct{ id, roleID string }{{retiredBinding, seeded.ID}, {keptBinding, kept.ID}} {
		if err := session.Exec("INSERT INTO role_bindings (id, created_at, updated_at, role_id, scope) VALUES (?, now(), now(), ?, 'global')", b.id, b.roleID).Error; err != nil {
			t.Fatalf("insert binding: %s", err)
		}
	}
	t.Cleanup(func() {
		session.Exec("DELETE FROM role_bindings WHERE id IN (?, ?)", retiredBinding, keptBinding)
	})

	migration := migrationRemoveGatewayOperatorWorkspaceCreatorRole()
	for run := 1; run <= 2; run++ {
		if err := migration.Migrate(session); err != nil {
			t.Fatalf("removal migration run %d: %s", run, err)
		}
	}

	count := func(query string, args ...interface{}) int64 {
		var n int64
		if err := session.Raw(query, args...).Scan(&n).Error; err != nil {
			t.Fatalf("count: %s", err)
		}
		return n
	}
	if n := count("SELECT count(*) FROM roles WHERE name = ?", retired); n != 0 {
		t.Errorf("retired role rows = %d, want 0", n)
	}
	if n := count("SELECT count(*) FROM role_bindings WHERE id = ?", retiredBinding); n != 0 {
		t.Errorf("bindings of the retired role = %d, want 0", n)
	}
	if n := count("SELECT count(*) FROM role_bindings WHERE id = ?", keptBinding); n != 1 {
		t.Errorf("binding of %s = %d, want 1 (untouched)", RoleGatewayCreator, n)
	}
	for _, seed := range builtInRoleSeeds {
		if seed.Name == retired {
			t.Errorf("builtInRoleSeeds must not include %s", retired)
		}
	}
	if JWTSyncedRoles[retired] {
		t.Errorf("%s must not be JWT-synced", retired)
	}
}

// TestClusterTargetingRoleSeedIsIdempotent proves the built-in role migration
// creates gateway:cluster-targeting with the expected built-in properties, that
// re-running it is a no-op, that the runtime seed list covers it, and that it is
// JWT-synced (SEC-RBAC-34).
// Verifies: SEC-RBAC-34.05
func TestClusterTargetingRoleSeedIsIdempotent(t *testing.T) {
	env := environments.Environment()
	if env == nil || env.Database.SessionFactory == nil {
		t.Fatal("test environment is not initialized")
	}
	session := env.Database.SessionFactory.New(context.Background())

	if err := session.Unscoped().Where("name = ?", RoleGatewayClusterTargeting).Delete(&Role{}).Error; err != nil {
		t.Fatalf("clear the seeded role: %s", err)
	}

	migration := migrationAddGatewayClusterTargetingRole()
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("first migration run: %s", err)
	}
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("second migration run must be a no-op: %s", err)
	}

	var seeded []Role
	if err := session.Where("name = ?", RoleGatewayClusterTargeting).Find(&seeded).Error; err != nil {
		t.Fatalf("read the seeded role: %s", err)
	}
	if len(seeded) != 1 {
		t.Fatalf("seeded role rows = %d, want exactly 1", len(seeded))
	}
	role := seeded[0]
	if !role.BuiltIn {
		t.Error("seeded role must be built-in")
	}
	if role.Description == nil || !strings.Contains(*role.Description, "cluster_id") {
		t.Errorf("seeded role description must explain the entitlement, got %v", role.Description)
	}
	if role.Permissions == nil || !strings.Contains(*role.Permissions, "target_cluster") {
		t.Errorf("seeded role permissions must carry the marker permission, got %v", role.Permissions)
	}

	found := false
	for _, seed := range builtInRoleSeeds {
		if seed.Name == RoleGatewayClusterTargeting {
			found = true
		}
	}
	if !found {
		t.Errorf("builtInRoleSeeds must include %s", RoleGatewayClusterTargeting)
	}
	if !JWTSyncedRoles[RoleGatewayClusterTargeting] {
		t.Errorf("%s must be JWT-synced", RoleGatewayClusterTargeting)
	}
}

// TestFleetReaderRoleSeedIsIdempotent proves the built-in role migration creates
// fleet:reader with the expected built-in properties, that re-running it is a
// no-op, that the runtime seed list covers it, and that it is JWT-synced
// (SEC-RBAC-29 / OBS-PRB-06).
func TestFleetReaderRoleSeedIsIdempotent(t *testing.T) {
	env := environments.Environment()
	if env == nil || env.Database.SessionFactory == nil {
		t.Fatal("test environment is not initialized")
	}
	session := env.Database.SessionFactory.New(context.Background())

	if err := session.Unscoped().Where("name = ?", RoleFleetReader).Delete(&Role{}).Error; err != nil {
		t.Fatalf("clear the seeded role: %s", err)
	}

	migration := migrationAddFleetReaderRole()
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("first migration run: %s", err)
	}
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("second migration run must be a no-op: %s", err)
	}

	var seeded []Role
	if err := session.Where("name = ?", RoleFleetReader).Find(&seeded).Error; err != nil {
		t.Fatalf("read the seeded role: %s", err)
	}
	if len(seeded) != 1 {
		t.Fatalf("seeded role rows = %d, want exactly 1", len(seeded))
	}
	role := seeded[0]
	if !role.BuiltIn {
		t.Error("seeded role must be built-in")
	}
	if role.DisplayName == nil || *role.DisplayName != "Fleet Reader" {
		t.Errorf("seeded role display name = %v, want \"Fleet Reader\"", role.DisplayName)
	}
	if role.Description == nil ||
		!strings.Contains(*role.Description, "fleet-wide") ||
		!strings.Contains(*role.Description, "read-only") {
		t.Errorf("seeded role description must name its read-only fleet-wide scope, got %v", role.Description)
	}
	if role.Permissions == nil ||
		!strings.Contains(*role.Permissions, "read") ||
		!strings.Contains(*role.Permissions, "list") {
		t.Errorf("seeded role permissions must carry the read/list markers, got %v", role.Permissions)
	}

	found := false
	for _, seed := range builtInRoleSeeds {
		if seed.Name == RoleFleetReader {
			found = true
		}
	}
	if !found {
		t.Errorf("builtInRoleSeeds must include %s", RoleFleetReader)
	}

	if !JWTSyncedRoles[RoleFleetReader] {
		t.Errorf("%s must be JWT-synced", RoleFleetReader)
	}
}

// Verifies: SEC-RBAC-30
// The platform-policy:admin seed is additive, idempotent,
// built-in, and not JWT-synced.
func TestMigrationAddPlatformPolicyAdminRoleIsIdempotent(t *testing.T) {
	env := environments.Environment()
	if env == nil || env.Database.SessionFactory == nil {
		t.Fatal("test environment is not initialized")
	}
	session := env.Database.SessionFactory.New(context.Background())
	if err := session.Unscoped().Where("name = ?", RolePlatformPolicyAdmin).Delete(&Role{}).Error; err != nil {
		t.Fatalf("clear the seeded role: %s", err)
	}
	migration := migrationAddPlatformPolicyAdminRole()
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("first migration run: %s", err)
	}
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("second migration run must be a no-op: %s", err)
	}
	var seeded []Role
	if err := session.Where("name = ?", RolePlatformPolicyAdmin).Find(&seeded).Error; err != nil {
		t.Fatalf("read the seeded role: %s", err)
	}
	if len(seeded) != 1 || !seeded[0].BuiltIn {
		t.Fatalf("want exactly one built-in %s row, got %+v", RolePlatformPolicyAdmin, seeded)
	}
	if seeded[0].Permissions == nil || !strings.Contains(*seeded[0].Permissions, "platform_gateway_policies") {
		t.Errorf("seeded permissions must name platform_gateway_policies, got %v", seeded[0].Permissions)
	}
	found := false
	for _, seed := range builtInRoleSeeds {
		if seed.Name == RolePlatformPolicyAdmin {
			found = true
		}
	}
	if !found {
		t.Errorf("builtInRoleSeeds must include %s", RolePlatformPolicyAdmin)
	}
	if JWTSyncedRoles[RolePlatformPolicyAdmin] {
		t.Errorf("%s must not be JWT-synced", RolePlatformPolicyAdmin)
	}
}

// Verifies: SEC-RBAC-37
// The dashboard:viewer seed is additive, idempotent, built-in, listed in the
// runtime seed list, and JWT-synced.
func TestMigrationAddDashboardViewerRoleIsIdempotent(t *testing.T) {
	env := environments.Environment()
	if env == nil || env.Database.SessionFactory == nil {
		t.Fatal("test environment is not initialized")
	}
	session := env.Database.SessionFactory.New(context.Background())
	if err := session.Unscoped().Where("name = ?", RoleDashboardViewer).Delete(&Role{}).Error; err != nil {
		t.Fatalf("clear the seeded role: %s", err)
	}
	migration := migrationAddDashboardViewerRole()
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("first migration run: %s", err)
	}
	if err := migration.Migrate(session); err != nil {
		t.Fatalf("second migration run must be a no-op: %s", err)
	}
	var seeded []Role
	if err := session.Where("name = ?", RoleDashboardViewer).Find(&seeded).Error; err != nil {
		t.Fatalf("read the seeded role: %s", err)
	}
	if len(seeded) != 1 || !seeded[0].BuiltIn {
		t.Fatalf("want exactly one built-in %s row, got %+v", RoleDashboardViewer, seeded)
	}
	if seeded[0].DisplayName == nil || *seeded[0].DisplayName != dashboardViewerDisplayName {
		t.Errorf("seeded display name = %v, want %q", seeded[0].DisplayName, dashboardViewerDisplayName)
	}
	if seeded[0].Permissions == nil || !strings.Contains(*seeded[0].Permissions, "managed_clusters") {
		t.Errorf("seeded permissions must name managed_clusters, got %v", seeded[0].Permissions)
	}
	found := false
	for _, seed := range builtInRoleSeeds {
		if seed.Name == RoleDashboardViewer {
			found = true
		}
	}
	if !found {
		t.Errorf("builtInRoleSeeds must include %s", RoleDashboardViewer)
	}
	if !JWTSyncedRoles[RoleDashboardViewer] {
		t.Errorf("%s must be JWT-synced", RoleDashboardViewer)
	}
}
