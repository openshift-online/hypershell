package ciBroker

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

// ecJWK returns the JWK of an EC public key from its uncompressed encoding.
func ecJWK(t *testing.T, crv string, pub *ecdsa.PublicKey) jwk {
	t.Helper()
	point, err := pub.Bytes()
	if err != nil {
		t.Fatalf("encode public key: %v", err)
	}
	size := (len(point) - 1) / 2
	return jwk{
		Kty: "EC",
		Crv: crv,
		X:   base64.RawURLEncoding.EncodeToString(point[1 : 1+size]),
		Y:   base64.RawURLEncoding.EncodeToString(point[1+size:]),
	}
}

// The CI token verifier reads the EC keys of the issuer's JWKS (PLAT-CITR-17,
// CI token verification). A key on its curve is accepted; a point that is not
// on the curve, or a curve the broker does not support, is skipped.
func TestECKeyAcceptsOnlyAPointOnASupportedCurve(t *testing.T) {
	for _, tc := range []struct {
		crv   string
		curve elliptic.Curve
	}{
		{"P-256", elliptic.P256()},
		{"P-384", elliptic.P384()},
		{"P-521", elliptic.P521()},
	} {
		t.Run(tc.crv, func(t *testing.T) {
			priv, err := ecdsa.GenerateKey(tc.curve, rand.Reader)
			if err != nil {
				t.Fatalf("generate key: %v", err)
			}
			k := ecJWK(t, tc.crv, &priv.PublicKey)
			got, ok := ecKey(k)
			if !ok {
				t.Fatalf("ecKey refused a valid %s key", tc.crv)
			}
			if !got.Equal(&priv.PublicKey) {
				t.Fatalf("ecKey returned a different %s key", tc.crv)
			}
		})
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	valid := ecJWK(t, "P-256", &priv.PublicKey)

	t.Run("point not on the curve", func(t *testing.T) {
		y, err := base64.RawURLEncoding.DecodeString(valid.Y)
		if err != nil {
			t.Fatalf("decode y: %v", err)
		}
		y[len(y)-1] ^= 1
		k := valid
		k.Y = base64.RawURLEncoding.EncodeToString(y)
		if _, ok := ecKey(k); ok {
			t.Fatal("ecKey accepted a point that is not on the curve")
		}
	})

	t.Run("unsupported curve", func(t *testing.T) {
		k := valid
		k.Crv = "secp256k1"
		if _, ok := ecKey(k); ok {
			t.Fatal("ecKey accepted an unsupported curve")
		}
	})

	t.Run("coordinate longer than the curve size", func(t *testing.T) {
		k := valid
		k.X = base64.RawURLEncoding.EncodeToString(append([]byte{1}, make([]byte, 32)...))
		if _, ok := ecKey(k); ok {
			t.Fatal("ecKey accepted a coordinate longer than the curve size")
		}
	})
}
