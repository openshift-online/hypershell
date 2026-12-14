package ciBroker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxTokenResponseBytes = 1 << 20

// keycloakClient is the TokenEndpoint adapter: a form-encoded POST to the
// realm token endpoint.
type keycloakClient struct {
	endpoint string
	client   *http.Client
}

// NewKeycloakClient returns the TokenEndpoint for endpoint. A nil client uses
// a client with a 15 second timeout. The client never follows a redirect: on
// a 307 or 308 the default client sends the form again, also to another host,
// and the form carries the CI token and a client assertion or an account
// ServiceAccount token. A redirect answer is a failed request.
func NewKeycloakClient(endpoint string, client *http.Client) TokenEndpoint {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	noRedirects := *client
	noRedirects.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &keycloakClient{endpoint: endpoint, client: &noRedirects}
}

func (k *keycloakClient) Token(ctx context.Context, form url.Values) (TokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return TokenResponse{}, fmt.Errorf("building token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := k.client.Do(req)
	if err != nil {
		// The error names the endpoint only; the form is never included.
		return TokenResponse{}, fmt.Errorf("token request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponseBytes))
	if err != nil {
		return TokenResponse{}, fmt.Errorf("reading token response: %w", err)
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   *int64 `json:"expires_in"`
		Error       string `json:"error"`
	}
	decodeErr := json.Unmarshal(body, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return TokenResponse{}, &OAuthError{Status: resp.StatusCode, Code: parsed.Error}
	}
	if decodeErr != nil || parsed.AccessToken == "" {
		return TokenResponse{}, fmt.Errorf("token response has no access token (status %d)", resp.StatusCode)
	}
	// A refresh token and an ID token in the answer are not read: the broker
	// never returns them (PLAT-CITR-24).
	out := TokenResponse{AccessToken: parsed.AccessToken}
	if parsed.ExpiresIn != nil {
		out.ExpiresIn, out.HasExpiresIn = *parsed.ExpiresIn, true
	}
	return out, nil
}
