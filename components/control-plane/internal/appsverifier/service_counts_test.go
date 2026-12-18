package appsverifier

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	core "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

// Verifies: OSG-SVCX-19, OSG-SVCX-33.01, OSG-SVCX-13
func TestPublicationCarriesOnlyLocalEventCounts(t *testing.T) {
	p := policyFixture(t)
	ns := p.Snapshot.Installation
	scopes := map[string]EnvoyScope{
		"one": {SystemNamespace: ns, Domain: "apps.hyp0-spoke1.infra.example.invalid"},
		"two": {SystemNamespace: "hyp0", Domain: "apps.hyp0.infra.example.invalid"},
	}
	local, err := newLocal(t.Context(), scopes)
	if err != nil {
		t.Fatal(err)
	}
	r := policyFixtureRoute(p, 1, generate(t, nil, "", 2).pem)
	p.Snapshot.Routes = []appsedge.Route{r}
	replica := Workload{"envoy", "replica", "proxy"}
	ctx := publicationPeer(t.Context(), "verified", time.Now().Add(time.Hour))
	resolutions := 0
	op := verify(scopes, replica, func(context.Context, Resolve) (Answer, error) {
		resolutions++
		return Answer{}, nil
	}, local.publish)
	deliver := func(receipt int64, want ServiceCounts) {
		t.Helper()
		p.Receipt = receipt
		p.Snapshot.IssuedAt = time.Now()
		p.Snapshot.Routes[0].Until = p.Snapshot.IssuedAt.Add(4 * time.Second)
		b, err := json.Marshal(p)
		var q Publication
		if err != nil || decode(b, &q) != nil {
			t.Fatal("policy roundtrip")
		}
		got, err := op(ctx, "one", "10.0.0.1", Request{Installation: ns, Replica: replica, LocalAuthorization: true, Policy: &q})
		if err != nil || !got.Published || got.Events == nil || *got.Events != want {
			t.Fatalf("received counts %+v; want %+v; error %v", got.Events, want, err)
		}
	}
	deliver(1, ServiceCounts{})
	local.events["hyp0"].record(ctx, "auth_failure", 37)
	local.events[ns].record(ctx, "unrecognized", 42)
	check := func(value string) {
		t.Helper()
		headers := &core.HeaderMap{Headers: []*core.HeaderValue{{Key: "authorization", RawValue: []byte(value)}}}
		input := &auth.AttributeContext_HttpRequest{Host: r.Host, Method: "GET", Path: "/", HeaderMap: headers}
		_, err := local.engines[ns].Check(ctx, &auth.CheckRequest{Attributes: &auth.AttributeContext{
			TlsSession: &auth.AttributeContext_TLSSession{Sni: r.Host},
			Request:    &auth.AttributeContext_Request{Http: input},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	check("Bearer malformed")
	check("Bearer malformed, Bearer malformed")
	check("Bearer malformed, Bearer malformed")
	deliver(2, ServiceCounts{AuthFailure: 1, AuthorizationRejected: 2})
	// Lost reply: repeat the prior receipt and collect subsequent failures too.
	check("Bearer malformed, Bearer malformed")
	deliver(2, ServiceCounts{AuthFailure: 1, AuthorizationRejected: 3})
	deliver(3, ServiceCounts{})
	if resolutions != 1 {
		t.Fatalf("unexpected live checks: %d", resolutions)
	}
}

// Verifies: OSG-SVCX-19
func TestConcurrentServiceCounts(t *testing.T) {
	var c serviceCounters
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				c.record(t.Context(), "authorization_rejected", 1)
			}
		})
	}
	var total int64
	for i := range 16 {
		total += c.report(int64(i + 1)).AuthorizationRejected
	}
	wg.Wait()
	total += c.report(17).AuthorizationRejected
	if total != 8000 {
		t.Fatalf("lost events: got %d", total)
	}
}
