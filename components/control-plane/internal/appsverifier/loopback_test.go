package appsverifier

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"text/template"
	"time"

	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"golang.org/x/net/websocket"
	"google.golang.org/grpc"
	transport "google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

func loopbackClient(t *testing.T, ca issuer) (string, []byte) {
	t.Helper()
	c := &credentials{dir: t.TempDir()}
	leaf := generate(t, &ca, "application-gateway", 4)
	leaf.cert.Subject.CommonName = "hypershell-application-gateway"
	leaf.cert.RawSubject = nil
	leaf.cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	der, err := x509.CreateCertificate(rand.Reader, leaf.cert, ca.cert, &leaf.key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalECPrivateKey(leaf.key)
	if err != nil {
		t.Fatal(err)
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	write(t, c, "tls.crt", cert)
	write(t, c, "tls.key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key}))
	write(t, c, "ca.crt", ca.pem)
	return c.dir, cert
}

func launchLoopback(t *testing.T, bin string, vars object) string {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	addr := ln.Addr().String()
	stream, err := json.Marshal(StreamConfig("local"))
	if err != nil {
		t.Fatal(err)
	}
	vars["Stream"] = string(stream)
	vars["Front"] = ln.Addr().(*net.TCPAddr).Port
	vars["Peer"] = verifierDNS
	tmpl, err := template.ParseFiles("testdata/loopback.yaml")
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
	var logs bytes.Buffer
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(logs.String())
		}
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

// Run with HYPERSHELL_TEST_ENVOY pointing to the Envoy v1.37.4 executable.
// Everything runs on ephemeral loopback ports, using temporary test roots.
// Verifies: OSG-SVCX-05.04, OSG-SVCX-13.08, OSG-SVCX-33.03
func TestEnvoyLocalAuthorization(t *testing.T) {
	bin := os.Getenv("HYPERSHELL_TEST_ENVOY")
	if bin == "" {
		t.Skip("set HYPERSHELL_TEST_ENVOY to a local Envoy v1.37.4 executable")
	}
	version, err := exec.CommandContext(t.Context(), bin, "--version").CombinedOutput()
	if err != nil || !bytes.Contains(version, []byte("/1.37.4/")) {
		t.Fatal("requires Envoy v1.37.4")
	}
	const ns = "hyp0"
	scope := EnvoyScope{SystemNamespace: ns, Domain: "apps.example.invalid", LocalAuthorization: true}
	scopes := map[string]EnvoyScope{controllerDNS(ns): scope}
	local, err := newLocal(t.Context(), scopes)
	if err != nil {
		t.Fatal(err)
	}
	ca := generate(t, nil, "", 1)
	controller := &credentials{dir: t.TempDir(), identity: controllerDNS(ns)}
	verifier := &credentials{dir: t.TempDir(), identity: verifierDNS}
	issue(t, &ca, controller, 2)
	issue(t, &ca, verifier, 3)
	clientDir, cert := loopbackClient(t, ca)

	// Use the real controller publication transport. Only the Kubernetes
	// inventory lookup is substituted, with a fixed workload identity.
	replica := Workload{"gateway", "uid", "container"}
	var lookups atomic.Int32
	resolve := func(_ context.Context, q Resolve) (Answer, error) {
		lookups.Add(1)
		if q.Request.Replica != replica || q.Request.Policy != nil {
			return Answer{}, errDenied
		}
		return Answer{}, nil
	}
	controllerRPC := httptest.NewUnstartedServer(serveRPC(verify(scopes, replica, resolve, local.publish)))
	controllerRPC.TLS = verifier.server(scopes)
	controllerRPC.StartTLS()
	t.Cleanup(controllerRPC.Close)

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	grpcServer := grpc.NewServer(grpc.Creds(transport.NewTLS(local.listenerTLS(verifier))), grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 2 * time.Second, PermitWithoutStream: true}))
	auth.RegisterAuthorizationServer(grpcServer, local)
	ep.RegisterExternalProcessorServer(grpcServer, local)
	go func() { _ = grpcServer.Serve(ln) }()
	t.Cleanup(grpcServer.Stop)

	target := Target{Gateway: "openshell-0123456789abcdef", Workspace: "team-a", Sandbox: "demo", Service: "web"}
	host := target.Host(scope.Domain)
	route := appsedge.Route{Gateway: target.Gateway, Host: host, Workspace: target.Workspace, Sandbox: target.Sandbox, Service: target.Service, IP: "10.2.3.4", Version: "v1", Generation: "g1", PodUID: "uid", SandboxID: "id", Public: true}
	publish := func(active bool) time.Time {
		t.Helper()
		now := time.Now()
		route.Until = now.Add(5 * time.Second)
		snap := appsedge.Snapshot{Installation: ns, IssuedAt: now}
		if active {
			snap.Routes = []appsedge.Route{route}
		}
		req := Request{Installation: ns, Controller: Workload{"controller", "uid", "container"}, Replica: replica, LocalAuthorization: true, Policy: &Publication{Snapshot: snap, ClientCert: cert}}
		ev, err := exchange[Request, Evidence](t.Context(), controller, controllerRPC.Listener.Addr().String(), verifierDNS, req)
		if err != nil || !ev.Published {
			t.Fatalf("policy publication failed: %v", err)
		}
		return route.Until
	}

	app := &credentials{dir: t.TempDir(), identity: host}
	appCA := generate(t, nil, "", 5)
	issue(t, &appCA, app, 6)
	pair, err := tls.LoadX509KeyPair(filepath.Join(app.dir, "tls.crt"), filepath.Join(app.dir, "tls.key"))
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	upstreamClosed := make(chan time.Time, 3)
	backend := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path == "/trail" {
			w.Header().Add("Trailer", "X-Trial")
			w.Header().Add("Trailer", "Set-Cookie")
			w.WriteHeader(200)
			_, _ = io.WriteString(w, "trial")
			w.Header().Set("X-Trial", "trailer")
			w.Header().Set("Set-Cookie", "temp")
			return
		}
		if r.URL.Path == "/ws" {
			websocket.Handler(func(ws *websocket.Conn) {
				defer func() { upstreamClosed <- time.Now() }()
				for {
					var msg string
					if websocket.Message.Receive(ws, &msg) != nil || websocket.Message.Send(ws, msg) != nil {
						return
					}
				}
			}).ServeHTTP(w, r)
			return
		}
		w.Header().Add("Set-Cookie", "__Host-hs-forged=value; Secure; Path=/")
		w.Header().Add("Set-Cookie", "app=ok; Secure; Path=/")
		w.WriteHeader(http.StatusNoContent)
	}))
	backend.TLS = hybridConfig()
	backend.TLS.Certificates = []tls.Certificate{pair}
	backend.StartTLS()
	t.Cleanup(backend.Close)
	addr := launchLoopback(t, bin, object{"Client": clientDir, "App": app.dir, "Host": host, "Backend": backend.Listener.Addr().(*net.TCPAddr).Port, "Local": ln.Addr().(*net.TCPAddr).Port})
	tlsConfig := hybridConfig()
	tlsConfig.ServerName = host
	tlsConfig.RootCAs = x509.NewCertPool()
	tlsConfig.RootCAs.AddCert(appCA.cert)
	tr := &http.Transport{TLSClientConfig: tlsConfig, DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	t.Cleanup(tr.CloseIdleConnections)
	status := func(want int) {
		t.Helper()
		before := requests.Load()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+host+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := (&http.Client{Transport: tr, Timeout: 4 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != want {
			t.Fatalf("HTTP status %d, want %d", res.StatusCode, want)
		}
		if want != 204 && requests.Load() != before {
			t.Fatal("denied request reached application")
		}
		if want == 204 && (len(res.Cookies()) != 1 || res.Cookies()[0].Name != "app") {
			t.Fatal("response cookie isolation failed")
		}
	}
	open := func() *websocket.Conn {
		t.Helper()
		conf, err := websocket.NewConfig("wss://"+host+"/ws", "https://"+host)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, tlsConfig)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		ws, err := websocket.NewClient(conf, conn)
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	echo := func(ws *websocket.Conn) {
		t.Helper()
		if err := ws.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var msg string
		if websocket.Message.Send(ws, "ping") != nil || websocket.Message.Receive(ws, &msg) != nil || msg != "ping" {
			t.Fatal("WebSocket echo failed")
		}
	}
	reset := func(ws *websocket.Conn, deadline time.Time) {
		t.Helper()
		// Verify application traffic stops within the lease. Envoy's
		// downstream delayed-close timer can add another second to TCP FIN.
		select {
		case at := <-upstreamClosed:
			if at.After(deadline) {
				t.Fatal("backend WebSocket outlived authorization")
			}
		case <-time.After(time.Until(deadline)):
			t.Fatal("backend WebSocket was not reset")
		}
		if err := ws.SetReadDeadline(deadline.Add(1500 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		var msg string
		err := websocket.Message.Receive(ws, &msg)
		if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, syscall.ECONNRESET) {
			t.Fatalf("WebSocket not reset: %v", err)
		}
	}

	initial := publish(true)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+host+"/trail", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (&http.Client{Transport: tr, Timeout: 4 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if err != nil || len(res.Trailer.Values("Set-Cookie")) != 0 || res.Trailer.Get("X-Trial") != "trailer" {
		t.Fatal("response trailers not isolated")
	}
	status(204)
	ws := open()
	echo(ws)
	time.Sleep(3 * time.Second)
	publish(true)
	time.Sleep(time.Until(initial.Add(100 * time.Millisecond)))
	echo(ws)
	status(204)
	if lookups.Load() != 2 {
		t.Fatal("request path called the controller")
	}
	t.Log("HTTP and WebSocket remained available beyond the first lease")
	publish(false)
	reset(ws, time.Now().Add(time.Second))
	status(404)
	t.Log("withdrawal reset WebSocket and denied new requests")
	publish(true)
	ws = open()
	echo(ws)
	route.Public = false
	route.ProxyCA = ca.pem
	publish(true)
	reset(ws, time.Now().Add(time.Second))
	t.Log("switch to protected access reset the public WebSocket")
	route.Public = true
	route.ProxyCA = nil
	end := publish(true)
	ws = open()
	echo(ws)
	controllerRPC.Close()
	status(204)
	reset(ws, end)
	time.Sleep(time.Until(end.Add(100 * time.Millisecond)))
	// Envoy rejects the untrusted gRPC response before dispatch.
	status(500)
	t.Log("controller disconnect failed closed at policy expiry")
}
