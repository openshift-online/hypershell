package grpctransport

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Verifies: OSG-SVCX-15.03
func TestServiceTransport(t *testing.T) {
	if ServiceCredentials().Info().SecurityProtocol != "tls" {
		t.Fatal("service transport must use TLS")
	}
	for _, tc := range []struct {
		name      string
		group     tls.CurveID
		trust, ok bool
	}{
		{"hybrid", tls.X25519MLKEM768, true, true},
		{"classical", tls.X25519, true, false},
		{"untrusted", tls.X25519MLKEM768, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewUnstartedServer(http.NotFoundHandler())
			s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tc.group}}
			s.StartTLS()
			defer s.Close()
			cfg := serviceTLSConfig()
			cfg.RootCAs = x509.NewCertPool()
			if tc.trust {
				cfg.RootCAs.AddCert(s.Certificate())
			}
			c, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", s.Listener.Addr().String(), cfg)
			if c != nil {
				_ = c.Close()
			}
			if (err == nil) != tc.ok {
				t.Fatalf("handshake: %v", err)
			}
		})
	}
}
