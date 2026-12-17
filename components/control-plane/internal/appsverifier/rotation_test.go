package appsverifier

import (
	"crypto/sha256"
	"io"
	"net"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

// Verifies: OSG-SVCX-33.02
func TestRotateOnlyMatchingEnvoyConnections(t *testing.T) {
	scopes := map[string]EnvoyScope{
		"one": {SystemNamespace: "hyp0", Domain: "apps.hyp0.example"},
		"two": {SystemNamespace: "hyp0-spoke1", Domain: "apps.hyp0-spoke1.example"},
	}
	l, err := newLocal(t.Context(), scopes)
	if err != nil {
		t.Fatal(err)
	}
	cert1, state1 := envoyLeaf(t, 71)
	cert2, state2 := envoyLeaf(t, 73)
	next, _ := envoyLeaf(t, 75)
	now := time.Now()
	publish := func(name string, cert []byte) {
		t.Helper()
		now = now.Add(time.Millisecond)
		p := Publication{ClientCert: cert, Snapshot: appsedge.Snapshot{Installation: scopes[name].SystemNamespace, IssuedAt: now}}
		if err := l.publish(scopes[name], p); err != nil {
			t.Fatal(err)
		}
	}
	publish("one", cert1)
	publish("two", cert2)
	l.connections = make(map[*pinnedConn][32]byte)
	track := func(raw []byte) net.Conn {
		a, b := net.Pipe()
		if err := b.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		c := &pinnedConn{Conn: a, raw: a, local: l}
		l.connections[c] = sha256.Sum256(raw)
		t.Cleanup(func() { _ = c.Close(); _ = b.Close() })
		return b
	}
	old := []net.Conn{track(state1.PeerCertificates[0].Raw), track(state1.PeerCertificates[0].Raw)}
	sibling := track(state2.PeerCertificates[0].Raw)
	publish("one", cert1)
	if len(l.connections) != 3 {
		t.Fatal("same-pin renewal interrupted live connections")
	}
	publish("one", next)
	if len(l.connections) != 1 {
		t.Fatal("rotation did not isolate retired connections")
	}
	for _, peer := range old {
		if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
			t.Fatal("retired connection remained open")
		}
	}
	if err := sibling.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal("sibling was disconnected")
	}
}
