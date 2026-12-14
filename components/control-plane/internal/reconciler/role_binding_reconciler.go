package reconciler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	cpotel "github.com/openshift-online/hypershell/components/control-plane/internal/otel"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// keycloakRoleMap maps a platform RoleBinding role to the gateway client roles a
// user must hold on the per-gateway Keycloak console client. The gateway admin
// API enforces openshell-admin and openshell-user independently (admin does not
// imply user), so an owner must be granted BOTH -- otherwise the console can read
// gateway info but is refused "list workspaces" with "role 'openshell-user' required".
var keycloakRoleMap = map[string][]string{
	"gateway:owner":  {"openshell-admin", "openshell-user"},
	"gateway:admin":  {"openshell-admin", "openshell-user"},
	"gateway:viewer": {"openshell-user"},
}

// allGatewayKcRoles is the full vocabulary of per-gateway Keycloak client roles
// the OIDC Role Bridge manages. Union reconcile assigns the roles a user should
// hold and removes the rest from this set, so it is listed explicitly (and
// deterministically) rather than derived from map iteration order.
var allGatewayKcRoles = []string{"openshell-admin", "openshell-user"}

type RoleBindingReconciler struct {
	mu             sync.Mutex
	active         map[string]struct{}
	keycloakClient *keycloak.Client
	grpcConn       *grpc.ClientConn
	// clusterID is this control plane's registered cluster. The RoleBinding
	// watch and list are cluster-filtered server-side by the binding's
	// gateway's cluster, so the api-server should only ever deliver bindings
	// for this cluster's gateways. Handle still re-checks the gateway's
	// cluster before touching Keycloak (defense in depth): only the control
	// plane whose cluster hosts the gateway owns its Keycloak client.
	clusterID string
}

func NewRoleBindingReconciler(keycloakClient *keycloak.Client, grpcConn *grpc.ClientConn, clusterID string) *RoleBindingReconciler {
	return &RoleBindingReconciler{
		active:         make(map[string]struct{}),
		keycloakClient: keycloakClient,
		grpcConn:       grpcConn,
		clusterID:      clusterID,
	}
}

func (r *RoleBindingReconciler) Handle(ctx context.Context, event watcher.Event[*pb.RoleBinding]) error {
	r.mu.Lock()
	if _, ok := r.active[event.ResourceID]; ok {
		r.mu.Unlock()
		return nil
	}
	r.active[event.ResourceID] = struct{}{}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.active, event.ResourceID)
		r.mu.Unlock()
	}()

	rb := event.Resource
	if rb == nil {
		slog.WarnContext(ctx, "Role binding event has nil resource, skipping", "role_binding_id", event.ResourceID)
		return nil
	}

	ctx, endSpan := cpotel.StartReconcileSpan(ctx, "RoleBinding", event.Type.String(), rb.GetMetadata().GetTraceparent())
	var reconcileErr error
	defer func() {
		outcome, reason := cpotel.ClassifyReconcileOutcome(reconcileErr)
		endSpan(outcome, reason, reconcileErr)
	}()

	if rb.GatewayId == nil || *rb.GatewayId == "" {
		slog.DebugContext(ctx, "Role binding has no gateway_id (global scope), skipping keycloak sync", "role_binding_id", event.ResourceID)
		return nil
	}

	kcRoles, ok := keycloakRoleMap[rb.RoleName]
	if !ok {
		if rb.RoleName == "" {
			reconcileErr = fmt.Errorf("role binding %s: role name not yet resolved", event.ResourceID)
			return reconcileErr
		}
		slog.DebugContext(ctx, "Role binding role has no keycloak mapping, skipping", "role_binding_id", event.ResourceID, "role", rb.RoleName)
		return nil
	}

	username := rb.Username
	if username == "" {
		reconcileErr = fmt.Errorf("role binding %s: username not yet resolved", event.ResourceID)
		return reconcileErr
	}

	kcClientID, gatewayClusterID, err := r.resolveKeycloakClientID(ctx, *rb.GatewayId)
	if err != nil {
		if isNotFoundRPC(err) {
			// The binding outlived its gateway: the gateway was deleted while the
			// stream was down, or the periodic resync's ListRoleBindings surfaced a
			// binding whose gateway is already gone. There is no per-gateway Keycloak
			// client left to reconcile, so this is a benign no-op, not a failure --
			// returning it as a (terminal) error would log at ERROR on every reconnect
			// and every resync interval, forever, for every such binding, drowning
			// real errors and tripping alerts. Deletion of roles a gone binding no
			// longer backs stays the stream's job (the resync never prunes).
			slog.DebugContext(ctx, "Role binding gateway no longer exists; nothing to reconcile", "role_binding_id", event.ResourceID, "gateway_id", *rb.GatewayId)
			return nil
		}
		reconcileErr = fmt.Errorf("resolve keycloak client id for role binding %s: %w", event.ResourceID, err)
		return reconcileErr
	}
	if gatewayClusterID != r.clusterID {
		slog.DebugContext(ctx, "Role binding gateway belongs to another cluster, skipping keycloak sync",
			"role_binding_id", event.ResourceID,
			"gateway_id", *rb.GatewayId,
			"gateway_cluster", gatewayClusterID,
			"cluster", r.clusterID)
		return nil
	}

	// On every event, reconcile the user's client roles on this gateway to the
	// exact union implied by their surviving bindings (GTW-ACC-02): assign any
	// missing role and remove any role no longer backed by a binding. This makes
	// promotions, demotions (including an in-place role_id UPDATE from
	// gateway:admin to gateway:viewer that must strip openshell-admin while
	// keeping openshell-user), and overlapping grants all converge correctly and
	// idempotently.
	var excludeID string
	if event.Type == watcher.EventDeleted {
		// The deleted binding may still be visible if the event races ahead of
		// its soft-delete; exclude it by ID.
		excludeID = rb.GetMetadata().GetId()
	}
	desired, err := r.effectiveKcRoles(ctx, rb, excludeID)
	if err != nil {
		reconcileErr = fmt.Errorf("compute effective keycloak roles for role binding %s: %w", event.ResourceID, err)
		return reconcileErr
	}
	if event.Type != watcher.EventDeleted {
		// Include the event binding's own roles even if the list has not yet
		// caught up with this create/update.
		for _, kcRole := range kcRoles {
			desired[kcRole] = true
		}
	} else if len(desired) == 0 {
		// GTW-ACC-15: the reconcile is about to remove the user's LAST client
		// role(s) on this gateway on the strength of a single successful-but-empty
		// ListRoleBindings carried with a delete event. A transient or partial
		// read during a cross-gateway delete burst would otherwise be amplified
		// into a full wipe of the user's console access. Treat the empty result as
		// unproven: re-confirm absence with a second authoritative read (mirroring
		// the gateway seed's point-read confirmation in watcher.go) before
		// revoking, and requeue rather than revoke on an unconfirmed or
		// inconsistent read. The removal path thus fails OPEN on both an RPC error
		// (handled above) and a successful-but-empty list. The confirming read uses
		// the same (user_id, gateway_id), cluster filter, and deleted-binding
		// exclusion.
		confirmed, err := r.effectiveKcRoles(ctx, rb, excludeID)
		if err != nil {
			reconcileErr = fmt.Errorf("confirm absence of surviving role bindings for role binding %s before revoke: %w", event.ResourceID, err)
			return reconcileErr
		}
		if len(confirmed) != 0 {
			// The confirming read disagrees with the first empty result: a role is
			// still backed by a surviving binding. Do not revoke anything; requeue
			// so a later consistent read drives the correct desired state.
			reconcileErr = fmt.Errorf("role binding %s: first ListRoleBindings returned empty but the confirming read found %d surviving client role(s); requeuing rather than revoking the user's last gateway roles", event.ResourceID, len(confirmed))
			return reconcileErr
		}
	}

	for _, kcRole := range allGatewayKcRoles {
		if desired[kcRole] {
			slog.InfoContext(ctx, "Assigning keycloak role to user", "role", kcRole, "username", username, "client_id", kcClientID)
			if err := r.keycloakClient.AssignClientRole(ctx, kcClientID, username, kcRole); err != nil {
				reconcileErr = fmt.Errorf("assign keycloak role %s to user %s on client %s: %w", kcRole, username, kcClientID, err)
				return reconcileErr
			}
			continue
		}
		slog.InfoContext(ctx, "Removing keycloak role from user", "role", kcRole, "username", username, "client_id", kcClientID)
		if err := r.keycloakClient.RemoveClientRole(ctx, kcClientID, username, kcRole); err != nil {
			reconcileErr = fmt.Errorf("remove keycloak role %s from user %s on client %s: %w", kcRole, username, kcClientID, err)
			return reconcileErr
		}
	}

	// A PlatformServiceAccount gets a token for this gateway only through the
	// gateway scope, linked while it holds a role here (PLAT-PSA-09).
	if keycloak.IsPlatformServiceAccountUsername(username) {
		if len(desired) > 0 {
			if err := r.keycloakClient.LinkGatewayScope(ctx, kcClientID, username); err != nil {
				reconcileErr = fmt.Errorf("link gateway scope of client %s to service account %s: %w", kcClientID, username, err)
				return reconcileErr
			}
		} else if err := r.keycloakClient.UnlinkGatewayScope(ctx, kcClientID, username); err != nil {
			reconcileErr = fmt.Errorf("unlink gateway scope of client %s from service account %s: %w", kcClientID, username, err)
			return reconcileErr
		}
	}

	return nil
}

// effectiveKcRoles returns the union of Keycloak client roles implied by every
// surviving RoleBinding for this user and gateway. The binding identified by
// excludeID (the one being deleted) is omitted; pass "" to include all.
func (r *RoleBindingReconciler) effectiveKcRoles(ctx context.Context, rb *pb.RoleBinding, excludeID string) (map[string]bool, error) {
	desired := make(map[string]bool)
	if rb.GatewayId == nil {
		return desired, nil
	}

	// The api-server requires a registered control plane to scope the list to
	// its own cluster; the binding's gateway is on this cluster (Handle checked),
	// so the filter never hides a binding that matters here.
	clusterFilter, err := watcher.ClusterFilter(r.clusterID)
	if err != nil {
		return nil, err
	}
	client := pb.NewRoleBindingServiceClient(r.grpcConn)
	resp, err := client.ListRoleBindings(ctx, &pb.ListRoleBindingsRequest{
		UserId:    rb.UserId,
		GatewayId: rb.GatewayId,
		ClusterId: clusterFilter,
	})
	if err != nil {
		return nil, fmt.Errorf("list role bindings for user %s on gateway %s: %w", rb.GetUserId(), *rb.GatewayId, err)
	}

	return unionKcRoles(resp.GetItems(), excludeID), nil
}

// unionKcRoles collects the Keycloak client roles granted by every binding in
// items except the one identified by excludeID (the binding being deleted).
func unionKcRoles(items []*pb.RoleBinding, excludeID string) map[string]bool {
	desired := make(map[string]bool)
	for _, rb := range items {
		if rb == nil || rb.GetMetadata().GetId() == excludeID {
			continue
		}
		for _, kcRole := range keycloakRoleMap[rb.RoleName] {
			desired[kcRole] = true
		}
	}
	return desired
}

// isNotFoundRPC reports whether err (possibly wrapped) is a gRPC NotFound.
// which GetGateway returns when the binding's gateway no longer exists. It walks
// the wrap chain because resolveKeycloakClientID wraps the RPC error with %w.
func isNotFoundRPC(err error) bool {
	for err != nil {
		if st, ok := status.FromError(err); ok && st.Code() == codes.NotFound {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

// resolveKeycloakClientID looks up the gateway by ID and returns its stored
// Keycloak client ID (see gatewayKeycloakClientID), plus the cluster the
// gateway is assigned to so the caller can tell whether this control plane
// owns it.
func (r *RoleBindingReconciler) resolveKeycloakClientID(ctx context.Context, gatewayID string) (string, string, error) {
	client := pb.NewGatewayServiceClient(r.grpcConn)
	resp, err := client.GetGateway(ctx, &pb.GetGatewayRequest{Id: gatewayID})
	if err != nil {
		return "", "", fmt.Errorf("get gateway %s: %w", gatewayID, err)
	}
	clientID, err := gatewayKeycloakClientID(gatewayID, resp.GetGateway())
	if err != nil {
		return "", "", fmt.Errorf("resolve Keycloak client for gateway %s: %w", gatewayID, err)
	}
	return clientID, resp.GetGateway().GetClusterId(), nil
}
