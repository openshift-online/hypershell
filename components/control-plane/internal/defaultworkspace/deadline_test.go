package defaultworkspace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/ctxlock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"k8s.io/client-go/kubernetes/fake"
)

// blockingOpenShellClient is a gateway that does not answer: every call waits
// until its context ends (GTW-ACC-18 Verification).
type blockingOpenShellClient struct{}

func (blockingOpenShellClient) AddMember(ctx context.Context, _ GatewayTarget, _, _, _ string) error {
	<-ctx.Done()
	return status.Error(codes.DeadlineExceeded, ctx.Err().Error())
}

func (blockingOpenShellClient) HasWorkspaceMember(ctx context.Context, _ GatewayTarget, _, _, _ string) (bool, error) {
	<-ctx.Done()
	return false, status.Error(codes.DeadlineExceeded, ctx.Err().Error())
}

func (blockingOpenShellClient) ListWorkspaceVisibility(ctx context.Context, _ GatewayTarget, _ string) (WorkspaceVisibility, error) {
	<-ctx.Done()
	return WorkspaceVisibility{}, status.Error(codes.DeadlineExceeded, ctx.Err().Error())
}

// gatewayLock takes the per-gateway lock the way a create or repair of the
// bootstrap admin holds it while it calls Keycloak. The returned function
// releases it.
func gatewayLock(t *testing.T, manager *Manager, gatewayID string) func() {
	t.Helper()
	lock, _ := manager.locks.LoadOrStore(gatewayID, &ctxlock.Mutex{})
	mutex := lock.(*ctxlock.Mutex)
	if err := mutex.Lock(context.Background()); err != nil {
		t.Fatalf("take the gateway lock: %v", err)
	}
	return mutex.Unlock
}

// Verifies: GTW-ACC-18.01
func TestManagerWorkspaceCallsDoNotWaitForTheGatewayLock(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	provider := &fakeProvider{issuer: tokenServer.URL}
	manager := NewManager(provider, fake.NewSimpleClientset(), &fakeOpenShellClient{})
	request := validMemberRequest(tokenServer.URL)
	if err := manager.AddMember(t.Context(), request); err != nil {
		t.Fatalf("first AddMember() error = %v", err)
	}

	// Another call holds the gateway's lock while it waits for Keycloak.
	release := gatewayLock(t, manager, request.GatewayID)
	defer release()

	// A regression waits on the lock without a context, so the calls run in
	// a goroutine and the test fails at its own bound instead of hanging.
	result := make(chan error, 1)
	go func() {
		if _, err := manager.ListWorkspaceVisibility(t.Context(), VisibilityRequest{
			AdminSpec: request.AdminSpec, Endpoint: request.Endpoint,
		}); err != nil {
			result <- err
			return
		}
		result <- manager.AddMember(t.Context(), request)
	}()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("workspace call error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a workspace call waited for the gateway lock")
	}
	if provider.provisionCalls != 1 {
		t.Fatalf("provision calls = %d, want 1: an existing admin is not written again", provider.provisionCalls)
	}
}

// Verifies: GTW-ACC-18.02
func TestManagerIncomingDeadlineEndsTheGatewayCall(t *testing.T) {
	tokenServer := newTokenServer(t)
	defer tokenServer.Close()
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), blockingOpenShellClient{})
	request := validMemberRequest(tokenServer.URL)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := manager.AddMember(ctx, request)
	if err == nil {
		t.Fatal("AddMember() error = nil, want the deadline error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("AddMember() returned after %s, want it to end at the 200ms deadline", elapsed)
	}
}

// Verifies: GTW-ACC-18.02
func TestManagerIncomingDeadlineEndsTheKeycloakTokenCall(t *testing.T) {
	done := make(chan struct{})
	tokenServer := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		select {
		case <-request.Context().Done():
		case <-done:
		}
	}))
	defer tokenServer.Close()
	defer close(done)
	manager := NewManager(&fakeProvider{issuer: tokenServer.URL}, fake.NewSimpleClientset(), &fakeOpenShellClient{})
	request := validMemberRequest(tokenServer.URL)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	if err := manager.AddMember(ctx, request); err == nil {
		t.Fatal("AddMember() error = nil, want the deadline error")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("AddMember() returned after %s, want it to end at the 200ms deadline", elapsed)
	}
}
