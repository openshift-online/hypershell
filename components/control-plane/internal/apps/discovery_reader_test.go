package apps

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// A gateway in the grant file form (OSG-SVXT-07) accepts a renewed reader
// certificate only after the kubelet refreshes its grant mount. Until then
// discovery uses the previous certificate, which the gateway still accepts.
// Verifies: OSG-SVXT-07.04
func TestDiscoveryReaderFallsBackToAcceptedCertificateAfterRenewal(t *testing.T) {
	issuer := newTestIssuer(t)
	now := time.Now()
	old := issuer.leaf(t, "reader", now.Add(8*time.Hour))
	renewed := issuer.leaf(t, "reader", now.Add(24*time.Hour))
	denied := fmt.Errorf("receive service routes of gateway gw: %w", status.Error(codes.PermissionDenied, "unknown discovery reader"))
	same := func(a, b tls.Certificate) bool { return bytes.Equal(a.Certificate[0], b.Certificate[0]) }

	c := &controller{}
	// The gateway accepts the first certificate.
	if err := c.watchWithReader(t.Context(), "gw", old, now, func(cert tls.Certificate, accepted func()) error {
		accepted()
		return errors.New("stream rotated")
	}); err == nil || err.Error() != "stream rotated" {
		t.Fatalf("watch error = %v", err)
	}

	type call struct{ renewed bool }
	run := func(c *controller, current tls.Certificate, at time.Time, gateway func(tls.Certificate, func()) error) ([]call, error) {
		var calls []call
		err := c.watchWithReader(t.Context(), "gw", current, at, func(cert tls.Certificate, accepted func()) error {
			calls = append(calls, call{renewed: same(cert, renewed)})
			return gateway(cert, accepted)
		})
		return calls, err
	}
	// Grant not refreshed yet: the renewed certificate is rejected, the
	// previous one is accepted.
	lagging := func(cert tls.Certificate, accepted func()) error {
		if same(cert, renewed) {
			return denied
		}
		accepted()
		return errors.New("stream rotated")
	}
	calls, err := run(c, renewed, now, lagging)
	if len(calls) != 2 || !calls[0].renewed || calls[1].renewed || !errors.Is(err, denied) || !strings.Contains(err.Error(), "previous discovery reader certificate: stream rotated") {
		t.Fatalf("calls = %v, err = %v; want the renewed certificate, then the previous one, with both errors", calls, err)
	}
	if prev, ok := c.readers.previous("gw", renewed, now); !ok || !same(prev, old) {
		t.Fatal("a fallback stream must not replace the accepted certificate")
	}

	for name, tc := range map[string]struct {
		at      time.Time
		gateway func(tls.Certificate, func()) error
		forget  bool
	}{
		"previous certificate expired": {at: now.Add(9 * time.Hour), gateway: lagging},
		"not a reader rejection": {at: now, gateway: func(tls.Certificate, func()) error {
			return status.Error(codes.Unavailable, "connection refused")
		}},
		"rejected after routes arrived": {at: now, gateway: func(_ tls.Certificate, accepted func()) error {
			accepted()
			return denied
		}},
		"reader revoked": {at: now, gateway: lagging, forget: true},
	} {
		t.Run(name, func(t *testing.T) {
			c := &controller{}
			c.readers.accept("gw", old)
			if tc.forget {
				c.readers.forget("gw")
			}
			calls, err := run(c, renewed, tc.at, tc.gateway)
			if len(calls) != 1 || err == nil {
				t.Fatalf("calls = %v, err = %v; want one attempt that returns its error", calls, err)
			}
		})
	}

	// The gateway that rejects the accepted certificate itself gets no retry.
	c = &controller{}
	c.readers.accept("gw", renewed)
	if calls, err := run(c, renewed, now, func(tls.Certificate, func()) error { return denied }); len(calls) != 1 || !errors.Is(err, denied) {
		t.Fatalf("calls = %v, err = %v; want one attempt", calls, err)
	}
	// Once the grant is refreshed, the renewed certificate becomes the
	// accepted one.
	c = &controller{}
	c.readers.accept("gw", old)
	if _, err := run(c, renewed, now, func(_ tls.Certificate, accepted func()) error { accepted(); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.readers.previous("gw", renewed, now); ok {
		t.Fatal("the renewed certificate was not recorded as accepted")
	}
}
