package appsedge

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	tp "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/golang-jwt/jwt/v4"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"
)

const (
	testGateway = "openshell-0011223344556677"
	testDomain  = "apps.hyp0.example.invalid"
	testIssuer  = "https://issuer.example.invalid/realms/hyp0"
)

func testEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := New(t.Context(), Config{Installation: "hyp0", Domain: testDomain, Issuer: testIssuer})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func testPolicy() Snapshot {
	now := time.Now()
	return Snapshot{Installation: "hyp0", IssuedAt: now, Routes: []Route{{
		Gateway: testGateway, Workspace: "team-a", Sandbox: "demo", Service: "web", Version: "v1", Generation: "g1", PodUID: "p1", SandboxID: "s1", IP: "10.2.3.4", Public: true, Until: now.Add(maxAge),
		Host: hostname(testGateway, "team-a", "demo", "web", testDomain),
	}}}
}

func apply(t *testing.T, e *Engine, s Snapshot) {
	t.Helper()
	if err := e.Apply(s); err != nil {
		t.Fatal(err)
	}
}

func checkRequest(host string, headers ...string) *auth.CheckRequest {
	raw := &core.HeaderMap{}
	for i := 0; i < len(headers); i += 2 {
		raw.Headers = append(raw.Headers, &core.HeaderValue{Key: headers[i], RawValue: []byte(headers[i+1])})
	}
	return &auth.CheckRequest{Attributes: &auth.AttributeContext{TlsSession: &auth.AttributeContext_TLSSession{Sni: host}, Request: &auth.AttributeContext_Request{Http: &auth.AttributeContext_HttpRequest{Host: host, HeaderMap: raw, Method: "GET", Path: "/"}}}}
}

func check(t *testing.T, e *Engine, req *auth.CheckRequest) *auth.CheckResponse {
	t.Helper()
	resp, err := e.Check(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestConfig(t *testing.T) {
	for _, bad := range []Config{
		{Installation: "hyp0", Domain: "", Issuer: testIssuer},
		{Installation: "hyp0", Domain: ".example.org", Issuer: testIssuer},
		{Installation: "hyp0", Domain: testDomain, Issuer: "http://example.org"},
		{Installation: "hyp0", Domain: testDomain, Issuer: "https://issuer.invalid?bad"},
		{Installation: "hyp0", Domain: testDomain, Issuer: testIssuer, IssuerCA: []byte("bad")},
	} {
		if _, err := New(t.Context(), bad); err == nil {
			t.Error("invalid config accepted")
		}
	}
	e := testEngine(t)
	srv := grpc.NewServer()
	defer srv.Stop()
	auth.RegisterAuthorizationServer(srv, e)
	ep.RegisterExternalProcessorServer(srv, e)
}

// Verifies: OSG-SVCX-05.04
func TestSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := testEngine(t)
		s := testPolicy()
		req := checkRequest(s.Routes[0].Host)
		if e.Valid(time.Now()) || check(t, e, req).GetOkResponse() != nil {
			t.Fatal("authorized without policy")
		}
		for _, mutate := range []func(*Snapshot){
			func(s *Snapshot) { s.Installation = "other" },
			func(s *Snapshot) { s.IssuedAt = s.IssuedAt.Add(2 * time.Second); s.Routes = nil },
			func(s *Snapshot) { s.IssuedAt = s.IssuedAt.Add(-maxAge); s.Routes = nil },
			func(s *Snapshot) { s.Routes = append(s.Routes, s.Routes[0]) },
			func(s *Snapshot) { s.Routes[0].Gateway = "other" },
			func(s *Snapshot) { s.Routes[0].Host = "bogus." + testDomain },
			func(s *Snapshot) { s.Routes[0].Workspace = "other" },
			func(s *Snapshot) { s.Routes[0].IP = "127.0.0.1" },
			func(s *Snapshot) { s.Routes[0].Generation = "" },
			func(s *Snapshot) { s.Routes[0].Until = s.Routes[0].Until.Add(time.Nanosecond) },
			func(s *Snapshot) { s.Routes[0].Until = s.IssuedAt },
			func(s *Snapshot) { s.Routes[0].Public = false },
		} {
			bad := testPolicy()
			mutate(&bad)
			if e.Apply(bad) == nil || e.Valid(time.Now()) {
				t.Fatal("malformed policy accepted")
			}
		}
		apply(t, e, s)
		if e.Apply(s) == nil {
			t.Fatal("replay accepted")
		}
		s.Routes[0].Public = false
		if check(t, e, req).GetOkResponse() == nil {
			t.Fatal("published policy aliased input")
		}
		time.Sleep(maxAge)
		if e.Valid(time.Now()) || check(t, e, req).GetOkResponse() != nil {
			t.Fatal("expired policy remained live")
		}
		apply(t, e, Snapshot{Installation: s.Installation, IssuedAt: time.Now()})
		if !e.Valid(time.Now()) || check(t, e, req).GetOkResponse() != nil {
			t.Fatal("empty policy must be fresh and deny all")
		}
	})
}

// Verifies: OSG-SVCX-08.03, OSG-SVCX-13.05, OSG-SVCX-13.11
func TestLocalRequest(t *testing.T) {
	e := testEngine(t)
	s := testPolicy()
	apply(t, e, s)
	h := s.Routes[0].Host
	for _, tt := range []struct {
		request *auth.CheckRequest
		want    tp.StatusCode
	}{
		{checkRequest(h, "origin", "https://other.invalid"), tp.StatusCode_Forbidden},
		{checkRequest(h, "origin", "https://"+h, "origin", "https://"+h), tp.StatusCode_Forbidden},
		{checkRequest(h, "authorization", "Bearer placeholder", "Authorization", "Bearer placeholder"), tp.StatusCode_BadRequest},
		{checkRequest(h, "authorization", "Basic placeholder"), tp.StatusCode_BadRequest},
		{checkRequest(h, "authorization", "Bearer one, Bearer two"), tp.StatusCode_BadRequest},
		{checkRequest("other." + testDomain), tp.StatusCode_NotFound},
	} {
		if check(t, e, tt.request).GetDeniedResponse().GetStatus().GetCode() != tt.want {
			t.Fatal("wrong rejection")
		}
	}
	req := checkRequest(h)
	req.Attributes.TlsSession.Sni = "other." + testDomain
	if check(t, e, req).GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_MisdirectedRequest {
		t.Fatal("mismatched SNI accepted")
	}
	req = checkRequest(h)
	req.Attributes.Request.Http.Headers = map[string]string{"authorization": "Bearer placeholder"}
	if check(t, e, req).GetOkResponse() != nil {
		t.Fatal("ambiguous header encoding accepted")
	}
	req = checkRequest(h, "authorization", "Bearer placeholder", "x-hypershell-user-id", "spoofed", "cookie", "app=one; __Host-hs-session=reserved; _oauth2_proxy=two")
	ok := check(t, e, req).GetOkResponse()
	if ok == nil || slices.Contains(ok.HeadersToRemove, "authorization") || !slices.Contains(ok.HeadersToRemove, "x-hypershell-user-id") || len(ok.Headers) != 1 || ok.Headers[0].Header.Value != "app=one" {
		t.Fatal("application credentials not isolated")
	}
	req.Attributes.Request.Http.Path = "/oauth2/start"
	ok = check(t, e, req).GetOkResponse()
	if ok == nil || !slices.Contains(ok.HeadersToRemove, "authorization") || len(ok.Headers) != 1 || strings.Contains(ok.Headers[0].Header.Value, "app=") {
		t.Fatal("OAuth received application credentials")
	}
}

type streamTestServer struct {
	ep.ExternalProcessor_ProcessServer
	ctx      context.Context
	decision *structpb.Struct
	received int
	sent     chan *ep.ProcessingResponse
}

func (s *streamTestServer) Context() context.Context { return s.ctx }
func (s *streamTestServer) Recv() (*ep.ProcessingRequest, error) {
	s.received++
	if s.received == 1 {
		return &ep.ProcessingRequest{Request: &ep.ProcessingRequest_RequestHeaders{RequestHeaders: &ep.HttpHeaders{}}, MetadataContext: &core.Metadata{FilterMetadata: map[string]*structpb.Struct{authzFilter: s.decision}}}, nil
	}

	<-s.ctx.Done()
	return nil, s.ctx.Err()
}
func (s *streamTestServer) Send(r *ep.ProcessingResponse) error {
	s.sent <- r
	return nil
}

// Verifies: OSG-SVCX-05.04
// Verifies: OSG-SVCX-33.03
func TestLiveStreams(t *testing.T) {
	ca := testCA()
	for _, test := range []string{"withdraw", "replace", "switch", "expires", "shortens"} {
		t.Run(test, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := testEngine(t)
				s := testPolicy()
				apply(t, e, s)
				resp := check(t, e, checkRequest(s.Routes[0].Host))
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				stream := &streamTestServer{ctx: ctx, decision: resp.GetDynamicMetadata(), sent: make(chan *ep.ProcessingResponse, 1)}
				done := make(chan error, 1)
				go func() { done <- e.Process(stream) }()
				if (<-stream.sent).GetRequestHeaders() == nil {
					t.Fatal("stream rejected")
				}
				time.Sleep(3 * time.Second)
				apply(t, e, testPolicy())
				time.Sleep(3 * time.Second)
				select {
				case err := <-done:
					t.Fatalf("continuous renewal interrupted stream: %v", err)
				default:
				}
				next := testPolicy()
				switch test {
				case "withdraw":
					next.Routes = nil
				case "replace":
					next.Routes[0].Generation = "g2"
				case "switch":
					next.Routes[0].Public = false
					next.Routes[0].ProxyCA = ca
				case "shortens":
					next.Routes[0].Until = time.Now().Add(time.Second)
				case "expires":
					time.Sleep(maxAge)
				}
				if test != "expires" {
					apply(t, e, next)
				}
				synctest.Wait()
				select {
				case err := <-done:
					if status.Code(err) != codes.PermissionDenied {
						t.Fatal("no stream reset")
					}
				default:
					t.Fatal("stream survived withdrawal")
				}
			})
		})
	}
}

func testCA() []byte {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Verifies: OSG-SVCX-13.06, OSG-SVCX-13.14
func TestLocalSSO(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	e := testEngine(t)
	e.keys = &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}
	s := testPolicy()
	s.Routes[0].Public = false
	s.Routes[0].ProxyCA = testCA()
	apply(t, e, s)
	h := s.Routes[0].Host
	r, _, _ := e.lookup(h)
	if r.proxy.endpoint != "https://hypershell-service-auth."+testGateway+".svc:4443/oauth2/auth" {
		t.Fatal("unexpected proxy")
	}
	hc := r.proxy.client
	tc := hc.Transport.(*http.Transport).TLSClientConfig
	if tc.RootCAs == nil || tc.MinVersion != tls.VersionTLS13 || tc.VerifyConnection(tls.ConnectionState{CurveID: tls.X25519}) == nil || hc.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("unsafe proxy transport")
	}
	s.IssuedAt = s.IssuedAt.Add(time.Millisecond)
	apply(t, e, s)
	renewed, _, _ := e.lookup(h)
	if renewed.proxy != r.proxy || renewed.epoch != r.epoch {
		t.Fatal("refresh reset OAuth verifier, transport or stream")
	}
	token := func(aud string) string {
		signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": testIssuer, "aud": "hypershell-services-" + aud, "exp": time.Now().Add(time.Minute).Unix(),
			"sub": "user", "hs_broker": "hub", "hs_directory_id": "employee", "name": "Jane", "email": "person@example.invalid", "typ": "Bearer",
		}).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + signed
	}
	req := checkRequest(h, "cookie", "app=one; __Host-hs-session=reserved")
	hc.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Cookie") != "__Host-hs-session=reserved" || req.Host != h || req.Header.Get("Authorization") != "" {
			t.Fatal("proxy received wrong request")
		}
		return &http.Response{StatusCode: 401, Body: http.NoBody}, nil
	})
	if check(t, e, req).GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_Found {
		t.Fatal("missing browser redirect")
	}
	if check(t, e, checkRequest(h, "authorization", token("other"))).GetOkResponse() != nil {
		t.Fatal("cross-gateway bearer accepted")
	}
	valid := token(testGateway)
	withdraw := false
	hc.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if withdraw {
			apply(t, e, Snapshot{Installation: "hyp0", IssuedAt: s.IssuedAt.Add(time.Millisecond)})
		}
		return &http.Response{StatusCode: 202, Header: http.Header{"Authorization": []string{valid}}, Body: http.NoBody}, nil
	})
	for _, request := range []*auth.CheckRequest{req, checkRequest(h, "authorization", valid)} {
		ok := check(t, e, request).GetOkResponse()
		if ok == nil || !slices.Contains(ok.HeadersToRemove, "authorization") {
			t.Fatal("platform credential leaked or request denied")
		}
		identity := false
		for _, h := range ok.Headers {
			if h.Header.Key == "x-hypershell-user-id" && h.Header.Value == "user" {
				identity = true
			}
			if h.Header.Key == "x-hypershell-email" {
				t.Fatal("unverified email")
			}
		}
		if !identity {
			t.Fatal("no identity")
		}
	}
	withdraw = true
	if check(t, e, req).GetOkResponse() != nil {
		t.Fatal("withdrawn policy survived OAuth wait")
	}
}
