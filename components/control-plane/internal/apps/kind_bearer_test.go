package apps

import (
	"bytes"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"text/template"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier/testdata/kindmatrix"

	"github.com/coreos/go-oidc/v3/oidc"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsverifier"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

func launchKindEnvoy(t *testing.T, bin string, vars object) string {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()
	stream, err := json.Marshal(appsverifier.StreamConfig("local"))
	if err != nil {
		t.Fatal(err)
	}
	vars["Stream"] = string(stream)
	vars["Front"] = ln.Addr().(*net.TCPAddr).Port
	vars["Peer"] = "auth.apps.example.invalid"
	tmpl, err := template.ParseFiles("lab-envoy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg bytes.Buffer
	if err := tmpl.Execute(&cfg, vars); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "envoy.yaml")
	if err := os.WriteFile(path, cfg.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), bin, "-c", path, "--concurrency", "1", "--disable-hot-restart", "-l", "warning")
	// Keep Envoy diagnostics private: an SDS rejection can include
	// fragments of the temporary client certificate payload.
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return addr
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("Envoy listener did not open")
	return ""
}

func testLabRoots(t *testing.T, path string) *x509.CertPool {
	b, err := os.ReadFile(path)
	p := x509.NewCertPool()
	if err != nil || !p.AppendCertsFromPEM(b) {
		t.Fatal("read trust root")
	}
	return p
}

// Verifies: OSG-SVCX-30.01, OSG-SVCX-13.06
// TestKindSSOBearer runs only from tests/e2e/codexservice/kind/run.sh.
// No browser session, discovery request or real broker credential participates.
func TestKindSSOBearer(t *testing.T) {
	if os.Getenv("HS_BEARER_PORT") == "" {
		t.Skip("requires disposable managed Kind fixture")
	}
	kindmatrix.Run(t, 18080, func(b kindmatrix.Backend) (string, kindmatrix.Publish) {
		iss, audience, priv := b.Issuer, kindmatrix.Audience, b.Key
		host, port := b.Host, b.Port
		verifier := oidc.NewVerifier(iss, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{priv}}, &oidc.Config{ClientID: audience})
		c := &controller{appGateway: true, index: map[string]route{}, public: map[string]string{}, served: map[string]bool{}, verifiers: map[string]*oidc.IDTokenVerifier{"lab": verifier}}
		serverCert, e := tls.LoadX509KeyPair("app.crt", "app.key")
		if e != nil {
			t.Fatal(e)
		}
		server := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{serverCert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: testLabRoots(t, "client-ca.crt"), MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}})))
		auth.RegisterAuthorizationServer(server, c)
		ep.RegisterExternalProcessorServer(server, streamMonitor{c: c})
		ln, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		go func() { _ = server.Serve(ln) }()
		t.Cleanup(server.Stop)
		c.mu.Lock()
		c.index[host] = route{Host: host, Version: "installed", Until: time.Now().Add(time.Minute), Gateway: Gateway{Name: "lab"}}
		c.served[host] = true
		c.mu.Unlock()
		addr := launchKindEnvoy(t, "./envoy", object{"Backend": port, "Host": host, "Local": ln.Addr().(*net.TCPAddr).Port, "App": ".", "Client": "."})
		return addr, func(_ *testing.T, public bool) {
			c.mu.Lock()
			if public {
				c.public[host] = "installed"
			} else {
				delete(c.public, host)
			}
			c.mu.Unlock()
		}
	})
}
