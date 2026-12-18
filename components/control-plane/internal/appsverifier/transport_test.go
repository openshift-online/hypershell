package appsverifier

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type issuer struct {
	key  *ecdsa.PrivateKey
	cert *x509.Certificate
	pem  []byte
}

func generate(t *testing.T, parent *issuer, id string, serial int64) issuer {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	crt := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature}
	if parent == nil {
		crt.IsCA = true
		crt.KeyUsage |= x509.KeyUsageCertSign
		parent = &issuer{key: key, cert: crt}
	} else {
		crt.DNSNames = []string{id}
		crt.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}
	}
	der, e := x509.CreateCertificate(rand.Reader, crt, parent.cert, &key.PublicKey, parent.key)
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	return issuer{key, parsed, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})}
}
func write(t *testing.T, c *credentials, file string, b []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.dir, file), b, 0600); err != nil {
		t.Fatal(err)
	}
}
func issue(t *testing.T, ca *issuer, c *credentials, n int64) {
	t.Helper()
	leaf := generate(t, ca, c.identity, n)
	der, e := x509.MarshalECPrivateKey(leaf.key)
	if e != nil {
		t.Fatal(e)
	}
	write(t, c, "tls.crt", leaf.pem)
	write(t, c, "tls.key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))
	write(t, c, "ca.crt", ca.pem)
}

func expireCache(c *credentials) { c.mu.Lock(); defer c.mu.Unlock(); c.next = time.Time{} }

// Verifies: OSG-SVCX-31.03
func TestRotation(t *testing.T) {
	ca := generate(t, nil, "", 1)
	client := &credentials{dir: t.TempDir(), identity: controllerDNS("hyp0")}
	server := &credentials{dir: t.TempDir(), identity: verifierDNS}
	issue(t, &ca, client, 2)
	issue(t, &ca, server, 3)
	peers := map[string]EnvoyScope{client.identity: {}}
	srv := httptest.NewUnstartedServer(serveRPC(func(_ context.Context, peer, _ string, r Request) (Answer, error) {
		if peer != client.identity {
			return Answer{}, errDenied
		}
		return Answer{IP: "ok"}, nil
	}))
	srv.TLS = server.server(peers)
	srv.StartTLS()
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	check := func(pass bool) {
		t.Helper()
		a, err := exchange[Request, Answer](t.Context(), client, addr, verifierDNS, Request{})
		if pass != (err == nil && a.IP == "ok") {
			t.Fatalf("expected pass=%v: %v", pass, err)
		}
	}
	check(true)
	// A partial update retains the last valid pair, never beyond expiry.
	write(t, server, "tls.key", []byte("incomplete"))
	expireCache(server)
	check(true)
	if _, err := server.load(time.Now().Add(2 * time.Hour)); err == nil {
		t.Fatal("retained expired server credentials")
	}
	issue(t, &ca, server, 4)
	expireCache(server)
	check(true)
	next := generate(t, nil, "", 5)
	write(t, server, "overlap.pem", next.pem)
	expireCache(server)
	write(t, client, "overlap.pem", ca.pem)
	issue(t, &next, client, 6)
	expireCache(client)
	check(true)
	write(t, server, "overlap.pem", ca.pem)
	issue(t, &next, server, 7)
	expireCache(server)
	check(true)
	write(t, server, "overlap.pem", nil)
	expireCache(server)
	write(t, client, "overlap.pem", nil)
	expireCache(client)
	check(true)
	issue(t, &ca, client, 8)
	write(t, client, "overlap.pem", next.pem)
	expireCache(client)
	check(false)
	issue(t, &next, client, 9)
	expireCache(client)
	for _, which := range []string{"wrong SAN", "classical", "missing client", "sibling"} {
		tc, err := client.client(verifierDNS)
		if err != nil {
			t.Fatal(err)
		}
		switch which {
		case "wrong SAN":
			tc.ServerName = inventoryDNS
		case "classical":
			tc.CurvePreferences = []tls.CurveID{tls.X25519}
			tc.VerifyConnection = nil
		case "missing client":
			tc.GetClientCertificate = nil
		case "sibling":
			other := &credentials{dir: t.TempDir(), identity: controllerDNS("hyp0-spoke1")}
			issue(t, &next, other, 10)
			tc, err = other.client(verifierDNS)
			if err != nil {
				t.Fatal(err)
			}
		}
		tr := &http.Transport{TLSClientConfig: tc}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+addr+rpcPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := tr.RoundTrip(req)
		if err == nil {
			_ = res.Body.Close()
			t.Fatalf("accepted %s handshake", which)
		}
	}
}

// Verifies: OSG-SVCX-31.01
func TestRequestBinding(t *testing.T) {
	cert := &x509.Certificate{DNSNames: []string{controllerDNS("hyp0")}}
	srv := serveRPC(func(_ context.Context, peer, ip string, q Request) (Answer, error) { return Answer{IP: ip}, nil })
	for i, stamp := range []int64{time.Now().Unix(), time.Now().Unix(), time.Now().Add(-time.Minute).Unix()} {
		b, err := json.Marshal(envelope[Request]{Nonce: "abcdefghijklmnopqrstuvwxyz", Time: stamp})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, rpcPath, bytes.NewReader(b))
		req.TLS = &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{cert}}, PeerCertificates: []*x509.Certificate{cert}}
		req.RemoteAddr = net.JoinHostPort("10.1.0.9", "34333")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if (rec.Code == 200) != (i == 0) {
			t.Fatalf("request %d status %d", i, rec.Code)
		}
	}
}

// Verifies: OSG-SVCX-31.02
func TestNoConfusedDeputy(t *testing.T) {
	who := controllerDNS("hyp0")
	scope := map[string]EnvoyScope{who: {SystemNamespace: "hyp0", Domain: "apps.hyp0.example.org"}}
	pod := Workload{"gateway", "uid", "proxy"}
	called := 0
	verifyRequest := verify(scope, pod, func(context.Context, Resolve) (Answer, error) { called++; return Answer{}, errDenied })
	for _, bad := range []Request{
		{Installation: "hyp0-spoke1", Replica: pod},
		{Installation: "hyp0", Replica: Workload{"gateway", "replaced", "proxy"}},
		{Installation: "hyp0", Replica: pod, Target: &Target{Gateway: "../../escape"}},
	} {
		if _, e := verifyRequest(t.Context(), who, "10.1.2.3", bad); e == nil {
			t.Fatal("accepted spoofed request")
		}
	}
	if called != 0 {
		t.Fatal("invalid input reached inventory")
	}
	for _, ip := range []string{"127.0.0.1", "::1", "169.254.169.254", "0.0.0.0", "example.org", "10.1.2.3:8000"} {
		if _, err := probe(t.Context(), ip, "a.apps.hyp0.example.org", nil); err == nil {
			t.Fatal("accepted invalid address")
		}
	}
}

// Verifies: OSG-SVCX-31.02
func TestSupervisorHybridRejectionIsNegativeEvidence(t *testing.T) {
	ca := generate(t, nil, "", 1)
	server := &credentials{dir: t.TempDir(), identity: "abc.apps.example.org"}
	issue(t, &ca, server, 2)
	m, err := server.load(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range []tls.CurveID{tls.X25519MLKEM768, tls.X25519} {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("probe sent application data") }))
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{m.pair}, CurvePreferences: []tls.CurveID{group}}
		srv.StartTLS()
		result, err := handshake(t.Context(), srv.Listener.Addr().String(), server.identity, ca.pem)
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if group == tls.X25519 && result.Failure != "invalid" {
			t.Fatalf("classical negotiation must invalidate existing proof, got %q", result.Failure)
		}
		if group == tls.X25519MLKEM768 && len(result.Chain) == 0 {
			t.Fatal("missing hybrid proof")
		}
	}
}
