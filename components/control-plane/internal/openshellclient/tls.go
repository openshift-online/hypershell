package openshellclient

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// ClientCertificate is the TLS material a gateway session presents when the
// gateway authorizes a client certificate instead of an OIDC bearer token.
// OpenShell's service discovery authenticates a certificate carrying the
// discovery role (OU=discovery) whose SHA-256 fingerprint is listed in the
// gateway's discovery grants file
// (specs/platform/openshell-service-discovery-client.spec.md, OSG-DISC-05).
type ClientCertificate struct {
	// Certificate is the client certificate chain and its private key.
	Certificate tls.Certificate
	// RootCAs verifies the gateway's serving certificate. It is the CA that
	// issued the gateway's TLS certificate, which is also the CA that issues the
	// discovery client certificate. It is required: a certificate-authenticated
	// session never falls back to skipping server verification.
	RootCAs *x509.CertPool
	// ServerName overrides the name verified in the gateway's serving
	// certificate. Empty verifies the host of the dialed authority.
	ServerName string
}

// NewClientCertificate parses a PEM client certificate, its PEM private key, and
// the PEM CA bundle that verifies the gateway. A malformed certificate, a key
// that does not match it, or an empty CA bundle is an error: the caller gets no
// partially configured material.
func NewClientCertificate(certPEM, keyPEM, caPEM []byte) (ClientCertificate, error) {
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return ClientCertificate{}, fmt.Errorf("load client certificate: %w", err)
	}
	if len(cert.Certificate) == 0 {
		return ClientCertificate{}, fmt.Errorf("load client certificate: empty certificate chain")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return ClientCertificate{}, fmt.Errorf("load client certificate: CA bundle contains no valid certificates")
	}
	return ClientCertificate{Certificate: cert, RootCAs: roots}, nil
}

// DialWithClientCertificate opens a session to the gateway's OpenShell gRPC
// endpoint that authenticates with a client certificate and presents no bearer
// token. The gateway's serving certificate is verified against cred.RootCAs, so
// a gateway presenting a certificate from another CA fails the handshake rather
// than being trusted (OSG-DISC-05). It is off by default in the sense that
// nothing selects it until discovery is enabled: Dial keeps the bearer path every
// existing gateway uses.
func DialWithClientCertificate(endpoint string, cred ClientCertificate) (*Session, error) {
	authority := normalizeEndpoint(endpoint)
	if authority == "" {
		return nil, fmt.Errorf("empty gateway endpoint")
	}
	if len(cred.Certificate.Certificate) == 0 || cred.Certificate.PrivateKey == nil {
		return nil, fmt.Errorf("client certificate dial mode for gateway %q: client certificate and key are required", authority)
	}
	if cred.RootCAs == nil {
		return nil, fmt.Errorf("client certificate dial mode for gateway %q: the gateway CA is required to verify the server", authority)
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cred.Certificate},
		RootCAs:      cred.RootCAs,
		ServerName:   cred.ServerName,
	}
	conn, err := grpc.NewClient(authority, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	if err != nil {
		return nil, fmt.Errorf("dial openshell gateway %q: %w", authority, err)
	}
	return NewSessionWithConn(conn, ""), nil
}
