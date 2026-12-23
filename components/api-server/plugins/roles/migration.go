package roles

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/openshift-online/hypershell/components/api-server/pkg/dbmigrate"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/db"
)

func migration() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026081112000002",
		Migrate: func(tx *gorm.DB) error {
			return dbmigrate.CreateTable(tx, &Role{})
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Migrator().DropTable(&Role{})
		},
	}
}

func migrationSeedBuiltInRoles() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026081112000004",
		Migrate: func(tx *gorm.DB) error {
			seeds := []struct {
				Name        string
				DisplayName string
				Description string
				Permissions map[string]interface{}
			}{
				{
					Name:        RolePlatformAdmin,
					DisplayName: "Platform Administrator",
					Description: "Platform-wide view and delete access for all gateways",
					Permissions: map[string]interface{}{
						"gateways": []string{"read", "delete"},
					},
				},
				{
					Name:        RoleGatewayCreator,
					DisplayName: "Gateway Creator",
					Description: "Can create gateways; auto-becomes owner on creation",
					Permissions: map[string]interface{}{
						"gateways":      []string{"create"},
						"role_bindings": []string{"create", "read", "delete", "list"},
					},
				},
				{
					Name:        RoleGatewayOwner,
					DisplayName: "Gateway Owner",
					Description: "Full CRUD on one gateway; can grant owner and viewer to others",
					Permissions: map[string]interface{}{
						"gateways":      []string{"read", "update", "delete"},
						"role_bindings": []string{"create", "read", "delete", "list"},
					},
				},
				{
					Name:        RoleGatewayViewer,
					DisplayName: "Gateway Viewer",
					Description: "Read-only access to a single gateway",
					Permissions: map[string]interface{}{
						"gateways": []string{"read"},
					},
				},
			}

			for _, seed := range seeds {
				permJSON, err := json.Marshal(seed.Permissions)
				if err != nil {
					return err
				}
				permStr := string(permJSON)
				displayName := seed.DisplayName
				description := seed.Description
				role := Role{
					Model:       db.Model{ID: api.NewID()},
					Name:        seed.Name,
					DisplayName: &displayName,
					Description: &description,
					Permissions: &permStr,
					BuiltIn:     true,
				}
				if err := tx.Create(&role).Error; err != nil {
					return err
				}
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("built_in = ?", true).Delete(&Role{}).Error
		},
	}
}

type roleSeed struct {
	Name        string
	DisplayName string
	Description string
	Permissions map[string]interface{}
}

var builtInRoleSeeds = []roleSeed{
	{
		Name:        RolePlatformAdmin,
		DisplayName: "Platform Administrator",
		Description: "Platform-wide view and delete access for all gateways",
		Permissions: map[string]interface{}{
			"gateways": []string{"read", "delete"},
		},
	},
	{
		Name:        RoleGatewayCreator,
		DisplayName: "Gateway Creator",
		Description: "Can create gateways; auto-becomes owner on creation",
		Permissions: map[string]interface{}{
			"gateways":      []string{"create"},
			"role_bindings": []string{"create", "read", "delete", "list"},
		},
	},
	{
		Name:        RoleGatewayOwner,
		DisplayName: "Gateway Owner",
		Description: "Full CRUD on one gateway; can grant owner, admin, and viewer to others",
		Permissions: map[string]interface{}{
			"gateways":         []string{"read", "update", "delete"},
			"role_bindings":    []string{"create", "read", "update", "delete", "list"},
			"service_accounts": []string{"create", "read", "delete", "list"},
		},
	},
	{
		Name:        RoleGatewayAdmin,
		DisplayName: "Gateway Admin",
		Description: "Granted administrator: read/update one gateway (no delete); can grant admin and viewer to others",
		Permissions: map[string]interface{}{
			"gateways":         []string{"read", "update"},
			"role_bindings":    []string{"create", "read", "update", "delete", "list"},
			"service_accounts": []string{"create", "read", "delete", "list"},
		},
	},
	{
		Name:        RoleGatewayViewer,
		DisplayName: "Gateway Viewer",
		Description: "Read-only access to a single gateway",
		Permissions: map[string]interface{}{
			"gateways": []string{"read"},
		},
	},
	{
		Name:        RoleGatewayDedicatedRouteCreator,
		DisplayName: "Gateway Dedicated Route Creator",
		Description: "Allows requesting a dedicated per-gateway route and certificate at gateway create; per-gateway certificates are a rate-limited resource.",
		Permissions: map[string]interface{}{
			"gateways": []string{"request_dedicated_route"},
		},
	},
	{
		Name:        RoleGatewayClusterTargeting,
		DisplayName: gatewayClusterTargetingDisplayName,
		Description: gatewayClusterTargetingDescription,
		Permissions: map[string]interface{}{
			"gateways": []string{"target_cluster"},
		},
	},
	{
		Name:        RoleCIFederationAdmin,
		DisplayName: "CI Federation Administrator",
		Description: "Authorizes registering CI OIDC forges (ci_providers) and nothing else; a least-privilege alternative to platform:admin for the CI-federation seeder.",
		Permissions: map[string]interface{}{
			"ci_providers": []string{"create", "read", "update", "delete"},
		},
	},
	{
		Name:        RoleCIFederationGrantor,
		DisplayName: "CI Federation Grantor",
		Description: "Narrow bootstrap role: authorizes creating and deleting a global ci-federation:admin RoleBinding and nothing else (SEC-RBAC-23). Lets gitops grant the CI-federation seeder its ci_providers authorization declaratively without platform:admin.",
		Permissions: map[string]interface{}{
			"role_bindings": []string{"create", "delete"},
		},
	},
	{
		Name:        RolePlatformPolicyAdmin,
		DisplayName: "Platform Policy Administrator",
		Description: "Authorizes PlatformGatewayPolicy administration (platform_gateway_policies and the platform_policy_settings enforcement toggle) and nothing else (SEC-RBAC-30); a least-privilege alternative to platform:admin for an IT or security group.",
		Permissions: map[string]interface{}{
			"platform_gateway_policies": []string{"create", "read", "update", "delete"},
			"platform_policy_settings":  []string{"read", "update"},
		},
	},
	{
		Name:        RoleFleetReader,
		DisplayName: "Fleet Reader",
		Description: "Read-only, fleet-wide gateway visibility: lists all gateways and reads any gateway, and nothing else (SEC-RBAC-29). A least-privilege alternative to platform:admin for a read-only fleet consumer such as the outside availability prober (OBS-PRB-06); confers no delete, access management, create, ManagedCluster access, or gateway login.",
		Permissions: map[string]interface{}{
			"gateways": []string{"read", "list"},
		},
	},
	{
		Name:        RoleDashboardViewer,
		DisplayName: dashboardViewerDisplayName,
		Description: dashboardViewerDescription,
		Permissions: dashboardViewerPermissions(),
	},
	{
		// Kept in lockstep with migrationSeedManagedClusterRegistrarRole
		// (2026091000000002): every built-in role is created by a migration for
		// existing databases AND listed here so a fresh database seeded through
		// SeedRoles, and a test environment re-seeded after ResetDB, ends in the
		// same state. Registration authority is JWT-direct (SEC-RBAC-16); this
		// role has no DB-binding lifecycle and is rejected by the role_bindings
		// write policy (SEC-RBAC-25).
		Name:        RoleManagedClusterRegistrar,
		DisplayName: "Managed Cluster Registrar",
		Description: "Allows a spoke control-plane to self-register via POST /managed_clusters/registration. JWT-direct: no DB binding lifecycle.",
		Permissions: map[string]interface{}{
			"managed_clusters": []string{"register"},
		},
	},
}

func migrationAddPlatformAdminRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026081812000001",
		Migrate: func(tx *gorm.DB) error {
			// Check if platform:admin role already exists
			var existing Role
			err := tx.Where("name = ?", RolePlatformAdmin).First(&existing).Error
			if err == nil {
				// Role already exists, nothing to do
				return nil
			}

			// Create platform:admin role
			permissions := map[string]interface{}{
				"gateways": []string{"read", "delete"},
			}
			permJSON, jsonErr := json.Marshal(permissions)
			if jsonErr != nil {
				return jsonErr
			}
			permStr := string(permJSON)
			displayName := "Platform Administrator"
			description := "Platform-wide view and delete access for all gateways"

			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RolePlatformAdmin,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RolePlatformAdmin).Delete(&Role{}).Error
		},
	}
}

func migrationSeedManagedClusterRegistrarRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026091000000002",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			if err := tx.Where("name = ?", RoleManagedClusterRegistrar).First(&existing).Error; err == nil {
				return nil
			}
			permissions := map[string]interface{}{
				"managed_clusters": []string{"register"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return err
			}
			permStr := string(permJSON)
			displayName := "Managed Cluster Registrar"
			description := "Allows a spoke control-plane to self-register via POST /managed_clusters/registration. JWT-direct: no DB binding lifecycle."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleManagedClusterRegistrar,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleManagedClusterRegistrar).Delete(&Role{}).Error
		},
	}
}

// migrationAddGatewayAdminRole seeds the gateway:admin built-in role
// idempotently (GTW-ACC-12). gateway:admin is a per-gateway, DB-assigned role (like
// gateway:owner and gateway:viewer); it is NOT JWT-synced. Re-running is safe,
// and no existing binding is touched.
func migrationAddGatewayAdminRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026100600000004",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			if err := tx.Where("name = ?", RoleGatewayAdmin).First(&existing).Error; err == nil {
				return nil
			}
			permissions := map[string]interface{}{
				"gateways":         []string{"read", "update"},
				"role_bindings":    []string{"create", "read", "update", "delete", "list"},
				"service_accounts": []string{"create", "read", "delete", "list"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return err
			}
			permStr := string(permJSON)
			displayName := "Gateway Admin"
			description := "Granted administrator: read/update one gateway (no delete); can grant admin and viewer to others"
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleGatewayAdmin,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleGatewayAdmin).Delete(&Role{}).Error
		},
	}
}

// migrationAddGatewayDedicatedRouteCreatorRole seeds the
// gateway:dedicated-route-creator built-in role idempotently. It is a
// platform-wide (global-scope) entitlement that gates
// GatewayCreateRequest.dedicated_route; per-gateway certificates are a rate-limited
// resource, so it is separate from gateway:creator. Like platform:admin and
// gateway:creator it is JWT-synced (assigned through the identity provider), and no
// existing binding is touched. Re-running is safe: an existing row short-circuits.
func migrationAddGatewayDedicatedRouteCreatorRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026102812000002",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RoleGatewayDedicatedRouteCreator).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			// Only a missing row means "seed it"; a real lookup failure must not be
			// swallowed into a duplicate-key create error.
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RoleGatewayDedicatedRouteCreator, lookupErr)
			}
			permissions := map[string]interface{}{
				"gateways": []string{"request_dedicated_route"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RoleGatewayDedicatedRouteCreator, err)
			}
			permStr := string(permJSON)
			displayName := "Gateway Dedicated Route Creator"
			description := "Allows requesting a dedicated per-gateway route and certificate at gateway create; per-gateway certificates are a rate-limited resource."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleGatewayDedicatedRouteCreator,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleGatewayDedicatedRouteCreator).Delete(&Role{}).Error
		},
	}
}

// migrationAddGatewayOperatorWorkspaceCreatorRole seeded the
// gateway:operator-workspace-creator built-in role, which entitled a caller to
// select the since-removed operator workspace mode at gateway create.
// migrationRemoveGatewayOperatorWorkspaceCreatorRole deletes it again; this
// migration stays so recorded migration IDs keep their history.
func migrationAddGatewayOperatorWorkspaceCreatorRole() *gormigrate.Migration {
	const retiredRoleGatewayOperatorWorkspaceCreator = "gateway:operator-workspace-creator"
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026111000000002",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", retiredRoleGatewayOperatorWorkspaceCreator).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			// Only a missing row means "seed it"; a real lookup failure must not be
			// swallowed into a duplicate-key create error.
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", retiredRoleGatewayOperatorWorkspaceCreator, lookupErr)
			}
			permissions := map[string]interface{}{
				"gateways": []string{"request_operator_workspace"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", retiredRoleGatewayOperatorWorkspaceCreator, err)
			}
			permStr := string(permJSON)
			displayName := "Gateway Operator Workspace Creator"
			description := "Allows selecting operator workspace mode at gateway create; operator mode gives a trusted external operator ownership of the gateway's workspace namespaces, so it is not granted to every gateway:creator."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        retiredRoleGatewayOperatorWorkspaceCreator,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", retiredRoleGatewayOperatorWorkspaceCreator).Delete(&Role{}).Error
		},
	}
}

const (
	gatewayClusterTargetingDisplayName = "Gateway Cluster Targeting"
	gatewayClusterTargetingDescription = "Allows sending a gateway to a chosen cluster at create: pinning by cluster_id, the managed-cluster/<name> selector, and requiring purpose/ labels. Ordinary creators place by capability selector only."
)

// migrationAddGatewayClusterTargetingRole seeds the gateway:cluster-targeting
// built-in role idempotently (SEC-RBAC-34). It is a platform-wide (global-scope)
// entitlement that gates choosing a gateway's cluster at create. Like
// gateway:dedicated-route-creator it is JWT-synced (assigned through the identity
// provider), and no existing binding is touched. Re-running is safe: an existing
// row short-circuits.
func migrationAddGatewayClusterTargetingRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026112512000001",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RoleGatewayClusterTargeting).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RoleGatewayClusterTargeting, lookupErr)
			}
			permJSON, err := json.Marshal(map[string]interface{}{"gateways": []string{"target_cluster"}})
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RoleGatewayClusterTargeting, err)
			}
			permStr := string(permJSON)
			displayName := gatewayClusterTargetingDisplayName
			description := gatewayClusterTargetingDescription
			return tx.Create(&Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleGatewayClusterTargeting,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleGatewayClusterTargeting).Delete(&Role{}).Error
		},
	}
}

// migrationAddCIFederationAdminRole seeds the ci-federation:admin built-in role
// idempotently (SEC-RBAC-21). It is a platform-wide (global-scope) entitlement
// that authorizes only the ci_providers ext kind; it is deliberately narrower
// than platform:admin so the CI-federation seeder holds least privilege. Unlike
// platform:admin and gateway:dedicated-route-creator it is NOT JWT-synced: it is
// granted through the RoleBinding API by a platform:admin, so HyperShell owns the
// authorization decision rather than delegating it to a Keycloak realm role. This
// migration only seeds the role record; no existing binding is touched.
// Re-running is safe: an existing row short-circuits.
func migrationAddCIFederationAdminRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026102912000001",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RoleCIFederationAdmin).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			// Only a missing row means "seed it"; a real lookup failure must not be
			// swallowed into a duplicate-key create error.
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RoleCIFederationAdmin, lookupErr)
			}
			permissions := map[string]interface{}{
				"ci_providers": []string{"create", "read", "update", "delete"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RoleCIFederationAdmin, err)
			}
			permStr := string(permJSON)
			displayName := "CI Federation Administrator"
			description := "Authorizes registering CI OIDC forges (ci_providers) and nothing else; a least-privilege alternative to platform:admin for the CI-federation seeder."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleCIFederationAdmin,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleCIFederationAdmin).Delete(&Role{}).Error
		},
	}
}

// migrationAddCIFederationGrantorRole seeds the ci-federation:grantor built-in
// role idempotently (SEC-RBAC-23). It is the narrow bootstrap role that authorizes
// creating/deleting a global ci-federation:admin RoleBinding and nothing else, so
// gitops can grant the CI-federation seeder its ci_providers authorization
// declaratively (via a Keycloak realm role on a bootstrap identity) instead of
// requiring platform:admin. Unlike ci-federation:admin it IS JWT-synced. This
// migration only seeds the role record; no existing binding is touched. Re-running
// is safe: an existing row short-circuits.
func migrationAddCIFederationGrantorRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026102912000002",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RoleCIFederationGrantor).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RoleCIFederationGrantor, lookupErr)
			}
			permissions := map[string]interface{}{
				"role_bindings": []string{"create", "delete"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RoleCIFederationGrantor, err)
			}
			permStr := string(permJSON)
			displayName := "CI Federation Grantor"
			description := "Narrow bootstrap role: authorizes creating and deleting a global ci-federation:admin RoleBinding and nothing else (SEC-RBAC-23)."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleCIFederationGrantor,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleCIFederationGrantor).Delete(&Role{}).Error
		},
	}
}

// migrationAddFleetReaderRole seeds the fleet:reader built-in role idempotently
// (SEC-RBAC-29). It is a platform-wide (global-scope) role that grants read-only,
// fleet-wide visibility of gateways -- listing all gateways and reading any
// gateway -- and nothing else. It exists so a read-only fleet consumer (the
// outside availability prober's workload identity foremost, OBS-PRB-06) can
// enumerate gateways and read their route_address without platform:admin, which
// additionally confers delete and access-management authority. Like platform:admin
// and gateway:dedicated-route-creator it IS JWT-synced (assigned through Keycloak),
// and no existing binding is touched. Re-running is safe: an existing row
// short-circuits.
func migrationAddFleetReaderRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026111900000001",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RoleFleetReader).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			// Only a missing row means "seed it"; a real lookup failure must not be
			// swallowed into a duplicate-key create error.
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RoleFleetReader, lookupErr)
			}
			permissions := map[string]interface{}{
				"gateways": []string{"read", "list"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RoleFleetReader, err)
			}
			permStr := string(permJSON)
			displayName := "Fleet Reader"
			// Kept identical to the builtInRoleSeeds entry so the stored role
			// metadata is the same whichever seed path runs first.
			description := "Read-only, fleet-wide gateway visibility: lists all gateways and reads any gateway, and nothing else (SEC-RBAC-29). A least-privilege alternative to platform:admin for a read-only fleet consumer such as the outside availability prober (OBS-PRB-06); confers no delete, access management, create, ManagedCluster access, or gateway login."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleFleetReader,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleFleetReader).Delete(&Role{}).Error
		},
	}
}

// migrationAddPlatformPolicyAdminRole seeds the platform-policy:admin built-in
// role idempotently (SEC-RBAC-30), mirroring the ci-federation:admin seed
// (SEC-RBAC-21). It is a platform-wide (global-scope) entitlement granted through
// the RoleBinding API by a platform:admin, not JWT-synced. This migration only
// seeds the role record; no existing binding is touched. Re-running is safe: an
// existing row short-circuits.
func migrationAddPlatformPolicyAdminRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026112310000003",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RolePlatformPolicyAdmin).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RolePlatformPolicyAdmin, lookupErr)
			}
			permissions := map[string]interface{}{
				"platform_gateway_policies": []string{"create", "read", "update", "delete"},
				"platform_policy_settings":  []string{"read", "update"},
			}
			permJSON, err := json.Marshal(permissions)
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RolePlatformPolicyAdmin, err)
			}
			permStr := string(permJSON)
			displayName := "Platform Policy Administrator"
			// Kept identical to the builtInRoleSeeds entry.
			description := "Authorizes PlatformGatewayPolicy administration (platform_gateway_policies and the platform_policy_settings enforcement toggle) and nothing else (SEC-RBAC-30); a least-privilege alternative to platform:admin for an IT or security group."
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RolePlatformPolicyAdmin,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RolePlatformPolicyAdmin).Delete(&Role{}).Error
		},
	}
}

func SeedRoles(ctx context.Context, dao RoleDao) error {
	for _, seed := range builtInRoleSeeds {
		_, err := dao.GetByName(ctx, seed.Name)
		if err == nil {
			continue
		}

		permJSON, jsonErr := json.Marshal(seed.Permissions)
		if jsonErr != nil {
			return fmt.Errorf("marshal permissions for %s: %w", seed.Name, jsonErr)
		}
		permStr := string(permJSON)
		displayName := seed.DisplayName
		description := seed.Description
		role := &Role{
			Meta:        api.Meta{ID: api.NewID()},
			Name:        seed.Name,
			DisplayName: &displayName,
			Description: &description,
			Permissions: &permStr,
			BuiltIn:     true,
		}
		if _, createErr := dao.Create(ctx, role); createErr != nil {
			return fmt.Errorf("seed role %s: %w", seed.Name, createErr)
		}
	}
	return nil
}

const (
	dashboardViewerDisplayName = "Dashboard Viewer"
	dashboardViewerDescription = "Read-only operational-dashboard access (SEC-RBAC-37): opens the platform-wide operational dashboard and reads what its panels need (list and read any gateway, list any gateway's access grants, read ManagedClusters), and nothing else. platform:admin implies it; confers no create, modify, delete, access management, or gateway login."
)

// dashboardViewerPermissions is shared by builtInRoleSeeds and
// migrationAddDashboardViewerRole so both seed paths store the same metadata.
func dashboardViewerPermissions() map[string]interface{} {
	return map[string]interface{}{
		"gateways":         []string{"read", "list"},
		"access":           []string{"list"},
		"managed_clusters": []string{"read", "list"},
		"dashboard":        []string{"view"},
	}
}

// migrationAddDashboardViewerRole seeds the dashboard:viewer built-in role
// idempotently (SEC-RBAC-37). It is a platform-wide (global-scope) role for the
// operational dashboard; platform:admin implies it. Like fleet:reader it IS
// JWT-synced (assigned through Keycloak), and no existing binding is touched.
// Re-running is safe: an existing row short-circuits.
func migrationAddDashboardViewerRole() *gormigrate.Migration {
	type Role struct {
		db.Model
		Name        string `gorm:"uniqueIndex"`
		DisplayName *string
		Description *string
		Permissions *string `gorm:"type:jsonb"`
		BuiltIn     bool
	}

	return &gormigrate.Migration{
		ID: "2026120412000001",
		Migrate: func(tx *gorm.DB) error {
			var existing Role
			lookupErr := tx.Where("name = ?", RoleDashboardViewer).First(&existing).Error
			if lookupErr == nil {
				return nil
			}
			if !stderrors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return fmt.Errorf("look up role %s: %w", RoleDashboardViewer, lookupErr)
			}
			permJSON, err := json.Marshal(dashboardViewerPermissions())
			if err != nil {
				return fmt.Errorf("marshal permissions for %s: %w", RoleDashboardViewer, err)
			}
			permStr := string(permJSON)
			displayName := dashboardViewerDisplayName
			description := dashboardViewerDescription
			role := Role{
				Model:       db.Model{ID: api.NewID()},
				Name:        RoleDashboardViewer,
				DisplayName: &displayName,
				Description: &description,
				Permissions: &permStr,
				BuiltIn:     true,
			}
			return tx.Create(&role).Error
		},
		Rollback: func(tx *gorm.DB) error {
			return tx.Where("name = ?", RoleDashboardViewer).Delete(&Role{}).Error
		},
	}
}

// migrationRemoveGatewayOperatorWorkspaceCreatorRole deletes the retired
// gateway:operator-workspace-creator role and every binding of it. The gateway
// operator workspace mode it entitled was removed, so the role grants nothing.
// The bindings go first because they reference the role by id. Rollback
// re-seeds nothing: migrationAddGatewayOperatorWorkspaceCreatorRole owns the seed.
func migrationRemoveGatewayOperatorWorkspaceCreatorRole() *gormigrate.Migration {
	const retiredRole = "gateway:operator-workspace-creator"
	return &gormigrate.Migration{
		ID: "2026121512000101",
		Migrate: func(tx *gorm.DB) error {
			if err := tx.Exec("DELETE FROM role_bindings WHERE role_id IN (SELECT id FROM roles WHERE name = ?)", retiredRole).Error; err != nil {
				return fmt.Errorf("delete bindings of role %s: %w", retiredRole, err)
			}
			if err := tx.Exec("DELETE FROM roles WHERE name = ?", retiredRole).Error; err != nil {
				return fmt.Errorf("delete role %s: %w", retiredRole, err)
			}
			return nil
		},
		Rollback: func(tx *gorm.DB) error {
			return nil
		},
	}
}
