// Package ciBroker serves the CI token broker, POST /api/hypershell/v1/ci/token
// (PLAT-CITR-17). The broker verifies a CI run's OIDC token against a
// CIProvider, matches it against a Ready CITrust or a federated credential of
// an imported PlatformServiceAccount, and only then asks Keycloak for a
// HyperShell token. The application core (Broker) depends only on the ports in
// ports.go; the adapters (database, Keycloak, Kubernetes, log, metrics) are
// wired in plugin.go.
package ciBroker

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/repourl"
)

// Settings of PLAT-CITR-19 and PLAT-CITT-02.
const (
	EnvClientID              = "HYPERSHELL_CI_BROKER_CLIENT_ID"
	EnvAssertionTokenFile    = "HYPERSHELL_CI_BROKER_ASSERTION_TOKEN_FILE"
	EnvAccountNamespace      = "HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE"
	EnvTelemetryRepositories = "HYPERSHELL_CI_BROKER_TELEMETRY_REPOSITORIES"
	EnvPublicClient          = "HYPERSHELL_CI_BROKER_PUBLIC_CLIENT"

	defaultClientID = "ci-federation"
)

// Config is the broker configuration, read once at start (PLAT-CITR-19).
type Config struct {
	// ClientID is the federation client ID.
	ClientID string
	// AssertionTokenFile is the projected service-account token file sent as
	// the federation client's assertion. It is re-read for every request.
	AssertionTokenFile string
	// AccountNamespace holds the account ServiceAccounts. Empty disables the
	// PlatformServiceAccount path.
	AccountNamespace string
	// TelemetryRepositories are the normalized allowlisted Repository URLs.
	TelemetryRepositories []string
	// PublicClient is the transitional setting of PLAT-CITT-02.
	PublicClient bool
	// Issuer is the realm issuer, derived from the API server's JWT issuer.
	Issuer string
	// TokenEndpoint is <Issuer>/protocol/openid-connect/token.
	TokenEndpoint string
}

// Enabled reports whether the broker serves requests (PLAT-CITR-19,
// PLAT-CITT-02).
func (c Config) Enabled() bool { return c.AssertionTokenFile != "" || c.PublicClient }

// AccountPathEnabled reports whether the PlatformServiceAccount path is on.
func (c Config) AccountPathEnabled() bool { return c.Enabled() && c.AccountNamespace != "" }

var rfc1123Label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// ParseConfig reads the broker settings through getenv. issuer is the API
// server's configured JWT issuer. readFile reads the assertion token file to
// check that it exists and is not empty; the content is not kept. Every
// error names the setting at fault, and the caller fails the start.
func ParseConfig(getenv func(string) string, issuer string, readFile func(string) ([]byte, error)) (Config, error) {
	cfg := Config{ClientID: strings.TrimSpace(getenv(EnvClientID))}
	if cfg.ClientID == "" {
		cfg.ClientID = defaultClientID
	}

	switch v := strings.TrimSpace(getenv(EnvPublicClient)); v {
	case "", "false":
	case "true":
		cfg.PublicClient = true
	default:
		return Config{}, fmt.Errorf("%s must be true or false", EnvPublicClient)
	}

	if path := strings.TrimSpace(getenv(EnvAssertionTokenFile)); path != "" {
		content, err := readFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("%s: cannot read the token file: %w", EnvAssertionTokenFile, err)
		}
		if strings.TrimSpace(string(content)) == "" {
			return Config{}, fmt.Errorf("%s: the token file is empty", EnvAssertionTokenFile)
		}
		cfg.AssertionTokenFile = path
	}

	if ns := strings.TrimSpace(getenv(EnvAccountNamespace)); ns != "" {
		if len(ns) > 63 || !rfc1123Label.MatchString(ns) {
			return Config{}, fmt.Errorf("%s must be a Kubernetes namespace name (an RFC 1123 label)", EnvAccountNamespace)
		}
		cfg.AccountNamespace = ns
	}

	for _, entry := range strings.Split(getenv(EnvTelemetryRepositories), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		u, err := url.Parse(entry)
		if err != nil || u.Scheme != "https" || u.Host == "" || strings.Trim(u.Path, "/") == "" {
			return Config{}, fmt.Errorf("%s: entry %q is not an https URL with a host and a path", EnvTelemetryRepositories, entry)
		}
		normalized, err := repourl.Normalize(entry)
		if err != nil {
			return Config{}, fmt.Errorf("%s: entry %q is not a valid repository URL", EnvTelemetryRepositories, entry)
		}
		cfg.TelemetryRepositories = append(cfg.TelemetryRepositories, normalized)
	}

	cfg.Issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	if cfg.Enabled() {
		u, err := url.Parse(cfg.Issuer)
		// The token endpoint gets the CI token, the client assertion and the
		// account ServiceAccount token, and PLAT-CITR-24 assumes TLS on it,
		// so the issuer must be https.
		if cfg.Issuer == "" || err != nil || u.Scheme != "https" || u.Host == "" {
			// Name the setting that turned the broker on.
			setting := EnvAssertionTokenFile
			if cfg.AssertionTokenFile == "" {
				setting = EnvPublicClient
			}
			return Config{}, fmt.Errorf("%s: the CI token broker needs the API server JWT issuer (--jwt-issuer), an https URL, to derive the Keycloak token endpoint", setting)
		}
		cfg.TokenEndpoint = cfg.Issuer + "/protocol/openid-connect/token"
	}
	return cfg, nil
}

// telemetryAllowed reports whether repositoryURL is on the allowlist,
// compared as Repository URLs (ASCII case-insensitive, PLAT-DATA-10).
func (c Config) telemetryAllowed(repositoryURL string) bool {
	if repositoryURL == "" {
		return false
	}
	key := repourl.Key(repositoryURL)
	for _, entry := range c.TelemetryRepositories {
		if repourl.Key(entry) == key {
			return true
		}
	}
	return false
}
