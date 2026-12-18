package e2e

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

type ownerTokenDriver struct {
	driver.E2EInfraDriver
	calls          int
	clientID, role string
	token          string
	failures       []error
}

func (*ownerTokenDriver) Name() string { return "openshift" }
func (d *ownerTokenDriver) issue() (driver.Token, error) {
	d.calls++
	if d.calls <= len(d.failures) {
		return driver.Token{}, d.failures[d.calls-1]
	}
	return driver.Token{AccessToken: d.token}, nil
}
func (d *ownerTokenDriver) AcquireGatewayTokenWithRole(_ context.Context, _ driver.Credentials, clientID, role string) (driver.Token, error) {
	d.clientID, d.role = clientID, role
	return d.issue()
}
func (d *ownerTokenDriver) AcquireOIDCToken(context.Context, driver.Credentials) (driver.Token, error) {
	return d.issue()
}

func ownerJWT(expiry time.Time) string {
	return "test." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, expiry.Unix()))) + ".test"
}

// Verifies: E2E-CORE-02, E2E-CORE-49.02
func TestOwnerTokenRenewalOnlyForRegisteredCLIHandle(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("E2E_OIDC_ISSUER", "https://issuer.example")
	d := &ownerTokenDriver{token: ownerJWT(time.Now().Add(5 * time.Minute))}
	s := newE2ESuite(d, nil)
	s.SetT(t)
	s.runner = harness.NewCommandRunner(t.Logf)
	local := s.registerGateway(t, testGateway, "https://gateway.example", ownerJWT(time.Now().Add(10*time.Second)))
	for _, other := range []string{local + "-developer", local + "-psa-user", "unregistered"} {
		if err := s.renewGatewayCLIToken(t.Context(), other); err != nil || d.calls != 0 {
			t.Fatalf("unexpected owner exchange for %q", other)
		}
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			if err := s.renewGatewayCLIToken(t.Context(), local); err != nil {
				t.Errorf("renew: %v", err)
			}
		})
	}
	group.Wait()
	if d.calls != 1 || d.clientID != testGateway.ClientID || d.role != "openshell-admin" {
		t.Fatalf("owner exchange count or scope incorrect (%d calls)", d.calls)
	}
	dir, err := cliGatewayConfigDir(local)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "oidc_token.json")
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal("expected private file")
	}
	var got cliOIDCToken
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &got) != nil || got.AccessToken != d.token || got.Issuer != "https://issuer.example" || got.ClientID != testGateway.ClientID || got.ExpiresAt != 0 {
		t.Fatal("unexpected token metadata")
	}
}

func TestOwnerTokenRenewalRejectsStaleAndDeniedTokens(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	d := &ownerTokenDriver{failures: []error{errors.New("rejected")}, token: ownerJWT(time.Now().Add(-time.Minute))}
	s := newE2ESuite(d, nil)
	s.SetT(t)
	s.runner = harness.NewCommandRunner(t.Logf)
	local := s.registerGateway(t, testGateway, "https://gateway.example", ownerJWT(time.Now().Add(-time.Minute)))
	for i := 1; i <= 2; i++ {
		if err := s.renewGatewayCLIToken(t.Context(), local); err == nil || d.calls != i {
			t.Fatalf("attempt %d should fail without retry", i)
		}
	}
}

func TestAdminTokenRetriesOnlyOneTransportEOF(t *testing.T) {
	eof := fmt.Errorf("request: %w", &url.Error{Op: "Post", Err: io.EOF})
	truncated := &url.Error{Op: "Post", Err: io.ErrUnexpectedEOF}
	denied := errors.New("token request refused (401)")
	for _, tc := range []struct {
		name     string
		failures []error
		calls    int
		want     error
	}{
		{"post EOF", []error{eof}, 2, nil},
		{"unexpected EOF", []error{truncated}, 2, nil},
		{"second failure", []error{eof, truncated}, 2, truncated},
		{"rejection", []error{denied}, 1, denied},
		{"rejection after EOF", []error{eof, denied}, 2, denied},
		{"parse error", []error{io.ErrUnexpectedEOF}, 1, io.ErrUnexpectedEOF},
		{"canceled", []error{context.Canceled}, 1, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &ownerTokenDriver{failures: tc.failures, token: "fresh"}
			_, err := newE2ESuite(d, nil).acquireAdminToken(t.Context())
			if !errors.Is(err, tc.want) || d.calls != tc.calls {
				t.Fatalf("got %v after %d attempts", err, d.calls)
			}
		})
	}
}
