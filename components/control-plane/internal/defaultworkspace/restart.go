package defaultworkspace

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"strings"

	"github.com/openshift-online/hypershell/components/control-plane/internal/hybridtls"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/google/uuid"
	dm "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	os "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
)

// RestartForListener uses the gateway's existing default-workspace identity.
// It cannot target a caller-supplied endpoint or a different workspace.
func (m *Manager) RestartForListener(ctx context.Context, ns, name, id, operation, phase string, mayStop bool) (string, error) {
	if !m.Configured() {
		return "", errors.New("workspace manager unavailable")
	}
	admin, err := m.readAdmin(ctx, ns)
	if err != nil || admin == nil {
		return "", errors.New("gateway identity unavailable")
	}
	token, _, err := m.accessToken(ctx, m.provider.Issuer(), admin)
	if err != nil {
		return "", errors.New("gateway login failed")
	}
	cert, roots, _, err := NewGRPCOpenShellClient(m.kube).clientTLS(ctx, ns)
	if err != nil {
		return "", err
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: []tls.Certificate{cert}, VerifyConnection: hybridtls.Verify}
	conn, err := grpc.NewClient("passthrough:///"+strings.TrimPrefix(clusterLocalGatewayEndpoint(ns), "https://"), grpc.WithTransportCredentials(credentials.NewTLS(tc)))
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	return reconcileRestart(metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token), os.NewOpenShellClient(conn), name, id, operation, phase, mayStop)
}

// Deterministic UUIDs distinguish the two durable OpenShell mutations.
func mutationID(operation, verb string) string {
	sum := sha256.Sum256([]byte(operation + "/" + verb))
	var id uuid.UUID
	copy(id[:], sum[:16])
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return id.String()
}

func reconcileRestart(ctx context.Context, client os.OpenShellClient, name, id, operation, phase string, mayStop bool) (string, error) {
	scope := &dm.WorkspaceSelector{Selection: &dm.WorkspaceSelector_Workspace{Workspace: "default"}}
	current, err := client.GetSandbox(ctx, &os.GetSandboxRequest{Name: name, WorkspaceScope: scope})
	if status.Code(err) == codes.NotFound {
		return "failed", nil
	}
	if err != nil {
		return "", err
	}
	if id == "" || current.GetSandbox().GetMetadata().GetId() != id {
		return "failed", nil
	}
	switch current.GetSandbox().GetStatus().GetPhase() {
	case os.SandboxPhase_SANDBOX_PHASE_READY:
		if phase != "restarting" {
			return "verifying", nil
		}
		if !mayStop {
			return "failed", nil
		}
		stopped, err := client.StopSandbox(ctx, &os.StopSandboxRequest{Name: name, WorkspaceScope: scope, RequestId: mutationID(operation, "stop")})
		if err != nil {
			return "", err
		}
		if stopped.GetSandbox().GetMetadata().GetId() != id {
			return "failed", nil
		}
		return "starting", nil
	case os.SandboxPhase_SANDBOX_PHASE_STOPPING:
		return "starting", nil
	case os.SandboxPhase_SANDBOX_PHASE_STOPPED:
		if phase != "starting" {
			return "starting", nil
		}
		started, err := client.StartSandbox(ctx, &os.StartSandboxRequest{Name: name, WorkspaceScope: scope, RequestId: mutationID(operation, "start")})
		if err != nil {
			return "", err
		}
		if started.GetSandbox().GetMetadata().GetId() != id {
			return "failed", nil
		}
		return "verifying", nil
	case os.SandboxPhase_SANDBOX_PHASE_STARTING, os.SandboxPhase_SANDBOX_PHASE_PROVISIONING:
		return "verifying", nil
	default:
		return "failed", nil
	}
}
