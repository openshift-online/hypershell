package driver

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

// A Route may drop a pooled connection before the client observes the
// close. Use a separate single-use transport for writes, where an EOF
// leaves the outcome unknown. Keep pooling the much more frequent reads.
type routeTransport struct {
	reads, writes *http.Transport
}

func newRouteTransport(base *http.Transport) *routeTransport {
	reads, writes := base.Clone(), base.Clone()
	reads.IdleConnTimeout = 15 * time.Second
	writes.DisableKeepAlives = true
	return &routeTransport{reads: reads, writes: writes}
}

func (tr *routeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := tr.writes
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		base = tr.reads
	}
	// Record only connection state, never an address, request or credential.
	var connected, reused, wrote atomic.Bool
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			connected.Store(true)
			reused.Store(info.Reused)
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) { wrote.Store(info.Err == nil) },
	}
	resp, err := base.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("OpenShift Route (connected=%t reused=%t wrote_request=%t): %w", connected.Load(), reused.Load(), wrote.Load(), err)
	}
	return resp, err
}

func (tr *routeTransport) CloseIdleConnections() {
	tr.reads.CloseIdleConnections()
	tr.writes.CloseIdleConnections()
}
