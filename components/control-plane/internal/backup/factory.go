package backup

import (
	"fmt"
	"net/http"
	"time"
)

// NewStore returns the S3-compatible backup store of cfg.
func NewStore(cfg *Config) (ObjectStore, error) {
	if !cfg.Enabled() {
		return nil, fmt.Errorf("backup store is not configured")
	}
	return NewS3Store(cfg.Endpoint, cfg.Region, cfg.Bucket, cfg.StoreCredentialsDir, &http.Client{Timeout: 60 * time.Second})
}

// NewControllerKEK returns the KEK that seals controller items (GTW-BKP-07).
func NewControllerKEK(cfg *Config) (KEK, error) {
	switch cfg.KEKProvider {
	case KEKProviderSecret:
		return NewSecretFileKEK(cfg.KEKDir), nil
	case KEKProviderKeyProtect:
		return NewKeyProtectKEK(KeyProtectConfig{
			URL:         cfg.KeyProtectURL,
			InstanceID:  cfg.KeyProtectInstanceID,
			KeyID:       cfg.KeyProtectKeyID,
			IAMTokenURL: cfg.IAMTokenURL,
			ProfileID:   cfg.ControllerProfileID,
			TokenFile:   cfg.ControllerIAMTokenFile,
			HTTPClient:  &http.Client{Timeout: 30 * time.Second},
		}), nil
	default:
		return nil, fmt.Errorf("unknown KEK provider %q", cfg.KEKProvider)
	}
}
