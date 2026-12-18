package codexservice

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed matrix_probe.py
var probeScript string

//go:embed matrix_login.cjs
var browserLogin string

type matrixRun struct {
	t                                                     *testing.T
	ctx, gateway, workspace, sandbox, namespace, endpoint string
	authorization, marker, process                        string
	seq                                                   int
	declared                                              map[string]bool
}

type app struct {
	target
	mode, session string
}
type grant struct {
	ID, Name, Workspace, Sandbox, Host, Version, Access string
	GatewayID                                           string `json:"gateway_id"`
	Legacy                                              string `json:"legacy_url"`
	Applied                                             bool
}
type declaration struct {
	Workspace, Sandbox, Service string
	Port                        int    `json:"target_port"`
	Mode                        string `json:"authorization_mode"`
	AppURL                      string `json:"application_url"`
}

// Keep all process diagnostics out of the test transcript. The CLIs use
// their own short-lived logins. No credential is passed as an argument.
func command(ctx context.Context, timeout time.Duration, tool string, args ...string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, tool, args...).Output()
	return out, err == nil
}

func (r *matrixRun) shell(ctx context.Context, kind, operation string, args ...string) ([]byte, bool) {
	prefix := []string{kind, operation, "-g", r.gateway, "--workspace", r.workspace}
	return command(ctx, 90*time.Second, "openshell", append(prefix, args...)...)
}

func (r *matrixRun) register() []*app {
	t := r.t
	if !label.MatchString(r.gateway) || !label.MatchString(r.workspace) || len(r.workspace) > 36 || r.ctx == "" || os.Getenv("OPENSHELL_GATEWAY_ENDPOINT") != "" || os.Getenv("OPENSHELL_GATEWAY_INSECURE") != "" {
		t.Fatal("specify the disposable gateway, workspace and explicit oc context without endpoint or TLS overrides")
	}
	var gateways []struct{ Name, Endpoint string }
	jsonCLI(t, &gateways, "openshell", "gateway", "list", "-o", "json")
	for _, gw := range gateways {
		if gw.Name != r.gateway {
			continue
		}
		m := endpoint.FindStringSubmatch(gw.Endpoint)
		if m == nil || r.endpoint != "" {
			t.Fatal("gateway registration is ambiguous or outside the four approved targets")
		}
		r.endpoint, r.namespace = gw.Endpoint, m[1]
	}
	if r.endpoint == "" {
		t.Fatal("gateway registration missing")
	}
	var services []*app
	for i, mode := range []string{"strip", "bearer-passthrough"} {
		s := &app{target: target{gateway: r.gateway, workspace: r.workspace, sandbox: r.sandbox, service: []string{"strip", "pass"}[i], port: 18080 + i}, mode: mode}
		if !s.bind(r.endpoint) {
			t.Fatal("cannot bind test service")
		}
		services = append(services, s)
	}
	// Read only pod identity and status. An incorrect oc context must fail
	// before the fixture can create a sandbox or request public access.
	r.pods(false)
	return services
}

func (r *matrixRun) pods(workspace bool) string {
	ns := r.namespace
	if workspace {
		ns += "-" + r.workspace
	}
	const format = `go-template={{range .items}}{{.metadata.name}} {{.metadata.uid}} {{range .metadata.ownerReferences}}{{.kind}}/{{.name}}/{{.uid}} {{end}}{{range .status.containerStatuses}}{{.name}}={{.containerID}}:{{.restartCount}} {{end}}{{"\n"}}{{end}}`
	b, ok := command(r.t.Context(), 15*time.Second, "oc", "--context", r.ctx, "-n", ns, "get", "pods", "-o", format)
	if !ok {
		r.t.Fatal("cannot read managed pod identities with the specified context")
	}
	var rows []string
	for _, line := range strings.Split(string(b), "\n") {
		if workspace {
			if strings.Contains(line, " Sandbox/"+r.sandbox+"/") && strings.Contains(line, " supervisor=") {
				rows = append(rows, line)
			}
		} else if strings.HasPrefix(line, "openshell-gateway-") && !strings.Contains(line, " Job/") && strings.Contains(line, "=") {
			rows = append(rows, line)
		}
	}
	if len(rows) == 0 {
		r.t.Fatal("gateway or supervisor incarnation missing")
	}
	slices.Sort(rows)
	return strings.Join(rows, "\n")
}

func (r *matrixRun) start() {
	t := r.t
	sum := sha256.Sum256([]byte(r.authorization))
	domain := "apps." + strings.Replace(endpoint.FindStringSubmatch(r.endpoint)[2], "hyp0-hub.", "hyp0.", 1)
	_, ok := r.shell(t.Context(), "sandbox", "create", "--name", r.sandbox, "--from", "registry.access.redhat.com/ubi9/python-311:latest", "--detach", "--", "python3", "-IS", "-c", probeScript, hex.EncodeToString(sum[:]), r.marker, domain, r.namespace, "18080", "18081", "18082")
	if !ok {
		t.Fatalf("sandbox creation did not complete; check disposable sandbox %s", r.sandbox)
	}
	r.declared = make(map[string]bool)
	t.Cleanup(func() {
		// Only the fresh random sandbox and its declarations belong to this run.
		ctx := context.WithoutCancel(t.Context())
		for svc := range r.declared {
			if _, ok := r.shell(ctx, "service", "delete", r.sandbox, svc); !ok {
				t.Errorf("could not delete service %s from %s", svc, r.sandbox)
			}
		}
		if _, ok := r.shell(ctx, "sandbox", "delete", r.sandbox); !ok {
			t.Errorf("could not delete disposable sandbox %s", r.sandbox)
		}
	})
}

func (r *matrixRun) expose(a *app) {
	if _, ok := r.shell(r.t.Context(), "service", "expose", "--authorization-mode", a.mode, r.sandbox, strconv.Itoa(a.port), a.service); !ok {
		r.t.Fatal("OpenShell could not declare the test service")
	}
	r.declared[a.service] = true
}

func (r *matrixRun) declaration(a *app) declaration {
	var list struct{ Services []declaration }
	b, ok := r.shell(r.t.Context(), "service", "list", r.sandbox, "-o", "json")
	if ok && json.Unmarshal(b, &list) == nil {
		for _, d := range list.Services {
			if d.Sandbox == r.sandbox && d.Workspace == r.workspace && d.Service == a.service && d.Port == a.port && d.Mode == strings.ReplaceAll(a.mode, "-", "_") && strings.TrimSuffix(d.AppURL, "/") == "https://"+a.host {
				return d
			}
		}
	}
	r.t.Fatal("OpenShell declaration does not match test inputs")
	return declaration{}
}

func (r *matrixRun) wait(a *app, mode, oldVersion string) grant {
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		b, ok := command(r.t.Context(), 12*time.Second, "hsctl", "get", "service", a.host, "-o", "json")
		var g grant
		if ok && json.Unmarshal(b, &g) == nil {
			if g.Host != a.host || g.Sandbox != r.sandbox || g.Workspace != r.workspace || g.Name != a.service || g.Legacy != "" || g.GatewayID == "" || g.ID == "" {
				r.t.Fatal("refusing a foreign or legacy service")
			}
			if g.Applied && g.Version != "" && g.Version != oldVersion && g.Access == mode {
				return g
			}
		}
		time.Sleep(2 * time.Second)
	}
	r.t.Fatalf("timed out waiting for applied %s policy on %s", mode, a.service)
	return grant{}
}

func (r *matrixRun) login(services []*app) {
	t := r.t
	var hosts []string
	for _, a := range services {
		hosts = append(hosts, a.host)
	}
	in, _ := json.Marshal(hosts)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "node", "-e", browserLogin)
	c.Dir = "../../../components/web-console"
	c.Stdin = bytes.NewReader(in)
	t.Log("Complete Red Hat sign-in in the isolated Chrome window. Do not copy cookies or login codes.")
	out, err := c.Output()
	var sessions []struct{ Host, Session string }
	if err != nil || json.Unmarshal(out, &sessions) != nil || len(sessions) != len(services) {
		t.Fatal("browser authentication or host-only session cookie check failed")
	}
	for i, s := range sessions {
		if s.Host != services[i].host || !strings.HasPrefix(s.Session, "__Host-hs-") {
			t.Fatal("session not bound to service host")
		}
		services[i].session = s.Session
	}
}

type receipt struct {
	Process, Authorization, Cookies string
	Port, Seq                       int
	Spoof, Identity, Profile        bool
}

type probe struct {
	auth                                     []string
	session, malformed, foreign, misdirected bool
	path                                     string
}

func (p probe) headers(a *app, marker string) http.Header {
	h := make(http.Header)
	h.Set("X-Matrix-Probe", marker)
	h.Set("Origin", "https://"+a.host)
	if p.foreign {
		h.Set("Origin", "https://foreign.invalid")
	}
	for _, name := range []string{"X-HyperShell-User-Id", "X-HyperShell-Spoof", "X-HyperShell-Name", "X-Auth-Request-User", "Proxy-Authorization", "X-Forwarded-User", "X-Forwarded-Access-Token", "X-Forwarded-Email", "X-Forwarded-Groups", "X-Forwarded-Preferred-Username"} {
		h.Set(name, "forged")
	}
	for _, v := range p.auth {
		h.Add("Authorization", v)
	}
	cookie := "app_session=trial; __Host-hs-forged=reserved; _oauth2_proxy=reserved; hypershell_session=reserved"
	if p.malformed {
		cookie += "; broken"
	}
	if p.session {
		cookie += "; " + a.session
	}
	h.Set("Cookie", cookie)
	return h
}

func (r *matrixRun) request(a *app, p probe, ws bool, want int, auth string, identity bool) *websocket.Conn {
	t := r.t
	t.Helper()
	tc := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: a.host, VerifyConnection: func(s tls.ConnectionState) error {
		if s.CurveID != tls.X25519MLKEM768 {
			return errors.New("hybrid TLS required")
		}
		return nil
	}}
	host := a.host
	if p.misdirected {
		host = "aaaaaaaaaaaaaaaa" + a.host[strings.IndexByte(a.host, '.'):]
		if host == a.host {
			t.Fatal("bad mismatch fixture")
		}
	}
	if p.path == "" {
		p.path = "/check"
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	headers := p.headers(a, r.marker)
	var resp *http.Response
	var conn *websocket.Conn
	var err error
	if ws {
		headers.Set("Host", host)
		d := websocket.Dialer{TLSClientConfig: tc, HandshakeTimeout: 7 * time.Second}
		conn, resp, err = d.DialContext(ctx, "wss://"+a.host+p.path, headers)
		if want == 200 {
			want = 101
		}
	} else {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+a.host+p.path, nil)
		if e != nil {
			t.Fatal("invalid test request")
		}
		req.Header, req.Host = headers, host
		tr := &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true}
		resp, err = tr.RoundTrip(req)
	}
	if resp == nil {
		t.Fatalf("%s %s WebSocket=%t failed before HTTP response", a.service, p.path, ws)
	}
	if resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if conn != nil {
		t.Cleanup(func() { _ = conn.Close() })
	}
	if want == 0 {
		if conn != nil {
			t.Fatal("reserved OAuth path upgraded to the workload")
		}
		if p.path == "/oauth2/start" {
			location, err := url.Parse(resp.Header.Get("Location"))
			if resp.StatusCode != 302 || err != nil || location.Scheme != "https" || location.Host == "" || location.Query().Get("state") == "" || location.Query().Get("client_id") == "" {
				t.Fatalf("OAuth sign-in did not return an OIDC redirect (status %d)", resp.StatusCode)
			}
		} else if resp.StatusCode != 302 && resp.StatusCode != 403 && resp.StatusCode != 404 {
			t.Fatalf("unexpected response to reserved OAuth prefix (status %d)", resp.StatusCode)
		}
		return nil
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s WebSocket=%t HTTP status %d, want %d", a.service, p.path, ws, resp.StatusCode, want)
	}
	if want != 101 && want != 200 {
		if want == 302 && !strings.HasPrefix(resp.Header.Get("Location"), "/oauth2/start?") {
			t.Fatal("unexpected SSO redirect")
		}
		return nil
	}
	if err != nil {
		t.Fatal("authorized request failed")
	}
	cookies := resp.Cookies()
	if len(cookies) != 2 || cookies[0].Name != "safe_a" || cookies[0].Value != "one" || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[1].Name != "safe_b" || cookies[1].Value != "two" || !cookies[1].Secure || len(resp.Header.Values("Set-Cookie")) != 2 {
		t.Fatal("reserved or Domain Set-Cookie passed or a safe cookie changed")
	}
	var got receipt
	if ws {
		got = exchange(t, conn)
	} else if json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&got) != nil {
		t.Fatal("invalid fixture response")
	}
	r.seq++
	if r.process == "" {
		r.process = got.Process
	}
	expected := "app"
	if p.malformed {
		expected = "none"
	}
	if got.Process == "" || got.Process != r.process || got.Seq != r.seq || got.Port != a.port || got.Authorization != auth || got.Identity != identity || !identity && got.Profile || got.Spoof || got.Cookies != expected {
		t.Fatalf("%s WebSocket=%t: credential, cookie, identity, routing or request-count mismatch", a.service, ws)
	}
	return conn
}

func exchange(t *testing.T, conn *websocket.Conn) receipt {
	t.Helper()
	var got receipt
	if conn == nil || conn.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil || conn.WriteMessage(websocket.TextMessage, []byte("probe")) != nil || conn.SetReadDeadline(time.Now().Add(5*time.Second)) != nil || conn.ReadJSON(&got) != nil {
		t.Fatal("WebSocket did not exchange the test frame")
	}
	return got
}

func (r *matrixRun) cases(a *app, public bool) {
	t := r.t
	p := probe{session: !public}
	expected := "none"
	if public && a.mode == "bearer-passthrough" {
		expected = "exact"
	}
	for _, ws := range []bool{false, true} {
		call := func(q probe, status int, auth string) {
			if conn := r.request(a, q, ws, status, auth, !public); conn != nil {
				_ = conn.Close()
			}
		}
		// An application bearer is deliberately invalid as a platform access
		// token. The protected positive control uses the real browser session.
		missing := 302
		if ws {
			missing = 401
		}
		if public {
			call(probe{}, 200, "none")
			call(probe{auth: []string{r.authorization}}, 200, expected)
			wrong := "none"
			if a.mode == "bearer-passthrough" {
				wrong = "other"
			}
			call(probe{auth: []string{"Bearer " + randomToken()}}, 200, wrong)
		} else {
			call(probe{}, missing, "")
			call(probe{auth: []string{r.authorization}}, 401, "")
			call(probe{auth: []string{"Bearer " + randomToken()}, session: true}, 401, "")
		}
		bad := 400
		if !public {
			bad = 401
		}
		call(probe{auth: []string{"Basic placeholder"}}, bad, "")
		call(probe{auth: []string{"Bearer invalid value"}}, 400, "")
		call(probe{auth: []string{r.authorization, r.authorization}}, 400, "")
		call(probe{foreign: true, session: !public}, 403, "")
		call(probe{misdirected: true, session: !public}, 421, "")
		for _, path := range []string{"/oauth2", "/oauth2/start"} {
			call(probe{auth: []string{r.authorization}, path: path}, 0, "")
		}
		call(probe{session: !public, malformed: true}, 200, "none")
		call(p, 200, "none")
	}
	t.Logf("%s public=%t: HTTP, WebSocket, identity, request and response cookie checks passed", a.mode, public)
}

// Read identity and the OpenShell declaration on both sides of a switch.
// The fixture's process nonce also changes on any sandbox process restart.
type incarnation struct {
	gateway, supervisor, version string
	declaration                  declaration
}

func (r *matrixRun) snapshot(a *app, g grant) incarnation {
	return incarnation{r.pods(false), r.pods(true), g.Version, r.declaration(a)}
}

func (r *matrixRun) reset(conn *websocket.Conn, mutate func()) {
	t := r.t
	if exchange(t, conn).Process != r.process {
		t.Fatal("stream not live before change")
	}
	defer func() { _ = conn.Close() }()
	// Start the observation window when the mutation has completed. A
	// slow CLI must not consume the revocation allowance.
	mutate()
	if conn.SetReadDeadline(time.Now().Add(10*time.Second)) != nil {
		t.Fatal("cannot set revocation deadline")
	}
	_, _, err := conn.ReadMessage()
	if !streamClosed(err) {
		t.Fatal("expected a closed stream before the authorization deadline")
	}
}

func streamClosed(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
		websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway, websocket.CloseAbnormalClosure, websocket.ClosePolicyViolation)
}

func TestStreamClosed(t *testing.T) {
	for _, err := range []error{nil, os.ErrDeadlineExceeded, errors.New("invalid frame"), &websocket.CloseError{Code: websocket.CloseProtocolError}} {
		if streamClosed(err) {
			t.Error("unrelated read failure accepted as revocation")
		}
	}
	for _, err := range []error{io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, &websocket.CloseError{Code: websocket.CloseAbnormalClosure}} {
		if !streamClosed(err) {
			t.Error("missed connection close")
		}
	}
}

func (r *matrixRun) switchMode(a *app, toPublic bool) {
	t := r.t
	from, to, flag := "public", "authenticated", "required"
	p := probe{}
	if toPublic {
		from, to, flag = "authenticated", "public", "public"
		p.session = true
	}
	g := r.wait(a, from, "")
	before := r.snapshot(a, g)
	conn := r.request(a, p, true, 200, "none", toPublic)
	r.reset(conn, func() {
		args := []string{"update", "service", g.ID, "--gateway", g.GatewayID, "--authentication", flag}
		if toPublic {
			args = append(args, "--confirm-public")
		}
		if _, ok := command(t.Context(), 15*time.Second, "hsctl", args...); !ok {
			t.Fatal("disposable grant update failed")
		}
	})
	if r.snapshot(a, r.wait(a, to, "")) != before {
		t.Fatal("mode switch changed the gateway, supervisor or OpenShell declaration")
	}
	// A fresh request confirms the same workload process survived the switch.
	r.request(a, probe{session: !toPublic}, false, 200, "none", !toPublic)
	t.Logf("%s switched to %s: old socket closed, incarnations and declaration unchanged", a.mode, to)
}

func (r *matrixRun) replace(a *app) {
	// Retarget and recreate the same service in each mode. Both actions
	// must withdraw the old stream and any previous public grant.
	for _, public := range []bool{false, true} {
		mode := "authenticated"
		if public {
			mode = "public"
		}
		for _, remove := range []bool{false, true} {
			if public {
				r.switchMode(a, true)
			}
			g := r.wait(a, mode, "")
			conn := r.request(a, probe{session: !public}, true, 200, "none", !public)
			r.reset(conn, func() {
				if remove {
					if _, ok := r.shell(r.t.Context(), "service", "delete", r.sandbox, a.service); !ok {
						r.t.Fatal("service deletion failed")
					}
					delete(r.declared, a.service)
				} else {
					if a.port == 18081 {
						a.port = 18082
					} else {
						a.port = 18081
					}
					r.expose(a)
				}
			})
			if remove {
				r.expose(a)
			}
			r.wait(a, "authenticated", g.Version)
			r.declaration(a)
			r.request(a, probe{}, false, 302, "", false)
			r.request(a, probe{session: true}, false, 200, "none", true)
			r.t.Logf("%s delete=%t: closed stream and required a fresh grant", mode, remove)
		}
	}
}

// reflag exposes the same service again on the same port and changes only
// its OpenShell authorization mode, in both directions. HyperShell cannot
// see the flag, so this proves that OpenShell reports a new declaration
// revision for a flag-only change and that the revision ends the earlier
// public grant and its streams (owner decision item 3, OSG-SVCX-14.07).
func (r *matrixRun) reflag(a *app) {
	t := r.t
	for range 2 {
		r.switchMode(a, true)
		g := r.wait(a, "public", "")
		before := r.snapshot(a, g)
		conn := r.request(a, probe{}, true, 200, "none", false)
		old := a.mode
		a.mode = map[string]string{"strip": "bearer-passthrough", "bearer-passthrough": "strip"}[old]
		r.reset(conn, func() { r.expose(a) })
		after := r.wait(a, "authenticated", g.Version)
		d := r.declaration(a)
		expected := before.declaration
		expected.Mode = strings.ReplaceAll(a.mode, "-", "_")
		if d != expected {
			t.Fatal("re-exposure changed the port or kept the authorization mode")
		}
		if r.pods(false) != before.gateway || r.pods(true) != before.supervisor {
			t.Fatal("re-exposure restarted the gateway or supervisor")
		}
		// HyperShell SSO applies until the new revision is confirmed.
		r.request(a, probe{}, false, 302, "", false)
		for _, ws := range []bool{false, true} {
			r.request(a, probe{auth: []string{r.authorization}}, ws, 401, "", false)
		}
		if _, ok := command(t.Context(), 15*time.Second, "hsctl", "update", "service", after.ID, "--gateway", after.GatewayID, "--authentication", "public"); ok {
			t.Fatal("new revision accepted application-managed access without confirmation")
		}
		r.request(a, probe{session: true}, false, 200, "none", true)
		// After confirmation the new flag alone decides delivery.
		r.switchMode(a, true)
		want := "none"
		if a.mode == "bearer-passthrough" {
			want = "exact"
		}
		for _, ws := range []bool{false, true} {
			if conn := r.request(a, probe{auth: []string{r.authorization}}, ws, 200, want, false); conn != nil {
				_ = conn.Close()
			}
		}
		r.switchMode(a, false)
		t.Logf("%s to %s: new revision, closed stream, HyperShell SSO until confirmed", old, a.mode)
	}
}

// Verifies: OSG-SVCX-30.01, OSG-SVCX-13.08, OSG-SVCX-14.06, OSG-SVCX-14.07
func TestManagedServiceMatrix(t *testing.T) {
	if os.Getenv("HS_MATRIX_RUN") != "create-disposable-sandbox" {
		t.Skip("explicit managed matrix opt-in required")
	}
	var id [6]byte
	_, _ = rand.Read(id[:])
	r := &matrixRun{t: t, ctx: os.Getenv("HS_MATRIX_CONTEXT"), gateway: os.Getenv("HS_MATRIX_GATEWAY"), workspace: os.Getenv("HS_MATRIX_WORKSPACE"), sandbox: "matrix-" + hex.EncodeToString(id[:]), authorization: "Bearer " + randomToken(), marker: randomToken()}
	apps := r.register()
	r.start()
	for _, a := range apps {
		r.expose(a)
		r.wait(a, "authenticated", "")
		r.declaration(a)
	}
	r.login(apps)
	for _, a := range apps {
		r.cases(a, false)
		g := r.wait(a, "authenticated", "")
		if _, ok := command(t.Context(), 15*time.Second, "hsctl", "update", "service", g.ID, "--gateway", g.GatewayID, "--authentication", "public"); ok {
			t.Fatal("grant accepted without explicit confirmation")
		}
		r.switchMode(a, true)
		r.cases(a, true)
		r.switchMode(a, false)
	}
	r.reflag(apps[1])
	r.replace(apps[1])
}
