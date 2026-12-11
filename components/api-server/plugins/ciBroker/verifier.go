package ciBroker

import (
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

// Verification failure reasons, in the order of PLAT-CITR-18.
const (
	reasonMalformedToken = "malformed_token"
	reasonSignature      = "signature"
	reasonIssuer         = "issuer"
	reasonAudience       = "audience"
	reasonExpired        = "expired"
	reasonJTIMissing     = "jti_missing"
)

// maxJTIBytes is the longest jti the broker accepts (PLAT-CITR-17, step 1).
const maxJTIBytes = 256

const (
	clockSkew = 60 * time.Second
	// jwksRefetchInterval throttles the fetch that an unknown key ID causes
	// (PLAT-CITR-17). Only a completed fetch starts the interval.
	jwksRefetchInterval = 60 * time.Second
	// jwksFailureBackoff throttles fetches after a failed fetch.
	jwksFailureBackoff = 5 * time.Second
	// jwksMaxAge is the age after which the broker replaces the whole key
	// set, so that a key the forge removed stops being trusted.
	jwksMaxAge = 15 * time.Minute
	// jwksStaleLimit is how long a key set stays usable while its refresh
	// fails.
	jwksStaleLimit = time.Hour
	// jwksFetchTimeout bounds one JWKS fetch. The fetch does not use the
	// caller's cancellation, so a caller that disconnects cannot cancel a
	// fetch that other requests wait for.
	jwksFetchTimeout = 10 * time.Second
	maxJWKSBytes     = 1 << 20
	minRSAKeyBits    = 2048
)

// asymmetricAlgs are the only accepted signing algorithms: RSA and ECDSA,
// never none or an HMAC algorithm (PLAT-CITR-17 step 1).
var asymmetricAlgs = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512"}

// verificationError carries the internal reason of a failed verification.
type verificationError struct{ reason string }

func (e *verificationError) Error() string { return "CI token verification failed: " + e.reason }

// JWKSError reports that the provider's JWKS could not be fetched. It is a
// failure of the broker, not a property of the CI token.
type JWKSError struct{ Err error }

func (e *JWKSError) Error() string { return "CI provider JWKS is not available: " + e.Err.Error() }

func (e *JWKSError) Unwrap() error { return e.Err }

// Verifier verifies CI tokens against a CIProvider with a per-provider JWKS
// cache. It fetches a provider's JWKS again at most once every 60 seconds
// when a token names an unknown key ID (PLAT-CITR-17), and replaces the
// whole key set when it is older than jwksMaxAge.
type Verifier struct {
	client *http.Client
	now    Clock
	// allowHTTP permits http:// JWKS URLs. Only tests set it.
	allowHTTP bool
	// onWait, when set, runs when a request starts to wait for another
	// request's fetch. Only tests set it.
	onWait func()

	mu    sync.Mutex
	cache map[string]*jwksEntry
}

type jwksEntry struct {
	// mu guards the fields below. It is never held during a fetch, so a
	// request whose key is cached is not blocked by a slow JWKS.
	mu          sync.Mutex
	keys        map[string]jwkKey
	fetchedAt   time.Time
	failedAt    time.Time
	lastFailure error
	// inflight is closed when the running fetch of this provider ends; nil
	// when no fetch runs. Concurrent requests share the one fetch.
	inflight chan struct{}
}

type jwkKey struct {
	pub crypto.PublicKey
	// alg is the JWK alg, or empty when the JWK does not set one.
	alg string
}

// NewVerifier returns a Verifier. A nil client uses a client with a 10 second
// timeout. The Verifier never follows a redirect and fetches only https URLs.
func NewVerifier(client *http.Client, now Clock) *Verifier {
	if client == nil {
		client = &http.Client{Timeout: jwksFetchTimeout}
	}
	noRedirects := *client
	noRedirects.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if now == nil {
		now = time.Now
	}
	return &Verifier{client: &noRedirects, now: now, cache: map[string]*jwksEntry{}}
}

// Verify checks raw against p and returns its claims. A failure is a
// *verificationError with the reason of PLAT-CITR-18, or a *JWKSError when
// the provider's JWKS could not be fetched.
func (v *Verifier) Verify(ctx context.Context, p *Provider, raw string) (map[string]any, error) {
	parser := jwt.NewParser(jwt.WithValidMethods(asymmetricAlgs), jwt.WithJSONNumber(), jwt.WithoutClaimsValidation())
	claims := jwt.MapClaims{}
	var jwksErr *JWKSError
	_, err := parser.ParseWithClaims(raw, claims, func(t *jwt.Token) (interface{}, error) {
		kid, _ := t.Header["kid"].(string)
		k, err := v.key(ctx, p, kid)
		if err != nil {
			errors.As(err, &jwksErr)
			return nil, err
		}
		if k.alg != "" && k.alg != t.Method.Alg() {
			return nil, errors.New("token alg does not match the JWK alg")
		}
		return k.pub, nil
	})
	if err != nil {
		var ve *jwt.ValidationError
		if errors.As(err, &ve) && ve.Errors&jwt.ValidationErrorMalformed != 0 {
			return nil, &verificationError{reasonMalformedToken}
		}
		if jwksErr != nil {
			return nil, jwksErr
		}
		return nil, &verificationError{reasonSignature}
	}
	if iss, _ := claims["iss"].(string); iss == "" || iss != p.Issuer {
		return nil, &verificationError{reasonIssuer}
	}
	if !audienceContains(claims["aud"], p.Audience) {
		return nil, &verificationError{reasonAudience}
	}
	now := v.now()
	exp, ok := numericDate(claims["exp"])
	if !ok || !now.Before(exp.Add(clockSkew)) {
		return nil, &verificationError{reasonExpired}
	}
	if raw, present := claims["nbf"]; present {
		nbf, ok := numericDate(raw)
		if !ok || now.Add(clockSkew).Before(nbf) {
			return nil, &verificationError{reasonExpired}
		}
	}
	// The jti is the single-use key (PLAT-CITR-24): a string of 1 to 256 bytes.
	if jti, ok := claims["jti"].(string); !ok || jti == "" || len(jti) > maxJTIBytes {
		return nil, &verificationError{reasonJTIMissing}
	}
	return claims, nil
}

func audienceContains(aud any, want string) bool {
	if want == "" {
		return false
	}
	switch a := aud.(type) {
	case string:
		return a == want
	case []any:
		for _, item := range a {
			if s, ok := item.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

func numericDate(v any) (time.Time, bool) {
	var seconds float64
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return time.Time{}, false
		}
		seconds = f
	case float64:
		seconds = n
	default:
		return time.Time{}, false
	}
	return time.Unix(int64(seconds), 0), true
}

var errUnknownKeyID = errors.New("unknown key ID")

func (v *Verifier) entry(p *Provider) *jwksEntry {
	v.mu.Lock()
	defer v.mu.Unlock()
	cacheKey := p.ID + "|" + p.JWKSURL
	e := v.cache[cacheKey]
	if e == nil {
		e = &jwksEntry{}
		v.cache[cacheKey] = e
	}
	return e
}

// key returns the key kid of p's JWKS. An empty kid matches only a JWKS with
// exactly one key.
func (v *Verifier) key(ctx context.Context, p *Provider, kid string) (jwkKey, error) {
	e := v.entry(p)
	e.mu.Lock()
	now := v.now()
	age := now.Sub(e.fetchedAt)
	hasKeys := !e.fetchedAt.IsZero()
	if hasKeys && age < jwksMaxAge {
		if k, ok := e.lookup(kid); ok {
			e.mu.Unlock()
			return k, nil
		}
		if age < jwksRefetchInterval {
			e.mu.Unlock()
			return jwkKey{}, errUnknownKeyID
		}
	}
	if !e.failedAt.IsZero() && now.Sub(e.failedAt) < jwksFailureBackoff {
		defer e.mu.Unlock()
		return e.staleOrFail(now, kid)
	}
	if done := e.inflight; done != nil {
		// Another request is fetching: wait for it, then answer from its
		// result without a second fetch. Like the fetch itself, the wait
		// does not end on the caller's context: the fetch is bounded by
		// jwksFetchTimeout, and a cancelled caller is not a JWKS failure.
		e.mu.Unlock()
		if v.onWait != nil {
			v.onWait()
		}
		<-done
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.afterFetch(v.now(), kid)
	}
	done := make(chan struct{})
	e.inflight = done
	e.mu.Unlock()

	err := v.fetchShared(ctx, e, p.JWKSURL, done)

	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		return e.staleOrFail(now, kid)
	}
	if k, ok := e.lookup(kid); ok {
		return k, nil
	}
	return jwkKey{}, errUnknownKeyID
}

// fetchShared runs the fetch that e.inflight (done) announces and stores its
// result in e: the keys, or the failure. Whatever happens in the fetch,
// including a panic, it then clears e.inflight and closes done under the
// same lock, so a waiting request is never left blocked and always reads the
// stored result.
func (v *Verifier) fetchShared(ctx context.Context, e *jwksEntry, jwksURL string, done chan struct{}) (err error) {
	var keys map[string]jwkKey
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("JWKS fetch panicked: %v", r)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if err != nil {
			e.failedAt = v.now()
			e.lastFailure = err
		} else {
			e.keys, e.fetchedAt, e.failedAt, e.lastFailure = keys, v.now(), time.Time{}, nil
		}
		e.inflight = nil
		close(done)
	}()
	keys, err = v.fetch(ctx, jwksURL)
	return err
}

// afterFetch answers a request that waited for another request's fetch.
// The caller holds e.mu.
func (e *jwksEntry) afterFetch(now time.Time, kid string) (jwkKey, error) {
	if e.lastFailure != nil {
		return e.staleOrFail(now, kid)
	}
	if !e.fetchedAt.IsZero() && now.Sub(e.fetchedAt) < jwksMaxAge {
		if k, ok := e.lookup(kid); ok {
			return k, nil
		}
	}
	return jwkKey{}, errUnknownKeyID
}

// staleOrFail answers from a key set whose refresh failed while it is
// younger than jwksStaleLimit; otherwise it reports the fetch failure.
func (e *jwksEntry) staleOrFail(now time.Time, kid string) (jwkKey, error) {
	if !e.fetchedAt.IsZero() && now.Sub(e.fetchedAt) < jwksStaleLimit {
		if k, ok := e.lookup(kid); ok {
			return k, nil
		}
		return jwkKey{}, errUnknownKeyID
	}
	cause := e.lastFailure
	if cause == nil {
		cause = errors.New("JWKS fetch failed")
	}
	return jwkKey{}, &JWKSError{Err: cause}
}

func (e *jwksEntry) lookup(kid string) (jwkKey, bool) {
	if kid == "" {
		if len(e.keys) == 1 {
			for _, k := range e.keys {
				return k, true
			}
		}
		return jwkKey{}, false
	}
	k, ok := e.keys[kid]
	return k, ok
}

func (v *Verifier) fetch(ctx context.Context, jwksURL string) (map[string]jwkKey, error) {
	u, err := url.Parse(jwksURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && (u.Scheme != "http" || !v.allowHTTP)) {
		return nil, errors.New("the CIProvider jwks_url is not an https URL")
	}
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jwksFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, fmt.Errorf("building JWKS request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching JWKS: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching JWKS %s: status %d (redirects are not followed)", u.Redacted(), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes))
	if err != nil {
		return nil, fmt.Errorf("reading JWKS: %w", err)
	}
	return parseJWKS(body)
}

type jwk struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// parseJWKS reads the RSA and EC signing keys of a JWKS. Other keys, RSA
// keys shorter than 2048 bits, and EC points that are not on the curve are
// skipped.
func parseJWKS(body []byte) (map[string]jwkKey, error) {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, fmt.Errorf("decoding JWKS: %w", err)
	}
	keys := map[string]jwkKey{}
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		var pub crypto.PublicKey
		switch k.Kty {
		case "RSA":
			n, errN := b64Int(k.N)
			e, errE := b64Int(k.E)
			if errN != nil || errE != nil || n.BitLen() < minRSAKeyBits || !e.IsInt64() || e.Int64() > 1<<31-1 {
				continue
			}
			pub = &rsa.PublicKey{N: n, E: int(e.Int64())}
		case "EC":
			ec, ok := ecKey(k)
			if !ok {
				continue
			}
			pub = ec
		default:
			continue
		}
		keys[k.Kid] = jwkKey{pub: pub, alg: k.Alg}
	}
	return keys, nil
}

// ecKey builds an EC public key. crypto/ecdh checks that the point is on the
// curve.
func ecKey(k jwk) (*ecdsa.PublicKey, bool) {
	var curve elliptic.Curve
	var ecdhCurve ecdh.Curve
	switch k.Crv {
	case "P-256":
		curve, ecdhCurve = elliptic.P256(), ecdh.P256()
	case "P-384":
		curve, ecdhCurve = elliptic.P384(), ecdh.P384()
	case "P-521":
		curve, ecdhCurve = elliptic.P521(), ecdh.P521()
	default:
		return nil, false
	}
	x, errX := b64Int(k.X)
	y, errY := b64Int(k.Y)
	if errX != nil || errY != nil {
		return nil, false
	}
	size := (curve.Params().BitSize + 7) / 8
	if len(x.Bytes()) > size || len(y.Bytes()) > size {
		return nil, false
	}
	point := make([]byte, 1+2*size)
	point[0] = 4
	x.FillBytes(point[1 : 1+size])
	y.FillBytes(point[1+size:])
	if _, err := ecdhCurve.NewPublicKey(point); err != nil {
		return nil, false
	}
	return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, true
}

func b64Int(s string) (*big.Int, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, errors.New("empty")
	}
	return new(big.Int).SetBytes(b), nil
}
