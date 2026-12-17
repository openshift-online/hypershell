package appsverifier

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	auth "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	ep "github.com/envoyproxy/go-control-plane/envoy/service/ext_proc/v3"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	transport "google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/openshift-online/hypershell/components/control-plane/internal/appsedge"
)

// Publication carries public certificates only. Installation and replica
// identity are independently checked by verify before dispatch.
type Publication struct {
	Snapshot   appsedge.Snapshot
	ClientCert []byte
	// Receipt identifies the last response consumed by this controller.
	// Zero leaves reporting off. The response itself is local to the RPC.
	Receipt int64 `json:",omitempty"`
	events  *ServiceCounts
}
type publisher func(EnvoyScope, Publication) error

func (c *Client) Publish(ctx context.Context, ip string, replica Workload, p Publication) (ServiceCounts, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.IsGlobalUnicast() || addr.Zone() != "" || replica.UID == "" || replica.ContainerID == "" || c.pod.UID == "" || p.Snapshot.Installation != c.installation {
		return ServiceCounts{}, errDenied
	}
	q := Request{LocalAuthorization: true, Installation: c.installation, Controller: c.pod, Replica: replica, Policy: &p}
	e, err := exchange[Request, Evidence](ctx, c.source, net.JoinHostPort(ip, "9444"), verifierDNS, q)
	if err != nil {
		return ServiceCounts{}, err
	}
	if !e.Published || e.Envoy != nil || e.Chain != nil || e.Failure != "" {
		return ServiceCounts{}, errDenied
	}
	if e.Events != nil && e.Events.AuthFailure >= 0 && e.Events.AuthorizationRejected >= 0 {
		return *e.Events, nil
	}
	return ServiceCounts{}, nil
}

// Isolate policy and the Envoy SDS client leaf per installation, including
// on clusters which share one physical application Gateway.
type localAuth struct {
	auth.UnimplementedAuthorizationServer
	ep.UnimplementedExternalProcessorServer
	mu      sync.RWMutex
	events  map[string]*serviceCounters
	engines map[string]*appsedge.Engine
	pins    map[[32]byte]string
}

const Hyp0Issuer = "https://keycloak.hyp0.infra.hypershell.app/realms/hypershell"

func newLocal(ctx context.Context, scopes map[string]EnvoyScope) (*localAuth, error) {
	l := &localAuth{events: map[string]*serviceCounters{}, engines: map[string]*appsedge.Engine{}, pins: map[[32]byte]string{}}
	for _, s := range scopes {
		counts := &serviceCounters{}
		l.events[s.SystemNamespace] = counts
		e, err := appsedge.New(ctx, appsedge.Config{ServiceEvent: counts.record, Installation: s.SystemNamespace, Domain: s.Domain, Issuer: Hyp0Issuer})
		if err != nil {
			return nil, fmt.Errorf("local authorization: %w", err)
		}
		l.engines[s.SystemNamespace] = e
	}
	return l, nil
}
func (l *localAuth) publish(s EnvoyScope, p Publication) error {
	block, _ := pem.Decode(p.ClientCert)
	if block == nil || block.Type != "CERTIFICATE" || len(p.Snapshot.Routes) > 4096 {
		return errDenied
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	now := time.Now()
	if err != nil || cert.IsCA || cert.Subject.CommonName != "hypershell-application-gateway" || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) || len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth {
		return errDenied
	}
	for i, r := range p.Snapshot.Routes {
		if cert.NotAfter.Before(r.Until) {
			p.Snapshot.Routes[i].Until = cert.NotAfter
		}
	}
	pin := sha256.Sum256(cert.Raw)
	ns := s.SystemNamespace
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.engines[ns]
	if e == nil || (l.pins[pin] != "" && l.pins[pin] != ns) || e.ApplyForPeer(p.Snapshot, pin) != nil {
		return errDenied
	}
	for old, owner := range l.pins {
		if owner == ns {
			delete(l.pins, old)
		}
	}
	l.pins[pin] = ns
	if p.events != nil {
		*p.events = l.events[ns].report(p.Receipt)
	}
	return nil
}
func (l *localAuth) authenticated(state tls.ConnectionState) *appsedge.Engine {
	if requireHybrid(state) != nil || len(state.PeerCertificates) == 0 {
		return nil
	}
	cert := state.PeerCertificates[0]
	now := time.Now()
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return nil
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	e := l.engines[l.pins[sha256.Sum256(cert.Raw)]]
	if e == nil || !e.Valid(now) {
		return nil
	}
	return e
}
func (l *localAuth) engine(ctx context.Context) *appsedge.Engine {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return nil
	}
	info, ok := p.AuthInfo.(transport.TLSInfo)
	if !ok {
		return nil
	}
	return l.authenticated(info.State)
}
func (l *localAuth) Check(ctx context.Context, q *auth.CheckRequest) (*auth.CheckResponse, error) {
	e := l.engine(ctx)
	if e == nil {
		return nil, status.Error(codes.PermissionDenied, "untrusted Envoy")
	}
	r, err := e.Check(ctx, q)
	if l.engine(ctx) != e {
		return nil, status.Error(codes.PermissionDenied, "expired Envoy identity")
	}
	return r, err
}
func (l *localAuth) Process(s ep.ExternalProcessor_ProcessServer) error {
	e := l.engine(s.Context())
	if e == nil {
		return status.Error(codes.PermissionDenied, "untrusted Envoy")
	}
	return e.Process(s)
}
func (l *localAuth) listenerTLS(c *credentials) *tls.Config {
	tc := hybridConfig()
	tc.GetConfigForClient = func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		if h.ServerName != verifierDNS {
			return nil, errDenied
		}
		m, err := c.load(time.Now())
		if err != nil {
			return nil, err
		}
		t := hybridConfig()
		t.NextProtos = []string{"h2"}
		t.Certificates = []tls.Certificate{m.pair}
		// TLS proves possession. VerifyConnection requires the exact current
		// client leaf from the authenticated installation's publication.
		t.ClientAuth = tls.RequireAnyClientCert
		t.VerifyConnection = func(st tls.ConnectionState) error {
			if l.authenticated(st) == nil {
				return errDenied
			}
			return nil
		}
		return t, nil
	}
	return tc
}
func runReplica(ctx context.Context, c *credentials, scopes map[string]EnvoyScope, me Workload, resolve resolver) error {
	g, ctx := errgroup.WithContext(ctx)
	l, err := newLocal(ctx, scopes)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", LocalAuthorizationPort))
	if err != nil {
		return fmt.Errorf("listen for Envoy: %w", err)
	}
	server := grpc.NewServer(grpc.Creds(transport.NewTLS(l.listenerTLS(c))), grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 2 * time.Second, PermitWithoutStream: true}))
	auth.RegisterAuthorizationServer(server, l)
	ep.RegisterExternalProcessorServer(server, l)
	stop := context.AfterFunc(ctx, server.Stop)
	defer stop()
	g.Go(func() error {
		if err := server.Serve(ln); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("local authorization: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		return serve(ctx, ":9444", c.server(scopes), serveRPC(verify(scopes, me, resolve, l.publish)))
	})
	return g.Wait()
}
