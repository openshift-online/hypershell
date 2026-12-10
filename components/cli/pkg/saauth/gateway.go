package saauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/openshift-online/hypershell/components/cli/pkg/gatewayconnect"
	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// GatewayScopePrefix starts the name of a gateway scope. The scope of a gateway
// is this prefix followed by the gateway's OIDC client ID.
const GatewayScopePrefix = "hs-gw-"

// ErrNotServiceAccount means the current login is not a PlatformServiceAccount.
var ErrNotServiceAccount = errors.New("the current login is not a platform service account")

// ErrNoGatewayAccess means the account holds no role on the gateway.
var ErrNoGatewayAccess = errors.New("the service account has no access to that gateway: ask a gateway owner to grant it a role, and wait a few seconds after a new grant")

// GatewayToken is a token for exactly one gateway (PLAT-PSA-17).
type GatewayToken struct {
	AccessToken     string `json:"access_token"`
	ExpiresAt       int64  `json:"expires_at"`
	Issuer          string `json:"issuer"`
	Audience        string `json:"audience"`
	GatewayEndpoint string `json:"gateway_endpoint"`
	// ClientID is the service-account client. It is not part of the printed
	// token object.
	ClientID string `json:"-"`
}

// credentials returns what a Client Credentials grant of the current login
// needs.
func credentials(ctx context.Context) (issuer, clientID, secret string, insecure bool, err error) {
	if EnvMode() {
		apiURL := os.Getenv(EnvURL)
		if apiURL == "" {
			return "", "", "", false, fmt.Errorf("%s is required when %s and %s are set", EnvURL, EnvClientID, EnvClientSecret)
		}
		cfg, err := login(ctx, apiURL, os.Getenv(EnvClientID), os.Getenv(EnvClientSecret), false)
		if err != nil {
			return "", "", "", false, err
		}
		return cfg.IssuerURL, cfg.ClientID, os.Getenv(EnvClientSecret), false, nil
	}
	cfg, saved, err := readFile()
	if err != nil {
		return "", "", "", false, err
	}
	if saved == "" || cfg.AccessToken == "" {
		return "", "", "", false, ErrNotServiceAccount
	}
	return cfg.IssuerURL, cfg.ClientID, saved, cfg.Insecure, nil
}

// RequestGatewayToken performs a Client Credentials grant with only the
// gateway scope of gw. The client secret goes to the issuer of the login,
// never to an address taken from the gateway.
func RequestGatewayToken(ctx context.Context, gw gatewayconnect.Gateway) (*GatewayToken, error) {
	issuer, clientID, secret, insecure, err := credentials(ctx)
	if err != nil {
		return nil, err
	}
	if gw.ClientID == "" || gw.Audience == "" || gw.Issuer == "" {
		return nil, errors.New("the gateway has no OIDC client yet; wait until it is ready")
	}
	if strings.TrimRight(gw.Issuer, "/") != strings.TrimRight(issuer, "/") {
		return nil, fmt.Errorf("the gateway uses issuer %s, but this login uses %s", gw.Issuer, issuer)
	}
	tokens, err := Grant(ctx, issuer, clientID, secret, GatewayScopePrefix+gw.ClientID, insecure)
	if errors.Is(err, ErrScopeNotAllowed) {
		return nil, ErrNoGatewayAccess
	}
	if err != nil {
		return nil, err
	}
	if !hasAudience(tokens.AccessToken, gw.Audience) {
		return nil, ErrNoGatewayAccess
	}
	return &GatewayToken{
		AccessToken: tokens.AccessToken, ExpiresAt: tokens.ExpiresAt(time.Now()),
		Issuer: strings.TrimRight(issuer, "/"), Audience: gw.Audience, GatewayEndpoint: gw.Endpoint,
		ClientID: clientID,
	}, nil
}

// hasAudience reports whether the access token names audience. The token is
// not verified here: the gateway verifies it.
func hasAudience(accessToken, audience string) bool {
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Audience any `json:"aud"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return false
	}
	switch value := claims.Audience.(type) {
	case string:
		return value == audience
	case []any:
		for _, item := range value {
			if item == audience {
				return true
			}
		}
	}
	return false
}

var localGatewayName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// OpenShellGatewayDir returns the directory the OpenShell CLI reads for the
// gateway registered under name, for the current operating-system user.
func OpenShellGatewayDir(name string) (string, error) {
	if !localGatewayName.MatchString(name) {
		return "", fmt.Errorf("local gateway name %q may contain only letters, digits, '.', '_' and '-'; pass --name", name)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("can't find the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "openshell", "gateways", name), nil
}

// RegisterWithOpenShell writes the OpenShell CLI registration of the gateway
// under name: metadata.json and oidc_token.json, both mode 0600. Each file is
// replaced atomically, so an OpenShell command that starts at the same moment
// reads the old or the new file, never half of one.
func RegisterWithOpenShell(name string, token *GatewayToken) (string, error) {
	dir, err := OpenShellGatewayDir(name)
	if err != nil {
		return "", err
	}
	if token.GatewayEndpoint == "" {
		return "", errors.New("the gateway has no endpoint yet; wait until it is ready")
	}
	// The openshell CLI needs a full URL; the API may return host:port only.
	endpoint := token.GatewayEndpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("can't create %s: %w", dir, err)
	}
	metadata, err := json.MarshalIndent(map[string]any{
		"name":             name,
		"gateway_endpoint": endpoint,
		"is_remote":        true,
		"gateway_port":     endpointPort(endpoint),
		"auth_mode":        "oidc",
		"oidc_issuer":      token.Issuer,
		"oidc_client_id":   token.ClientID,
	}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := WritePrivateFile(filepath.Join(dir, "metadata.json"), metadata); err != nil {
		return "", err
	}
	if err := writeOpenShellToken(dir, token); err != nil {
		return "", err
	}
	return dir, nil
}

func writeOpenShellToken(dir string, token *GatewayToken) error {
	data, err := json.MarshalIndent(map[string]any{
		"access_token": token.AccessToken,
		"issuer":       token.Issuer,
		"client_id":    token.ClientID,
		"expires_at":   token.ExpiresAt,
	}, "", "  ")
	if err != nil {
		return err
	}
	return WritePrivateFile(filepath.Join(dir, "oidc_token.json"), data)
}

func endpointPort(endpoint string) int {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return 443
	}
	if port, err := strconv.Atoi(parsed.Port()); err == nil {
		return port
	}
	if parsed.Scheme == "http" {
		return 80
	}
	return 443
}

// WritePrivateFile replaces path atomically with data, mode 0600.
func WritePrivateFile(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("can't write %s: %w", path, err)
	}
	defer func() { _ = os.Remove(temporary.Name()) }()
	err = temporary.Chmod(0o600)
	if err == nil {
		_, err = temporary.Write(append(data, '\n'))
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("can't write %s: %w", path, err)
	}
	return nil
}

// GatewayTokenFor reads the gateway from the API and requests a gateway token
// for it.
func GatewayTokenFor(ctx context.Context, gatewayID string) (gatewayconnect.Gateway, *GatewayToken, error) {
	if _, active := Active(); !active {
		return gatewayconnect.Gateway{}, nil, ErrNotServiceAccount
	}
	body, status, err := psa.Call(http.MethodGet, urls.GatewayPath(gatewayID), nil, nil, http.StatusOK)
	// The API hides a gateway the account holds no role on.
	if status == http.StatusNotFound {
		return gatewayconnect.Gateway{}, nil, fmt.Errorf("gateway %s was not found, or %w", gatewayID, ErrNoGatewayAccess)
	}
	if err != nil {
		return gatewayconnect.Gateway{}, nil, fmt.Errorf("can't read the gateway: %w", err)
	}
	gateway, err := gatewayconnect.Describe(body)
	if err != nil {
		return gatewayconnect.Gateway{}, nil, err
	}
	token, err := RequestGatewayToken(ctx, gateway)
	return gateway, token, err
}
