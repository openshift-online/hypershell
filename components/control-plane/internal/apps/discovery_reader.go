package apps

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// readerCache holds, per gateway, the reader certificate of the last
// discovery stream that the gateway accepted.
//
// In the grant file form (OSG-SVXT-07) the gateway reads the reader
// fingerprint from a mounted Secret. The kubelet refreshes that mount some
// time after prepare() writes the fingerprint of a renewed reader
// certificate. Until then the gateway rejects the renewed certificate and
// still accepts the previous one, which stays valid for the renewal margin
// (readerCertificateRenewBefore). Discovery uses the previous certificate in
// that window, so a renewal does not disconnect the gateway. Revocation
// deletes the reader Secret and empties the grant, so the fallback never
// outlives a revocation: without a current Secret discovery does not start.
type readerCache struct {
	mu       sync.Mutex
	accepted map[string]tls.Certificate
}

func (r *readerCache) accept(gateway string, cert tls.Certificate) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.accepted == nil {
		r.accepted = map[string]tls.Certificate{}
	}
	r.accepted[gateway] = cert
}

func (r *readerCache) forget(gateway string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.accepted, gateway)
}

// previous returns the last accepted certificate of the gateway when it is
// not current and has not expired at now.
func (r *readerCache) previous(gateway string, current tls.Certificate, now time.Time) (tls.Certificate, bool) {
	r.mu.Lock()
	prev, ok := r.accepted[gateway]
	r.mu.Unlock()
	if !ok || len(prev.Certificate) == 0 || len(current.Certificate) == 0 || bytes.Equal(prev.Certificate[0], current.Certificate[0]) {
		return tls.Certificate{}, false
	}
	leaf, err := x509.ParseCertificate(prev.Certificate[0])
	if err != nil || !now.Before(leaf.NotAfter) {
		return tls.Certificate{}, false
	}
	return prev, true
}

// rejectedReader reports whether the gateway refused the reader identity.
// OpenShell checks the grant after the TLS handshake and answers an
// ungranted fingerprint with PermissionDenied and an expired certificate with
// Unauthenticated (crates/openshell-server/src/auth/discovery.rs, grant, at
// v0.1.12-rhaiv.3).
func rejectedReader(err error) bool {
	c := status.Code(err)
	return c == codes.PermissionDenied || c == codes.Unauthenticated
}

// watchWithReader opens discovery with the current reader certificate. When
// the gateway rejects it before any snapshot arrives, it retries once with
// the last accepted certificate (see readerCache). The rejection is logged,
// and returned with the retry's error when the retry fails too.
func (c *controller) watchWithReader(ctx context.Context, gateway string, current tls.Certificate, now time.Time, watch func(cert tls.Certificate, accepted func()) error) error {
	delivered := false
	err := watch(current, func() {
		delivered = true
		c.readers.accept(gateway, current)
	})
	if err == nil || delivered || !rejectedReader(err) {
		return err
	}
	prev, ok := c.readers.previous(gateway, current, now)
	if !ok {
		return err
	}
	slog.WarnContext(ctx, "Gateway rejected the renewed discovery reader certificate; using the previous one until its grant updates", "gateway", gateway, "error", redactError(err))
	if retryErr := watch(prev, func() {}); retryErr != nil {
		return errors.Join(err, fmt.Errorf("previous discovery reader certificate: %w", retryErr))
	}
	return nil
}
