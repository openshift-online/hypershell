package appsverifier

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	rpcPath     = "/v1/verify"
	timeout     = 5 * time.Second
	maxRequest  = 3072 << 10
	maxResponse = 3 << 20
)

// Workload identifies a pod incarnation, not a network destination.
type Workload struct{ Name, UID, ContainerID string }
type Target struct {
	Gateway, Workspace, WorkspaceUID, Sandbox, SandboxID, Service, Revision string
	Supervisor                                                              Workload
	Root                                                                    []byte
}
type Request struct {
	Policy              *Publication `json:",omitempty"`
	LocalAuthorization  bool         `json:",omitempty"`
	Installation        string
	Controller, Replica Workload
	Target              *Target
}
type Resolve struct {
	Request Request
	Source  string
}
type Answer struct {
	IP string
}
type Evidence struct {
	Events    *ServiceCounts `json:",omitempty"`
	Published bool           `json:",omitempty"`
	Envoy     *EnvoyEvidence
	Chain     [][]byte
	Failure   string
}
type envelope[T any] struct {
	Nonce string
	Time  int64
	Body  T
}
type response[T any] struct {
	Binding [32]byte
	Body    T
}

func decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errors.New("invalid verification message")
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing verification data")
	}
	return nil
}

func exchange[Q, R any](ctx context.Context, c *credentials, addr, server string, q Q) (R, error) {
	var zero R
	tc, err := c.client(server)
	if err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	now := time.Now()
	b, err := json.Marshal(envelope[Q]{rand.Text(), now.Unix(), q})
	if err != nil || len(b) > maxRequest {
		return zero, errors.New("invalid verification request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+rpcPath, bytes.NewReader(b))
	if err != nil {
		return zero, fmt.Errorf("create verification request: %w", err)
	}
	// One authenticated handshake per challenge. RoundTrip never follows redirects.
	tr := &http.Transport{TLSClientConfig: tc, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 4096}
	var established atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{TLSHandshakeDone: func(state tls.ConnectionState, e error) { established.Store(e == nil && len(state.VerifiedChains) > 0) }}))
	res, err := tr.RoundTrip(req)
	if err != nil {
		if established.Load() && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)) {
			return zero, ErrInterrupted
		}
		return zero, errors.New("verification connection rejected")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return zero, errors.New("verification rejected")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	var result response[R]
	if err != nil || len(raw) > maxResponse || decode(raw, &result) != nil || result.Binding != sha256.Sum256(b) || ctx.Err() != nil || time.Since(now) > timeout {
		return zero, errors.New("invalid or stale verification result")
	}
	return result.Body, nil
}

type operation[Q, R any] func(context.Context, string, string, Q) (R, error)

func serveRPC[Q, R any](op operation[Q, R]) http.Handler {
	slots := make(chan struct{}, 8)
	var mu sync.Mutex
	recent := map[string]time.Time{}
	accept := func(nonce string) bool {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		for key, until := range recent {
			if !now.Before(until) {
				delete(recent, key)
			}
		}
		if _, found := recent[nonce]; found || len(recent) >= 2048 {
			return false
		}
		recent[nonce] = now.Add(2 * timeout)
		return true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fail := func() { http.Error(w, "verification denied", http.StatusForbidden) }
		if r.Method != http.MethodPost || r.RequestURI != rpcPath || r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 || len(r.TLS.PeerCertificates[0].DNSNames) != 1 {
			fail()
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			fail()
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
		var msg envelope[Q]
		if err != nil || decode(b, &msg) != nil || len(msg.Nonce) != 26 || time.Since(time.Unix(msg.Time, 0)).Abs() > timeout || !accept(msg.Nonce) {
			fail()
			return
		}
		peer := r.TLS.PeerCertificates[0]
		val, err := op(context.WithValue(ctx, rpcPeerKey{}, peer), peer.DNSNames[0], ip, msg.Body)
		if err != nil || ctx.Err() != nil {
			fail()
			return
		}
		out, err := json.Marshal(response[R]{sha256.Sum256(b), val})
		if err != nil || len(out) > maxResponse {
			fail()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if _, err = w.Write(out); err != nil {
			return
		}
	})
}

func serve(ctx context.Context, addr string, tc *tls.Config, h http.Handler) error {
	srv := &http.Server{Addr: addr, TLSConfig: tc, Handler: h, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: timeout, WriteTimeout: timeout + time.Second, MaxHeaderBytes: 4096}
	srv.SetKeepAlivesEnabled(false)
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err := srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve verification: %w", err)
	}
	return nil
}

func self() Workload { return Workload{Name: os.Getenv("POD_NAME"), UID: os.Getenv("POD_UID")} }
