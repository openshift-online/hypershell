package defaultworkspace

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"

	datamodelv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/datamodelv1"
	openshellv1 "github.com/openshift-online/hypershell/components/control-plane/internal/openshellclient/gen/openshellv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// GRPCOpenShellClient calls OpenShell gateways for default-workspace
// bootstrap. It keeps one gRPC connection per gateway target and reuses it
// across calls, so a call does not pay a fresh DNS lookup, TCP connect and TLS
// handshake. A new connection is made only when the target's TLS material
// changes (for example after the client certificate rotates).
type GRPCOpenShellClient struct {
	kube kubernetes.Interface

	mu    sync.Mutex
	conns map[string]*gatewayConnection
}

type gatewayConnection struct {
	fingerprint string
	conn        *grpc.ClientConn
}

func NewGRPCOpenShellClient(kube kubernetes.Interface) *GRPCOpenShellClient {
	return &GRPCOpenShellClient{kube: kube, conns: map[string]*gatewayConnection{}}
}

// connection returns the shared connection for gateway, dialing one when none
// exists or when the gateway's TLS material changed since the last dial.
func (c *GRPCOpenShellClient) connection(ctx context.Context, gateway GatewayTarget) (*grpc.ClientConn, error) {
	target, transportCredentials, fingerprint, err := c.grpcTarget(ctx, gateway)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.conns[target]; ok {
		if existing.fingerprint == fingerprint {
			return existing.conn, nil
		}
		_ = existing.conn.Close()
		delete(c.conns, target)
	}
	connection, err := grpc.NewClient(target, grpc.WithTransportCredentials(transportCredentials))
	if err != nil {
		return nil, err
	}
	c.conns[target] = &gatewayConnection{fingerprint: fingerprint, conn: connection}
	return connection, nil
}

// Close closes every shared gateway connection.
func (c *GRPCOpenShellClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for target, existing := range c.conns {
		_ = existing.conn.Close()
		delete(c.conns, target)
	}
}

func (c *GRPCOpenShellClient) AddMember(ctx context.Context, gateway GatewayTarget, accessToken, workspace, subject, role string) error {
	connection, err := c.connection(ctx, gateway)
	if err != nil {
		return err
	}

	workspaceRole := openshellv1.WorkspaceRole_WORKSPACE_ROLE_USER
	if role == "admin" {
		workspaceRole = openshellv1.WorkspaceRole_WORKSPACE_ROLE_ADMIN
	}
	callCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+accessToken)
	_, err = openshellv1.NewOpenShellClient(connection).AddWorkspaceMember(callCtx, &openshellv1.AddWorkspaceMemberRequest{
		WorkspaceScope:   &datamodelv1.WorkspaceSelector{Selection: &datamodelv1.WorkspaceSelector_Workspace{Workspace: workspace}},
		PrincipalSubject: subject, Role: workspaceRole,
		RequestId: workspaceRequestID("member", gateway.Namespace, workspace, subject, role),
	})
	if status.Code(err) == codes.AlreadyExists {
		return nil
	}
	return err
}

func (c *GRPCOpenShellClient) HasWorkspaceMember(
	ctx context.Context, gateway GatewayTarget, accessToken, workspace, subject string,
) (bool, error) {
	connection, err := c.connection(ctx, gateway)
	if err != nil {
		return false, err
	}

	client := openshellv1.NewOpenShellClient(connection)
	callCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+accessToken)
	workspaceScope := &datamodelv1.WorkspaceSelector{
		Selection: &datamodelv1.WorkspaceSelector_Workspace{Workspace: workspace},
	}
	for pageToken := ""; ; {
		response, err := client.ListWorkspaceMembers(callCtx, &openshellv1.ListWorkspaceMembersRequest{
			WorkspaceScope: workspaceScope, PageSize: 1000, PageToken: pageToken,
		})
		if err != nil {
			return false, fmt.Errorf("list members of workspace %q: %w", workspace, err)
		}
		for _, member := range response.GetMembers() {
			if member.GetPrincipalSubject() == subject {
				return true, nil
			}
		}
		pageToken = response.GetNextPageToken()
		if pageToken == "" {
			return false, nil
		}
	}
}

// WorkspaceExists reports whether the gateway already has the named workspace.
func (c *GRPCOpenShellClient) WorkspaceExists(ctx context.Context, gateway GatewayTarget, accessToken, workspace string) (bool, error) {
	connection, err := c.connection(ctx, gateway)
	if err != nil {
		return false, err
	}

	callCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+accessToken)
	_, err = openshellv1.NewOpenShellClient(connection).GetWorkspace(callCtx, &openshellv1.GetWorkspaceRequest{Name: workspace})
	switch status.Code(err) {
	case codes.OK:
		return true, nil
	case codes.NotFound:
		return false, nil
	default:
		return false, err
	}
}

// CreateWorkspace creates the named workspace with the gateway bootstrap admin
// identity. The caller must have checked that it does not already exist.
func (c *GRPCOpenShellClient) CreateWorkspace(ctx context.Context, gateway GatewayTarget, accessToken, workspace string) error {
	connection, err := c.connection(ctx, gateway)
	if err != nil {
		return err
	}

	callCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+accessToken)
	_, err = openshellv1.NewOpenShellClient(connection).CreateWorkspace(callCtx, &openshellv1.CreateWorkspaceRequest{
		Name:      workspace,
		RequestId: workspaceRequestID("create", gateway.Namespace, workspace, "", ""),
	})
	return err
}

func (c *GRPCOpenShellClient) ListWorkspaceVisibility(ctx context.Context, gateway GatewayTarget, accessToken string) (WorkspaceVisibility, error) {
	connection, err := c.connection(ctx, gateway)
	if err != nil {
		return WorkspaceVisibility{}, err
	}
	client := openshellv1.NewOpenShellClient(connection)
	callCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+accessToken)

	workspaces := make([]string, 0)
	for pageToken := ""; ; {
		response, err := client.ListWorkspaces(callCtx, &openshellv1.ListWorkspacesRequest{
			PageSize: 1000, PageToken: pageToken,
		})
		if err != nil {
			return WorkspaceVisibility{}, fmt.Errorf("list workspaces: %w", err)
		}
		for _, workspace := range response.GetWorkspaces() {
			if name := workspace.GetMetadata().GetName(); name != "" {
				workspaces = append(workspaces, name)
			}
		}
		pageToken = response.GetNextPageToken()
		if pageToken == "" {
			break
		}
	}

	visibility := WorkspaceVisibility{Workspaces: workspaces, Memberships: make([]WorkspaceMembership, 0)}
	for _, workspace := range workspaces {
		for pageToken := ""; ; {
			response, err := client.ListWorkspaceMembers(callCtx, &openshellv1.ListWorkspaceMembersRequest{
				WorkspaceScope: &datamodelv1.WorkspaceSelector{Selection: &datamodelv1.WorkspaceSelector_Workspace{Workspace: workspace}},
				PageSize:       1000, PageToken: pageToken,
			})
			if err != nil {
				return WorkspaceVisibility{}, fmt.Errorf("list members of workspace %q: %w", workspace, err)
			}
			for _, member := range response.GetMembers() {
				if subject := member.GetPrincipalSubject(); subject != "" {
					visibility.Memberships = append(visibility.Memberships, WorkspaceMembership{Workspace: workspace, Subject: subject})
				}
			}
			pageToken = response.GetNextPageToken()
			if pageToken == "" {
				break
			}
		}
	}
	return visibility, nil
}

// bootstrapRequestID is the replay-protection UUID of the reserved default
// workspace's one-shot membership add. Its derivation is unchanged from the
// original so a retry across a control-plane upgrade still replays as success.
func bootstrapRequestID(namespace, subject, role string) string {
	digest := sha256.Sum256([]byte("hypershell:default-workspace:" + namespace + ":" + subject + ":" + role))
	return formatRequestID(digest)
}

// workspaceRequestID derives the stable replay-protection UUID for an OpenShell
// workspace mutation. OpenShell replays a matching ID and payload as success for
// 24 hours, so a retried create or membership add stays idempotent.
func workspaceRequestID(kind, namespace, workspace, subject, role string) string {
	digest := sha256.Sum256([]byte("hypershell:" + kind + ":" + namespace + ":" + workspace + ":" + subject + ":" + role))
	return formatRequestID(digest)
}

func formatRequestID(digest [32]byte) string {
	id := digest[:16]
	id[6] = (id[6] & 0x0f) | 0x50
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		id[0:4], id[4:6], id[6:8], id[8:10], id[10:16],
	)
}

// grpcTarget returns the dial target, its transport credentials, and a
// fingerprint of the TLS material behind them. The fingerprint changes when
// the gateway's client certificate, key or CA changes.
func (c *GRPCOpenShellClient) grpcTarget(ctx context.Context, gateway GatewayTarget) (string, credentials.TransportCredentials, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(gateway.Endpoint))
	if err != nil || parsed.Host == "" {
		return "", nil, "", errInvalidGatewayEndpoint()
	}
	if gateway.Public {
		target, transportCredentials, err := publicGRPCTarget(parsed)
		return target, transportCredentials, "public", err
	}
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		clientCertificate, rootCAs, fingerprint, err := c.clientTLS(ctx, gateway.Namespace)
		if err != nil {
			return "", nil, "", fmt.Errorf("%w: %w", errGatewayTLS, err)
		}
		tlsConfig := &tls.Config{
			MinVersion: tls.VersionTLS12, RootCAs: rootCAs, Certificates: []tls.Certificate{clientCertificate},
		}
		return "passthrough:///" + parsed.Host, credentials.NewTLS(tlsConfig), fingerprint, nil
	case "http":
		return "passthrough:///" + parsed.Host, insecure.NewCredentials(), "insecure", nil
	default:
		return "", nil, "", errInvalidGatewayEndpoint()
	}
}

func (c *GRPCOpenShellClient) clientTLS(ctx context.Context, namespace string) (tls.Certificate, *x509.CertPool, string, error) {
	secret, err := c.kube.CoreV1().Secrets(namespace).Get(ctx, clientTLSSecretName, metav1.GetOptions{})
	if err != nil {
		return tls.Certificate{}, nil, "", fmt.Errorf("read gateway client TLS secret: %w", err)
	}
	clientCertificate, err := tls.X509KeyPair(secret.Data[corev1.TLSCertKey], secret.Data[corev1.TLSPrivateKeyKey])
	if err != nil {
		return tls.Certificate{}, nil, "", fmt.Errorf("load gateway client TLS certificate: %w", err)
	}
	rootCAs := x509.NewCertPool()
	if !rootCAs.AppendCertsFromPEM(secret.Data[corev1.ServiceAccountRootCAKey]) {
		return tls.Certificate{}, nil, "", fmt.Errorf("gateway client TLS secret %s/%s contains no valid CA certificates", namespace, clientTLSSecretName)
	}
	digest := sha256.New()
	for _, key := range []string{corev1.TLSCertKey, corev1.TLSPrivateKeyKey, corev1.ServiceAccountRootCAKey} {
		value := secret.Data[key]
		_, _ = fmt.Fprintf(digest, "%s:%d:", key, len(value))
		_, _ = digest.Write(value)
	}
	return clientCertificate, rootCAs, fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// publicGRPCTarget dials a gateway's public route. The route serves a publicly
// trusted certificate and does not ask for a client certificate (OSG-TLS-05),
// so the system trust store verifies it and no gateway Secret is read.
func publicGRPCTarget(endpoint *url.URL) (string, credentials.TransportCredentials, error) {
	if !strings.EqualFold(endpoint.Scheme, "https") {
		return "", nil, errPublicEndpointRequired
	}
	host := endpoint.Host
	if endpoint.Port() == "" {
		host = net.JoinHostPort(endpoint.Hostname(), "443")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: endpoint.Hostname()}
	return "passthrough:///" + host, credentials.NewTLS(tlsConfig), nil
}
