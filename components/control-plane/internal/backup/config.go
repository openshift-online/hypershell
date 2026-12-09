package backup

// KEK providers (GTW-BKP-04).
const (
	KEKProviderKeyProtect = "keyprotect"
	KEKProviderSecret     = "secret"
)

// Mounted paths (GTW-BKP-04). The controller re-reads them for every backup or
// restore.
const (
	DefaultStoreCredentialsDir = "/etc/hypershell/backup-store"
	DefaultKEKDir              = "/etc/hypershell/backup-kek"
	DefaultAgentKEKDir         = "/etc/hypershell/backup-agent-kek"
	// DefaultControllerIAMTokenFile is the controller's projected
	// ServiceAccount token of audience "iam", exchanged through its trusted
	// profile for an IAM token in "keyprotect" mode.
	DefaultControllerIAMTokenFile = "/var/run/secrets/hypershell/iam/token"

	StoreAccessKeyIDFile     = "access_key_id"
	StoreSecretAccessKeyFile = "secret_access_key"
)

// Config is the backup store and KEK configuration of one controller
// (GTW-BKP-04). A zero Bucket means the controller has no backup store.
type Config struct {
	Bucket   string
	Endpoint string
	Region   string
	// StoreCredentialsDir holds access_key_id and secret_access_key.
	StoreCredentialsDir string

	KEKProvider string

	KeyProtectURL        string
	KeyProtectInstanceID string
	KeyProtectKeyID      string
	AgentKeyProtectKeyID string
	IAMTokenURL          string
	ControllerProfileID  string
	AgentProfileID       string
	// ControllerIAMTokenFile is the controller's projected token (audience
	// iam) for the trusted-profile exchange in "keyprotect" mode.
	ControllerIAMTokenFile string

	AgentEgressCIDRs []string

	// KEKDir and AgentKEKDir hold the "secret" mode keys (file kek).
	KEKDir      string
	AgentKEKDir string
}

// Enabled reports whether the controller has a backup store.
func (c *Config) Enabled() bool {
	return c != nil && c.Bucket != ""
}
