package agent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// VaultClientConfig locates the gateway's Vault mount and the agent identity.
type VaultClientConfig struct {
	Address   string
	CAFile    string
	AuthMount string
	Role      string
	TokenFile string
	// Mount is openshell-gw/<namespace>.
	Mount      string
	HTTPClient *http.Client
}

// VaultClient speaks the Vault HTTP API as the backup agent role.
type VaultClient struct {
	address string
	mount   string
	token   string
	http    *http.Client
}

// NewVaultClient logs in through Kubernetes authentication with the projected
// token (audience vault) and returns a client for the mount.
func NewVaultClient(ctx context.Context, cfg VaultClientConfig) (*VaultClient, error) {
	client := cfg.HTTPClient
	if client == nil {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if cfg.CAFile != "" {
			pemBytes, err := os.ReadFile(cfg.CAFile)
			if err != nil {
				return nil, fmt.Errorf("read vault CA file: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pemBytes) {
				return nil, fmt.Errorf("vault CA file contains no certificate")
			}
			tlsCfg.RootCAs = pool
		}
		client = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: tlsCfg}}
	}
	jwt, err := os.ReadFile(cfg.TokenFile)
	if err != nil {
		return nil, fmt.Errorf("read vault token file: %w", err)
	}
	c := &VaultClient{address: strings.TrimRight(cfg.Address, "/"), mount: strings.Trim(cfg.Mount, "/"), http: client}
	payload, _ := json.Marshal(map[string]string{"role": cfg.Role, "jwt": strings.TrimSpace(string(jwt))})
	code, body, err := c.do(ctx, http.MethodPost, "/v1/auth/"+strings.Trim(cfg.AuthMount, "/")+"/login", payload)
	if err != nil {
		return nil, fmt.Errorf("vault login: %w", err)
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("vault login denied (HTTP %d)", code)
	}
	var out struct {
		Auth struct {
			ClientToken string `json:"client_token"`
		} `json:"auth"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Auth.ClientToken == "" {
		return nil, fmt.Errorf("vault login returned no client token")
	}
	c.token = out.Auth.ClientToken
	return c, nil
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// List returns the keys under path; a missing path lists nothing.
func (c *VaultClient) List(ctx context.Context, path string) ([]string, error) {
	code, body, err := c.do(ctx, http.MethodGet, "/v1/"+c.mount+"/metadata/"+escapePath(path)+"?list=true", nil)
	if err != nil {
		return nil, err
	}
	if code == http.StatusNotFound {
		return nil, nil
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("vault list: HTTP %d", code)
	}
	var out struct {
		Data struct {
			Keys []string `json:"keys"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("vault list: unparseable response")
	}
	return out.Data.Keys, nil
}

// Read returns the latest version's data.
func (c *VaultClient) Read(ctx context.Context, path string) (map[string]any, error) {
	code, body, err := c.do(ctx, http.MethodGet, "/v1/"+c.mount+"/data/"+escapePath(path), nil)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("vault read: HTTP %d", code)
	}
	var out struct {
		Data struct {
			Data map[string]any `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("vault read: unparseable response")
	}
	if out.Data.Data == nil {
		return map[string]any{}, nil
	}
	return out.Data.Data, nil
}

// Write stores data as a new version at path.
func (c *VaultClient) Write(ctx context.Context, path string, data map[string]string) error {
	payload, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return fmt.Errorf("vault write: encode")
	}
	defer zeroBytes(payload)
	code, _, err := c.do(ctx, http.MethodPost, "/v1/"+c.mount+"/data/"+escapePath(path), payload)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("vault write: HTTP %d", code)
	}
	return nil
}

// RevokeSelf revokes the agent's Vault token.
func (c *VaultClient) RevokeSelf(ctx context.Context) error {
	if c.token == "" {
		return nil
	}
	code, _, err := c.do(ctx, http.MethodPost, "/v1/auth/token/revoke-self", nil)
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("vault revoke-self: HTTP %d", code)
	}
	return nil
}

func (c *VaultClient) do(ctx context.Context, method, path string, payload []byte) (int, []byte, error) {
	var rdr io.Reader
	if payload != nil {
		rdr = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.address+path, rdr)
	if err != nil {
		return 0, nil, fmt.Errorf("build vault request")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("X-Vault-Token", c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("vault request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read vault response")
	}
	return resp.StatusCode, body, nil
}

func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// HTTPTransfer moves objects through pre-signed URLs. Errors carry only the
// status code: the URL holds a signature.
type HTTPTransfer struct {
	client *http.Client
}

// NewHTTPTransfer returns a Transfer with the given request timeout.
func NewHTTPTransfer(timeout time.Duration) *HTTPTransfer {
	return &HTTPTransfer{client: &http.Client{Timeout: timeout}}
}

func (t *HTTPTransfer) Get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("build download request")
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, fmt.Errorf("download: read body")
	}
	return data, nil
}

func (t *HTTPTransfer) Put(ctx context.Context, u string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("build upload request")
	}
	req.ContentLength = int64(len(data))
	resp, err := t.client.Do(req)
	if err != nil {
		return fmt.Errorf("upload request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("upload: HTTP %d", resp.StatusCode)
	}
	return nil
}
