package defaultworkspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// WorkspaceMember is one membership of a gateway workspace with its role.
type WorkspaceMember struct {
	Workspace string
	Subject   string
	Role      openshellv1.WorkspaceRole
}

// GatewaySession calls one gateway on this control plane's cluster through
// its OpenShell API as the gateway bootstrap admin
// (default-workspace-membership-bootstrap.spec.md GTW-BOOT-01). A gateway
// restore uses it to move service-account workspace grants and to rebuild
// sandboxes (gateway-backup-restore.spec.md GTW-BKP-12, GTW-BKP-13). The
// access token is held only in memory and never logged.
type GatewaySession struct {
	conn   *grpc.ClientConn
	client openshellv1.OpenShellClient
	token  string
	ns     string
}

// OpenGatewaySession provisions or reuses the gateway's bootstrap admin,
// obtains its access token, and dials the gateway in-cluster with its client
// TLS Secret. The caller must Close the session.
func (m *Manager) OpenGatewaySession(ctx context.Context, spec AdminSpec) (*GatewaySession, error) {
	if !m.Configured() {
		return nil, errors.New("gateway bootstrap admin is not configured on this control plane")
	}
	admin, err := m.ensureAdmin(ctx, spec)
	if err != nil {
		return nil, fmt.Errorf("gateway bootstrap admin: %w", err)
	}
	token, err := m.accessToken(ctx, m.provider.Issuer(), admin)
	if err != nil {
		return nil, fmt.Errorf("authenticate gateway bootstrap admin: %w", err)
	}
	target := GatewayTarget{Endpoint: clusterLocalGatewayEndpoint(spec.GatewayNamespace), Namespace: spec.GatewayNamespace}
	dialTarget, transportCredentials, err := (&GRPCOpenShellClient{kube: m.kube}).grpcTarget(ctx, target)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(dialTarget, grpc.WithTransportCredentials(transportCredentials))
	if err != nil {
		return nil, fmt.Errorf("dial gateway: %w", err)
	}
	return &GatewaySession{conn: conn, client: openshellv1.NewOpenShellClient(conn), token: token, ns: spec.GatewayNamespace}, nil
}

// NewGatewaySessionForTest wraps an OpenShell client for tests.
func NewGatewaySessionForTest(client openshellv1.OpenShellClient) *GatewaySession {
	return &GatewaySession{client: client, token: "test-token", ns: "test"}
}

// Close releases the session's connection.
func (s *GatewaySession) Close() error {
	if s == nil || s.conn == nil {
		return nil
	}
	return s.conn.Close()
}

func (s *GatewaySession) callCtx(ctx context.Context) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+s.token)
}

func workspaceScope(workspace string) *datamodelv1.WorkspaceSelector {
	return &datamodelv1.WorkspaceSelector{Selection: &datamodelv1.WorkspaceSelector_Workspace{Workspace: workspace}}
}

// ListWorkspaceMembers returns every member of every workspace with its role.
func (s *GatewaySession) ListWorkspaceMembers(ctx context.Context) ([]WorkspaceMember, error) {
	callCtx := s.callCtx(ctx)
	var workspaces []string
	for pageToken := ""; ; {
		resp, err := s.client.ListWorkspaces(callCtx, &openshellv1.ListWorkspacesRequest{PageSize: 1000, PageToken: pageToken})
		if err != nil {
			return nil, fmt.Errorf("list workspaces: %w", err)
		}
		for _, ws := range resp.GetWorkspaces() {
			if name := ws.GetMetadata().GetName(); name != "" {
				workspaces = append(workspaces, name)
			}
		}
		if pageToken = resp.GetNextPageToken(); pageToken == "" {
			break
		}
	}
	var members []WorkspaceMember
	for _, ws := range workspaces {
		for pageToken := ""; ; {
			resp, err := s.client.ListWorkspaceMembers(callCtx, &openshellv1.ListWorkspaceMembersRequest{
				WorkspaceScope: workspaceScope(ws), PageSize: 1000, PageToken: pageToken,
			})
			if err != nil {
				return nil, fmt.Errorf("list members of workspace %q: %w", ws, err)
			}
			for _, m := range resp.GetMembers() {
				if m.GetPrincipalSubject() != "" {
					members = append(members, WorkspaceMember{Workspace: ws, Subject: m.GetPrincipalSubject(), Role: m.GetRole()})
				}
			}
			if pageToken = resp.GetNextPageToken(); pageToken == "" {
				break
			}
		}
	}
	return members, nil
}

// AddWorkspaceMember grants subject role in workspace. An existing membership
// is success.
func (s *GatewaySession) AddWorkspaceMember(ctx context.Context, workspace, subject string, role openshellv1.WorkspaceRole) error {
	_, err := s.client.AddWorkspaceMember(s.callCtx(ctx), &openshellv1.AddWorkspaceMemberRequest{
		WorkspaceScope: workspaceScope(workspace), PrincipalSubject: subject, Role: role,
		RequestId: sessionRequestID("add-member", s.ns, workspace, subject, role.String()),
	})
	if err == nil || status.Code(err) == codes.AlreadyExists {
		return nil
	}
	return fmt.Errorf("add member to workspace %q: %w", workspace, err)
}

// RemoveWorkspaceMember removes subject from workspace. An absent membership
// is success.
func (s *GatewaySession) RemoveWorkspaceMember(ctx context.Context, workspace, subject string) error {
	_, err := s.client.RemoveWorkspaceMember(s.callCtx(ctx), &openshellv1.RemoveWorkspaceMemberRequest{
		WorkspaceScope: workspaceScope(workspace), PrincipalSubject: subject, AllowMissing: true,
		RequestId: sessionRequestID("remove-member", s.ns, workspace, subject),
	})
	if err == nil || status.Code(err) == codes.NotFound {
		return nil
	}
	return fmt.Errorf("remove member from workspace %q: %w", workspace, err)
}

// GetSandbox returns the sandbox, or nil when it does not exist.
func (s *GatewaySession) GetSandbox(ctx context.Context, workspace, name string) (*openshellv1.Sandbox, error) {
	resp, err := s.client.GetSandbox(s.callCtx(ctx), &openshellv1.GetSandboxRequest{WorkspaceScope: workspaceScope(workspace), Name: name})
	if status.Code(err) == codes.NotFound {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get sandbox %s/%s: %w", workspace, name, err)
	}
	return resp.GetSandbox(), nil
}

// DeleteSandbox deletes the sandbox, tolerating its absence.
func (s *GatewaySession) DeleteSandbox(ctx context.Context, workspace, name string) error {
	_, err := s.client.DeleteSandbox(s.callCtx(ctx), &openshellv1.DeleteSandboxRequest{
		WorkspaceScope: workspaceScope(workspace), Name: name, AllowMissing: true,
	})
	if err == nil || status.Code(err) == codes.NotFound {
		return nil
	}
	return fmt.Errorf("delete sandbox %s/%s: %w", workspace, name, err)
}

// CreateSandbox creates a sandbox.
func (s *GatewaySession) CreateSandbox(ctx context.Context, request *openshellv1.CreateSandboxRequest) error {
	if _, err := s.client.CreateSandbox(s.callCtx(ctx), request); err != nil {
		return fmt.Errorf("create sandbox %s: %w", request.GetName(), err)
	}
	return nil
}

// sessionRequestID derives a stable, nonzero UUID (version 5 layout) for an
// idempotent OpenShell mutation, so a retried call replays instead of
// duplicating.
func sessionRequestID(parts ...string) string {
	h := sha256.New()
	_, _ = h.Write([]byte("hypershell:gateway-restore"))
	for _, p := range parts {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(p))
	}
	id := h.Sum(nil)[:16]
	id[6] = (id[6] & 0x0f) | 0x50
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}
