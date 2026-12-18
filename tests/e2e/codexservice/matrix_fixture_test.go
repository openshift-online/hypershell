package codexservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Exercise the actual disposable workload before relying on its reports.
// This runs on loopback and grants no access or cluster permissions.
func TestMatrixWorkload(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires Python 3")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_, port, _ := net.SplitHostPort(addr)
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	token, marker := "Bearer "+randomToken(), randomToken()
	digest := sha256.Sum256([]byte(token))
	cmd := exec.CommandContext(ctx, "python3", "-IS", "-c", probeScript, hex.EncodeToString(digest[:]), marker, "apps.example.invalid", "openshell-0123456789abcdef", port)
	var logs bytes.Buffer
	cmd.Stdout = &logs
	cmd.Stderr = &logs
	if err := cmd.Start(); err != nil {
		t.Fatal("could not launch fixture")
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if logs.Len() != 0 {
			t.Error("workload emitted diagnostics")
		}
	}()
	for {
		c, err := net.DialTimeout("tcp4", addr, 100*time.Millisecond)
		if err == nil {
			_ = c.Close()
			break
		}
		if ctx.Err() != nil {
			t.Fatal("workload did not listen")
		}
		time.Sleep(30 * time.Millisecond)
	}
	last := ""
	for i, v := range []string{"", token, "Bearer " + randomToken()} {
		headers := http.Header{"X-Matrix-Probe": []string{marker}, "Cookie": []string{"app_session=trial"}}
		if v != "" {
			headers.Set("Authorization", v)
		}
		if i == 2 {
			headers.Set("Cookie", "__Host-hs-fixture=invalid")
			headers.Set("X-Auth-Request-User", "forged")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/check", nil)
		if err != nil {
			t.Fatal("create local request")
		}
		req.Header = headers
		resp, err := (&http.Transport{}).RoundTrip(req)
		if err != nil {
			t.Fatal("fixture HTTP failed")
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 2048))
		_ = resp.Body.Close()
		var got receipt
		if err != nil || json.Unmarshal(body, &got) != nil || len(resp.Cookies()) != 6 || strings.Contains(string(body), token) || strings.Contains(string(body), "app_session=trial") {
			t.Fatal("expected a redacted receipt and all six fixture cookies before filtering")
		}
		if got.Authorization != []string{"none", "exact", "other"}[i] || got.Seq != i*2+1 || got.Spoof != (i == 2) || (got.Cookies == "unexpected") != (i == 2) || got.Process == "" || last != "" && last != got.Process {
			t.Fatal("incorrect HTTP receipt")
		}
		last = got.Process
		conn, res, err := (&websocket.Dialer{}).DialContext(ctx, "ws://"+addr+"/check", headers)
		if err != nil || len(res.Cookies()) != 6 {
			t.Fatal("fixture upgrade failed")
		}
		got.Seq++
		if ws := exchange(t, conn); ws != got || exchange(t, conn) != got {
			t.Fatal("WebSocket probe does not report the handshake headers")
		}
		_ = conn.Close()
	}
}
