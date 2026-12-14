// Package apiclient is a thin wrapper over the generated HyperShell Go SDK
// (components/sdk-go). It embeds the SDK client so the suite uses the typed
// resource APIs (Gateways, ManagedClusters, Users, RoleBindings) directly, and
// adds a raw authenticated request helper for
// the handful of endpoints the typed SDK does not cover (the unauthenticated 401
// probe, POST /managed_clusters/registration, and phase-write validation).
package apiclient

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	sdkclient "github.com/openshift-online/hypershell/components/sdk-go/client"
)

// APIBasePath is the HyperShell API prefix every resource path sits under. The
// typed SDK adds this itself; the raw helper here adds it too so callers pass a
// resource-relative path like "/managed_clusters/registration".
const APIBasePath = "/api/hypershell/v1"

// Client wraps the generated SDK client with a raw request escape hatch.
type Client struct {
	*sdkclient.Client
	baseURL string
	token   string
	http    *http.Client
}

// New builds a wrapper around the generated SDK client for baseURL authenticated
// with token. httpClient is used for the raw helper only and SHOULD trust the
// cluster CA; the embedded SDK client reaches the API through http.DefaultTransport
// (see harness.InstallDefaultCA). A non-nil httpClient is required.
func New(baseURL, token string, httpClient *http.Client) (*Client, error) {
	sdk, err := sdkclient.NewClient(baseURL, token)
	if err != nil {
		return nil, fmt.Errorf("construct SDK client: %w", err)
	}
	if httpClient == nil {
		return nil, fmt.Errorf("httpClient is required")
	}
	return &Client{
		Client:  sdk,
		baseURL: strings.TrimSuffix(baseURL, "/"),
		token:   token,
		http:    httpClient,
	}, nil
}

// WithRenewal returns a client whose typed and raw requests obtain a current token.
// The source is shared by concurrent requests and never retries a potentially mutating request.
func (c *Client) WithRenewal(initial string, acquire func(context.Context) (string, error)) (*Client, error) {
	source := &renewingTransport{base: c.http.Transport, acquire: acquire, token: initial}
	source.expiry = tokenExpiry(initial)
	if source.base == nil {
		source.base = http.DefaultTransport
	}
	raw := *c.http
	raw.Transport = source
	sdkHTTP := &http.Client{Transport: source, Timeout: 30 * time.Second}
	sdk, err := sdkclient.NewClient(c.baseURL, initial, sdkclient.WithHTTPClient(sdkHTTP))
	if err != nil {
		return nil, err
	}
	return &Client{Client: sdk, baseURL: c.baseURL, token: initial, http: &raw}, nil
}

type renewingTransport struct {
	mu      sync.Mutex
	base    http.RoundTripper
	acquire func(context.Context) (string, error)
	token   string
	expiry  time.Time
}

func tokenExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(data, &claims) != nil || claims.Exp <= 0 {
		return time.Time{}
	}
	return time.Unix(claims.Exp, 0)
}

func (r *renewingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	if r.token == "" || !time.Now().Add(30*time.Second).Before(r.expiry) {
		token, err := r.acquire(req.Context())
		if err != nil {
			r.mu.Unlock()
			return nil, fmt.Errorf("renew management token: %w", err)
		}
		if token == "" {
			r.mu.Unlock()
			return nil, fmt.Errorf("renew management token: empty token")
		}
		r.token, r.expiry = token, tokenExpiry(token)
	}
	token := r.token
	r.mu.Unlock()
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+token)
	return r.base.RoundTrip(clone)
}

// BaseURL reports the API base URL (scheme://host), without the API path prefix.
func (c *Client) BaseURL() string { return c.baseURL }

// RawJSON issues an authenticated JSON request to an API-relative path (for
// example "/managed_clusters/registration") and returns the status code and raw
// response body. body, when non-nil, is marshaled as JSON. It is the escape hatch
// for endpoints the typed SDK does not model; typed CRUD SHOULD use the embedded
// SDK APIs instead.
func (c *Client) RawJSON(ctx context.Context, method, path string, body any) (int, []byte, error) {
	return c.RawJSONAt(ctx, method, APIBasePath+path, body)
}

// ExtBasePath is the Extension API prefix (PlatformGatewayPolicy, settings, and
// the other ext kinds sit under it rather than under APIBasePath).
const ExtBasePath = "/api/hypershell/ext"

// RawExtJSON is RawJSON for an Extension API path relative to ExtBasePath (for
// example "/platform_gateway_policies"), so a caller can assert the exact status
// of an ext write (400 validation, 403 authorization).
func (c *Client) RawExtJSON(ctx context.Context, method, path string, body any) (int, []byte, error) {
	return c.RawJSONAt(ctx, method, ExtBasePath+path, body)
}

// RawJSONAt issues an authenticated JSON request to an absolute API path (one
// that already carries its /api/... prefix).
func (c *Client) RawJSONAt(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("marshal request body: %w", err)
		}
		reader = bytes.NewReader(buf)
	}

	url := c.baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return 0, nil, fmt.Errorf("build request: %w", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read response body: %w", err)
	}
	return resp.StatusCode, respBody, nil
}
