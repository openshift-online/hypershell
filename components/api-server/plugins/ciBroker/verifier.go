package ciBroker

import (
	"context"
	"crypto"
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
)

const (
	clockSkew           = 60 * time.Second
	jwksRefetchInterval = 60 * time.Second
	maxJWKSBytes        = 1 << 20
)

// asymmetricAlgs are the only accepted signing algorithms: RSA and ECDSA,
// never none or an HMAC algorithm (PLAT-CITR-17 step 1).
var asymmetricAlgs = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512"}

// verificationError carries the internal reason of a failed verification.
type verificationError struct{ reason string }

func (e *verificationError) Error() string { return "CI token verification failed: " + e.reason }

// Verifier verifies CI tokens against a CIProvider with a per-provider JWKS
// cache. It fetches a provider's JWKS again at most once every 60 seconds
// when a token names an unknown key ID (PLAT-CITR-17).
type Verifier struct {
	client *http.Client
	now    Clock

	mu    sync.Mutex
	cache map[string]*jwksEntry
}

type jwksEntry struct {
	url       string
	keys      map[string]crypto.PublicKey
	fetchedAt time.Time
	fetched   bool
}

// NewVerifier returns a Verifier. A nil client uses a client with a 10 second
// timeout.
func NewVerifier(client *http.Client, now Clock) *Verifier {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if now == nil {
		now = time.Now
	}
	return &Verifier{client: client, now: now, cache: map[string]*jwksEntry{}}
}

// Verify checks raw against p and returns its claims. A failure is a
// *verificationError with the reason of PLAT-CITR-18.
func (v *Verifier) Verify(ctx context.Context, p *Provider, raw string) (map[string]any, error) {
	parser := jwt.NewParser(jwt.WithValidMethods(asymmetricAlgs), jwt.WithJSONNumber(), jwt.WithoutClaimsValidation())
	claims := jwt.MapClaims{}
	_, err := parser.ParseWithClaims(raw, claims, func(t *jwt.Token) (interface{}, error) {
		kid, _ := t.Header["kid"].(string)
		return v.key(ctx, p, kid)
	})
	if err != nil {
		var ve *jwt.ValidationError
		if errors.As(err, &ve) && ve.Errors&jwt.ValidationErrorMalformed != 0 {
			return nil, &verificationError{reasonMalformedToken}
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

// key returns the key kid of p's JWKS. An empty kid matches only a JWKS with
// exactly one key.
func (v *Verifier) key(ctx context.Context, p *Provider, kid string) (crypto.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	cacheKey := p.ID + "|" + p.JWKSURL
	entry := v.cache[cacheKey]
	if entry == nil {
		entry = &jwksEntry{url: p.JWKSURL}
		v.cache[cacheKey] = entry
	}
	if k := entry.lookup(kid); k != nil {
		return k, nil
	}
	if entry.fetched && v.now().Sub(entry.fetchedAt) < jwksRefetchInterval {
		return nil, errors.New("unknown key ID")
	}
	entry.fetched = true
	entry.fetchedAt = v.now()
	keys, err := v.fetch(ctx, p.JWKSURL)
	if err != nil {
		return nil, err
	}
	entry.keys = keys
	if k := entry.lookup(kid); k != nil {
		return k, nil
	}
	return nil, errors.New("unknown key ID")
}

func (e *jwksEntry) lookup(kid string) crypto.PublicKey {
	if kid == "" {
		if len(e.keys) == 1 {
			for _, k := range e.keys {
				return k
			}
		}
		return nil
	}
	return e.keys[kid]
}

func (v *Verifier) fetch(ctx context.Context, jwksURL string) (map[string]crypto.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, fmt.Errorf("building JWKS request: %w", err)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching JWKS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching JWKS: status %d", resp.StatusCode)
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
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// parseJWKS reads the RSA and EC signing keys of a JWKS. Other keys are
// skipped.
func parseJWKS(body []byte) (map[string]crypto.PublicKey, error) {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, fmt.Errorf("decoding JWKS: %w", err)
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		var pub crypto.PublicKey
		switch k.Kty {
		case "RSA":
			n, errN := b64Int(k.N)
			e, errE := b64Int(k.E)
			if errN != nil || errE != nil || !e.IsInt64() || e.Int64() > 1<<31-1 {
				continue
			}
			pub = &rsa.PublicKey{N: n, E: int(e.Int64())}
		case "EC":
			var curve elliptic.Curve
			switch k.Crv {
			case "P-256":
				curve = elliptic.P256()
			case "P-384":
				curve = elliptic.P384()
			case "P-521":
				curve = elliptic.P521()
			default:
				continue
			}
			x, errX := b64Int(k.X)
			y, errY := b64Int(k.Y)
			if errX != nil || errY != nil || !curve.IsOnCurve(x, y) {
				continue
			}
			pub = &ecdsa.PublicKey{Curve: curve, X: x, Y: y}
		default:
			continue
		}
		keys[k.Kid] = pub
	}
	return keys, nil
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
