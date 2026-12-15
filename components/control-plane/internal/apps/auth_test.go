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
	ok := check().GetOkResponse()
	if ok == nil || len(ok.Headers) > 0 {
		t.Fatal("public requests must never receive identity")
	}
	for _, k := range []string{"authorization", "cookie", "x-hypershell-user-id", "x-hypershell-name", "x-hypershell-email"} {
		if !slices.Contains(ok.HeadersToRemove, k) {
			t.Errorf("missing removal of %s", k)
		}
	}
	attrs.ContextExtensions["installation"] = "stale"
	denied(tp.StatusCode_NotFound)
	attrs.ContextExtensions["installation"] = r.Version
	r.Until = time.Now().Add(-time.Second)
	c.index[host] = r
	denied(tp.StatusCode_NotFound)
}
