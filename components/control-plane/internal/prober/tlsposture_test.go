package prober

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// startTLSServer starts a TLS server. serverCfg (optional) configures the
// server side, for example to restrict it to classical key exchange. It returns
// the host:port and a client TLS config that trusts the server's certificate.
func startTLSServer(t *testing.T, serverCfg *tls.Config) (string, *tls.Config) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	if serverCfg != nil {
		srv.TLS = serverCfg
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	addr := strings.TrimPrefix(srv.URL, "https://")
	return addr, &tls.Config{RootCAs: pool, ServerName: "example.com"}
}

// Verifies: OBS-PRB-12.01
func TestTLSPostureQuantumSafeServer(t *testing.T) {
	addr, clientCfg := startTLSServer(t, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	posture, err := probeTLSPosture(ctx, newTLSPostureDialer(clientCfg), addr)
	if err != nil {
		t.Fatalf("probeTLSPosture: %v", err)
	}
	if !posture.QuantumSafe || posture.KeyExchange != "X25519MLKEM768" {
		t.Fatalf("posture = %+v, want quantum-safe X25519MLKEM768", posture)
	}
	if posture.Version != "TLS 1.3" {
		t.Fatalf("version = %q, want TLS 1.3", posture.Version)
	}
	if posture.CertKey == "unknown" || posture.CertKey == "" {
		t.Fatalf("cert key not classified: %+v", posture)
	}
}

// Verifies: OBS-PRB-12.02
func TestTLSPostureClassicalServer(t *testing.T) {
	addr, clientCfg := startTLSServer(t, &tls.Config{CurvePreferences: []tls.CurveID{tls.X25519}})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	posture, err := probeTLSPosture(ctx, newTLSPostureDialer(clientCfg), addr)
	if err != nil {
		t.Fatalf("probeTLSPosture: %v", err)
	}
	if posture.QuantumSafe || posture.KeyExchange != "X25519" {
		t.Fatalf("posture = %+v, want classical X25519", posture)
	}
}

// Verifies: OBS-PRB-12.03
func TestTLSPostureUntrustedCertificateFails(t *testing.T) {
	addr, _ := startTLSServer(t, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// nil config: the system trust store, which does not trust the test CA.
	if _, err := probeTLSPosture(ctx, newTLSPostureDialer(nil), addr); err == nil {
		t.Fatal("expected a verification failure for an untrusted certificate")
	}
}

func TestIsQuantumSafeGroup(t *testing.T) {
	for name, want := range map[string]bool{
		"X25519MLKEM768":     true,
		"SecP256r1MLKEM768":  true,
		"SecP384r1MLKEM1024": true,
		"MLKEM1024":          true,
		"X25519":             false,
		"CurveP256":          false,
		"none":               false,
	} {
		if got := isQuantumSafeGroup(name); got != want {
			t.Errorf("isQuantumSafeGroup(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestStaticTLSTargetsNormalizesAndDeduplicates(t *testing.T) {
	got := staticTLSTargets(
		[]string{"https://api.example.com", "keycloak.example.com", " ", "grpc.example.com:443"},
		[]string{"https://api.example.com/"},
	)
	want := []TLSTarget{
		{Kind: TLSKindAPI, Name: "api.example.com:443", Addr: "api.example.com:443"},
		{Kind: TLSKindEndpoint, Name: "keycloak.example.com:443", Addr: "keycloak.example.com:443"},
		{Kind: TLSKindEndpoint, Name: "grpc.example.com:443", Addr: "grpc.example.com:443"},
	}
	if len(got) != len(want) {
		t.Fatalf("targets = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("target %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Verifies: OBS-PRB-12.04
func TestGatewayIngressTargetsOnePerCluster(t *testing.T) {
	got := gatewayIngressTargets([]GatewayTarget{
		{GatewayID: "b", ManagedCluster: "hyp2-spoke1", RouteAddress: "b.gw.example.com"},
		{GatewayID: "a", ManagedCluster: "hyp2-spoke1", RouteAddress: "a.gw.example.com"},
		{GatewayID: "c", ManagedCluster: "hyp2-spoke2", RouteAddress: "grpcs://c.gw.example.com:443"},
		{GatewayID: "d", ManagedCluster: "hyp2-spoke3", RouteAddress: ""},
	})
	byCluster := map[string]TLSTarget{}
	for _, target := range got {
		byCluster[target.Name] = target
	}
	if len(byCluster) != 2 {
		t.Fatalf("targets = %+v, want one per cluster with a route address", got)
	}
	if byCluster["hyp2-spoke1"].Addr != "a.gw.example.com:443" {
		t.Fatalf("spoke1 target = %+v, want the lowest gateway id", byCluster["hyp2-spoke1"])
	}
	if byCluster["hyp2-spoke2"].Addr != "c.gw.example.com:443" || byCluster["hyp2-spoke2"].Kind != TLSKindGateway {
		t.Fatalf("spoke2 target = %+v", byCluster["hyp2-spoke2"])
	}
}

// Verifies: OBS-PRB-12.05
func TestTLSMetricsReplaceAndClearPosture(t *testing.T) {
	m := NewMetrics()
	m.RecordTLSPosture(TLSKindEndpoint, "a:443", TLSPosture{Version: "TLS 1.3", KeyExchange: "X25519", CertKey: "RSA-2048"})
	m.RecordTLSPosture(TLSKindEndpoint, "a:443", TLSPosture{Version: "TLS 1.3", KeyExchange: "X25519MLKEM768", CertKey: "RSA-2048", QuantumSafe: true})

	body := scrape(t, m)
	for _, want := range []string{
		`hypershell_probe_tls_quantum_safe{kind="endpoint",target="a:443"} 1`,
		`hypershell_probe_tls_info{cert_key="RSA-2048",key_exchange="X25519MLKEM768",kind="endpoint",target="a:443",tls_version="TLS 1.3"} 1`,
		`hypershell_probe_tls_handshake_total{kind="endpoint",result="success",target="a:443"} 2`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing series %s\ngot:\n%s", want, body)
		}
	}
	if strings.Contains(body, `key_exchange="X25519",`) {
		t.Fatalf("old negotiation was not replaced:\n%s", body)
	}

	m.RecordTLSFailure(TLSKindEndpoint, "a:443")
	body = scrape(t, m)
	if strings.Contains(body, "hypershell_probe_tls_quantum_safe{") || strings.Contains(body, "hypershell_probe_tls_info{") {
		t.Fatalf("posture series survived a failed handshake:\n%s", body)
	}
	if !strings.Contains(body, `hypershell_probe_tls_handshake_total{kind="endpoint",result="failure",target="a:443"} 1`) {
		t.Fatalf("failure not counted:\n%s", body)
	}

	m.DeleteTLSTarget(TLSKindEndpoint, "a:443")
	if body = scrape(t, m); strings.Contains(body, "hypershell_probe_tls_handshake_total{") {
		t.Fatalf("handshake series survived delete:\n%s", body)
	}
}
