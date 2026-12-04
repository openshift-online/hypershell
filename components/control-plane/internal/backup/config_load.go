package backup

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
)

// Backup settings (GTW-BKP-04).
const (
	EnvStoreBucket          = "HYPERSHELL_BACKUP_STORE_BUCKET"
	EnvStoreEndpoint        = "HYPERSHELL_BACKUP_STORE_ENDPOINT"
	EnvStoreRegion          = "HYPERSHELL_BACKUP_STORE_REGION"
	EnvKEKProvider          = "HYPERSHELL_BACKUP_KEK_PROVIDER"
	EnvKeyProtectURL        = "HYPERSHELL_BACKUP_KEYPROTECT_URL"
	EnvKeyProtectInstanceID = "HYPERSHELL_BACKUP_KEYPROTECT_INSTANCE_ID"
	EnvKeyProtectKeyID      = "HYPERSHELL_BACKUP_KEYPROTECT_KEY_ID"
	EnvAgentKeyProtectKeyID = "HYPERSHELL_BACKUP_AGENT_KEYPROTECT_KEY_ID"
	EnvIAMTokenURL          = "HYPERSHELL_BACKUP_IAM_TOKEN_URL"
	EnvControllerProfileID  = "HYPERSHELL_BACKUP_CONTROLLER_PROFILE_ID"
	EnvAgentProfileID       = "HYPERSHELL_BACKUP_AGENT_PROFILE_ID"
	EnvAgentEgressCIDRs     = "HYPERSHELL_BACKUP_AGENT_EGRESS_CIDRS"
	EnvStoreCredentialsDir  = "HYPERSHELL_BACKUP_STORE_CREDENTIALS_DIR"
	EnvKEKDir               = "HYPERSHELL_BACKUP_KEK_DIR"
	EnvAgentKEKDir          = "HYPERSHELL_BACKUP_AGENT_KEK_DIR"
	EnvIAMTokenFile         = "HYPERSHELL_BACKUP_IAM_TOKEN_FILE"
	EnvCapabilities         = "HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES"
)

// LoadConfig reads and validates the backup settings (GTW-BKP-04). It returns
// one error naming every missing or invalid setting. Errors never contain
// secret values.
func LoadConfig(getenv func(string) string, capabilities []string) (*Config, error) {
	get := func(k string) string { return strings.TrimSpace(getenv(k)) }
	orDefault := func(k, def string) string {
		if v := get(k); v != "" {
			return v
		}
		return def
	}
	cfg := &Config{
		StoreCredentialsDir:    orDefault(EnvStoreCredentialsDir, DefaultStoreCredentialsDir),
		KEKDir:                 orDefault(EnvKEKDir, DefaultKEKDir),
		AgentKEKDir:            orDefault(EnvAgentKEKDir, DefaultAgentKEKDir),
		ControllerIAMTokenFile: orDefault(EnvIAMTokenFile, DefaultControllerIAMTokenFile),
	}

	hasCapability := false
	for _, c := range capabilities {
		if strings.TrimSpace(c) == backupcontract.CapabilityGatewayBackup {
			hasCapability = true
		}
	}

	var errs []error
	bucket := get(EnvStoreBucket)
	if bucket == "" {
		if hasCapability {
			errs = append(errs, fmt.Errorf("%s advertises %s but %s is not set", EnvCapabilities, backupcontract.CapabilityGatewayBackup, EnvStoreBucket))
		}
		return cfg, errors.Join(errs...)
	}
	if !hasCapability {
		errs = append(errs, fmt.Errorf("%s is set but %s does not advertise %s", EnvStoreBucket, EnvCapabilities, backupcontract.CapabilityGatewayBackup))
	}

	cfg.Bucket = bucket
	cfg.Endpoint = get(EnvStoreEndpoint)
	cfg.Region = get(EnvStoreRegion)
	cfg.KEKProvider = get(EnvKEKProvider)
	cfg.KeyProtectURL = get(EnvKeyProtectURL)
	cfg.KeyProtectInstanceID = get(EnvKeyProtectInstanceID)
	cfg.KeyProtectKeyID = get(EnvKeyProtectKeyID)
	cfg.AgentKeyProtectKeyID = get(EnvAgentKeyProtectKeyID)
	cfg.IAMTokenURL = get(EnvIAMTokenURL)
	cfg.ControllerProfileID = get(EnvControllerProfileID)
	cfg.AgentProfileID = get(EnvAgentProfileID)

	required := func(name, value, when string) {
		if value == "" {
			errs = append(errs, fmt.Errorf("%s is required when %s", name, when))
		}
	}
	whenBucket := EnvStoreBucket + " is set"
	required(EnvStoreEndpoint, cfg.Endpoint, whenBucket)
	if cfg.Endpoint != "" {
		if err := validateHTTPURL(cfg.Endpoint); err != nil {
			errs = append(errs, fmt.Errorf("%s is invalid: %w", EnvStoreEndpoint, err))
		}
	}
	required(EnvStoreRegion, cfg.Region, whenBucket)

	if raw := get(EnvAgentEgressCIDRs); raw == "" {
		errs = append(errs, fmt.Errorf("%s is required when %s", EnvAgentEgressCIDRs, whenBucket))
	} else {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if _, _, err := net.ParseCIDR(part); err != nil {
				errs = append(errs, fmt.Errorf("%s contains an invalid CIDR %q", EnvAgentEgressCIDRs, part))
				continue
			}
			cfg.AgentEgressCIDRs = append(cfg.AgentEgressCIDRs, part)
		}
		if len(cfg.AgentEgressCIDRs) == 0 {
			errs = append(errs, fmt.Errorf("%s must name at least one CIDR", EnvAgentEgressCIDRs))
		}
	}

	errs = append(errs, checkStoreCredentials(cfg.StoreCredentialsDir)...)

	switch cfg.KEKProvider {
	case "":
		errs = append(errs, fmt.Errorf("%s is required when %s", EnvKEKProvider, whenBucket))
	case KEKProviderKeyProtect:
		when := EnvKEKProvider + " is keyprotect"
		required(EnvKeyProtectURL, cfg.KeyProtectURL, when)
		if cfg.KeyProtectURL != "" {
			if err := validateHTTPURL(cfg.KeyProtectURL); err != nil {
				errs = append(errs, fmt.Errorf("%s is invalid: %w", EnvKeyProtectURL, err))
			}
		}
		required(EnvKeyProtectInstanceID, cfg.KeyProtectInstanceID, when)
		required(EnvKeyProtectKeyID, cfg.KeyProtectKeyID, when)
		required(EnvAgentKeyProtectKeyID, cfg.AgentKeyProtectKeyID, when)
		required(EnvIAMTokenURL, cfg.IAMTokenURL, when)
		if cfg.IAMTokenURL != "" {
			if err := validateHTTPURL(cfg.IAMTokenURL); err != nil {
				errs = append(errs, fmt.Errorf("%s is invalid: %w", EnvIAMTokenURL, err))
			}
		}
		required(EnvControllerProfileID, cfg.ControllerProfileID, when)
		required(EnvAgentProfileID, cfg.AgentProfileID, when)
		if cfg.KeyProtectKeyID != "" && cfg.KeyProtectKeyID == cfg.AgentKeyProtectKeyID {
			errs = append(errs, fmt.Errorf("%s and %s must name different root keys", EnvKeyProtectKeyID, EnvAgentKeyProtectKeyID))
		}
		if info, err := os.Stat(cfg.ControllerIAMTokenFile); err != nil || info.IsDir() {
			errs = append(errs, fmt.Errorf("projected IAM token file %s (%s) is missing", cfg.ControllerIAMTokenFile, EnvIAMTokenFile))
		}
	case KEKProviderSecret:
		controllerKEK, err := ReadKEKFile(filepath.Join(cfg.KEKDir, KEKFileName))
		if err != nil {
			errs = append(errs, fmt.Errorf("the Secret hypershell-backup-kek mounted at %s is missing or invalid (%s)", cfg.KEKDir, EnvKEKDir))
		}
		agentKEK, err := ReadKEKFile(filepath.Join(cfg.AgentKEKDir, KEKFileName))
		if err != nil {
			errs = append(errs, fmt.Errorf("the Secret hypershell-backup-agent-kek mounted at %s is missing or invalid (%s)", cfg.AgentKEKDir, EnvAgentKEKDir))
		}
		// One key per sealing party (GTW-BKP-04, GTW-BKP-06): with the same
		// key the controller could unwrap provider-secrets data keys.
		if controllerKEK != nil && agentKEK != nil && subtle.ConstantTimeCompare(controllerKEK, agentKEK) == 1 {
			errs = append(errs, fmt.Errorf("the Secrets hypershell-backup-kek (%s) and hypershell-backup-agent-kek (%s) must hold different keys", EnvKEKDir, EnvAgentKEKDir))
		}
		Zero(controllerKEK)
		Zero(agentKEK)
	default:
		errs = append(errs, fmt.Errorf("%s must be %q or %q", EnvKEKProvider, KEKProviderKeyProtect, KEKProviderSecret))
	}

	if len(errs) > 0 {
		return nil, fmt.Errorf("invalid gateway backup configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

func checkStoreCredentials(dir string) []error {
	var errs []error
	for _, name := range []string{StoreAccessKeyIDFile, StoreSecretAccessKeyFile} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || strings.TrimSpace(string(raw)) == "" {
			errs = append(errs, fmt.Errorf("the Secret hypershell-backup-store mounted at %s has no %s (%s)", dir, name, EnvStoreCredentialsDir))
		}
	}
	return errs
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be an absolute http or https URL")
	}
	return nil
}
