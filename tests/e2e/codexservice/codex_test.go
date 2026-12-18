// Package codexservice exercises Codex app-server through a managed service.
// See README.md for explicit opt-in, setup and scope.
package codexservice

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	_ "embed"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed sandbox.py
var script string

var (
	endpoint = regexp.MustCompile(`^https://gw-(openshell-[0-9a-f]{16})\.(hyp0(?:-hub|-spoke[012])?\.infra\.hypershell\.app)(?::443)?/?$`)
	label    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
)

func jsonCLI(t *testing.T, result any, tool string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, tool, args...).Output()
	if err != nil || json.Unmarshal(data, result) != nil {
		t.Fatalf("%s %s %s failed or returned invalid JSON; check CLI version and login", tool, args[0], args[1])
	}
}

type target struct {
	gateway, workspace, sandbox, service string
	host                                 string
	port                                 int
}

func (s *target) bind(address string) bool {
	m := endpoint.FindStringSubmatch(address)
	if m == nil || !label.MatchString(s.workspace) || !label.MatchString(s.sandbox) || !label.MatchString(s.service) {
		return false
	}
	hash := sha256.Sum256([]byte(strings.Join([]string{m[1], s.workspace, s.sandbox, s.service}, "\x00")))
	s.host = strings.ToLower(base32.StdEncoding.EncodeToString(hash[:10])) + ".apps." + strings.Replace(m[2], "hyp0-hub.", "hyp0.", 1)
	return true
}

// Check both declarations before sandbox exec. Never select an active/default
// gateway, accept endpoint overrides, change a grant, or follow a redirect.
func managed(t *testing.T) target {
	t.Helper()
	s := target{gateway: os.Getenv("HS_CODEX_GATEWAY"), workspace: os.Getenv("HS_CODEX_WORKSPACE"), sandbox: os.Getenv("HS_CODEX_SANDBOX"), service: os.Getenv("HS_CODEX_SERVICE")}
	if !label.MatchString(s.gateway) || os.Getenv("OPENSHELL_GATEWAY_ENDPOINT") != "" || os.Getenv("OPENSHELL_GATEWAY_INSECURE") != "" {
		t.Fatal("use an explicit managed gateway registration without endpoint or TLS overrides")
	}
	var registered []struct{ Name, Endpoint string }
	jsonCLI(t, &registered, "openshell", "gateway", "list", "-o", "json")
	matches := 0
	for _, gw := range registered {
		if gw.Name == s.gateway {
			matches++
			if !s.bind(gw.Endpoint) {
				t.Fatal("invalid sandbox selection or gateway outside the four approved instances")
			}
		}
	}
	if matches != 1 {
		t.Fatal("expected one approved gateway registration")
	}
	var page struct {
		Services []struct {
			Workspace, Sandbox, Service string
			Port                        int    `json:"target_port"`
			Mode                        string `json:"authorization_mode"`
			AppURL                      string `json:"application_url"`
		}
	}
	jsonCLI(t, &page, "openshell", "service", "list", "-g", s.gateway, "--workspace", s.workspace, s.sandbox, "-o", "json")
	for _, row := range page.Services {
		if row.Workspace == s.workspace && row.Sandbox == s.sandbox && row.Service == s.service {
			if s.port != 0 || row.Mode != "bearer_passthrough" || strings.TrimSuffix(row.AppURL, "/") != "https://"+s.host || row.Port < 1024 || row.Port > 65535 {
				t.Fatal("expected one bearer-passthrough declaration on the computed application host and an unprivileged port")
			}
			s.port = row.Port
		}
	}
	if s.port == 0 {
		t.Fatal("dedicated service declaration missing from first page")
	}
	var grant struct {
		Workspace, Sandbox, Name, Host, Access string
		Applied                                bool
		Legacy                                 string `json:"legacy_url"`
	}
	jsonCLI(t, &grant, "hsctl", "get", "service", s.host, "-o", "json")
	if grant.Workspace != s.workspace || grant.Sandbox != s.sandbox || grant.Name != s.service || grant.Host != s.host || grant.Access != "public" || !grant.Applied || grant.Legacy != "" {
		t.Fatal("expected an active application-managed grant on the same service without legacy routing")
	}
	return s
}

type evidence struct {
	Port           int
	Missing, Wrong string
}

func launch(t *testing.T, s target, token string) evidence {
	t.Helper()
	// Keep stdin open until the fixture has terminated its child. t.Context
	// is canceled before cleanup, so give the fixture its own hard deadline.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 75*time.Second)
	t.Cleanup(cancel)
	argv := []string{"python3", "-IS", "-c", script, strconv.Itoa(s.port)}
	if s.host != "" {
		argv = append(argv, "managed")
		argv = append([]string{"openshell", "sandbox", "exec", "-g", s.gateway, "--workspace", s.workspace, "--no-login-shell", "--timeout", "70", "-n", s.sandbox, "--"}, argv...)
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal("fixture input unavailable")
	}
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		t.Fatal("cannot start fixture")
	}
	t.Cleanup(func() {
		_, _ = io.WriteString(stdin, "stop\n")
		if cmd.Wait() != nil {
			t.Error("fixture cleanup failed")
		}
	})
	digest := sha256.Sum256([]byte(token))
	if _, err = io.WriteString(stdin, hex.EncodeToString(digest[:])+"\n"); err != nil {
		t.Fatal("fixture input failed")
	}
	var proof evidence
	scan := bufio.NewScanner(out)
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &proof) != nil || proof.Port == 0 || s.port != 0 && proof.Port != s.port || len(proof.Missing) != 64 || len(proof.Wrong) != 64 {
		t.Fatal("fixture unavailable; verify unused port, Python 3 and Codex bearer support")
	}
	return proof
}

func randomToken() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func smoke(t *testing.T, s target) {
	t.Helper()
	token := randomToken()
	proof := launch(t, s, token)
	url := "ws://127.0.0.1:" + strconv.Itoa(proof.Port) + "/"
	dialer := websocket.Dialer{HandshakeTimeout: 6 * time.Second}
	if s.host != "" {
		url = "wss://" + s.host + "/"
		dialer.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13, VerifyConnection: func(state tls.ConnectionState) error {
			if state.CurveID != tls.X25519MLKEM768 {
				return io.ErrUnexpectedEOF
			}
			return nil
		}}
	}
	for _, trial := range []struct{ name, token, body string }{{"missing", "", proof.Missing}, {"wrong", randomToken(), proof.Wrong}, {"correct", token, ""}} {
		headers := http.Header{}
		if trial.token != "" {
			headers.Set("Authorization", "Bearer "+trial.token)
		}
		conn, res, err := dialer.DialContext(t.Context(), url, headers)
		if res == nil {
			t.Fatalf("%s: no handshake response; check route, certificate and TLS group", trial.name)
		}
		if trial.body != "" {
			if conn != nil {
				_ = conn.Close()
				t.Fatalf("%s: unauthorized handshake succeeded", trial.name)
			}
			if err == nil || res.StatusCode != http.StatusUnauthorized || res.Body == nil {
				t.Fatalf("%s: expected Codex HTTP 401, received HTTP %d", trial.name, res.StatusCode)
			}
			body, readErr := io.ReadAll(io.LimitReader(res.Body, 1025))
			_ = res.Body.Close()
			sum := sha256.Sum256(body)
			if readErr != nil || hex.EncodeToString(sum[:]) != trial.body {
				t.Fatalf("%s: HTTP 401 does not match the sandbox Codex denial", trial.name)
			}
			t.Logf("%s credential: matched direct Codex denial", trial.name)
			continue
		}
		if err != nil || conn == nil || res.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("valid credential: upgrade failed with HTTP %d", res.StatusCode)
		}
		defer func() { _ = conn.Close() }()
		conn.SetReadLimit(65536)
		deadline := time.Now().Add(5 * time.Second)
		if conn.SetWriteDeadline(deadline) != nil || conn.SetReadDeadline(deadline) != nil {
			t.Fatal("cannot bound Codex handshake")
		}
		if conn.WriteMessage(websocket.TextMessage, []byte(`{"method":"initialize","id":1,"params":{"clientInfo":{"name":"hypershell-smoke","version":"1.0.0"}}}`)) != nil {
			t.Fatal("initialize request failed")
		}
		var reply struct {
			ID     int
			Result struct {
				UserAgent string `json:"userAgent"`
			}
		}
		if conn.ReadJSON(&reply) != nil || reply.ID != 1 || reply.Result.UserAgent == "" {
			t.Fatal("Codex initialize response missing or invalid")
		}
		if conn.WriteMessage(websocket.TextMessage, []byte(`{"method":"initialized","params":{}}`)) != nil {
			t.Fatal("initialized notification failed")
		}
		t.Log("valid credential: WebSocket upgrade and Codex initialize exchange succeeded")
	}
}

// Verifies: OSG-SVCX-30.02
func TestManagedCodex(t *testing.T) {
	if os.Getenv("HS_CODEX_SMOKE") != "managed" {
		t.Skip("set HS_CODEX_SMOKE=managed for the scoped real ingress test")
	}
	smoke(t, managed(t))
}
func TestLocalCodex(t *testing.T) {
	if os.Getenv("HS_CODEX_SMOKE") != "local" {
		t.Skip("set HS_CODEX_SMOKE=local to run an installed Codex executable")
	}
	smoke(t, target{})
}

func TestManagedScope(t *testing.T) {
	const prefix = "https://gw-openshell-0123456789abcdef."
	hub := target{workspace: "check", sandbox: "evidence-check", service: "verify"}
	if !hub.bind(prefix+"hyp0-hub.infra.hypershell.app:443") || !strings.HasSuffix(hub.host, ".apps.hyp0.infra.hypershell.app") {
		t.Fatal("hyp0-hub gateway did not bind to hyp0 application domain")
	}
	for _, instance := range []string{"hyp0", "hyp0-spoke0", "hyp0-spoke1", "hyp0-spoke2"} {
		s := target{workspace: "team-a", sandbox: "isolated", service: "codex"}
		if !s.bind(prefix+instance+".infra.hypershell.app:443/") || !strings.HasSuffix(s.host, ".apps."+instance+".infra.hypershell.app") {
			t.Fatal("approved gateway did not bind to its application domain")
		}
		old := s.host
		s.workspace = "team-b"
		if !s.bind(prefix+instance+".infra.hypershell.app") || s.host == old {
			t.Fatal("workspace not bound to hostname")
		}
	}
	for _, address := range []string{
		prefix + "hyp0-spoke3.infra.hypershell.app", prefix + "hyp0-spoke4.infra.hypershell.app",
		prefix + "hyp2.infra.hypershell.app", prefix + "hyp0.infra.hypershell.app.evil.invalid",
		prefix + "hyp0.infra.hypershell.app:8443", prefix + "hyp0.infra.hypershell.app@evil.invalid",
		"http://gw-openshell-0123456789abcdef.hyp0.infra.hypershell.app",
	} {
		s := target{workspace: "team-a", sandbox: "isolated", service: "codex"}
		if s.bind(address) {
			t.Fatal("out-of-scope target accepted")
		}
	}
}
