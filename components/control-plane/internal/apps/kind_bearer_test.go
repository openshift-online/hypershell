package apps

import (
	"bufio"
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"text/template"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"github.com/golang-jwt/jwt/v4"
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
	port, err := strconv.ParseUint(os.Getenv("HS_BEARER_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid supervisor tunnel")
	}
	data, err := os.ReadFile("services.json")
	var result struct {
		Services []struct {
			Service string
			Mode    string `json:"authorization_mode"`
			AppURL  string `json:"application_url"`
			Port    int    `json:"target_port"`
		}
	}
	if err != nil || json.Unmarshal(data, &result) != nil || len(result.Services) != 2 {
		t.Fatal("invalid managed declarations")
	}
	seen := map[string]int{"stripped": 18080, "bearer": 18081}
	for _, svc := range result.Services {
		if svc.Port == 0 || svc.Port != seen[svc.Service] || svc.Mode != map[string]string{"stripped": "strip", "bearer": "bearer_passthrough"}[svc.Service] || !regexp.MustCompile(`^https://[a-z0-9]{16}\.apps\.example\.invalid/?$`).MatchString(svc.AppURL) {
			t.Fatal("incorrect managed declaration")
		}
		delete(seen, svc.Service)
	}

	priv, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	iss := "https://issuer.apps.example.invalid"
	const audience = "hypershell-services-lab"
	sign := func(aud string) string {
		token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": iss, "aud": aud, "sub": "probe-user", "name": "Probe", "email": "probe@example.invalid", "email_verified": true,
			"hs_broker": "hub", "hs_directory_id": "synthetic", "typ": "Bearer", "exp": time.Now().Add(3 * time.Minute).Unix(),
		}).SignedString(priv)
		if err != nil {
			t.Fatal("unable to sign temporary lab credential")
		}
		return "Bearer " + token
	}
	value, wrong := sign(audience), sign(audience+"-other")
	verifier := oidc.NewVerifier(iss, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&priv.PublicKey}}, &oidc.Config{ClientID: audience})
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
	defer server.Stop()
	body, e := os.ReadFile("matrix_probe.py")
	if e != nil {
		t.Fatal(e)
	}
	probe := exec.CommandContext(t.Context(), "./openshell", "-g", "lab", "sandbox", "exec", "-n", "probe", "--", "python3", "-IS", "-c", string(body), fmt.Sprintf("%x", sha256.Sum256([]byte(value))), "marker", "apps.example.invalid", "openshell-1529152915291529", "18080", "18081")
	probe.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=/usr/bin:/bin"}
	if e = probe.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = probe.Process.Kill(); _ = probe.Wait() }()
	seq := 0
	for _, svc := range result.Services {
		service, host := svc.Service, strings.TrimSuffix(strings.TrimPrefix(svc.AppURL, "https://"), "/")
		// A ready supervisor pod may still be waiting for its service
		// snapshot. Verify loopback reachability without any credentials
		// before sending the matrix through Envoy. Never retry matrix calls.
		tr := &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs: testLabRoots(t, "ca.crt"), ServerName: host, MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		}, DisableKeepAlives: true}
		ready := false
		for until := time.Now().Add(20 * time.Second); time.Now().Before(until); {
			request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("https://127.0.0.1:%d/ready", port), nil)
			request.Host = host
			if response, err := tr.RoundTrip(request); err == nil {
				var receipt struct{ Port int }
				ready = response.StatusCode == 200 && json.NewDecoder(io.LimitReader(response.Body, 2048)).Decode(&receipt) == nil && receipt.Port == svc.Port
				_ = response.Body.Close()
				if ready {
					break
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		if !ready {
			t.Fatal("supervisor did not reach the test application")
		}
		c.mu.Lock()
		c.index[host] = route{Host: host, Version: "installed", Until: time.Now().Add(time.Minute), Gateway: Gateway{Name: "lab"}}
		c.served[host] = true
		c.mu.Unlock()
		addr := launchKindEnvoy(t, "./envoy", object{"Backend": port, "Host": host, "Local": ln.Addr().(*net.TCPAddr).Port, "App": ".", "Client": "."})
		// A signed credential for another gateway must be rejected.
		request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+addr+"/check", nil)
		request.Host = host
		request.Header.Set("Authorization", wrong)
		response, err := tr.RoundTrip(request)
		if err != nil {
			t.Fatal("wrong audience control failed")
		}
		_ = response.Body.Close()
		if response.StatusCode != 401 {
			t.Fatalf("wrong audience status %d", response.StatusCode)
		}
		for _, public := range []bool{false, true} {
			c.mu.Lock()
			if public {
				c.public[host] = "installed"
			} else {
				delete(c.public, host)
			}
			c.mu.Unlock()
			for _, ws := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s-public-%v-ws-%v", service, public, ws), func(t *testing.T) {
					conn, e := tls.Dial("tcp", addr, &tls.Config{ServerName: host, RootCAs: testLabRoots(t, "ca.crt"), MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519MLKEM768}})
					if e != nil {
						t.Fatal(e)
					}
					defer func() { _ = conn.Close() }()
					_ = conn.SetDeadline(time.Now().Add(6 * time.Second))
					req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://"+host+"/check", nil)
					req.Header.Set("Authorization", value)
					req.Header.Set("X-Matrix-Probe", "marker")
					req.Header.Set("X-Hypershell-User-ID", "forged")
					req.Header.Set("Cookie", "app_session=trial; __Host-hs-openshell-1529152915291529=synthetic")
					if ws {
						req.Header.Set("Connection", "Upgrade")
						req.Header.Set("Upgrade", "websocket")
						req.Header.Set("Sec-WebSocket-Version", "13")
						req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
					}
					if e = req.Write(conn); e != nil {
						t.Fatal(e)
					}
					br := bufio.NewReader(conn)
					resp, e := http.ReadResponse(br, req)
					if e != nil {
						t.Fatal(e)
					}
					defer func() { _ = resp.Body.Close() }()
					if (ws && resp.StatusCode != 101) || (!ws && resp.StatusCode != 200) {
						t.Fatalf("status %d", resp.StatusCode)
					}
					var report struct {
						Authorization, Cookies   string
						Identity, Profile, Spoof bool
						Port, Seq                int
					}
					var b []byte
					if ws {
						_, e = conn.Write([]byte{0x81, 0x85, 1, 2, 3, 4, 'p' ^ 1, 'r' ^ 2, 'o' ^ 3, 'b' ^ 4, 'e' ^ 1})
						if e != nil {
							t.Fatal("ws probe write failed")
						}
						h := make([]byte, 4)
						if _, err := io.ReadFull(br, h); err != nil || h[0] != 129 || h[1] != 126 {
							t.Fatalf("ws frame error %v", err)
						}
						b = make([]byte, binary.BigEndian.Uint16(h[2:]))
						_, e = io.ReadFull(br, b)
					} else {
						b, e = io.ReadAll(io.LimitReader(resp.Body, 4096))
					}
					if e != nil || json.Unmarshal(b, &report) != nil {
						t.Fatalf("bad report %v", e)
					}
					expected := "none"
					if public && service == "bearer" {
						expected = "exact"
					}
					seq++
					if report.Seq != seq || report.Port != svc.Port || report.Authorization != expected || report.Identity == public || report.Profile == public || report.Spoof || report.Cookies != "app" {
						t.Error("wrong outcome")
					}
					if len(resp.Cookies()) != 2 {
						t.Error("cookie count mismatch")
					}
					if ws {
						start := time.Now()
						c.mu.Lock()
						if public {
							delete(c.public, host)
						} else {
							c.public[host] = "installed"
						}
						c.mu.Unlock()
						_ = conn.SetReadDeadline(start.Add(3 * time.Second))
						_, err := br.ReadByte()
						closed := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)
						if !closed || time.Since(start) >= 3*time.Second {
							t.Error("stream not revoked")
						} else {
							t.Log("stream closed after decision change", time.Since(start).Round(time.Millisecond))
						}
					}
					for _, ck := range resp.Cookies() {
						if !strings.HasPrefix(ck.Name, "safe_") {
							t.Error("unsafe cookie")
						}
					}
				})
			}
		}
	}
}
