package defaultworkspace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/provisioner/v1"
)

// GatewayTarget says how to reach one OpenShell gateway.
//
// A gateway on this control plane's own cluster is reached through in-cluster
// DNS with the gateway's client TLS Secret. A gateway on another managed
// cluster is reached through its public route: the TLS Secret lives on that
// cluster, and Gateway API routing serves a publicly trusted certificate without
// requiring a client certificate (OSG-TLS-05).
type GatewayTarget struct {
	Endpoint  string
	Namespace string
	Public    bool
}

var (
	// ErrControlPlaneNotRegistered means the control plane does not yet know its
	// own cluster ID, so it cannot tell whether a gateway is local.
	ErrControlPlaneNotRegistered = errors.New("control plane has not registered its managed cluster yet")

	errRemoteBootstrapAdminMissing = errors.New("gateway bootstrap admin client was not found in this control plane's Keycloak realm; the gateway's own control plane may not have provisioned it yet")
	errPublicEndpointRequired      = errors.New("gateway on another managed cluster has no https route address")
)

// SetLocalClusterID records the cluster ID this control plane registered as.
// Until it is set, requests that name a gateway cluster fail as unavailable.
func (m *Manager) SetLocalClusterID(clusterID string) {
	m.localClusterID.Store(strings.TrimSpace(clusterID))
}

func (m *Manager) localCluster() string {
	value, _ := m.localClusterID.Load().(string)
	return value
}

// gatewayIsRemote reports whether the gateway runs on another managed cluster.
// An empty gateway cluster ID comes from an API server that predates routing
// and keeps the in-cluster behavior.
func (m *Manager) gatewayIsRemote(gatewayClusterID string) (bool, error) {
	gatewayClusterID = strings.TrimSpace(gatewayClusterID)
	if gatewayClusterID == "" {
		return false, nil
	}
	local := m.localCluster()
	if local == "" {
		return false, ErrControlPlaneNotRegistered
	}
	return gatewayClusterID != local, nil
}

// gatewayAccess resolves where to send an OpenShell call and the bootstrap
// admin token to send with it.
// gatewayAccess finds the gateway target and the bootstrap admin's access
// token. timing, which may be nil, records how long the admin and token hops
// take (GTW-ACC-18).
func (m *Manager) gatewayAccess(ctx context.Context, timing *callTiming, spec AdminSpec, gatewayClusterID, publicEndpoint string) (GatewayTarget, string, error) {
	remote, err := m.gatewayIsRemote(gatewayClusterID)
	if err != nil {
		return GatewayTarget{}, "", err
	}
	var admin *bootstrapAdmin
	var target GatewayTarget
	adminStarted := time.Now()
	if remote {
		target, err = publicGatewayTarget(publicEndpoint, spec.GatewayNamespace)
		if err != nil {
			return GatewayTarget{}, "", &BootstrapError{Reason: pb.BootstrapGatewayConnection, Cause: err}
		}
		admin, err = m.remoteAdmin(ctx, spec)
	} else {
		target = GatewayTarget{Endpoint: clusterLocalGatewayEndpoint(spec.GatewayNamespace), Namespace: spec.GatewayNamespace}
		admin, err = m.ensureAdmin(ctx, spec)
	}
	timing.recordAdmin(adminStarted)
	if err != nil {
		if errors.Is(err, ErrInvalidRequest) {
			return GatewayTarget{}, "", err
		}
		return GatewayTarget{}, "", &BootstrapError{Reason: pb.BootstrapAdminUnavailable, Cause: err}
	}
	tokenStarted := time.Now()
	_, cached := m.cachedAccessToken(admin.ClientUUID)
	token, err := m.accessToken(ctx, m.provider.Issuer(), admin)
	timing.recordToken(tokenStarted, cached)
	if err != nil {
		return GatewayTarget{}, "", &BootstrapError{
			Reason: pb.BootstrapAdminAuthentication, Cause: fmt.Errorf("authenticate gateway bootstrap admin: %w", err),
		}
	}
	return target, token, nil
}

// remoteAdmin reads the bootstrap admin of a gateway on another cluster from
// Keycloak. It never creates, replaces, or stores the admin: the gateway's own
// control plane owns that lifecycle and the credential Secret on its cluster.
func (m *Manager) remoteAdmin(ctx context.Context, spec AdminSpec) (*bootstrapAdmin, error) {
	if err := validateAdminSpec(spec); err != nil {
		return nil, err
	}
	client, err := m.provider.GetManagedClient(
		ctx, BootstrapAdminClientIDPrefix+spec.GatewayID, spec.GatewayID, BootstrapAdminServiceAccountID,
	)
	if err != nil {
		return nil, fmt.Errorf("look up gateway bootstrap admin: %w", err)
	}
	if client == nil {
		return nil, errRemoteBootstrapAdminMissing
	}
	admin := &bootstrapAdmin{ClientID: client.ClientID, ClientUUID: client.UUID}
	if _, cached := m.cachedAccessToken(admin.ClientUUID); cached {
		return admin, nil
	}
	secret, err := m.provider.ClientSecret(ctx, client.UUID)
	if err != nil {
		return nil, fmt.Errorf("read gateway bootstrap admin credential: %w", err)
	}
	admin.ClientSecret = secret
	return admin, nil
}

func publicGatewayTarget(endpoint, namespace string) (GatewayTarget, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Host == "" || !strings.EqualFold(parsed.Scheme, "https") {
		return GatewayTarget{}, errPublicEndpointRequired
	}
	return GatewayTarget{Endpoint: parsed.String(), Namespace: namespace, Public: true}, nil
}
