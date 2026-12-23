package openshellclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

// testCA is a throwaway certificate authority for a TLS test: it issues the
// gateway's serving certificate and the discovery client certificate, so a test
// can prove which CA a peer trusts.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
	pool *x509.CertPool
	pem  []byte
}

func newTestCA(t *testing.T, commonName string) *testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatalf("create CA certificate: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse CA certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &testCA{
		cert: cert,
		key:  key,
		pool: pool,
		pem:  pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
	}
}

// issue returns a leaf certificate signed by the CA, as a parsed tls.Certificate
// and as PEM certificate and key.
func (ca *testCA) issue(t *testing.T, commonName string, organizations []string, dnsNames []string, usage x509.ExtKeyUsage) (tls.Certificate, []byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate leaf key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName, Organization: organizations},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{usage},
		DNSNames:     dnsNames,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca.cert, key.Public(), ca.key)
	if err != nil {
		t.Fatalf("create leaf certificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("marshal leaf key: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("X509KeyPair: %v", err)
	}
	return certificate, certPEM, keyPEM
}

// startTLSGateway serves fake over a real TLS listener. When requireClient is
// true the server requires and verifies a client certificate against ca.
func startTLSGateway(t *testing.T, ca *testCA, serverCert tls.Certificate, requireClient bool, fake *fakeDiscovery) string {
	t.Helper()
	clientAuth := tls.NoClientCert
	if requireClient {
		clientAuth = tls.RequireAndVerifyClientCert
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   clientAuth,
		ClientCAs:    ca.pool,
	})))
	openshellv1.RegisterServiceDiscoveryServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	return lis.Addr().String()
}

// Verifies: OSG-DISC-05.01, OSG-DISC-05.04
func TestDialWithClientCertificatePresentsCertificateOverMTLS(t *testing.T) {
	ca := newTestCA(t, "gateway-ca")
	serverCert, _, _ := ca.issue(t, "openshell-gateway", nil, []string{"gateway.test"}, x509.ExtKeyUsageServerAuth)
	_, clientCertPEM, clientKeyPEM := ca.issue(t, "discovery-client", []string{"discovery"}, nil, x509.ExtKeyUsageClientAuth)

	fake := &fakeDiscovery{snapshot: sampleSnapshot("rev-1", "abc.apps.example.com")}
	address := startTLSGateway(t, ca, serverCert, true, fake)

	cred, err := NewClientCertificate(clientCertPEM, clientKeyPEM, ca.pem)
	if err != nil {
		t.Fatalf("NewClientCertificate: %v", err)
	}
	// The test listens on 127.0.0.1 while the certificate names gateway.test, so
	// the session verifies the name the gateway actually serves.
	cred.ServerName = "gateway.test"
	session, err := DialWithClientCertificate("https://"+address, cred)
	if err != nil {
		t.Fatalf("DialWithClientCertificate: %v", err)
	}
	defer func() { _ = session.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := session.GetServiceRouteSnapshot(ctx, AllWorkspacesScope()); err != nil {
		t.Fatalf("GetServiceRouteSnapshot over mTLS: %v", err)
	}

	chains := fake.recordedPeerChains()
	if len(chains) != 1 || len(chains[0]) == 0 {
		t.Fatalf("gateway saw peer chains %v, want the presented client certificate", chains)
	}
	if got := chains[0][0].Subject.Organization; len(got) != 1 || got[0] != "discovery" {
		t.Fatalf("client certificate organizations = %v, want [discovery]", got)
	}
	// A certificate-authenticated session must not also claim a bearer identity.
	if bearers := fake.recordedBearers(); len(bearers) != 1 || bearers[0] != "" {
		t.Fatalf("bearer metadata = %v, want none on a certificate-authenticated session", bearers)
	}
}

// Verifies: OSG-DISC-05.02
func TestDialWithClientCertificateRefusesGatewayFromAnotherCA(t *testing.T) {
	gatewayCA := newTestCA(t, "gateway-ca")
	otherCA := newTestCA(t, "other-ca")
	serverCert, _, _ := gatewayCA.issue(t, "openshell-gateway", nil, []string{"gateway.test"}, x509.ExtKeyUsageServerAuth)
	_, clientCertPEM, clientKeyPEM := gatewayCA.issue(t, "discovery-client", []string{"discovery"}, nil, x509.ExtKeyUsageClientAuth)

	fake := &fakeDiscovery{snapshot: sampleSnapshot("rev-1")}
	address := startTLSGateway(t, gatewayCA, serverCert, true, fake)

	cred, err := NewClientCertificate(clientCertPEM, clientKeyPEM, gatewayCA.pem)
	if err != nil {
		t.Fatalf("NewClientCertificate: %v", err)
	}
	// Verify the gateway against a CA that did not sign its certificate.
	cred.RootCAs = otherCA.pool
	cred.ServerName = "gateway.test"
	session, err := DialWithClientCertificate("https://"+address, cred)
	if err != nil {
		t.Fatalf("DialWithClientCertificate: %v", err)
	}
	defer func() { _ = session.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err = session.GetServiceRouteSnapshot(ctx, AllWorkspacesScope())
	if err == nil {
		t.Fatal("GetServiceRouteSnapshot error = nil, want a failed handshake against an untrusted gateway CA")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "certificate") {
		t.Fatalf("error = %v, want a certificate verification failure", err)
	}
	if calls := fake.recordedCalls(); calls != 0 {
		t.Fatalf("gateway calls = %d, want 0: the handshake must fail before the RPC", calls)
	}
}

// Verifies: OSG-DISC-05.02
func TestDialWithClientCertificateRejectedWhenGatewayDoesNotTrustIt(t *testing.T) {
	gatewayCA := newTestCA(t, "gateway-ca")
	otherCA := newTestCA(t, "other-ca")
	serverCert, _, _ := gatewayCA.issue(t, "openshell-gateway", nil, []string{"gateway.test"}, x509.ExtKeyUsageServerAuth)
	// A client certificate from a CA the gateway does not trust.
	_, clientCertPEM, clientKeyPEM := otherCA.issue(t, "discovery-client", []string{"discovery"}, nil, x509.ExtKeyUsageClientAuth)

	fake := &fakeDiscovery{snapshot: sampleSnapshot("rev-1")}
	address := startTLSGateway(t, gatewayCA, serverCert, true, fake)

	cred, err := NewClientCertificate(clientCertPEM, clientKeyPEM, gatewayCA.pem)
	if err != nil {
		t.Fatalf("NewClientCertificate: %v", err)
	}
	cred.ServerName = "gateway.test"
	session, err := DialWithClientCertificate("https://"+address, cred)
	if err != nil {
		t.Fatalf("DialWithClientCertificate: %v", err)
	}
	defer func() { _ = session.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := session.GetServiceRouteSnapshot(ctx, AllWorkspacesScope()); err == nil {
		t.Fatal("GetServiceRouteSnapshot error = nil, want the gateway to reject an untrusted client certificate")
	}
	if calls := fake.recordedCalls(); calls != 0 {
		t.Fatalf("gateway calls = %d, want 0: the handshake must fail before the RPC", calls)
	}
}

// Verifies: OSG-DISC-05.03
func TestClientCertificateDialModeFailsClosedWithoutMaterial(t *testing.T) {
	ca := newTestCA(t, "gateway-ca")
	clientCert, clientCertPEM, clientKeyPEM := ca.issue(t, "discovery-client", []string{"discovery"}, nil, x509.ExtKeyUsageClientAuth)

	if _, err := DialWithClientCertificate("https://gateway.test", ClientCertificate{}); err == nil {
		t.Fatal("DialWithClientCertificate without a certificate error = nil, want a fail-closed error")
	}
	if _, err := DialWithClientCertificate("https://gateway.test", ClientCertificate{Certificate: clientCert}); err == nil {
		t.Fatal("DialWithClientCertificate without a CA error = nil, want a fail-closed error")
	}
	if _, err := DialWithClientCertificate("  ", ClientCertificate{Certificate: clientCert, RootCAs: ca.pool}); err == nil {
		t.Fatal("DialWithClientCertificate with an empty endpoint error = nil, want an error")
	}

	if _, err := NewClientCertificate(clientCertPEM, clientKeyPEM, []byte("not a certificate")); err == nil {
		t.Fatal("NewClientCertificate with a garbage CA bundle error = nil, want an error")
	}
	if _, err := NewClientCertificate([]byte("not a certificate"), clientKeyPEM, ca.pem); err == nil {
		t.Fatal("NewClientCertificate with a garbage certificate error = nil, want an error")
	}
	_, _, otherKeyPEM := ca.issue(t, "other", nil, []string{"other.test"}, x509.ExtKeyUsageClientAuth)
	if _, err := NewClientCertificate(clientCertPEM, otherKeyPEM, ca.pem); err == nil {
		t.Fatal("NewClientCertificate with a mismatched key error = nil, want an error")
	}
}
