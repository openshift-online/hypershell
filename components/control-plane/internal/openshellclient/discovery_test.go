package openshellclient

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

// fakeDiscovery implements openshellv1.ServiceDiscoveryServer. It records the
// selector and metadata each RPC arrived with, then replays the configured
// snapshot or watch frames.
type fakeDiscovery struct {
	openshellv1.UnimplementedServiceDiscoveryServer

	mu sync.Mutex

	snapshot *openshellv1.ServiceRouteSnapshot
	snapErr  error

	watchFrames []*openshellv1.ServiceRouteSnapshot
	watchErr    error

	calls   int
	scopes  []*datamodelv1.WorkspaceSelector
	bearers []string
	// peers records the verified TLS peer chain of each call that arrived over
	// mTLS, so a test can prove which client certificate the gateway saw.
	peers [][]*x509.Certificate
}

func (f *fakeDiscovery) record(ctx context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	md, _ := metadata.FromIncomingContext(ctx)
	bearer := ""
	if v := md.Get("authorization"); len(v) > 0 {
		bearer = v[0]
	}
	f.bearers = append(f.bearers, bearer)
	if p, ok := peer.FromContext(ctx); ok {
		if info, ok := p.AuthInfo.(credentials.TLSInfo); ok {
			f.peers = append(f.peers, info.State.PeerCertificates)
		}
	}
}

func (f *fakeDiscovery) recordedPeerChains() [][]*x509.Certificate {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]*x509.Certificate(nil), f.peers...)
}

func (f *fakeDiscovery) recordScope(sel *datamodelv1.WorkspaceSelector) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scopes = append(f.scopes, sel)
}

func (f *fakeDiscovery) GetServiceRouteSnapshot(ctx context.Context, req *openshellv1.GetServiceRouteSnapshotRequest) (*openshellv1.GetServiceRouteSnapshotResponse, error) {
	f.record(ctx)
	f.recordScope(req.GetWorkspaceScope())
	if f.snapErr != nil {
		return nil, f.snapErr
	}
	return &openshellv1.GetServiceRouteSnapshotResponse{Snapshot: f.snapshot}, nil
}

func (f *fakeDiscovery) WatchServiceRoutes(req *openshellv1.WatchServiceRoutesRequest, stream grpc.ServerStreamingServer[openshellv1.WatchServiceRoutesResponse]) error {
	f.record(stream.Context())
	f.recordScope(req.GetWorkspaceScope())
	for _, frame := range f.watchFrames {
		if err := stream.Send(&openshellv1.WatchServiceRoutesResponse{Snapshot: frame}); err != nil {
			return err
		}
	}
	return f.watchErr
}

func (f *fakeDiscovery) recordedCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeDiscovery) recordedScopes() []*datamodelv1.WorkspaceSelector {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*datamodelv1.WorkspaceSelector(nil), f.scopes...)
}

func (f *fakeDiscovery) recordedBearers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.bearers...)
}

// newDiscoverySession serves fake on a bufconn listener and returns a session
// whose discovery client talks to it. tok is the bearer token the session
// carries ("" for a transport-authenticated session).
func newDiscoverySession(t *testing.T, fake *fakeDiscovery, tok string) *Session {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	srv := grpc.NewServer()
	openshellv1.RegisterServiceDiscoveryServer(srv, fake)
	go func() {
		_ = srv.Serve(lis)
	}()
	t.Cleanup(srv.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///bufconn",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return NewSessionWithConn(conn, tok)
}

func sampleSnapshot(revision string, hostnames ...string) *openshellv1.ServiceRouteSnapshot {
	routes := make([]*openshellv1.DiscoveredServiceRoute, 0, len(hostnames))
	for i, hostname := range hostnames {
		routes = append(routes, &openshellv1.DiscoveredServiceRoute{
			Workspace:           "default",
			Sandbox:             "sbx",
			Name:                "web",
			Hostname:            hostname,
			Endpoint:            &openshellv1.ServiceRouteEndpoint{Host: fmt.Sprintf("10.0.0.%d", i+1), Port: 9443},
			InstallationVersion: "iv-1",
			DeclarationRevision: 7,
			ExpiresAt:           timestamppb.New(time.Unix(1700000000, 0)),
		})
	}
	return &openshellv1.ServiceRouteSnapshot{Routes: routes, Revision: revision}
}

// Verifies: OSG-DISC-02.01, OSG-DISC-02.03, OSG-DISC-03.01
func TestGetServiceRouteSnapshotReturnsReplacementView(t *testing.T) {
	fake := &fakeDiscovery{snapshot: sampleSnapshot("rev-1", "abc.apps.example.com")}
	session := newDiscoverySession(t, fake, "admin-token")

	snapshot, err := session.GetServiceRouteSnapshot(context.Background(), WorkspaceScope("default"))
	if err != nil {
		t.Fatalf("GetServiceRouteSnapshot: %v", err)
	}
	if snapshot.GetRevision() != "rev-1" {
		t.Fatalf("revision = %q, want rev-1", snapshot.GetRevision())
	}
	if len(snapshot.GetRoutes()) != 1 {
		t.Fatalf("routes = %d, want 1", len(snapshot.GetRoutes()))
	}
	route := snapshot.GetRoutes()[0]
	if route.GetHostname() != "abc.apps.example.com" {
		t.Fatalf("hostname = %q, want abc.apps.example.com", route.GetHostname())
	}
	if route.GetEndpoint().GetPort() != 9443 {
		t.Fatalf("endpoint port = %d, want 9443", route.GetEndpoint().GetPort())
	}

	scopes := fake.recordedScopes()
	if len(scopes) != 1 || scopes[0].GetWorkspace() != "default" {
		t.Fatalf("selector = %v, want workspace \"default\"", scopes)
	}
	if bearers := fake.recordedBearers(); len(bearers) != 1 || bearers[0] != "Bearer admin-token" {
		t.Fatalf("bearer metadata = %v, want the session token", bearers)
	}
}

// Verifies: OSG-DISC-03.02
func TestGetServiceRouteSnapshotAllWorkspaces(t *testing.T) {
	fake := &fakeDiscovery{snapshot: sampleSnapshot("rev-all")}
	session := newDiscoverySession(t, fake, "admin-token")

	if _, err := session.GetServiceRouteSnapshot(context.Background(), AllWorkspacesScope()); err != nil {
		t.Fatalf("GetServiceRouteSnapshot: %v", err)
	}
	scopes := fake.recordedScopes()
	if len(scopes) != 1 || scopes[0].GetAllWorkspaces() == nil {
		t.Fatalf("selector = %v, want the explicit all_workspaces selector", scopes)
	}
	if scopes[0].GetWorkspace() != "" {
		t.Fatalf("all_workspaces selector also set workspace %q", scopes[0].GetWorkspace())
	}
}

// Verifies: OSG-DISC-02.02, OSG-DISC-02.03, OSG-DISC-04.01
func TestWatchServiceRoutesDeliversReplacementsUntilCleanEnd(t *testing.T) {
	fake := &fakeDiscovery{watchFrames: []*openshellv1.ServiceRouteSnapshot{
		sampleSnapshot("rev-1", "one.apps.example.com"),
		sampleSnapshot("rev-2", "one.apps.example.com", "two.apps.example.com"),
		sampleSnapshot("rev-3"),
	}}
	session := newDiscoverySession(t, fake, "admin-token")

	stream, err := session.WatchServiceRoutes(context.Background(), WorkspaceScope("default"))
	if err != nil {
		t.Fatalf("WatchServiceRoutes: %v", err)
	}
	var revisions []string
	for {
		frame, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		revisions = append(revisions, frame.GetSnapshot().GetRevision())
	}
	if len(revisions) != 3 || revisions[0] != "rev-1" || revisions[1] != "rev-2" || revisions[2] != "rev-3" {
		t.Fatalf("revisions = %v, want rev-1, rev-2, rev-3 in order", revisions)
	}
	if bearers := fake.recordedBearers(); len(bearers) != 1 || bearers[0] != "Bearer admin-token" {
		t.Fatalf("bearer metadata = %v, want the session token", bearers)
	}
	if scopes := fake.recordedScopes(); len(scopes) != 1 || scopes[0].GetWorkspace() != "default" {
		t.Fatalf("selector = %v, want workspace \"default\"", scopes)
	}
}

// Verifies: OSG-DISC-04.01
func TestWatchServiceRoutesEmptyWatchEndsWithEOF(t *testing.T) {
	fake := &fakeDiscovery{}
	session := newDiscoverySession(t, fake, "admin-token")

	stream, err := session.WatchServiceRoutes(context.Background(), AllWorkspacesScope())
	if err != nil {
		t.Fatalf("WatchServiceRoutes: %v", err)
	}
	if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
		t.Fatalf("Recv error = %v, want io.EOF (the gateway ends the bounded watch)", err)
	}
}

// Verifies: OSG-DISC-04.02
func TestWatchServiceRoutesErrorIsNotEndOfStream(t *testing.T) {
	fake := &fakeDiscovery{
		watchFrames: []*openshellv1.ServiceRouteSnapshot{sampleSnapshot("rev-1")},
		watchErr:    status.Error(codes.Unavailable, "workspace set changed during discovery; retry"),
	}
	session := newDiscoverySession(t, fake, "admin-token")

	stream, err := session.WatchServiceRoutes(context.Background(), AllWorkspacesScope())
	if err != nil {
		t.Fatalf("WatchServiceRoutes: %v", err)
	}
	if _, err := stream.Recv(); err != nil {
		t.Fatalf("first Recv: %v", err)
	}
	_, err = stream.Recv()
	if err == nil {
		t.Fatal("second Recv error = nil, want the discovery failure")
	}
	if errors.Is(err, io.EOF) {
		t.Fatal("a discovery failure must not look like a clean end of stream")
	}
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("status code = %v, want Unavailable", status.Code(err))
	}
}

// Verifies: OSG-DISC-04.02
func TestGetServiceRouteSnapshotErrorIsNotAnEmptyReplacement(t *testing.T) {
	fake := &fakeDiscovery{snapErr: status.Error(codes.Unavailable, "workspace set changed during discovery; retry")}
	session := newDiscoverySession(t, fake, "admin-token")

	snapshot, err := session.GetServiceRouteSnapshot(context.Background(), AllWorkspacesScope())
	if err == nil {
		t.Fatal("GetServiceRouteSnapshot error = nil, want the discovery failure")
	}
	if snapshot != nil {
		t.Fatalf("snapshot = %v, want nil so a failure is never an empty replacement", snapshot)
	}
}

// Verifies: OSG-DISC-03.03
func TestDiscoveryRejectsOmittedScope(t *testing.T) {
	fake := &fakeDiscovery{}
	session := newDiscoverySession(t, fake, "admin-token")

	if _, err := session.GetServiceRouteSnapshot(context.Background(), ServiceRouteScope{}); err == nil {
		t.Fatal("GetServiceRouteSnapshot with an omitted scope error = nil, want a caller error")
	}
	if _, err := session.WatchServiceRoutes(context.Background(), ServiceRouteScope{}); err == nil {
		t.Fatal("WatchServiceRoutes with an omitted scope error = nil, want a caller error")
	}
	if _, err := session.GetServiceRouteSnapshot(context.Background(), WorkspaceScope("   ")); err == nil {
		t.Fatal("GetServiceRouteSnapshot with a blank workspace error = nil, want a caller error")
	}
	if calls := fake.recordedCalls(); calls != 0 {
		t.Fatalf("server calls = %d, want 0: an omitted scope must not reach the gateway", calls)
	}
}
