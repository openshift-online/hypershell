package ciBroker

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

func rsaJWKS(pub *rsa.PublicKey, kid, alg string) string {
	algField := ""
	if alg != "" {
		algField = fmt.Sprintf(`,"alg":%q`, alg)
	}
	return fmt.Sprintf(`{"keys":[{"kty":"RSA","kid":%q,"use":"sig"%s,"n":%q,"e":%q}]}`, kid, algField,
		base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()))
}

// A JWKS outage is a broker failure with its own error, never a signature
// denial.
func TestJWKSUnavailableIsAFailure(t *testing.T) {
	keys := newTestKeys(t)
	down := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer down.Close()
	v := NewVerifier(down.Client(), func() time.Time { return testNow })
	p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: down.URL}
	_, err := v.Verify(context.Background(), p, keys.sign(t, githubClaims(), "k1", keys.key))
	var je *JWKSError
	if !errors.As(err, &je) {
		t.Fatalf("err = %v, want *JWKSError", err)
	}
}

// The JWKS fetch never follows a redirect and never uses plain http.
func TestJWKSFetchRefusesRedirectAndHTTP(t *testing.T) {
	keys := newTestKeys(t)
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, keys.server.URL, http.StatusFound)
	}))
	defer redirect.Close()
	token := keys.sign(t, githubClaims(), "k1", keys.key)

	v := NewVerifier(redirect.Client(), func() time.Time { return testNow })
	if _, err := v.Verify(context.Background(), &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: redirect.URL}, token); err == nil {
		t.Fatal("a redirected JWKS verified the token")
	}
	if keys.fetches != 0 {
		t.Fatalf("the redirect target was fetched %d times", keys.fetches)
	}

	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, rsaJWKS(&keys.key.PublicKey, "k1", "RS256"))
	}))
	defer plain.Close()
	v = NewVerifier(nil, func() time.Time { return testNow })
	if _, err := v.Verify(context.Background(), &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: plain.URL}, token); err == nil {
		t.Fatal("an http JWKS verified the token")
	}
}

// A caller that cancels its request does not cancel the JWKS fetch, and the
// fetched keys serve the next request.
func TestJWKSFetchIgnoresCallerCancellation(t *testing.T) {
	keys := newTestKeys(t)
	v := NewVerifier(keys.server.Client(), func() time.Time { return testNow })
	p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: keys.server.URL}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	token := keys.sign(t, githubClaims(), "k1", keys.key)
	if _, err := v.Verify(ctx, p, token); err != nil {
		t.Fatalf("verify with a cancelled caller: %v", err)
	}
	if _, err := v.Verify(context.Background(), p, token); err != nil {
		t.Fatal(err)
	}
	if keys.fetches != 1 {
		t.Fatalf("fetches = %d, want 1", keys.fetches)
	}
}

// The broker replaces the whole key set after jwksMaxAge, so a removed key
// stops verifying.
func TestJWKSKeySetExpires(t *testing.T) {
	keys := newTestKeys(t)
	var rotated atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if rotated.Load() {
			_, _ = io.WriteString(w, rsaJWKS(&keys.stranger.PublicKey, "k2", "RS256"))
			return
		}
		_, _ = io.WriteString(w, rsaJWKS(&keys.key.PublicKey, "k1", "RS256"))
	}))
	defer srv.Close()
	now := testNow
	v := NewVerifier(srv.Client(), func() time.Time { return now })
	p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: srv.URL}
	old := keys.sign(t, githubClaims(), "k1", keys.key)
	if _, err := v.Verify(context.Background(), p, old); err != nil {
		t.Fatal(err)
	}
	rotated.Store(true)
	now = now.Add(jwksMaxAge + time.Second)
	claims := githubClaims()
	claims["exp"] = now.Add(5 * time.Minute).Unix()
	claims["nbf"] = now.Unix()
	if _, err := v.Verify(context.Background(), p, keys.sign(t, claims, "k1", keys.key)); err == nil {
		t.Fatal("a key removed from the JWKS still verified after the key set expired")
	}
	if _, err := v.Verify(context.Background(), p, keys.sign(t, claims, "k2", keys.stranger)); err != nil {
		t.Fatalf("the new key: %v", err)
	}
}

// A JWK alg that differs from the token alg, and an RSA key shorter than
// 2048 bits, never verify.
func TestJWKSKeyConstraints(t *testing.T) {
	keys := newTestKeys(t)
	small, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		jwks string
		key  *rsa.PrivateKey
	}{
		"alg mismatch":   {rsaJWKS(&keys.key.PublicKey, "k1", "PS256"), keys.key},
		"short RSA key":  {rsaJWKS(&small.PublicKey, "k1", "RS256"), small},
		"matching alg":   {rsaJWKS(&keys.key.PublicKey, "k1", "RS256"), keys.key},
		"no alg in JWKS": {rsaJWKS(&keys.key.PublicKey, "k1", ""), keys.key},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.jwks)
			}))
			defer srv.Close()
			v := NewVerifier(srv.Client(), func() time.Time { return testNow })
			p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: srv.URL}
			tok := jwt.NewWithClaims(jwt.SigningMethodRS256, githubClaims())
			tok.Header["kid"] = "k1"
			raw, err := tok.SignedString(tc.key)
			if err != nil {
				t.Fatal(err)
			}
			_, err = v.Verify(context.Background(), p, raw)
			wantOK := name == "matching alg" || name == "no alg in JWKS"
			if (err == nil) != wantOK {
				t.Fatalf("err = %v, want ok=%v", err, wantOK)
			}
		})
	}
}

// A fetch that an unknown key ID starts does not hold up a request whose key
// is cached, and requests that also miss wait for that one fetch instead of
// starting another.
func TestJWKSFetchDoesNotBlockCachedKeys(t *testing.T) {
	keys := newTestKeys(t)
	var fetches atomic.Int32
	block := make(chan struct{})
	started := make(chan struct{}, 4)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fetches.Add(1) > 1 {
			started <- struct{}{}
			<-block
		}
		_, _ = io.WriteString(w, rsaJWKS(&keys.key.PublicKey, "k1", "RS256"))
	}))
	defer srv.Close()
	var offset atomic.Int64
	v := NewVerifier(srv.Client(), func() time.Time { return testNow.Add(time.Duration(offset.Load())) })
	p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: srv.URL}
	cached := keys.sign(t, githubClaims(), "k1", keys.key)
	if _, err := v.Verify(context.Background(), p, cached); err != nil {
		t.Fatal(err)
	}
	// Past the unknown-kid throttle, so an unknown kid fetches again.
	offset.Store(int64(jwksRefetchInterval + time.Second))

	waiting := make(chan struct{}, 4)
	v.onWait = func() { waiting <- struct{}{} }
	missed := make(chan error, 2)
	go func() {
		_, err := v.Verify(context.Background(), p, keys.sign(t, githubClaims(), "k9", keys.stranger))
		missed <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the unknown key ID did not start a fetch")
	}
	// The second miss comes from a caller that has gone away: it still
	// waits for the shared fetch and gets its answer, not a JWKS failure.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	go func() {
		_, err := v.Verify(gone, p, keys.sign(t, githubClaims(), "k8", keys.stranger))
		missed <- err
	}()
	select {
	case <-waiting:
	case <-time.After(5 * time.Second):
		close(block)
		t.Fatal("the second unknown key ID did not wait for the running fetch")
	}

	done := make(chan error, 1)
	go func() {
		_, err := v.Verify(context.Background(), p, cached)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cached key during a fetch: %v", err)
		}
	case <-time.After(2 * time.Second):
		close(block)
		t.Fatal("a request with a cached key waited for another request's JWKS fetch")
	}

	close(block)
	for range 2 {
		select {
		case err := <-missed:
			var ve *verificationError
			if !errors.As(err, &ve) || ve.reason != reasonSignature {
				t.Fatalf("unknown key ID: %v, want a signature denial", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a request that missed the cache did not finish")
		}
	}
	if n := fetches.Load(); n != 2 {
		t.Fatalf("fetches = %d, want 2 (the first load and one shared refetch)", n)
	}
}

type panickingTransport struct{ calls atomic.Int32 }

func (p *panickingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	p.calls.Add(1)
	panic("transport failure")
}

// A panic during a JWKS fetch is a JWKS failure, and it leaves no fetch
// marked as running: the next request is answered at once from the failure
// backoff instead of waiting forever.
func TestJWKSFetchPanicReleasesWaiters(t *testing.T) {
	keys := newTestKeys(t)
	rt := &panickingTransport{}
	v := NewVerifier(&http.Client{Transport: rt}, func() time.Time { return testNow })
	p := &Provider{ID: "p", Issuer: testIssuer, Audience: testAudience, JWKSURL: "https://jwks.example.com/keys"}
	token := keys.sign(t, githubClaims(), "k1", keys.key)

	for i := range 2 {
		done := make(chan error, 1)
		go func() {
			_, err := v.Verify(context.Background(), p, token)
			done <- err
		}()
		select {
		case err := <-done:
			var je *JWKSError
			if !errors.As(err, &je) {
				t.Fatalf("request %d: %v, want a JWKS failure", i, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("request %d blocked after a panicking fetch", i)
		}
	}
	if n := rt.calls.Load(); n != 1 {
		t.Fatalf("fetches = %d, want 1 (the second request is in the failure backoff)", n)
	}
	if e := v.entry(p); e.inflight != nil {
		t.Fatal("a fetch is still marked as running")
	}
}
