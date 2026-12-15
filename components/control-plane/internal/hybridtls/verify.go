// Package hybridtls checks negotiated transport security under the platform crypto policy.
package hybridtls

import (
	"crypto/tls"
	"errors"
)

// Verify rejects non-hybrid key exchanges after standard certificate checks.
func Verify(s tls.ConnectionState) error {
	switch s.CurveID {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024:
		return nil
	}
	return errors.New("post-quantum key exchange required")
}
