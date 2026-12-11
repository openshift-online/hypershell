package openshellclient

import (
	"context"
	"fmt"
	"strings"

	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
)

// ServiceDiscovery is OpenShell's application-ingress API
// (openshell.v1.ServiceDiscovery). A snapshot or watch reports the service
// routes supervisors have installed: hostname, owning supervisor endpoint,
// installation version, declaration revision and serving expiry. The routes are
// installation evidence, not application health or ingress readiness
// (specs/platform/openshell-service-discovery-client.spec.md, OSG-DISC-02).
//
// The watch is bounded: the gateway sends full replacement views and then ends
// the stream after a short lifetime, so a clean end of stream means "relist",
// not failure, and an error is never an empty replacement. Callers keep the last
// known state and expire it themselves (OSG-DISC-04). Reconnect and relist are
// the caller's responsibility: this client returns the stream the gateway
// closes rather than re-opening one behind the caller's back.

// ServiceRouteScope selects the workspaces one discovery call reads: exactly one
// explicit workspace, or all active workspaces when the caller's grant allows it
// (OSG-DISC-03).
type ServiceRouteScope struct {
	workspace string
	all       bool
}

// WorkspaceScope selects one explicitly named workspace.
func WorkspaceScope(workspace string) ServiceRouteScope {
	return ServiceRouteScope{workspace: workspace}
}

// AllWorkspacesScope selects every active workspace the caller's discovery
// grant covers. Discovery authorizes a client certificate whose grant lists
// all_workspaces, so the sync loop watches once per gateway rather than once
// per workspace (OSG-DISC-03).
func AllWorkspacesScope() ServiceRouteScope {
	return ServiceRouteScope{all: true}
}

// String describes the scope for error messages.
func (s ServiceRouteScope) String() string {
	if s.all {
		return "all workspaces"
	}
	return fmt.Sprintf("workspace %q", s.workspace)
}

// selector builds the wire selector. Discovery rejects an omitted selector, and
// the zero ServiceRouteScope is an omitted selector, so it is a caller error
// rather than something the gateway reports later (OSG-DISC-03).
func (s ServiceRouteScope) selector() (*datamodelv1.WorkspaceSelector, error) {
	if s.all {
		return allWorkspacesSelector(), nil
	}
	if strings.TrimSpace(s.workspace) == "" {
		return nil, fmt.Errorf("discovery requires exactly one workspace or all workspaces")
	}
	return workspaceSelector(s.workspace), nil
}

// workspaceSelector builds the single-workspace selector.
func workspaceSelector(workspace string) *datamodelv1.WorkspaceSelector {
	return &datamodelv1.WorkspaceSelector{
		Selection: &datamodelv1.WorkspaceSelector_Workspace{Workspace: workspace},
	}
}

// allWorkspacesSelector builds the explicit all-workspaces selector.
func allWorkspacesSelector() *datamodelv1.WorkspaceSelector {
	return &datamodelv1.WorkspaceSelector{
		Selection: &datamodelv1.WorkspaceSelector_AllWorkspaces{AllWorkspaces: &datamodelv1.AllWorkspaces{}},
	}
}

// GetServiceRouteSnapshot reads one authoritative route snapshot for the scope.
func (s *Session) GetServiceRouteSnapshot(ctx context.Context, scope ServiceRouteScope) (*openshellv1.ServiceRouteSnapshot, error) {
	sel, err := scope.selector()
	if err != nil {
		return nil, fmt.Errorf("get service route snapshot: %w", err)
	}
	if s.disc == nil {
		return nil, fmt.Errorf("get service route snapshot: session has no discovery client")
	}
	resp, err := s.disc.GetServiceRouteSnapshot(s.authCtx(ctx), &openshellv1.GetServiceRouteSnapshotRequest{
		WorkspaceScope: sel,
	})
	if err != nil {
		return nil, fmt.Errorf("get service route snapshot for %s: %w", scope, err)
	}
	return resp.GetSnapshot(), nil
}

// WatchServiceRoutes opens the bounded route watch for the scope and returns the
// stream. The first message is an initial full replacement view and later
// messages are replacements, including lease-only renewals. The gateway ends the
// stream by design, so io.EOF from Recv is the normal end of a watch lifetime
// while any other error is a discovery failure that must not be treated as an
// empty replacement. The caller owns Close (OSG-DISC-04).
func (s *Session) WatchServiceRoutes(ctx context.Context, scope ServiceRouteScope) (openshellv1.ServiceDiscovery_WatchServiceRoutesClient, error) {
	sel, err := scope.selector()
	if err != nil {
		return nil, fmt.Errorf("watch service routes: %w", err)
	}
	if s.disc == nil {
		return nil, fmt.Errorf("watch service routes: session has no discovery client")
	}
	stream, err := s.disc.WatchServiceRoutes(s.authCtx(ctx), &openshellv1.WatchServiceRoutesRequest{
		WorkspaceScope: sel,
	})
	if err != nil {
		return nil, fmt.Errorf("watch service routes for %s: %w", scope, err)
	}
	return stream, nil
}
