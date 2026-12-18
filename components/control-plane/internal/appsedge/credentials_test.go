package appsedge

import (
	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"slices"
	"testing"
)

// Test values are placeholders, never real credentials.
const (
	appToken = "Bearer app-token.placeholder_value~1="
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

func rawHeaders(kv ...string) *core.HeaderMap {
	m := &core.HeaderMap{}
	for i := 0; i < len(kv); i += 2 {
		m.Headers = append(m.Headers, &core.HeaderValue{Key: kv[i], RawValue: []byte(kv[i+1])})
	}
	return m
}

// Verifies: OSG-SVCX-13.10
func TestApplicationPath(t *testing.T) {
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

// Verifies: OSG-SVCX-12
func TestBrokeredSession(t *testing.T) {
	for _, i := range []identity{{}, {Broker: "hub"}, {DirectoryID: "linked"}, {Broker: "kubernetes", DirectoryID: "linked"}} {
		if i.brokered() {
			t.Fatal("accepted a session without broker and directory evidence")
		}
	}
	if !(identity{Broker: "hub", DirectoryID: "linked"}).brokered() {
		t.Fatal("rejected brokered login")
	}
}
