package appsverifier

import (
	"crypto/sha256"
	"net"
	"time"

	"google.golang.org/grpc"
	transport "google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
)

// SDS updates the client identity for new handshakes. Envoy can keep sending
// RPCs on an existing HTTP/2 connection indefinitely, even after a pin change.
// Track connections by authenticated client leaf so only the retired identity
// is disconnected. A connection age limit would disrupt unrelated WebSockets.
type pinnedTransport struct {
	transport.TransportCredentials
	local *localAuth
}

func (l *localAuth) newServer(c *credentials, opts ...grpc.ServerOption) *grpc.Server {
	opts = append(opts,
		grpc.Creds(pinnedTransport{transport.NewTLS(l.listenerTLS(c)), l}),
		// The application listener pings every four seconds, including while idle.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 2 * time.Second, PermitWithoutStream: true}),
	)
	return grpc.NewServer(opts...)
}

func (t pinnedTransport) Clone() transport.TransportCredentials {
	return pinnedTransport{t.TransportCredentials.Clone(), t.local}
}

type pinnedConn struct {
	net.Conn
	raw   net.Conn
	local *localAuth
}

func (c *pinnedConn) Close() error {
	c.local.mu.Lock()
	delete(c.local.connections, c)
	c.local.mu.Unlock()
	return c.Conn.Close()
}

func (t pinnedTransport) ServerHandshake(raw net.Conn) (net.Conn, transport.AuthInfo, error) {
	conn, info, err := t.TransportCredentials.ServerHandshake(raw)
	if err != nil {
		return nil, nil, err
	}
	state, ok := info.(transport.TLSInfo)
	l := t.local
	l.mu.Lock()
	defer l.mu.Unlock()
	// Close the race between the TLS verification callback and registration.
	if !ok || l.authenticatedLocked(state.State) == nil {
		_ = raw.Close()
		return nil, nil, errDenied
	}
	if l.connections == nil {
		l.connections = make(map[*pinnedConn][32]byte)
	}
	tracked := &pinnedConn{Conn: conn, raw: raw, local: l}
	l.connections[tracked] = sha256.Sum256(state.State.PeerCertificates[0].Raw)
	return tracked, info, nil
}
