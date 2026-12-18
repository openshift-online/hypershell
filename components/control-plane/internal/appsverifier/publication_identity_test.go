package appsverifier

import (
	"context"
	"crypto/x509"
	"testing"
	"testing/synctest"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

func publicationPeer(ctx context.Context, raw string, expiry time.Time) context.Context {
	return context.WithValue(ctx, rpcPeerKey{}, &x509.Certificate{Raw: []byte(raw), NotAfter: expiry})
}

// Verifies: OSG-SVCX-33.01, OSG-SVCX-33.02
func TestPublicationIdentityLease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx := publicationPeer(t.Context(), "leaf", start.Add(time.Minute))
		request := Resolve{Request: Request{Controller: Workload{"controller", "pod", ""}, Replica: Workload{"envoy", "replica", "proxy"}, Installation: "hyp0"}, Source: "10.1.0.1"}
		var cache publicationEvidence
		calls := 0
		allow := true
		resolve := func(context.Context, Resolve) (Answer, error) {
			calls++
			time.Sleep(50 * time.Millisecond)
			if !allow {
				return Answer{}, errDenied
			}
			return Answer{}, nil
		}
		check := func(publication bool, expected time.Time) {
			t.Helper()
			until, err := cache.verify(ctx, request, resolve, publication)
			if err != nil || !until.Equal(expected) {
				t.Fatalf("until=%v err=%v want %v", until, err, expected)
			}
		}
		check(false, start.Add(8*time.Second))
		for range 1000 {
			check(true, start.Add(8*time.Second))
		}
		if calls != 1 {
			t.Fatal("published policy polled the inventory")
		}
		check(false, time.Now().Add(8*time.Second))
		if calls != 2 {
			t.Fatal("inspection reused a publication decision")
		}
		time.Sleep(6 * time.Second)
		check(true, time.Now().Add(8*time.Second))
		if calls != 3 {
			t.Fatal("did not refresh short lease")
		}
		allow = false
		if _, err := cache.verify(ctx, request, resolve, false); err == nil {
			t.Fatal("negative live check accepted")
		}
		if _, err := cache.verify(ctx, request, resolve, true); err == nil {
			t.Fatal("reused superseded evidence")
		}
	})
}

// Verifies: OSG-SVCX-33.02
func TestPublicationIdentityBinding(t *testing.T) {
	me := Workload{"envoy", "replica", "proxy"}
	q := Request{Controller: Workload{"controller", "pod", ""}, Replica: me, Installation: "hyp0", LocalAuthorization: true}
	const source = "10.0.0.1"
	start := time.Now()
	expiry := start.Add(time.Minute)
	ctx := publicationPeer(t.Context(), "cert", expiry)
	for _, change := range []func(*context.Context, *string, *Request){
		func(ctx *context.Context, _ *string, _ *Request) { *ctx = publicationPeer(*ctx, "other", expiry) },
		func(_ *context.Context, ip *string, _ *Request) { *ip = "10.0.0.2" },
		func(_ *context.Context, _ *string, r *Request) { r.Controller.UID = "new" },
		func(_ *context.Context, _ *string, r *Request) { r.Controller.Name = "new" },
		func(_ *context.Context, _ *string, r *Request) { r.Replica.ContainerID = "restarted" },
	} {
		calls := 0
		op := verify(map[string]EnvoyScope{"controller": {SystemNamespace: "hyp0"}}, me, func(context.Context, Resolve) (Answer, error) {
			calls++
			if calls > 1 {
				return Answer{}, errDenied
			}
			return Answer{}, nil
		}, func(EnvoyScope, Publication) error { return nil })
		r := q
		r.Policy = &Publication{}
		if _, err := op(ctx, "controller", source, r); err != nil {
			t.Fatal(err)
		}
		ip, peer := source, ctx
		change(&peer, &ip, &r)
		if _, err := op(peer, "controller", ip, r); err == nil || calls != 2 {
			t.Fatal("different identity reused an inventory check")
		}
	}
}

// Verifies: OSG-SVCX-33.01
func TestPublicationCapsDownstreamLease(t *testing.T) {
	me := Workload{"envoy", "replica", "proxy"}
	now := time.Now()
	expiry := now.Add(2 * time.Second)
	ctx := publicationPeer(t.Context(), "cert", expiry)
	q := Request{Controller: Workload{"controller", "pod", ""}, Replica: me, Installation: "hyp0", LocalAuthorization: true, Policy: &Publication{
		Snapshot: appsedge.Snapshot{Routes: []appsedge.Route{{Until: now.Add(time.Second)}, {Until: now.Add(4 * time.Second)}}},
	}}
	var got []appsedge.Route
	op := verify(map[string]EnvoyScope{"controller": {SystemNamespace: "hyp0"}}, me, func(context.Context, Resolve) (Answer, error) { return Answer{}, nil }, func(_ EnvoyScope, p Publication) error { got = p.Snapshot.Routes; return nil })
	if _, err := op(ctx, "controller", "10.0.0.1", q); err != nil || len(got) != 2 || !got[0].Until.Equal(now.Add(time.Second)) || !got[1].Until.Equal(expiry) {
		t.Fatal("downstream deadline exceeded its evidence")
	}
}
