package appsverifier

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	ServerDir    = "/etc/hypershell-verifier"
	ClientDir    = "/etc/hypershell-apps/verifier"
	gatewayNS    = "hypershell-apps"
	verifierDNS  = "apps-verifier.hypershell-apps.svc.cluster.local"
	inventoryDNS = "apps-inventory.hypershell-apps.svc.cluster.local"
)

func controllerDNS(ns string) string { return "hypershell-controller." + ns + ".svc.cluster.local" }

// Material is one complete, immutable snapshot. Never publish a partial pair
// during a projected volume switch. Existing sessions cannot outlive one RPC.
type material struct {
	expires time.Time
	pair    tls.Certificate
	roots   *x509.CertPool
}
type credentials struct {
	dir, identity string
	mu            sync.Mutex
	current       *material
	next          time.Time
}

func (c *credentials) load(now time.Time) (*material, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !now.Before(c.next) {
		m, err := readMaterial(c.dir, c.identity, now)
		if err == nil {
			c.current = m
			c.next = now.Add(30 * time.Second)
			if c.next.After(m.expires) {
				c.next = m.expires
			}
			slog.Info("Application verification credentials reloaded", "event", "verifier_reload", "serial", m.pair.Leaf.SerialNumber.Text(16))
		} else {
			c.next = now.Add(time.Second)
			slog.Warn("Application verification credentials unavailable", "event", "verifier_reload_error")
		}
	}
	m := c.current
	if m == nil || now.Before(m.pair.Leaf.NotBefore) || !now.Before(m.expires) {
		return nil, errors.New("no valid verification credentials")
	}
	return m, nil
}
func readMaterial(dir, identity string, now time.Time) (*material, error) {
	// Projected volumes publish one generation via an atomic symlink.
	before, readErr := os.Readlink(filepath.Join(dir, "..data"))
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read volume revision: %w", readErr)
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err != nil {
		return nil, fmt.Errorf("read workload key pair: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || !exactIdentity(leaf, identity) {
		return nil, errors.New("invalid verification identity")
	}
	pair.Leaf = leaf
	roots := x509.NewCertPool()
	for _, file := range []string{"ca.crt", "overlap.pem"} {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if file == "overlap.pem" && (errors.Is(err, os.ErrNotExist) || (err == nil && len(b) == 0)) {
			continue
		}
		if err != nil || !roots.AppendCertsFromPEM(b) {
			return nil, errors.New("invalid verification trust bundle")
		}
	}
	chain := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("parse certificate: %w", err)
		}
		chain.AddCert(cert)
	}
	usages := []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	if identity == inventoryDNS {
		usages = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
	if identity == verifierDNS {
		usages = append(usages, x509.ExtKeyUsageServerAuth)
	}
	expiry := leaf.NotAfter
	for _, usage := range usages {
		paths, e := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: chain, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{usage}})
		if e != nil {
			return nil, fmt.Errorf("validate verification key pair: %w", e)
		}
		for _, cert := range paths[0] {
			if cert.NotAfter.Before(expiry) {
				expiry = cert.NotAfter
			}
		}
	}
	after, readErr := os.Readlink(filepath.Join(dir, "..data"))
	if after != before || (readErr != nil && !errors.Is(readErr, os.ErrNotExist)) {
		return nil, errors.New("credential volume changed during reload")
	}
	return &material{expiry, pair, roots}, nil
}

func exactIdentity(c *x509.Certificate, name string) bool {
	return c != nil && !c.IsCA && len(c.DNSNames) == 1 && c.DNSNames[0] == name && len(c.URIs)+len(c.IPAddresses)+len(c.EmailAddresses) == 0
}
func hybridConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true, VerifyConnection: requireHybrid}
}

var errHybrid = errors.New("hybrid TLS 1.3 required")

func requireHybrid(s tls.ConnectionState) error {
	if s.Version != tls.VersionTLS13 || s.CurveID != tls.X25519MLKEM768 {
		return errHybrid
	}
	return nil
}
func (c *credentials) server(peers map[string]EnvoyScope) *tls.Config {
	cfg := hybridConfig()
	cfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if hello.ServerName != c.identity {
			return nil, errors.New("wrong verification server")
		}
		m, err := c.load(time.Now())
		if err != nil {
			return nil, err
		}
		t := hybridConfig()
		t.Certificates = []tls.Certificate{m.pair}
		t.ClientAuth = tls.RequireAndVerifyClientCert
		t.ClientCAs = m.roots
		t.VerifyConnection = func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) > 0 {
				for name := range peers {
					if exactIdentity(s.PeerCertificates[0], name) {
						return requireHybrid(s)
					}
				}
			}
			return errors.New("unknown verification peer")
		}
		return t, nil
	}
	return cfg
}
func (c *credentials) client(server string) (*tls.Config, error) {
	m, err := c.load(time.Now())
	if err != nil {
		return nil, err
	}
	t := hybridConfig()
	t.ServerName = server
	t.RootCAs = m.roots
	t.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &m.pair, nil }
	t.VerifyConnection = func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) == 0 || !exactIdentity(s.PeerCertificates[0], server) {
			return errors.New("wrong server identity")
		}
		return requireHybrid(s)
	}
	return t, nil
}
