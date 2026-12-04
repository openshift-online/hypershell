package urls

const (
	APIPrefix           = "/api/hypershell/v1"
	GatewaysPath        = APIPrefix + "/gateways"
	GatewayBackupsPath  = APIPrefix + "/gateway_backups"
	GatewayRestoresPath = APIPrefix + "/gateway_restores"
	ManagedClustersPath = APIPrefix + "/managed_clusters"
	RolesPath           = APIPrefix + "/roles"
	RoleBindingsPath    = APIPrefix + "/role_bindings"
	UsersPath           = APIPrefix + "/users"
)

func GatewayPath(id string) string {
	return GatewaysPath + "/" + id
}

func GatewayBackupPath(id string) string {
	return GatewayBackupsPath + "/" + id
}

func GatewayRestorePath(id string) string {
	return GatewayRestoresPath + "/" + id
}

func ManagedClusterPath(id string) string {
	return ManagedClustersPath + "/" + id
}

func RolePath(id string) string {
	return RolesPath + "/" + id
}

func RoleBindingPath(id string) string {
	return RoleBindingsPath + "/" + id
}

func UserPath(id string) string {
	return UsersPath + "/" + id
}
