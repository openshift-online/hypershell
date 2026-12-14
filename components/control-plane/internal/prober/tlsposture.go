package prober

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strings"
)

// TLS posture probe kinds (OBS-PRB-12). The kind label tells the dashboard what
// sort of endpoint a target is, so each endpoint family can be read on its own.
const (
	// TLSKindEndpoint labels a configured public endpoint (HYPERSHELL_PROBE_TLS_TARGETS).
	TLSKindEndpoint = "endpoint"
	// TLSKindAPI labels a production API instance (HYPERSHELL_PROBE_API_INSTANCES).
	TLSKindAPI = "api"
	// TLSKindGateway labels the gateway ingress of one managed cluster, measured
	// through one eligible gateway on that cluster.
	TLSKindGateway = "gateway"
)

// TLSPosture is what one TLS handshake negotiated (OBS-PRB-12).
type TLSPosture struct {
	// Version is the negotiated TLS version, for example "TLS 1.3".
	Version string
	// KeyExchange is the negotiated key-exchange group, for example
	// "X25519MLKEM768" or "X25519".
	KeyExchange string
	// CertKey is the leaf certificate's public key type and size, for example
	// "RSA-2048" or "ECDSA-P256".
	CertKey string
	// QuantumSafe is true when the key exchange is a hybrid or pure ML-KEM group.
	QuantumSafe bool
}

// tlsPostureDialer completes one TLS handshake with addr and returns the
// connection state. It is a seam for tests.
type tlsPostureDialer func(ctx context.Context, addr string) (tls.ConnectionState, error)

// newTLSPostureDialer returns a dialer that handshakes exactly as an external
// client does (OBS-PRB-01): normal certificate verification and the Go runtime's
// default key-exchange groups. It never pins groups, cipher suites, or a maximum
// TLS version (cryptographic guardrails in the security standard), so a server
// that supports a quantum-safe group can select it.
//
// tlsConfig is nil in production (the system trust store verifies the
// certificate); tests supply a config that trusts their test CA.
func newTLSPostureDialer(tlsConfig *tls.Config) tlsPostureDialer {
	return func(ctx context.Context, addr string) (tls.ConnectionState, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return tls.ConnectionState{}, fmt.Errorf("parse TLS target %q: %w", addr, err)
		}
		cfg := tlsConfig.Clone()
		if cfg == nil {
			cfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		if cfg.MinVersion == 0 {
			cfg.MinVersion = tls.VersionTLS12
		}
		if cfg.ServerName == "" {
			cfg.ServerName = host
		}
		dialer := &tls.Dialer{Config: cfg}
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return tls.ConnectionState{}, fmt.Errorf("TLS handshake with %s: %w", addr, err)
		}
		defer func() { _ = conn.Close() }()
		tlsConn, ok := conn.(*tls.Conn)
		if !ok {
			return tls.ConnectionState{}, fmt.Errorf("TLS handshake with %s: unexpected connection type %T", addr, conn)
		}
		return tlsConn.ConnectionState(), nil
	}
}

// probeTLSPosture runs one TLS posture probe (OBS-PRB-12) against addr under
// ctx, which carries the per-probe timeout.
func probeTLSPosture(ctx context.Context, dial tlsPostureDialer, addr string) (TLSPosture, error) {
	state, err := dial(ctx, addr)
	if err != nil {
		return TLSPosture{}, err
	}
	return postureFromState(state), nil
}

// postureFromState classifies a completed handshake (OBS-PRB-12).
func postureFromState(state tls.ConnectionState) TLSPosture {
	keyExchange := keyExchangeName(state.CurveID)
	posture := TLSPosture{
		Version:     tls.VersionName(state.Version),
		KeyExchange: keyExchange,
		CertKey:     "unknown",
		QuantumSafe: isQuantumSafeGroup(keyExchange),
	}
	if len(state.PeerCertificates) > 0 {
		posture.CertKey = certKeyName(state.PeerCertificates[0])
	}
	return posture
}

// keyExchangeName names the negotiated key-exchange group. Go reports a zero
// CurveID when the handshake used no (EC)DHE group, for example RSA key
// transport in TLS 1.2.
func keyExchangeName(id tls.CurveID) string {
	if id == 0 {
		return "none"
	}
	return id.String()
}

// isQuantumSafeGroup reports whether a key-exchange group includes ML-KEM
// (FIPS 203), either as a hybrid (X25519MLKEM768, SecP256r1MLKEM768,
// SecP384r1MLKEM1024) or as a pure group (MLKEM768, MLKEM1024).
func isQuantumSafeGroup(name string) bool {
	return strings.Contains(strings.ToUpper(name), "MLKEM")
}

// certKeyName names a certificate's public key type and size.
func certKeyName(cert *x509.Certificate) string {
	switch key := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA-%d", key.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA-" + strings.ReplaceAll(key.Curve.Params().Name, "-", "")
	case ed25519.PublicKey:
		return "Ed25519"
	default:
		if cert.PublicKeyAlgorithm != x509.UnknownPublicKeyAlgorithm {
			return cert.PublicKeyAlgorithm.String()
		}
		return "unknown"
	}
}

// normalizeTLSTarget turns a configured target (a URL or host[:port]) into the
// host:port the probe dials. It returns "" for an empty target. A target with
// no port uses 443.
func normalizeTLSTarget(raw string) string {
	return normalizeGatewayEndpoint(raw)
}

// TLSTarget is one endpoint the TLS posture probe measures (OBS-PRB-12).
type TLSTarget struct {
	// Kind is the endpoint family (TLSKindEndpoint, TLSKindAPI, TLSKindGateway).
	Kind string
	// Name is the target label: host:port for endpoints and API instances, the
	// managed cluster name for gateway ingress.
	Name string
	// Addr is the host:port the probe dials.
	Addr string
}

// staticTLSTargets builds the configured TLS posture targets: every
// HYPERSHELL_PROBE_TLS_TARGETS entry and every production API instance, each
// once (OBS-PRB-12).
func staticTLSTargets(endpoints, apiInstances []string) []TLSTarget {
	seen := map[string]struct{}{}
	var targets []TLSTarget
	add := func(kind, raw string) {
		addr := normalizeTLSTarget(raw)
		if addr == "" {
			return
		}
		if _, dup := seen[addr]; dup {
			return
		}
		seen[addr] = struct{}{}
		targets = append(targets, TLSTarget{Kind: kind, Name: addr, Addr: addr})
	}
	for _, instance := range apiInstances {
		add(TLSKindAPI, instance)
	}
	for _, endpoint := range endpoints {
		add(TLSKindEndpoint, endpoint)
	}
	return targets
}

// gatewayIngressTargets picks one eligible gateway per managed cluster (the
// lowest gateway id, so the choice is stable across cycles) to measure that
// cluster's gateway ingress (OBS-PRB-12). The target label is the managed
// cluster, so cardinality is bounded by the number of clusters, not gateways.
func gatewayIngressTargets(gateways []GatewayTarget) []TLSTarget {
	chosen := map[string]GatewayTarget{}
	for _, g := range gateways {
		addr := normalizeTLSTarget(g.RouteAddress)
		if addr == "" {
			continue
		}
		current, ok := chosen[g.ManagedCluster]
		if !ok || g.GatewayID < current.GatewayID {
			chosen[g.ManagedCluster] = g
		}
	}
	targets := make([]TLSTarget, 0, len(chosen))
	for cluster, g := range chosen {
		targets = append(targets, TLSTarget{
			Kind: TLSKindGateway,
			Name: cluster,
			Addr: normalizeTLSTarget(g.RouteAddress),
		})
	}
	return targets
}
