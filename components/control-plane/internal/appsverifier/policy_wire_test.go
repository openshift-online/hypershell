package appsverifier

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
	"reflect"
	"strings"
	"testing"
	"time"
)

func policyFixture(t *testing.T) Publication {
	t.Helper()
	cert, _ := envoyLeaf(t, 21)
	now := time.Now().UTC()
	return Publication{Snapshot: appsedge.Snapshot{Installation: "hyp0-spoke1", IssuedAt: now}, ClientCert: cert}
}

func policyFixtureRoute(p Publication, i int, ca []byte) appsedge.Route {
	target := Target{Gateway: fmt.Sprintf("openshell-%016x", i%16), Workspace: "team-a", Sandbox: fmt.Sprintf("sandbox-%04d", i), Service: "frontend"}
	return appsedge.Route{
		Host: target.Host("apps.hyp0-spoke1.infra.example.invalid"), Gateway: target.Gateway, Workspace: target.Workspace, Sandbox: target.Sandbox, Service: target.Service,
		Version: strings.Repeat("a", 64) + "-123456", Generation: strings.Repeat("b", 26), PodUID: fmt.Sprintf("50000000-1000-1000-1000-%012d", i),
		SandboxID: fmt.Sprintf("20000000-1000-1000-1000-%012d", i), IP: "10.221.102.104", Public: ca == nil, ProxyCA: ca, Until: p.Snapshot.IssuedAt.Add(4 * time.Second),
	}
}

// Verifies: OSG-SVCX-33.01
func TestCompactPublication(t *testing.T) {
	p := policyFixture(t)
	var roots [16][]byte
	for i := range roots {
		roots[i] = generate(t, nil, "", int64(i+1)).pem
	}
	for i := range maxPolicyRows {
		p.Snapshot.Routes = append(p.Snapshot.Routes, policyFixtureRoute(p, i, roots[i%len(roots)]))
	}
	req := envelope[Request]{Nonce: strings.Repeat("x", 26), Time: p.Snapshot.IssuedAt.Unix(), Body: Request{
		LocalAuthorization: true, Installation: p.Snapshot.Installation,
		Controller: Workload{"controller", "controller-uid", strings.Repeat("f", 64)},
		Replica:    Workload{"gateway", "envoy-uid", strings.Repeat("e", 64)}, Policy: &p,
	}}
	data, err := json.Marshal(req)
	if err != nil || len(data) > maxRequest {
		t.Fatalf("4096 routes do not fit: size %d, err %v", len(data), err)
	}
	t.Logf("%d protected routes, %d gateways, %d of %d request bytes", len(p.Snapshot.Routes), len(roots), len(data), maxRequest)
	if bytes.Count(data, []byte(`"ca":`)) != len(roots) {
		t.Fatal("expected one root per gateway")
	}
	var got envelope[Request]
	if decode(data, &got) != nil || !reflect.DeepEqual(req, got) {
		t.Fatal("policy changed during round trip")
	}
	p.Snapshot.Routes = append(p.Snapshot.Routes, p.Snapshot.Routes[0])
	if _, err := json.Marshal(req); err == nil {
		t.Fatal("accepted too many routes")
	}
	p.Snapshot.Routes = p.Snapshot.Routes[:1]
	p.Snapshot.Routes[0].Version = strings.Repeat("x", maxRequest)
	if _, err := json.Marshal(req); err == nil {
		t.Fatal("accepted oversized row")
	}
}

// Verifies: OSG-SVCX-33.01
func TestIdleAndMixedPublication(t *testing.T) {
	p := policyFixture(t)
	ca := append(generate(t, nil, "", 1).pem, generate(t, nil, "", 2).pem...)
	for _, rows := range [][]appsedge.Route{nil, {}, {
		policyFixtureRoute(p, 0, nil), policyFixtureRoute(p, 16, ca), policyFixtureRoute(p, 32, nil), policyFixtureRoute(p, 48, ca),
	}} {
		p.Snapshot.Routes = rows
		data, err := json.Marshal(p)
		var got Publication
		if err != nil || decode(data, &got) != nil || !reflect.DeepEqual(p, got) {
			t.Fatal("idle or mixed policy changed")
		}
	}
}

// Verifies: OSG-SVCX-33.02
func TestPublicationRejectsAmbiguousTrust(t *testing.T) {
	p := policyFixture(t)
	ca := generate(t, nil, "", 1).pem
	p.Snapshot.Routes = []appsedge.Route{policyFixtureRoute(p, 0, ca), policyFixtureRoute(p, 16, ca)}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var wire wirePolicy
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	malformed := [][]byte{
		bytes.Replace(data, []byte(`"Routes":`), []byte(`"unknown":true,"Routes":`), 1),
		bytes.Replace(data, []byte(`"h":`), []byte(`"unknown":true,"h":`), 1),
		bytes.Replace(data, []byte(`"Routes":[`), []byte(`"Routes":[`+strings.Repeat("{},", maxPolicyRows)), 1),
		append(data, bytes.Repeat([]byte(" "), maxRequest)...),
	}
	for _, mutate := range []func(*wirePolicy){
		func(w *wirePolicy) { w.ClientCert = append(w.ClientCert, []byte("non-certificate")...) },
		func(w *wirePolicy) { w.Routes[0].ProxyCA = append(w.Routes[0].ProxyCA, []byte("non-certificate")...) },
		func(w *wirePolicy) { w.Routes[0].Public = true },
		func(w *wirePolicy) { w.Routes[0].ProxyCA = nil },
		func(w *wirePolicy) { w.Routes[1].Gateway = "openshell-1111111111111111" },
		func(w *wirePolicy) { w.Routes[1].ProxyCA = ca },
	} {
		bad := wire
		bad.Routes = append(policyRows{}, wire.Routes...)
		mutate(&bad)
		b, err := json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		malformed = append(malformed, b)
	}
	for i, b := range malformed {
		got := p
		if got.UnmarshalJSON(b) == nil || !reflect.DeepEqual(got, p) {
			t.Fatalf("bad policy %d accepted or partially applied", i)
		}
	}
	p.Snapshot.Routes[1].ProxyCA = generate(t, nil, "", 2).pem
	if _, err := json.Marshal(p); err == nil {
		t.Fatal("conflicting gateway roots were silently merged")
	}
	p.Snapshot.Routes[1].ProxyCA = ca
	p.ClientCert = append(p.ClientCert, []byte("non-certificate")...)
	if _, err := json.Marshal(p); err == nil {
		t.Fatal("non-certificate data sent")
	}
}
