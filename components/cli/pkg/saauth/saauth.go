// Package saauth lets hsctl authenticate as a PlatformServiceAccount with a
// client ID and client secret (specs/platform/platform-service-accounts.spec.md,
// PLAT-PSA-16). It plugs into the generated code through the hooks that code
// offers (config.SetStore and connection.SetTokenProviderFactory), so no
// generated file is edited.
//
// There are two modes:
//   - Saved login: 'hsctl login --client-id ... --client-secret-file ...' keeps
//     the client secret in the mode-0600 configuration file.
//   - Environment: HSCTL_URL, HSCTL_CLIENT_ID and HSCTL_CLIENT_SECRET. Nothing
//     is read from or written to the configuration file.
//
// A PlatformServiceAccount has no refresh token. hsctl asks for a new token
// with the client credentials when the current one is about to expire.
package saauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/oidc"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

const (
	// ManagementScope is the only scope requested for a HyperShell API token.
	ManagementScope = "hypershell-api-access"

	EnvURL          = "HSCTL_URL"
	EnvClientID     = "HSCTL_CLIENT_ID"
	EnvClientSecret = "HSCTL_CLIENT_SECRET"

	// renewMargin is how long before expiry a new token is requested.
	renewMargin = 30 * time.Second

	authModeKey         = "auth_mode"
	authModeCredentials = "client_credentials"
	clientSecretKey     = "client_secret"
	maxResponseBytes    = 1 << 20
)

// ErrCredentialsRejected is returned when the token endpoint refuses the
// client ID and client secret.
// hsctl cannot tell the causes apart before it has a token, so the message
// names all of them, including an imported account, which has no client
// secret (PLAT-PSA-16).
var ErrCredentialsRejected = errors.New("the issuer rejected the client credentials: the client secret is wrong or was regenerated, the service account is disabled or deleted, or the client ID belongs to an imported account, which has no client secret (CI that acts as an imported account gets its tokens from the CI token broker)")

// ErrScopeNotAllowed means the issuer does not offer the requested scope to
// this client.
var ErrScopeNotAllowed = errors.New("the issuer does not allow the scope for this client")

// Grant performs a Client Credentials grant for exactly one scope.
func Grant(ctx context.Context, issuer, clientID, clientSecret, scope string, insecure bool) (*oidc.Tokens, error) {
	client := oidc.NewClient(issuer, clientID, insecure)
	endpoints, err := client.Discover(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"scope":         {scope},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoints.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := client.HTTP.Do(request)
	if err != nil {
		// A transport error can quote the request; never let it carry the form.
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
		}
		return nil, fmt.Errorf("request to the issuer failed: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("can't read the issuer response: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		var failure struct {
			Code        string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &failure)
		switch failure.Code {
		case "invalid_client", "unauthorized_client":
			return nil, ErrCredentialsRejected
		case "invalid_scope":
			return nil, fmt.Errorf("%w: %q", ErrScopeNotAllowed, scope)
		case "":
			return nil, fmt.Errorf("the issuer returned status %d", response.StatusCode)
		}
		return nil, fmt.Errorf("the issuer refused the token request: %s", failure.Code)
	}
	var tokens oidc.Tokens
	if err := json.Unmarshal(body, &tokens); err != nil {
		return nil, errors.New("can't parse the issuer response")
	}
	if tokens.AccessToken == "" {
		return nil, errors.New("the issuer response has no access token")
	}
	return &tokens, nil
}

// EnvMode reports whether the environment selects a PlatformServiceAccount.
func EnvMode() bool {
	return os.Getenv(EnvClientID) != "" && os.Getenv(EnvClientSecret) != ""
}

// Install registers the configuration store and the token provider. Call it
// once at startup, before any command runs.
func Install() {
	s := &store{}
	config.SetStore(s)
	connection.SetTokenProviderFactory(s.tokenProvider)
}

// store is the configuration store hsctl uses. For a human login it behaves
// like the default file store. For a PlatformServiceAccount login it also
// keeps the client secret next to the generated fields.
type store struct {
	mu  sync.Mutex
	env *config.Config
}

func (s *store) Load() (*config.Config, error) {
	if EnvMode() {
		return s.loadEnv()
	}
	cfg, _, err := readFile()
	return cfg, err
}

// Save writes the configuration. The saved client secret survives only while
// the configuration still describes the same PlatformServiceAccount login.
// A logout, a browser login and a token-file login all drop it.
func (s *store) Save(cfg *config.Config) error {
	if EnvMode() {
		return nil
	}
	previous, secret, err := readFile()
	if err != nil {
		return err
	}
	if secret == "" || cfg.AccessToken == "" || cfg.RefreshToken != "" || cfg.ClientID == "" || cfg.ClientID != previous.ClientID {
		secret = ""
	}
	return writeFile(cfg, secret)
}

func (s *store) loadEnv() (*config.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.env == nil || s.env.AccessTokenExpiring(renewMargin) {
		apiURL := os.Getenv(EnvURL)
		if apiURL == "" {
			return nil, fmt.Errorf("%s is required when %s and %s are set", EnvURL, EnvClientID, EnvClientSecret)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cfg, err := login(ctx, apiURL, os.Getenv(EnvClientID), os.Getenv(EnvClientSecret), false)
		if err != nil {
			return nil, fmt.Errorf("can't authenticate with %s and %s: %w", EnvClientID, EnvClientSecret, err)
		}
		s.env = cfg
	}
	copied := *s.env
	return &copied, nil
}

func (s *store) tokenProvider(cfg *config.Config) connection.TokenProvider {
	if EnvMode() {
		return providerFunc(func() (string, error) {
			current, err := s.loadEnv()
			if err != nil {
				return "", err
			}
			return current.AccessToken, nil
		})
	}
	saved, secret, err := readFile()
	if err != nil || secret == "" || saved.ClientID != cfg.ClientID {
		return connection.NewConfigTokenProvider(cfg)
	}
	var mu sync.Mutex
	return providerFunc(func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if !cfg.AccessTokenExpiring(renewMargin) {
			return cfg.AccessToken, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		tokens, err := Grant(ctx, cfg.IssuerURL, cfg.ClientID, secret, ManagementScope, cfg.Insecure)
		if err != nil {
			return "", err
		}
		cfg.AccessToken, cfg.ExpiresAt = tokens.AccessToken, tokens.ExpiresAt(time.Now())
		if err := writeFile(cfg, secret); err != nil {
			return "", fmt.Errorf("got a new token but can't save it: %w", err)
		}
		return cfg.AccessToken, nil
	})
}

type providerFunc func() (string, error)

func (f providerFunc) GetToken() (string, error) { return f() }

// login discovers the issuer from the API and requests a management token.
func login(ctx context.Context, apiURL, clientID, clientSecret string, insecure bool) (*config.Config, error) {
	issuer, baseURL, err := oidc.DiscoverAPI(ctx, apiURL, urls.APIPrefix, insecure)
	if err != nil {
		return nil, fmt.Errorf("API login discovery failed: %w", err)
	}
	tokens, err := Grant(ctx, issuer, clientID, clientSecret, ManagementScope, insecure)
	if err != nil {
		return nil, err
	}
	return &config.Config{
		AccessToken: tokens.AccessToken,
		URL:         baseURL,
		Insecure:    insecure,
		IssuerURL:   strings.TrimRight(issuer, "/"),
		ClientID:    clientID,
		ExpiresAt:   tokens.ExpiresAt(time.Now()),
	}, nil
}

// SaveLogin logs in and saves the session, with the client secret, to the
// mode-0600 configuration file.
func SaveLogin(ctx context.Context, apiURL, clientID, clientSecret string, insecure bool) error {
	cfg, err := login(ctx, apiURL, clientID, clientSecret, insecure)
	if err != nil {
		return err
	}
	if previous, _, err := readFile(); err == nil {
		cfg.Pager = previous.Pager
	}
	return writeFile(cfg, clientSecret)
}

// Active reports whether the current login is a PlatformServiceAccount, and
// its client ID.
func Active() (string, bool) {
	if EnvMode() {
		return os.Getenv(EnvClientID), true
	}
	cfg, secret, err := readFile()
	if err != nil || secret == "" || cfg.AccessToken == "" {
		return "", false
	}
	return cfg.ClientID, true
}

// readFile returns the saved configuration and, for a PlatformServiceAccount
// login, its client secret. A missing file is an empty configuration.
func readFile() (*config.Config, string, error) {
	file, err := config.Location()
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) || (err == nil && len(data) == 0) {
		return &config.Config{}, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("can't read config file '%s': %v", file, err)
	}
	cfg := &config.Config{}
	var extra map[string]any
	// The parse error is not wrapped: it could quote part of the file.
	if json.Unmarshal(data, cfg) != nil || json.Unmarshal(data, &extra) != nil {
		return nil, "", fmt.Errorf("can't parse config file '%s'", file)
	}
	secret := ""
	if extra[authModeKey] == authModeCredentials {
		secret, _ = extra[clientSecretKey].(string)
	}
	return cfg, secret, nil
}

func writeFile(cfg *config.Config, secret string) error {
	file, err := config.Location()
	if err != nil {
		return err
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("can't marshal config: %v", err)
	}
	if secret != "" {
		fields := map[string]any{}
		if err := json.Unmarshal(data, &fields); err != nil {
			return fmt.Errorf("can't marshal config: %v", err)
		}
		fields[authModeKey], fields[clientSecretKey] = authModeCredentials, secret
		if data, err = json.Marshal(fields); err != nil {
			return fmt.Errorf("can't marshal config: %v", err)
		}
	}
	var indented []byte
	if indented, err = indent(data); err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("can't create directory %s: %v", dir, err)
	}
	// Write a private temporary file and rename it, so the file that holds the
	// secret is never readable by others and never half written.
	temporary, err := os.CreateTemp(dir, ".hsctl-config-*")
	if err != nil {
		return fmt.Errorf("can't write file '%s': %v", file, err)
	}
	defer os.Remove(temporary.Name())
	err = temporary.Chmod(0600)
	if err == nil {
		_, err = temporary.Write(indented)
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temporary.Name(), file)
	}
	if err != nil {
		return fmt.Errorf("can't write file '%s': %v", file, err)
	}
	return nil
}

func indent(data []byte) ([]byte, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("can't marshal config: %v", err)
	}
	return json.MarshalIndent(value, "", "  ")
}
