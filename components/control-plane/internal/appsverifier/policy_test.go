package appsverifier

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

func envoyLeaf(t *testing.T, n int64) ([]byte, tls.ConnectionState) {
	t.Helper()
	ca := generate(t, nil, "", n)
	leaf := generate(t, &ca, "client", n+1)
	leaf.cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	leaf.cert.RawSubject = nil
	leaf.cert.Subject.CommonName = "hypershell-application-gateway"
	der, err := x509.CreateCertificate(rand.Reader, leaf.cert, ca.cert, &leaf.key.PublicKey, ca.key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), tls.ConnectionState{Version: tls.VersionTLS13, CurveID: tls.X25519MLKEM768, PeerCertificates: []*x509.Certificate{cert}}
}

// Verifies: OSG-SVCX-33.02
func TestInstallationPinRotation(t *testing.T) {
	scopes := map[string]EnvoyScope{"one": {SystemNamespace: "hyp0", Domain: "apps.hyp0.example"}, "two": {SystemNamespace: "hyp0-spoke1", Domain: "apps.hyp0-spoke1.example"}}
	l, err := newLocal(t.Context(), scopes)
	if err != nil {
		t.Fatal(err)
	}
	cert, session := envoyLeaf(t, 51)
	p := Publication{Snapshot: appsedge.Snapshot{Installation: "hyp0", IssuedAt: time.Now()}, ClientCert: cert}
	if l.authenticated(session) != nil || l.publish(scopes["one"], p) != nil || l.authenticated(session) != l.engines["hyp0"] {
		t.Fatal("installation pin not enforced")
	}
	if l.publish(scopes["one"], p) == nil || l.publish(scopes["two"], p) == nil {
		t.Fatal("replay or wrong installation admitted")
	}
	p.Snapshot.Installation = "hyp0-spoke1"
	if l.publish(scopes["two"], p) == nil {
		t.Fatal("duplicate client pin admitted")
	}
	p.Snapshot.Installation = "hyp0"
	replacement, newSession := envoyLeaf(t, 55)
	p.ClientCert = replacement
	p.Snapshot.IssuedAt = time.Now()
	if l.publish(scopes["one"], p) != nil || l.authenticated(session) != nil || l.authenticated(newSession) == nil {
		t.Fatal("stale client after rotation")
	}
	newSession.CurveID = tls.X25519
	if l.authenticated(newSession) != nil {
		t.Fatal("classical exchange admitted")
	}
}

// Verifies: OSG-SVCX-33.02
func TestPublicationBoundToReplica(t *testing.T) {
	replica := Workload{Name: "envoy", UID: "uid", ContainerID: "id"}
	q := Request{Installation: "hyp0", LocalAuthorization: true, Policy: &Publication{}, Replica: replica}
	resolved, published := 0, 0
	op := verify(map[string]EnvoyScope{"controller": {SystemNamespace: "hyp0"}}, replica, func(_ context.Context, r Resolve) (Answer, error) {
		if r.Request.Policy != nil {
			t.Fatal("inventory received policy contents")
		}
		resolved++
		return Answer{}, nil
	}, func(_ EnvoyScope, _ Publication) error { published++; return nil })
	ctx := context.WithValue(t.Context(), rpcPeerKey{}, &x509.Certificate{Raw: []byte("leaf"), NotAfter: time.Now().Add(time.Hour)})
	if e, err := op(ctx, "controller", "10.0.0.1", q); err != nil || !e.Published {
		t.Fatal("expected acknowledgment")
	}
	q.Replica.UID = "replaced"
	if _, err := op(ctx, "controller", "10.0.0.1", q); err == nil || resolved != 1 || published != 1 {
		t.Fatal("wrong replica published")
	}
}
