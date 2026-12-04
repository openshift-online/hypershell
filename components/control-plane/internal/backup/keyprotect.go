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

// Wrap wraps dataKey with the root key and returns Key Protect's ciphertext.
func (k *KeyProtectKEK) Wrap(ctx context.Context, dataKey []byte) (string, error) {
	var out struct {
		Ciphertext string `json:"ciphertext"`
	}
	if err := k.action(ctx, "wrap", map[string]string{"plaintext": base64.StdEncoding.EncodeToString(dataKey)}, &out); err != nil {
		return "", err
	}
	if out.Ciphertext == "" {
		return "", errors.New("key protect wrap returned no ciphertext")
	}
	return out.Ciphertext, nil
}

// Unwrap returns the data key wrapped in wrapped.
func (k *KeyProtectKEK) Unwrap(ctx context.Context, wrapped string) ([]byte, error) {
	var out struct {
		Plaintext string `json:"plaintext"`
	}
	if err := k.action(ctx, "unwrap", map[string]string{"ciphertext": wrapped}, &out); err != nil {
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

func (k *KeyProtectKEK) action(ctx context.Context, action string, body map[string]string, out any) error {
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
