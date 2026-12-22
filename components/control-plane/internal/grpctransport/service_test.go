package grpctransport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	pb "google.golang.org/grpc/health/grpc_health_v1"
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

// Verifies: OSG-SVCX-32.04, OSG-SVCX-15.03
func TestServiceReconnectAfterStalledHandshake(t *testing.T) {
	// The retiring endpoint accepts a socket but never completes TLS. Every
	// subsequent connection reaches the replacement API server.
	server := grpc.NewServer()
	pb.RegisterHealthServer(server, health.NewServer())
	s := httptest.NewUnstartedServer(server)
	s.EnableHTTP2 = true
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}}
	s.StartTLS()
	defer s.Close()

	cfg := serviceTLSConfig()
	cfg.RootCAs = x509.NewCertPool()
	cfg.RootCAs.AddCert(s.Certificate())
	var attempts atomic.Int32
	dial := func(ctx context.Context, addr string) (net.Conn, error) {
		if attempts.Add(1) == 1 {
			client, stalled := net.Pipe()
			t.Cleanup(func() { _ = stalled.Close() })
			go func() { _, _ = io.Copy(io.Discard, stalled) }()
			return client, nil
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	params := ServiceConnectParams()
	b := params.Backoff
	if b.Jitter <= 0 || b.BaseDelay <= 0 || b.Multiplier <= 1 || b.MaxDelay < b.BaseDelay {
		t.Fatal("expected bounded exponential reconnect backoff with jitter")
	}
	if params.MinConnectTimeout > 2*time.Second || time.Duration(float64(b.MaxDelay)*(1+b.Jitter)) > 2*time.Second {
		t.Fatal("reconnect budget exceeded")
	}
	conn, err := grpc.NewClient("passthrough:///"+s.Listener.Addr().String(),
		grpc.WithTransportCredentials(credentials.NewTLS(cfg)),
		grpc.WithConnectParams(params),
		grpc.WithContextDialer(dial))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// WaitForReady is only for this read-only test probe. The normal fleet
	// heartbeat, inventory and authorization deadlines remain independent.
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	reply, err := pb.NewHealthClient(conn).Check(ctx, &pb.HealthCheckRequest{}, grpc.WaitForReady(true))
	if err != nil || reply.GetStatus() != pb.HealthCheckResponse_SERVING || attempts.Load() != 2 {
		t.Fatalf("replacement endpoint unreachable after %d attempts: %v", attempts.Load(), err)
	}
}
