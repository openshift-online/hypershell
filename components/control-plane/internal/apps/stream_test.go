package apps

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

type streamTestServer struct {
	ep.ExternalProcessor_ProcessServer
	ctx      context.Context
	decision *structpb.Struct
	accepted bool
	received int
	// first replaces the request headers as the first message.
	first *ep.ProcessingRequest
	// later messages after the request headers; nil blocks until the
	// stream ends, as Envoy does while the HTTP stream is open.
	later chan *ep.ProcessingRequest
	sent  chan *ep.ProcessingResponse
}

func (s *streamTestServer) Context() context.Context { return s.ctx }
func (s *streamTestServer) Recv() (*ep.ProcessingRequest, error) {
	s.received++
	if s.received == 1 && s.first != nil {
		return s.first, nil
	}
	if s.received == 1 {
		return &ep.ProcessingRequest{Request: &ep.ProcessingRequest_RequestHeaders{RequestHeaders: &ep.HttpHeaders{}}, MetadataContext: &core.Metadata{FilterMetadata: map[string]*structpb.Struct{authzFilter: s.decision}}}, nil
	}
	select {
	case m, ok := <-s.later:
		if ok {
			return m, nil
		}
		return nil, io.EOF
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}
func (s *streamTestServer) Send(r *ep.ProcessingResponse) error {
	if r.GetRequestHeaders() != nil {
		s.accepted = true
	}
	if s.sent != nil {
		s.sent <- r
	}
	return nil
}

// Verifies: OSG-SVCX-05.04
func TestActiveApplicationStream(t *testing.T) {
	const h = "web.apps.example.test"
	for _, test := range []string{"withdraw", "protect", "replace", "move", "expire", "untrusted", "cancel"} {
		t.Run(test, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := route{Host: h, IP: "10.1.2.3", Version: "v1", Until: time.Now().Add(15 * time.Second)}
				c := &controller{index: map[string]route{h: r}, public: map[string]string{h: r.Version}, served: map[string]bool{h: true}, appGateway: true}
				req := &auth.CheckRequest{Attributes: &auth.AttributeContext{TlsSession: &auth.AttributeContext_TLSSession{Sni: h}, Request: &auth.AttributeContext_Request{Http: &auth.AttributeContext_HttpRequest{Host: h, Path: "/ws"}}}}
				resp, err := c.Check(t.Context(), req)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				s := &streamTestServer{ctx: ctx, decision: resp.GetDynamicMetadata()}
				if test == "untrusted" {
					s.decision = nil
				}
				done := make(chan error, 1)
				go func() { done <- (streamMonitor{c: c}).Process(s) }()
				synctest.Wait()
				if test == "untrusted" {
					if s.accepted || status.Code(<-done) != codes.PermissionDenied {
						t.Fatal("missing trusted decision accepted")
					}
					return
				}
				if !s.accepted {
					t.Fatal("stream rejected")
				}
				for range 3 {
					time.Sleep(10 * time.Second)
					c.mu.Lock()
					r.Until = time.Now().Add(15 * time.Second)
					c.index[h] = r
					c.mu.Unlock()
					synctest.Wait()
					select {
					case err := <-done:
						t.Fatalf("renewal interrupted an active stream: %v", err)
					default:
					}
				}
				c.mu.Lock()
				switch test {
				case "withdraw":
					delete(c.served, h)
				case "protect":
					delete(c.public, h)
				case "replace":
					r.Version = "v2"
					c.index[h] = r
				case "move":
					r.IP = "10.1.2.4"
					c.index[h] = r
				case "cancel":
					cancel()
				}
				c.mu.Unlock()
				deadline := 2 * time.Second
				if test == "expire" {
					deadline = 15 * time.Second
				}
				select {
				case err := <-done:
					if test == "cancel" {
						if ctx.Err() != err {
							t.Fatal(err)
						}
					} else if status.Code(err) != codes.PermissionDenied {
						t.Fatal(err)
					}
				case <-time.After(deadline):
					t.Fatal("revoked stream stayed open")
				}
			})
		})
	}
}

// Verifies: OSG-SVCX-05.04
func TestStreamCannotOutliveHubAuthorization(t *testing.T) {
	now := time.Now()
	r := route{Host: "service.apps.invalid", Gateway: Gateway{Name: "gw"}, Version: "v", Until: now.Add(time.Hour)}
	c := &controller{managed: true, index: map[string]route{r.Host: r}, served: map[string]bool{r.Host: true}, syncExpiry: map[string]time.Time{"gw": now.Add(syncLifetime)}}
	monitor := streamMonitor{c: c}
	if monitor.nextCheck(r.Host, streamDecision(r, false), now) <= 0 {
		t.Fatal("fresh authorization rejected")
	}
	if monitor.nextCheck(r.Host, streamDecision(r, false), now.Add(syncLifetime)) > 0 {
		t.Fatal("discovery extended hub policy")
	}
}
