package backup

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrKEKDenied reports that Key Protect refused the wrap or unwrap (HTTP 401
// or 403), for example because the caller's trusted profile has no access to
// the root key (GTW-BKP-06.02).
var ErrKEKDenied = errors.New("key protect denied the request")

// KeyProtectConfig locates one Key Protect root key and the trusted profile
// that may use it.
type KeyProtectConfig struct {
	URL         string
	InstanceID  string
	KeyID       string
	IAMTokenURL string
	ProfileID   string
	TokenFile   string
	HTTPClient  *http.Client
}

// KeyProtectKEK wraps and unwraps data keys with IBM Key Protect.
type KeyProtectKEK struct {
	cfg    KeyProtectConfig
	tokens *IAMTokenSource
	client *http.Client
}

// NewKeyProtectKEK returns a KEK backed by Key Protect.
func NewKeyProtectKEK(cfg KeyProtectConfig) *KeyProtectKEK {
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &KeyProtectKEK{
		cfg:    cfg,
		client: client,
		tokens: &IAMTokenSource{URL: cfg.IAMTokenURL, ProfileID: cfg.ProfileID, TokenFile: cfg.TokenFile, HTTPClient: client},
	}
}

// wrapRequest is the body of the Key Protect v2 wrap and unwrap actions. AAD
// is Key Protect's "aad" field: additional authentication data that must be
// given again, unchanged, to unwrap.
type wrapRequest struct {
	Plaintext  string   `json:"plaintext,omitempty"`
	Ciphertext string   `json:"ciphertext,omitempty"`
	AAD        []string `json:"aad,omitempty"`
}

func aadList(aad []byte) []string {
	if len(aad) == 0 {
		return nil
	}
	return []string{string(aad)}
}

// Wrap wraps dataKey with the root key, bound to aad, and returns Key
// Protect's ciphertext.
func (k *KeyProtectKEK) Wrap(ctx context.Context, dataKey, aad []byte) (string, error) {
	var out struct {
		Ciphertext string `json:"ciphertext"`
	}
	if err := k.action(ctx, "wrap", wrapRequest{Plaintext: base64.StdEncoding.EncodeToString(dataKey), AAD: aadList(aad)}, &out); err != nil {
		return "", err
	}
	if out.Ciphertext == "" {
		return "", errors.New("key protect wrap returned no ciphertext")
	}
	return out.Ciphertext, nil
}

// Unwrap returns the data key wrapped in wrapped. aad must be the aad the key
// was wrapped with.
func (k *KeyProtectKEK) Unwrap(ctx context.Context, wrapped string, aad []byte) ([]byte, error) {
	var out struct {
		Plaintext string `json:"plaintext"`
	}
	if err := k.action(ctx, "unwrap", wrapRequest{Ciphertext: wrapped, AAD: aadList(aad)}, &out); err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(out.Plaintext)
	out.Plaintext = ""
	if err != nil {
		return nil, errors.New("key protect unwrap returned an invalid data key")
	}
	if len(key) != DataKeySize {
		Zero(key)
		return nil, errors.New("key protect unwrap returned a data key of the wrong size")
	}
	return key, nil
}

func (k *KeyProtectKEK) action(ctx context.Context, action string, body wrapRequest, out any) error {
	token, err := k.tokens.Token(ctx)
	if err != nil {
		return fmt.Errorf("key protect %s: %w", action, err)
	}
	payload, _ := json.Marshal(body)
	endpoint := strings.TrimRight(k.cfg.URL, "/") + "/api/v2/keys/" + url.PathEscape(k.cfg.KeyID) + "/actions/" + action
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("key protect %s: build request", action)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Bluemix-Instance", k.cfg.InstanceID)
	req.Header.Set("Content-Type", "application/vnd.ibm.kms.key_action+json")
	req.Header.Set("Accept", "application/json")
	resp, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("key protect %s: request failed", action)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("key protect %s: status %d: %w", action, resp.StatusCode, ErrKEKDenied)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("key protect %s: status %d", action, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("key protect %s: unparseable response", action)
	}
	return nil
}
