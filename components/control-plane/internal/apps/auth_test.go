package apps

import (
	"slices"
	"testing"
	"time"

	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	tp "github.com/envoyproxy/go-control-plane/envoy/type/v3"
)

func TestAccessPolicy(t *testing.T) {
	const host = "sample.apps.example.test"
	r := route{Host: host, Version: "installed", Until: time.Now().Add(time.Minute)}
	c := &controller{index: map[string]route{host: r}, public: map[string]string{}}
	req := &auth.AttributeContext_HttpRequest{Host: host, Method: "POST", Headers: map[string]string{"authorization": "Invalid", "content-type": "application/grpc"}}
	attrs := &auth.AttributeContext{Request: &auth.AttributeContext_Request{Http: req}, ContextExtensions: map[string]string{"installation": r.Version}}
	check := func() *auth.CheckResponse {
		t.Helper()
		response, err := c.Check(t.Context(), &auth.CheckRequest{Attributes: attrs})
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	denied := func(want tp.StatusCode) {
		t.Helper()
		if got := check().GetDeniedResponse().GetStatus().GetCode(); got != want {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	denied(tp.StatusCode_Unauthorized)
	c.public[host] = "previous"
	denied(tp.StatusCode_Unauthorized)
	c.public[host] = r.Version
	// Application-managed authentication rejects a scheme other than Bearer
	// before forwarding (OSG-SVCX-13.13).
	denied(tp.StatusCode_BadRequest)
	req.Headers["authorization"] = "Bearer application-token"
	ok := check().GetOkResponse()
	if ok == nil || len(ok.Headers) > 0 {
		t.Fatal("public requests must never receive identity")
	}
	for _, k := range []string{"cookie", "x-hypershell-user-id", "x-hypershell-name", "x-hypershell-email"} {
		if !slices.Contains(ok.HeadersToRemove, k) {
			t.Errorf("missing removal of %s", k)
		}
	}
	if slices.Contains(ok.HeadersToRemove, "authorization") {
		t.Error("the application Bearer credential was removed")
	}
	attrs.ContextExtensions["installation"] = "stale"
	denied(tp.StatusCode_NotFound)
	attrs.ContextExtensions["installation"] = r.Version
	r.Until = time.Now().Add(-time.Second)
	c.index[host] = r
	denied(tp.StatusCode_NotFound)
}

// Verifies: OSG-SVCX-25.06
func TestGatewayAuthorizationMetadata(t *testing.T) {
	const host = "web.apps.example.test"
	r := route{Host: host, Version: "live", Until: time.Now().Add(time.Minute)}
	c := &controller{appGateway: true, index: map[string]route{host: r}, public: map[string]string{host: r.Version}, served: map[string]bool{host: true}}
	req := &auth.AttributeContext_HttpRequest{Host: host, Method: "GET", Headers: map[string]string{"authorized": "yes"}}
	attrs := &auth.AttributeContext{Request: &auth.AttributeContext_Request{Http: req}, TlsSession: &auth.AttributeContext_TLSSession{Sni: host}}
	for _, path := range []string{"/", "/oauth2/start"} {
		req.Path = path
		for _, served := range []bool{true, false} {
			c.served[host] = served
			resp, err := c.Check(t.Context(), &auth.CheckRequest{Attributes: attrs})
			marked := resp.GetDynamicMetadata().GetFields()["authorized"].GetStringValue() == "yes"
			if err != nil || marked != served || (resp.GetOkResponse() != nil) != served {
				t.Fatalf("path %s served %t metadata %t error %v", path, served, marked, err)
			}
		}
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

// Verifies: OSG-SVCX-08.03
func TestMisdirectedApplicationRequest(t *testing.T) {
	const host = "second.apps.example.test"
	r := route{Host: host, Version: "live", Until: time.Now().Add(time.Minute)}
	c := &controller{appGateway: true, index: map[string]route{host: r}, public: map[string]string{host: r.Version}, served: map[string]bool{host: true}}
	for _, authority := range []string{host, "unknown.apps.example.test"} {
		for _, path := range []string{"/", "/oauth2/start", "/oauth2/callback"} {
			req := &auth.AttributeContext_HttpRequest{Host: authority, Method: "GET", Path: path, Protocol: "HTTP/2"}
			attrs := &auth.AttributeContext{Request: &auth.AttributeContext_Request{Http: req}, TlsSession: &auth.AttributeContext_TLSSession{Sni: "first.apps.example.test"}}
			resp, err := c.Check(t.Context(), &auth.CheckRequest{Attributes: attrs})
			if err != nil || resp.GetDeniedResponse().GetStatus().GetCode() != tp.StatusCode_MisdirectedRequest || !resp.GetDynamicMetadata().GetFields()["denied"].GetBoolValue() || len(resp.GetDynamicMetadata().GetFields()) != 1 || resp.GetOkResponse() != nil {
				t.Fatalf("mismatched authority %s on %s was not rejected with 421", authority, path)
			}
		}
	}
}
