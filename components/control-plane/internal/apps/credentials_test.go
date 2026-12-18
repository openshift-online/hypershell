package apps

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	tp "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"google.golang.org/protobuf/types/known/structpb"
)

// Test values are placeholders, never real credentials.
const (
	appToken = "Bearer app-token.placeholder_value~1="
	credHost = "web.apps.example.test"
)

// Verifies: OSG-SVCX-13.05, OSG-SVCX-13.13, OSG-SVCX-13.14
func TestAuthorizationRejection(t *testing.T) {
	for _, test := range []struct {
		values []string
		sso    string
		public string
	}{
		{nil, "", ""},
		{[]string{appToken}, "", ""},
		{[]string{"bearer abc"}, "", ""},
		{[]string{"BEARER   abc=="}, "", ""},
		{[]string{appToken, appToken}, "duplicate", "duplicate"},
		{[]string{""}, "empty", "empty"},
		{[]string{"Bearer a,Bearer b"}, "malformed", "malformed"},
		{[]string{"Bearer a, Bearer b"}, "malformed", "malformed"},
		{[]string{"Bearer abc,"}, "malformed", "malformed"},
		{[]string{"Bearer a\x00b"}, "malformed", "malformed"},
		{[]string{"Bearer a\r\nX: y"}, "malformed", "malformed"},
		{[]string{"Bearer abé"}, "malformed", "malformed"},
		{[]string{"Bearer "}, "malformed", "malformed"},
		{[]string{" Bearer abc"}, "malformed", "malformed"},
		{[]string{"Bea(rer abc"}, "malformed", "malformed"},
		// RFC 9110 allows a scheme without credentials and auth-params.
		{[]string{"Negotiate"}, "", "unsupported_scheme"},
		{[]string{"Bearer"}, "", "unsupported_scheme"},
		{[]string{"Basic dXNlcjpwYXNz"}, "", "unsupported_scheme"},
		{[]string{`Digest realm="x", nonce="y"`}, "", "unsupported_scheme"},
		{[]string{"Bearer realm=x"}, "", "unsupported_scheme"},
		{[]string{"Bearer a b"}, "malformed", "malformed"},
	} {
		if got := authorizationRejection(test.values, false); got != test.sso {
			t.Errorf("SSO %q: got %q, want %q", test.values, got, test.sso)
		}
		if got := authorizationRejection(test.values, true); got != test.public {
			t.Errorf("application-managed %q: got %q, want %q", test.values, got, test.public)
		}
	}
}

func credController(public bool) (*controller, route) {
	r := route{Host: credHost, Version: "inst-1", Until: time.Now().Add(time.Minute)}
	c := &controller{appGateway: true, index: map[string]route{credHost: r}, public: map[string]string{}, served: map[string]bool{credHost: true}}
	if public {
		c.public[credHost] = r.Version
	}
	return c, r
}

func credCheck(t *testing.T, c *controller, req *auth.AttributeContext_HttpRequest) *auth.CheckResponse {
	t.Helper()
	req.Host = credHost
	if req.Method == "" {
		req.Method = "GET"
	}
	if req.Path == "" {
		req.Path = "/"
	}
	resp, err := c.Check(t.Context(), &auth.CheckRequest{Attributes: &auth.AttributeContext{Request: &auth.AttributeContext_Request{Http: req}, TlsSession: &auth.AttributeContext_TLSSession{Sni: credHost}}})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func setHeader(ok *auth.OkHttpResponse, name string) (string, bool) {
	for _, h := range ok.GetHeaders() {
		if h.GetHeader().GetKey() == name {
			return h.GetHeader().GetValue(), true
		}
	}
	return "", false
}

func rawHeaders(kv ...string) *core.HeaderMap {
	m := &core.HeaderMap{}
	for i := 0; i < len(kv); i += 2 {
		m.Headers = append(m.Headers, &core.HeaderValue{Key: kv[i], RawValue: []byte(kv[i+1])})
	}
	return m
}

// Verifies: OSG-SVCX-13.01, OSG-SVCX-13.03, OSG-SVCX-13.04, OSG-SVCX-13.07
func TestApplicationManagedForwarding(t *testing.T) {
	c, _ := credController(true)
	resp := credCheck(t, c, &auth.AttributeContext_HttpRequest{Headers: map[string]string{
		"authorization":        appToken,
		"upgrade":              "websocket",
		"x-hypershell-user-id": "spoofed",
		"x-hypershell-groups":  "admins",
		"x-auth-request-email": "spoofed",
		"x-forwarded-user":     "spoofed",
		"proxy-authorization":  "Basic placeholder",
		"cookie":               "__Host-hs-gw=platform; app_session=one; _oauth2_proxy_csrf=x; theme=dark; HYPERSHELL_session=s",
	}})
	ok := resp.GetOkResponse()
	if ok == nil {
		t.Fatalf("application-managed request denied: %v", resp.GetDeniedResponse().GetStatus())
	}
	if slices.Contains(ok.HeadersToRemove, "authorization") {
		t.Fatal("the application Bearer credential was removed")
	}
	if _, set := setHeader(ok, "authorization"); set {
		t.Fatal("ingress rewrote the application Authorization header")
	}
	for _, k := range []string{"x-hypershell-user-id", "x-hypershell-name", "x-hypershell-email", "x-hypershell-groups", "x-auth-request-email", "x-forwarded-user", "proxy-authorization", "x-forwarded-access-token"} {
		if !slices.Contains(ok.HeadersToRemove, k) {
			t.Errorf("missing removal of %s", k)
		}
	}
	for _, h := range ok.GetHeaders() {
		if strings.HasPrefix(h.GetHeader().GetKey(), "x-hypershell-") {
			t.Fatalf("application-managed request received identity header %s", h.GetHeader().GetKey())
		}
	}
	if v, _ := setHeader(ok, "cookie"); v != "app_session=one; theme=dark" {
		t.Fatalf("forwarded cookies %q, want only the application cookies in order", v)
	}
	if got := resp.GetDynamicMetadata().GetFields()[responseFilterKey].GetStringValue(); got != "application" {
		t.Fatalf("response cookie filter %q", got)
	}

	// A missing credential stays missing and is not an error.
	ok = credCheck(t, c, &auth.AttributeContext_HttpRequest{Headers: map[string]string{}}).GetOkResponse()
	if ok == nil {
		t.Fatal("anonymous request denied in application-managed authentication")
	}
	if _, set := setHeader(ok, "authorization"); set {
		t.Fatal("ingress added an Authorization header")
	}
}

// Verifies: OSG-SVCX-13.05, OSG-SVCX-13.13
func TestAuthorizationRejectedBeforeForwarding(t *testing.T) {
	for _, public := range []bool{true, false} {
		c, _ := credController(public)
		for name, req := range map[string]*auth.AttributeContext_HttpRequest{
			"duplicate fields": {HeaderMap: rawHeaders("authorization", appToken, "authorization", appToken)},
			"joined fields":    {Headers: map[string]string{"authorization": appToken + "," + appToken}},
			"empty":            {Headers: map[string]string{"authorization": ""}},
			"control":          {Headers: map[string]string{"authorization": "Bearer a\x01"}},
			"oauth path":       {Path: "/oauth2/start", Headers: map[string]string{"authorization": appToken + "," + appToken}},
		} {
			denied := credCheck(t, c, req).GetDeniedResponse()
			if denied.GetStatus().GetCode() != tp.StatusCode_BadRequest {
				t.Fatalf("public %t %s: got %v, want 400", public, name, denied.GetStatus())
			}
			if strings.Contains(denied.GetBody(), "Bearer") || strings.Contains(denied.String(), "placeholder") {
				t.Fatalf("public %t %s: response echoes the credential", public, name)
			}
		}
	}
	c, _ := credController(true)
	for _, v := range []string{"Basic dXNlcjpwYXNz", "Negotiate", "Bearer"} {
		if got := credCheck(t, c, &auth.AttributeContext_HttpRequest{Headers: map[string]string{"authorization": v}}).GetDeniedResponse().GetStatus().GetCode(); got != tp.StatusCode_BadRequest {
			t.Fatalf("unsupported scheme accepted in application-managed authentication: %v", got)
		}
	}
}

// Verifies: OSG-SVCX-13.06, OSG-SVCX-13.14, OSG-SVCX-13.16
func TestHyperShellSSONeverForwardsAuthorization(t *testing.T) {
	c, _ := credController(false)
	// No verifier: a platform-looking token fails and is never forwarded,
	// and the failure never falls back to application-managed rules.
	for _, v := range []string{appToken, "Negotiate", "Basic dXNlcjpwYXNz"} {
		resp := credCheck(t, c, &auth.AttributeContext_HttpRequest{Headers: map[string]string{"authorization": v}})
		if resp.GetOkResponse() != nil || resp.GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_Unauthorized {
			t.Fatalf("SSO request with %q: got %v, want 401", strings.SplitN(v, " ", 2)[0], resp.GetDeniedResponse().GetStatus())
		}
	}
}

// Verifies: OSG-SVCX-13.09, OSG-SVCX-13.17
func TestRequestCookieSeparation(t *testing.T) {
	c, _ := credController(true)
	for name, test := range map[string]struct {
		req  *auth.AttributeContext_HttpRequest
		want string
	}{
		"ambiguous":     {&auth.AttributeContext_HttpRequest{Headers: map[string]string{"cookie": "app_session=one; =broken"}}, ""},
		"no equals":     {&auth.AttributeContext_HttpRequest{Headers: map[string]string{"cookie": "app_session"}}, ""},
		"bad value":     {&auth.AttributeContext_HttpRequest{Headers: map[string]string{"cookie": "app=a b"}}, ""},
		"only platform": {&auth.AttributeContext_HttpRequest{Headers: map[string]string{"cookie": "__host-HS-gw_1=x"}}, ""},
		"split http2":   {&auth.AttributeContext_HttpRequest{HeaderMap: rawHeaders("cookie", "app_session=one", "cookie", "__Host-hs-gw=p; theme=dark")}, "app_session=one; theme=dark"},
		"quoted":        {&auth.AttributeContext_HttpRequest{Headers: map[string]string{"cookie": `pref="a"`}}, `pref="a"`},
	} {
		ok := credCheck(t, c, test.req).GetOkResponse()
		if ok == nil {
			t.Fatalf("%s: request denied", name)
		}
		got, set := setHeader(ok, "cookie")
		if test.want == "" {
			if set || !slices.Contains(ok.HeadersToRemove, "cookie") {
				t.Fatalf("%s: the application received a Cookie header", name)
			}
			continue
		}
		if got != test.want || slices.Contains(ok.HeadersToRemove, "cookie") {
			t.Fatalf("%s: got %q, want %q", name, got, test.want)
		}
	}
}

// Verifies: OSG-SVCX-13.10
func TestReservedOAuthPath(t *testing.T) {
	for _, public := range []bool{true, false} {
		c, _ := credController(public)
		for _, path := range []string{"/oauth2/start", "/oauth2", "/oauth2?rd=%2F"} {
			resp := credCheck(t, c, &auth.AttributeContext_HttpRequest{Path: path, Headers: map[string]string{"authorization": appToken, "cookie": "app_session=one; __Host-hs-gw_csrf=c", "x-hypershell-groups": "x"}})
			ok := resp.GetOkResponse()
			if ok == nil {
				t.Fatalf("OAuth path %s denied", path)
			}
			for _, k := range []string{"authorization", "x-hypershell-groups", "proxy-authorization", "set-cookie"} {
				if !slices.Contains(ok.HeadersToRemove, k) {
					t.Fatalf("public %t: OAuth2 Proxy receives %s", public, k)
				}
			}
			if v, _ := setHeader(ok, "cookie"); v != "__Host-hs-gw_csrf=c" {
				t.Fatalf("public %t: OAuth2 Proxy cookies %q", public, v)
			}
			if got := resp.GetDynamicMetadata().GetFields()[responseFilterKey].GetStringValue(); got != "platform" {
				t.Fatalf("OAuth path response filter %q", got)
			}
		}
	}
	for _, path := range []string{"/oauth2x", "/app/oauth2/", "/?next=/oauth2/"} {
		if reservedOAuthPath(path) {
			t.Fatalf("%s treated as an OAuth2 Proxy path", path)
		}
	}
}

// Verifies: OSG-SVCX-13.09
// A malformed application cookie withholds every cookie from the application
// but does not end the platform session.
func TestMalformedCookieKeepsPlatformSession(t *testing.T) {
	app, platform, ok := splitRequestCookies([]string{"app=a b; __Host-hs-gw=p", "_oauth2_proxy_csrf=c; hypershell_x=a b"})
	if ok || app != "" || platform != "__Host-hs-gw=p; _oauth2_proxy_csrf=c" {
		t.Fatalf("got app %q platform %q ok %t", app, platform, ok)
	}
}

// Verifies: OSG-SVCX-13.08
// A local reply of the authorization filter reaches the monitor as a stream
// that starts with the response headers. It is filtered and ends cleanly.
func TestStreamMonitorLocalReply(t *testing.T) {
	c, _ := credController(true)
	s := &streamTestServer{ctx: t.Context(), sent: make(chan *ep.ProcessingResponse, 1), first: &ep.ProcessingRequest{MetadataContext: &core.Metadata{FilterMetadata: map[string]*structpb.Struct{authzFilter: deny(tp.StatusCode_Found).GetDynamicMetadata()}}, Request: &ep.ProcessingRequest_ResponseHeaders{ResponseHeaders: &ep.HttpHeaders{EndOfStream: true, Headers: rawHeaders(":status", "302", "set-cookie", "__Host-hs-gw=forged", "set-cookie", "app=1")}}}}
	if err := (streamMonitor{c: c}).Process(s); err != nil {
		t.Fatalf("local reply failed: %v", err)
	}
	m := (<-s.sent).GetResponseHeaders().GetResponse().GetHeaderMutation()
	if len(m.GetSetHeaders()) != 0 || !slices.Equal(m.GetRemoveHeaders(), []string{"set-cookie"}) {
		t.Fatalf("local reply cookies not filtered: %v", m)
	}
}

// Verifies: OSG-SVCX-13.08
func TestSetCookieFilter(t *testing.T) {
	fields := []string{
		"__HOST-HS-gw=forged; Secure; HttpOnly; Path=/",
		"hypershell_session=forged",
		"theme=dark; Domain=apps.example.test",
		"app_session=one; Secure; HttpOnly; Path=/",
		"nameonly",
		"=value",
		"bad\x01=x",
		"pref=two; DOMAIN = other.apps.example.test; Secure",
		"_oauth2_proxy=x",
		"cart=\"a\"; Max-Age=60",
	}
	in := &ep.HttpHeaders{Headers: &core.HeaderMap{}}
	for _, f := range fields {
		in.Headers.Headers = append(in.Headers.Headers, &core.HeaderValue{Key: "set-cookie", RawValue: []byte(f)})
	}
	in.Headers.Headers = append(in.Headers.Headers, &core.HeaderValue{Key: "content-type", RawValue: []byte("text/html")})
	mutation := filterSetCookies(in, true).GetResponse().GetHeaderMutation()
	if !slices.Equal(mutation.GetRemoveHeaders(), []string{"set-cookie"}) {
		t.Fatalf("removal %v", mutation.GetRemoveHeaders())
	}
	var kept []string
	for _, h := range mutation.GetSetHeaders() {
		if h.GetHeader().GetKey() != "set-cookie" || !h.GetAppend().GetValue() { //nolint:staticcheck // Envoy ext_proc reads only the wrapped append flag.
			t.Fatalf("unexpected mutation %v", h)
		}
		kept = append(kept, string(h.GetHeader().GetRawValue()))
	}
	if want := []string{"app_session=one; Secure; HttpOnly; Path=/", "cart=\"a\"; Max-Age=60"}; !slices.Equal(kept, want) {
		t.Fatalf("kept %q, want %q", kept, want)
	}
	if filterSetCookies(in, false).GetResponse() != nil {
		t.Fatal("the OAuth2 Proxy response was filtered")
	}
	clean := &ep.HttpHeaders{Headers: rawHeaders("set-cookie", "app_session=one; Path=/")}
	if filterSetCookies(clean, true).GetResponse() != nil {
		t.Fatal("a response without forbidden cookies was rewritten")
	}
}

// Verifies: OSG-SVCX-13.08
func TestStreamMonitorFiltersResponseCookies(t *testing.T) {
	c, r := credController(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	decision := &structpb.Struct{Fields: map[string]*structpb.Value{"host": structpb.NewStringValue(credHost), "decision": structpb.NewStringValue(streamDecision(r, true)), responseFilterKey: structpb.NewStringValue("application")}}
	s := &streamTestServer{ctx: ctx, decision: decision, later: make(chan *ep.ProcessingRequest, 1), sent: make(chan *ep.ProcessingResponse, 2)}
	done := make(chan error, 1)
	go func() { done <- (streamMonitor{c: c}).Process(s) }()
	<-s.sent
	s.later <- &ep.ProcessingRequest{Request: &ep.ProcessingRequest_ResponseHeaders{ResponseHeaders: &ep.HttpHeaders{Headers: rawHeaders("set-cookie", "__Host-hs-gw=forged", "set-cookie", "app=1")}}}
	select {
	case resp := <-s.sent:
		m := resp.GetResponseHeaders().GetResponse().GetHeaderMutation()
		if len(m.GetSetHeaders()) != 1 || string(m.GetSetHeaders()[0].GetHeader().GetRawValue()) != "app=1" {
			t.Fatalf("response cookies not filtered: %v", m)
		}
	case err := <-done:
		t.Fatalf("monitor ended: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no response header answer")
	}
	s.later <- &ep.ProcessingRequest{Request: &ep.ProcessingRequest_ResponseTrailers{ResponseTrailers: &ep.HttpTrailers{Trailers: rawHeaders("set-cookie", "app=1")}}}
	select {
	case resp := <-s.sent:
		m := resp.GetResponseTrailers().GetHeaderMutation()
		if len(m.GetSetHeaders()) != 0 || !slices.Equal(m.GetRemoveHeaders(), []string{"set-cookie"}) {
			t.Fatal("response trailer cookies must be removed")
		}
	case err := <-done:
		t.Fatalf("monitor ended: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no response trailer answer")
	}
	// Envoy ending its side keeps the monitor running until the stream ends.
	close(s.later)
	select {
	case err := <-done:
		t.Fatalf("monitor ended when Envoy closed its side: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("monitor ended with %v, want context canceled", err)
	}
}

// Verifies: OSG-SVCX-14.06, OSG-SVCX-14.07
func TestModeChangesAndDeclarationRevision(t *testing.T) {
	c, r := credController(false)
	sso := streamDecision(r, false)
	monitor := streamMonitor{c: c}
	if monitor.nextCheck(credHost, sso, time.Now()) <= 0 {
		t.Fatal("SSO stream rejected")
	}
	// Switching to application-managed authentication changes only the
	// HyperShell policy and ends streams opened under HyperShell SSO.
	c.public[credHost] = r.Version
	if monitor.nextCheck(credHost, sso, time.Now()) > 0 {
		t.Fatal("SSO stream survived the switch to application-managed authentication")
	}
	if got := c.index[credHost]; got.Version != r.Version || got.Generation != r.Generation {
		t.Fatal("a mode switch changed the installation or declaration")
	}
	// Exposing the service again in OpenShell creates a new declaration
	// revision and therefore a new route version: the grant no longer
	// applies and the service is back on HyperShell SSO.
	next := r
	next.Version = "inst-2"
	c.index[credHost] = next
	if _, _, public := c.lookup(credHost); public {
		t.Fatal("a public grant carried over to a new declaration revision")
	}
	resp := credCheck(t, c, &auth.AttributeContext_HttpRequest{Headers: map[string]string{"authorization": appToken}})
	if resp.GetOkResponse() != nil {
		t.Fatal("a Bearer credential reached the new declaration revision without a new confirmation")
	}
}

// Verifies: OSG-SVCX-13.10, OSG-SVCX-13.11, OSG-SVCX-25.04
func TestRawHeaderGuards(t *testing.T) {
	for _, public := range []bool{true, false} {
		c, _ := credController(public)
		for _, path := range []string{"/", "/oauth2/start"} {
			for _, fields := range [][]string{{"origin", ""}, {"origin", "https://other.invalid"}, {"origin", "https://" + credHost, "origin", "https://" + credHost}} {
				req := &auth.AttributeContext_HttpRequest{Path: path, HeaderMap: rawHeaders(fields...)}
				if credCheck(t, c, req).GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_Forbidden {
					t.Fatal("invalid raw Origin accepted")
				}
			}
		}
		if !public {
			for _, fields := range [][]string{{"upgrade", "websocket"}, {"content-type", "application/grpc"}} {
				req := &auth.AttributeContext_HttpRequest{HeaderMap: rawHeaders(fields...)}
				if credCheck(t, c, req).GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_Unauthorized {
					t.Fatal("non-browser client redirected")
				}
			}
		}
		c.managed = true
		for _, raw := range []*core.HeaderMap{nil, rawHeaders("cookie", "theme=dark")} {
			req := &auth.AttributeContext_HttpRequest{HeaderMap: raw, Headers: map[string]string{"authorization": appToken}}
			if credCheck(t, c, req).GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_Forbidden {
				t.Fatal("managed request accepted ambiguous or stale header encoding")
			}
		}
	}
}
