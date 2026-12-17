package gateway

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	cryptoRand "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// testPKI is a throwaway CA that can issue server certificates for the fake
// PostgreSQL server below.
type testPKI struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pem  string
}

func newTestPKI(t *testing.T, name string) *testPKI {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), cryptoRand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(cryptoRand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create CA: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse CA: %v", err)
	}
	return &testPKI{cert: cert, key: key, pem: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

// serverCert issues a server certificate valid for ip between notBefore and notAfter.
func (p *testPKI) serverCert(t *testing.T, ip string, notBefore, notAfter time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), cryptoRand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "db"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP(ip)},
	}
	der, err := x509.CreateCertificate(cryptoRand.Reader, tmpl, p.cert, &key.PublicKey, p.key)
	if err != nil {
		t.Fatalf("create server certificate: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// fakePostgresMarker is the message of the ErrorResponse the fake server sends
// after a successful TLS handshake. A client error carrying it proves the
// handshake was accepted and the client spoke PostgreSQL over the TLS session.
const fakePostgresMarker = "fake postgres reached over verified TLS"

// startFakeTLSPostgres listens on 127.0.0.1, answers the PostgreSQL SSLRequest
// with 'S' and performs a TLS handshake with cert. On success it reads the
// client's startup message and answers with a FATAL ErrorResponse carrying
// fakePostgresMarker, so a client that accepts the certificate fails with that
// marker and one that rejects it fails in the handshake without it.
func startFakeTLSPostgres(t *testing.T, cert tls.Certificate) (host, port string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				buf := make([]byte, 8) // SSLRequest
				if _, err := io.ReadFull(conn, buf); err != nil {
					return
				}
				if _, err := conn.Write([]byte("S")); err != nil {
					return
				}
				tconn := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}})
				if err := tconn.Handshake(); err != nil {
					return
				}
				// Startup message: int32 length (including itself), then the body.
				if _, err := io.ReadFull(tconn, buf[:4]); err != nil {
					return
				}
				if _, err := io.CopyN(io.Discard, tconn, int64(binary.BigEndian.Uint32(buf[:4]))-4); err != nil {
					return
				}
				fields := "SFATAL\x00VFATAL\x00CXX000\x00M" + fakePostgresMarker + "\x00\x00"
				msg := append([]byte{'E'}, binary.BigEndian.AppendUint32(nil, uint32(4+len(fields)))...)
				_, _ = tconn.Write(append(msg, fields...))
			}()
		}
	}()
	host, port, _ = net.SplitHostPort(ln.Addr().String())
	return host, port
}

func adminCredsFor(t *testing.T, host, port, caBundle string) *adminCredentials {
	t.Helper()
	files := validAdminFiles(t)
	files["host"], files["port"], files["sslrootcert"] = host, port, caBundle
	creds, err := readAdminCredentials(writeAdminDir(t, files))
	if err != nil {
		t.Fatalf("read admin credentials: %v", err)
	}
	return creds
}

// TestDatabaseServerCertificateFailsClosed checks that an expired, mismatched or
// untrusted server certificate, or a CA bundle that lacks the server's CA, stops
// both the admin connection and the gateway readiness probe with a tls_failed
// error that names the certificate problem, and that a bundle holding the old and
// the new CA still verifies (the rotation overlap of OSG-DBS-05).
// Verifies: OSG-DBS-05.01, OSG-DBS-05.02
func TestDatabaseServerCertificateFailsClosed(t *testing.T) {
	now := time.Now()
	ca := newTestPKI(t, "server-ca")
	other := newTestPKI(t, "other-ca")
	good := ca.serverCert(t, "127.0.0.1", now.Add(-time.Hour), now.Add(time.Hour))

	cases := []struct {
		name     string
		cert     tls.Certificate
		bundle   string
		wantFail string // substring of the driver error; empty means the handshake must succeed
	}{
		{"valid certificate", good, ca.pem, ""},
		{"rotation overlap: bundle holds old and new CA", good, other.pem + ca.pem, ""},
		{"expired certificate", ca.serverCert(t, "127.0.0.1", now.Add(-48*time.Hour), now.Add(-24*time.Hour)), ca.pem, "expired"},
		{"hostname mismatch", ca.serverCert(t, "127.0.0.2", now.Add(-time.Hour), now.Add(time.Hour)), ca.pem, "127.0.0.2"},
		{"server signed by a CA outside the bundle", good, other.pem, "unknown authority"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel() // the failing cases wait out the probe's retry backoff
			host, port := startFakeTLSPostgres(t, tc.cert)
			creds := adminCredsFor(t, host, port, tc.bundle)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()

			_, release, adminErr := openAdminConn(ctx, creds)
			release()
			connector, err := tenantProbeConnector(creds, "gw_abc", "pw")
			if err != nil {
				t.Fatalf("tenantProbeConnector: %v", err)
			}
			probeErr := pingTenant(ctx, connector)

			for label, err := range map[string]error{"admin": adminErr, "probe": probeErr} {
				if err == nil {
					t.Fatalf("%s connection to a fake server unexpectedly succeeded", label)
				}
				if tc.wantFail == "" {
					// The handshake was accepted and the client reached the fake
					// server's PostgreSQL response.
					if !strings.Contains(err.Error(), fakePostgresMarker) {
						t.Errorf("%s: did not get past TLS to the server: %v", label, err)
					}
					continue
				}
				if strings.Contains(err.Error(), fakePostgresMarker) {
					t.Errorf("%s: invalid certificate accepted: %v", label, err)
				}
				if got := connErrorCategory(err); got != connErrorTLSFailed {
					t.Errorf("%s: category = %q, want %q (err: %v)", label, got, connErrorTLSFailed, err)
				}
				if !strings.Contains(err.Error(), tc.wantFail) {
					t.Errorf("%s: error %q does not mention %q", label, err, tc.wantFail)
				}
			}
			if tc.wantFail != "" {
				msg := wrapAdminConnError(adminErr).Error()
				if !strings.Contains(msg, connErrorTLSFailed) || !strings.Contains(msg, tc.wantFail) {
					t.Errorf("wrapped admin error is not actionable: %q", msg)
				}
				// The readiness probe's final, redacted error must stay actionable too.
				final := verifyTenantConn(ctx, creds, "abc", "gw_abc", "pw")
				if final == nil || !strings.Contains(final.Error(), connErrorTLSFailed) || !strings.Contains(final.Error(), tc.wantFail) {
					t.Errorf("final probe error is not actionable: %v", final)
				}
			}
		})
	}
}
