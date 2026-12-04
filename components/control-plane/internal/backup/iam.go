package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// IAMTokenSource exchanges a projected ServiceAccount token (audience iam) for
// an IBM IAM access token through a trusted profile (GTW-BKP-04). It reads the
// token file on every exchange and caches the IAM token until 60 seconds
// before it expires.
type IAMTokenSource struct {
	URL        string
	ProfileID  string
	TokenFile  string
	HTTPClient *http.Client
	now        func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

const iamTokenSkew = 60 * time.Second

// Token returns a valid IAM access token.
func (s *IAMTokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now
	if s.now != nil {
		now = s.now
	}
	if s.token != "" && now().Before(s.expires) {
		return s.token, nil
	}
	raw, err := os.ReadFile(s.TokenFile)
	if err != nil {
		return "", fmt.Errorf("read projected IAM token file %s: %w", s.TokenFile, errors.Unwrap(err))
	}
	form := url.Values{
		"grant_type": {"urn:ibm:params:oauth:grant-type:cr-token"},
		"cr_token":   {strings.TrimSpace(string(raw))},
		"profile_id": {s.ProfileID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("build IAM token request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", transportError("call IAM token endpoint", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return "", fmt.Errorf("IAM token endpoint returned status %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
		Expiration  int64  `json:"expiration"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.AccessToken == "" {
		return "", errors.New("parse IAM token response")
	}
	var expires time.Time
	switch {
	case out.ExpiresIn > 0:
		expires = now().Add(time.Duration(out.ExpiresIn) * time.Second)
	case out.Expiration > 0:
		expires = time.Unix(out.Expiration, 0)
	default:
		expires = now()
	}
	s.token = out.AccessToken
	s.expires = expires.Add(-iamTokenSkew)
	return s.token, nil
}
