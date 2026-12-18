package driver

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Verifies: E2E-CORE-02
func TestRouteTransportSeparatesWritesFromPooledReads(t *testing.T) {
	for _, protocol := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(protocol, func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Test-Connection", r.RemoteAddr)
				w.WriteHeader(http.StatusNoContent)
			}))
			server.EnableHTTP2 = protocol == "HTTP/2.0"
			server.StartTLS()
			defer server.Close()

			base := server.Client().Transport.(*http.Transport)
			before := base.IdleConnTimeout
			client := &http.Client{Transport: newRouteTransport(base)}
			defer client.CloseIdleConnections()
			var ids []string
			for _, method := range []string{"GET", "POST", "PATCH", "GET"} {
				req, err := http.NewRequestWithContext(t.Context(), method, server.URL, nil)
				if err != nil {
					t.Fatal(err)
				}
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				_ = resp.Body.Close()
				if resp.Proto != protocol {
					t.Fatalf("got %s, want %s", resp.Proto, protocol)
				}
				ids = append(ids, resp.Header.Get("X-Test-Connection"))
			}
			if ids[0] != ids[3] || ids[1] == ids[2] || ids[0] == ids[1] || ids[0] == ids[2] {
				t.Fatal("only reads should reuse a connection")
			}
			if base.DisableKeepAlives || base.IdleConnTimeout != before {
				t.Fatal("mutated shared transport")
			}
		})
	}
}

// Verifies: E2E-CORE-02
func TestRouteTransportSurfacesAmbiguousWriteOnce(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_ = conn.Close()
	}))
	defer server.Close()
	base := server.Client().Transport.(*http.Transport)
	tr := newRouteTransport(base)
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, server.URL+"/private-path", strings.NewReader("private-body"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Test", "private-header")
	resp, err := tr.RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, io.EOF) || attempts.Load() != 1 {
		t.Fatal("expected a single ambiguous write and wrapped EOF")
	}
	if !strings.Contains(err.Error(), "connected=true reused=false wrote_request=true") || strings.Contains(err.Error(), "private-") {
		t.Fatal("missing or unsafe EOF diagnostics")
	}
}
