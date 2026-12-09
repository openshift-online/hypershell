package rbac

import (
	"context"
	"net/http"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// gRPC authorization (rbac-enforcement.spec.md, "gRPC Authorization"): every
// hypershell.v1 method is decided per caller kind, default-deny.
//
//   - A registered control plane (its JWT sub is a ManagedCluster's
//     oidc_subject) may read fleet-wide records it reconciles from, write only
//     gateways assigned to its own cluster, and delete only its own ManagedCluster record.
//   - An RBAC_SERVICE_ACCOUNTS account that has not registered keeps the
//     bootstrap exemption, except that it may not create, change, or delete
//     ManagedCluster records.
//   - Every other caller gets the HTTP rules: per-gateway bindings for one
//     gateway, platform:admin for the unfiltered gateway list and watch, and no
//     access to the control-plane-only methods or the RoleBinding service.
//
// The hub exposes gRPC through a public passthrough Route (hub-grpc-tls.spec.md),
// so these rules, not network placement, are what keep a tenant, or a
// compromised spoke, inside its own gateways and cluster.

// GatewayClusterResolver resolves the managed cluster a gateway is assigned to.
type GatewayClusterResolver interface {
	// GatewayClusterID returns the cluster of the gateway with this id, live or
	// soft-deleted.
	GatewayClusterID(ctx context.Context, gatewayID string) (clusterID string, found bool, err error)
	// GatewayTombstoneClusterID returns the cluster of the gateway with this id
	// ONLY when it is a tombstone (soft-deleted); isTombstone is false for a live
	// gateway or an unknown id. The lookup includes soft-deleted rows because the
	// normal lookup does not find a tombstone. It backs the FinalizeGatewayDeletion
	// own-cluster-tombstone authorization (GTW-DEL-10, SEC-RBAC-09, PLAT-CLUS-11).
	GatewayTombstoneClusterID(ctx context.Context, gatewayID string) (clusterID string, isTombstone bool, err error)
	// NamespaceClusterID returns the cluster of the live gateway in namespace.
	NamespaceClusterID(ctx context.Context, namespace string) (clusterID string, found bool, err error)
	// CITrustGatewayClusterID returns the cluster of the gateway the CITrust with
	// this id references. It backs the own-cluster gate on the control plane's
	// CITrust status write-back (SEC-RBAC-27): a status-only UpdateCITrust is
	// authorized only when the referenced gateway belongs to the writing control
	// plane's cluster. found is false when the trust or its gateway does not exist.
	CITrustGatewayClusterID(ctx context.Context, ciTrustID string) (clusterID string, found bool, err error)
	// GatewayBackupCluster returns the cluster_id and phase of the live
	// GatewayBackup with this id; found is false for an unknown id. It backs the
	// own-cluster gate on the control plane's backup reads and writes
	// (SEC-RBAC-38).
	GatewayBackupCluster(ctx context.Context, backupID string) (clusterID, phase string, found bool, err error)
	// GatewayRestoreCluster returns the cluster_id and phase of the live
	// GatewayRestore with this id; found is false for an unknown id. It backs the
	// own-cluster and phase gates on the control plane's restore reads and writes
	// (SEC-RBAC-38).
	GatewayRestoreCluster(ctx context.Context, restoreID string) (clusterID, phase string, found bool, err error)
}

// restorePhaseRestoring is the GatewayRestore phase in which the control plane
// may reactivate the gateway and restore its service accounts (GTW-BKP-11).
const restorePhaseRestoring = "Restoring"

// backupPhaseRunning is the GatewayBackup phase in which the control plane may
// read the backup's API-owned items (SEC-RBAC-38).
const backupPhaseRunning = "Running"

const hypershellGRPCPrefix = "/hypershell.v1."

// splitHypershellMethod splits "/hypershell.v1.GatewayService/GetGateway" into
// ("GatewayService", "GetGateway"). ok is false for any other package (health,
// reflection).
func splitHypershellMethod(fullMethod string) (service, method string, ok bool) {
	if !strings.HasPrefix(fullMethod, hypershellGRPCPrefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(fullMethod, hypershellGRPCPrefix)
	service, method, ok = strings.Cut(rest, "/")
	return service, method, ok && service != "" && method != ""
}

func isReadMethodName(method string) bool {
	return strings.HasPrefix(method, "Get") || strings.HasPrefix(method, "List") || strings.HasPrefix(method, "Watch")
}

func denied() error { return status.Error(codes.PermissionDenied, "forbidden") }

// notFound hides whether a resource the caller may not read exists, like the
// HTTP API's 404 for a GET by id.
func notFound() error { return status.Error(codes.NotFound, "not found") }

func unexpectedRequest() error {
	return status.Error(codes.Internal, "unexpected request type for authorization")
}

// isManagedClusterRecordMutation reports the ManagedCluster record writes the
// bootstrap allowlist no longer covers.
func isManagedClusterRecordMutation(fullMethod string) bool {
	service, method, ok := splitHypershellMethod(fullMethod)
	return ok && service == "ManagedClusterService" && !isReadMethodName(method)
}

// authorizeControlPlaneGRPC decides a call from the control plane registered as
// clusterID. req is nil on a streaming call, where only Watch methods exist. imports
// validates the reconciled Repository on a declarative-import write.
func authorizeControlPlaneGRPC(ctx context.Context, clusterID, fullMethod string, req interface{}, gateways GatewayClusterResolver, imports ImportRepositoryResolver) error {
	service, method, ok := splitHypershellMethod(fullMethod)
	if !ok {
		return nil
	}
	switch service {
	case "GatewayService":
		// A declarative-import write (Create/Update/Delete) is marked with the
		// reconciled Repository id in trusted metadata. It is authorized as an import
		// write (control-plane identity + a real named Repository), and the handler
		// sets repository_id ownership server-side and refuses a cross-Repository
		// write. A Gateway write WITHOUT that mark is the control plane's
		// cluster-scoped health/status path, decided per method below and held to its
		// own cluster. Gateway and AgentRuntime are not in importExtKindServices, so
		// the bootstrap-allowlist guard in the interceptor does not cover them; this
		// registered-identity path is where their import writes are authorized.
		//
		// FinalizeGatewayDeletion is never a declarative-import write: it is the
		// finalization-completion signal (GTW-DEL-10), authorized ONLY for an
		// own-cluster tombstone. Excluding it keeps an import-marked context from
		// routing it to the import-write path, which does not apply the tombstone or
		// own-cluster check, so its authority cannot be widened beyond the spec.
		if method != "FinalizeGatewayDeletion" && !isReadMethodName(method) && ImportRepositoryIDFromContext(ctx) != "" {
			return authorizeImportWrite(ctx, imports)
		}
		switch method {
		case "ListGateways", "WatchGateways":
			// The watch-stream caller binding already requires cluster_id to be
			// this control plane's own (cluster_binding.go).
			return nil
		case "GetGateway":
			// PLAT-CLUS-11 / SEC-RBAC-09: a control-plane identity's GetGateway is a
			// fleet-wide read. It resolves any gateway by id regardless of the owning
			// cluster (the hub reconciler needs to read spoke-owned gateways, e.g. to
			// resolve a CITrust's gateway client id), so this returns nil like the
			// ListGateways/WatchGateways fleet-wide read above. Cross-cluster
			// isolation and existence-hiding stay on the non-control-plane path
			// (authorizeUserGRPC), and all Gateway WRITES below remain own-cluster-only.
			return nil
		case "UpdateGateway":
			r, ok := req.(*pb.UpdateGatewayRequest)
			if !ok {
				return unexpectedRequest()
			}
			if r.ClusterId != nil && r.GetClusterId() != clusterID {
				return denied()
			}
			return requireGatewayOnCluster(ctx, gateways, r.GetId(), clusterID, denied)
		case "SetGatewayVersion":
			r, ok := req.(*pb.SetGatewayVersionRequest)
			if !ok {
				return unexpectedRequest()
			}
			return requireGatewayOnCluster(ctx, gateways, r.GetId(), clusterID, denied)
		case "FinalizeGatewayDeletion":
			// The finalization-completion signal (GTW-DEL-10) is authorized ONLY for an
			// own-cluster tombstone, resolved with a lookup that includes soft-deleted
			// rows. A live gateway, a foreign-cluster gateway, and an unknown id are all
			// PERMISSION_DENIED, so this narrow authority cannot probe or finalize
			// gateways the caller does not own. It does NOT relax the DeleteGateway
			// denial below (SEC-RBAC-09, PLAT-CLUS-11).
			r, ok := req.(*pb.FinalizeGatewayDeletionRequest)
			if !ok {
				return unexpectedRequest()
			}
			return requireTombstoneGatewayOnCluster(ctx, gateways, r.GetId(), clusterID)
		case "AdjustActiveSandboxCount":
			r, ok := req.(*pb.AdjustActiveSandboxCountRequest)
			if !ok {
				return unexpectedRequest()
			}
			return requireNamespaceOnCluster(ctx, gateways, r.GetNamespace(), clusterID)
		case "SetActiveSandboxCount":
			r, ok := req.(*pb.SetActiveSandboxCountRequest)
			if !ok {
				return unexpectedRequest()
			}
			return requireNamespaceOnCluster(ctx, gateways, r.GetNamespace(), clusterID)
		case "ReportSandboxEvents":
			r, ok := req.(*pb.ReportSandboxEventsRequest)
			if !ok {
				return unexpectedRequest()
			}
			return requireNamespaceOnCluster(ctx, gateways, r.GetNamespace(), clusterID)
		}
		return denied()
	case "ManagedClusterService":
		if isReadMethodName(method) {
			return nil
		}
		if method == "DeleteManagedCluster" {
			r, ok := req.(*pb.DeleteManagedClusterRequest)
			if !ok {
				return unexpectedRequest()
			}
			if r.GetId() == clusterID {
				return nil
			}
		}
		return denied()
	case "RoleBindingService":
		if method == "ListRoleBindings" || method == "WatchRoleBindings" {
			// Scoped to the caller's cluster by the caller binding.
			return nil
		}
		return denied()
	case "AgentRuntimeService":
		// A declarative-import write (Create/Update/Delete) marked with the reconciled
		// Repository id is authorized as an import write; the handler sets and enforces
		// repository_id ownership server-side (see the GatewayService note above).
		if !isReadMethodName(method) && ImportRepositoryIDFromContext(ctx) != "" {
			return authorizeImportWrite(ctx, imports)
		}
		if method == "ListAgentRuntimes" || method == "WatchAgentRuntimes" {
			// Scoped to the caller's cluster by the caller binding, which resolves
			// each AgentRuntime's effective cluster (its own cluster_id, or the
			// cluster of its referenced gateway) server-side. The import reconciler's
			// Repository-scoped, cross-cluster read is the one exemption, decided in
			// cluster_binding.go (import binding + repository_id filter).
			return nil
		}
		// UpdateAgentRuntimeStatus (the control-plane status write-back) without an
		// import mark remains out of this registered-cluster path; it is reached
		// through the bootstrap-service-account allowlist, unchanged.
		return denied()
	case "SandboxTemplateService", "ProviderSpecService",
		"ProviderBindingService", "InferenceRouteService", "SecretSourceService":
		// A registered control plane may READ these owned import kinds (list/watch/get)
		// to drive reconciliation. WRITES are the declarative-import reconciler's
		// bounded path: they are authorized only when the write carries the reconciled
		// Repository id in trusted metadata and that Repository exists
		// (authorizeImportWrite / import_binding.go). The handler then sets the
		// repository_id ownership mark server-side from that metadata and refuses a
		// write to a resource owned by a different Repository, so a registered spoke
		// cannot forge ownership of or prune another Repository's resources.
		if isReadMethodName(method) {
			return nil
		}
		return authorizeImportWrite(ctx, imports)
	case "RepositoryService":
		// A Repository is the owner (no ownership mark) and is registered and managed
		// by an admin over HTTP, not created, updated, or pruned by the import
		// reconciler. The control plane may READ repositories to drive the import;
		// Repository writes over gRPC stay denied.
		if isReadMethodName(method) {
			return nil
		}
		return denied()
	case "AgentWorkspaceService", "WorkspaceMembershipService":
		// AgentWorkspace and WorkspaceMembership are not importable kinds; they are
		// authored over HTTP by an admin and embedded in the AgentRuntime reconcile
		// payload (data-model.spec.md "AgentRuntime Reconcile Payload Completeness"),
		// so the control plane does not write them over gRPC. A registered control
		// plane may READ them; writes over gRPC stay denied.
		if isReadMethodName(method) {
			return nil
		}
		return denied()
	case "CITrustService":
		// CITrust is on the declarative-import write path (SEC-RBAC-09.09, SEC-RBAC-26):
		// a registered control plane may READ it, and an import-marked write is
		// authorized only when the write carries the reconciled Repository id in trusted
		// metadata and that Repository exists (authorizeImportWrite / import_binding.go).
		// The handler then sets the repository_id ownership mark server-side and refuses
		// a write whose referenced gateway is not owned by that same Repository. A user
		// CITrust write over gRPC stays denied (authorizeUserGRPC, SEC-RBAC-09.08).
		if isReadMethodName(method) {
			return nil
		}
		// A declarative-import spec write carries the reconciled Repository id.
		if ImportRepositoryIDFromContext(ctx) != "" {
			return authorizeImportWrite(ctx, imports)
		}
		// Separately from the import path, a status-only reconcile write-back is
		// authorized for the control-plane identity (SEC-RBAC-27), scoped to a CITrust
		// whose referenced gateway belongs to this control plane's cluster (mirroring
		// the own-cluster bound on Gateway/AgentRuntime writes and CTRL-CORE-20.03). It
		// is field-scoped like the Gateway Field Write Policy: a write that changes any
		// spec field is denied, because the control plane never authors CITrust spec.
		if method == "UpdateCITrust" {
			r, ok := req.(*pb.UpdateCITrustRequest)
			if !ok {
				return unexpectedRequest()
			}
			if ciTrustUpdateChangesSpec(r) {
				return denied()
			}
			return requireCITrustGatewayOnCluster(ctx, gateways, r.GetId(), clusterID)
		}
		return denied()
	case "CIProviderService":
		// CIProvider is a platform-wide registration whose spec is authored over HTTP by
		// a ci-federation:admin; it is NOT importable, so Create and Delete over gRPC stay
		// denied for every caller (SEC-RBAC-09.08). A registered control plane may READ it
		// to drive CI federation reconciliation, and may write back its reconcile status
		// (SEC-RBAC-27): a status-only UpdateCIProvider is authorized platform-wide
		// (CIProvider carries no cluster). It is field-scoped like the Gateway Field Write
		// Policy: a write that changes a spec field (over gRPC the only settable spec field
		// is jwks_url) is denied, because the control plane never authors CIProvider spec.
		if isReadMethodName(method) {
			return nil
		}
		if method == "UpdateCIProvider" {
			r, ok := req.(*pb.UpdateCIProviderRequest)
			if !ok {
				return unexpectedRequest()
			}
			if r.JwksUrl != nil {
				return denied()
			}
			return nil
		}
		return denied()
	case "PlatformGatewayPolicyService":
		// A registered control plane reads every policy to build per-gateway
		// bundles (CTRL-CORE-22) and writes back only the rollout status of
		// gateways on its own cluster (status-only, mirroring SEC-RBAC-27).
		// Policy spec is authored over HTTP by a platform-policy:admin; there is
		// no gRPC spec write.
		if isReadMethodName(method) {
			return nil
		}
		if method == "UpdatePlatformGatewayPolicyStatus" {
			r, ok := req.(*pb.UpdatePlatformGatewayPolicyStatusRequest)
			if !ok {
				return unexpectedRequest()
			}
			for _, entry := range r.GetGatewayStatuses() {
				if err := requireGatewayOnCluster(ctx, gateways, entry.GetGatewayId(), clusterID, denied); err != nil {
					return err
				}
			}
			for _, gatewayID := range r.GetRemovedGatewayIds() {
				if err := requireGatewayOnCluster(ctx, gateways, gatewayID, clusterID, denied); err != nil {
					return err
				}
			}
			return nil
		}
		return denied()
	case "PlatformPolicySettingsService":
		// The control plane reads and watches the global toggle (CTRL-CORE-22).
		if isReadMethodName(method) {
			return nil
		}
		return denied()
	case "GatewayBackupService":
		return authorizeControlPlaneBackupGRPC(ctx, clusterID, method, req, gateways)
	case "GatewayRestoreService":
		return authorizeControlPlaneRestoreGRPC(ctx, clusterID, method, req, gateways)
	case "PolicyAuditFindingService":
		// Interceptor findings the control plane accepted after TokenReview and the
		// namespace check are forwarded under its registered identity (SEC-RBAC-32).
		// Every finding must belong to the request's gateway, and that gateway
		// must be on this control plane's cluster.
		if method == "ReportPolicyAuditFindings" {
			r, ok := req.(*pb.ReportPolicyAuditFindingsRequest)
			if !ok {
				return unexpectedRequest()
			}
			for _, f := range r.GetFindings() {
				if f.GetGatewayId() != r.GetGatewayId() {
					return denied()
				}
			}
			return requireGatewayOnCluster(ctx, gateways, r.GetGatewayId(), clusterID, denied)
		}
		return denied()
	}
	return denied()
}

// authorizeControlPlaneBackupGRPC holds a control plane to the GatewayBackups of
// its own cluster (SEC-RBAC-38). List and watch are bound to its own cluster_id
// by the caller binding (cluster_binding.go); a get of another cluster's backup
// is NOT_FOUND; the status write-back needs an own-cluster backup, and the
// snapshot read an own-cluster backup in phase Running. Create and delete do not
// exist over gRPC.
func authorizeControlPlaneBackupGRPC(ctx context.Context, clusterID, method string, req interface{}, gateways GatewayClusterResolver) error {
	switch method {
	case "ListGatewayBackups", "WatchGatewayBackups":
		return nil
	case "GetGatewayBackup":
		r, ok := req.(*pb.GetGatewayBackupRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireBackupOnCluster(ctx, gateways, r.GetId(), clusterID, "", notFound)
	case "UpdateGatewayBackupStatus":
		r, ok := req.(*pb.UpdateGatewayBackupStatusRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireBackupOnCluster(ctx, gateways, r.GetId(), clusterID, "", denied)
	case "GetGatewayBackupSnapshot":
		r, ok := req.(*pb.GetGatewayBackupSnapshotRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireBackupOnCluster(ctx, gateways, r.GetBackupId(), clusterID, backupPhaseRunning, denied)
	}
	return denied()
}

// authorizeControlPlaneRestoreGRPC holds a control plane to the GatewayRestores
// whose destination is its own cluster (SEC-RBAC-38). For the status
// write-back this interceptor checks only the cluster; the gatewayRestores
// service then accepts only the allowed phase transitions under the restore's
// row lock and keeps a finished restore frozen. Reactivation and the
// service-account restore steps are authorized only while the restore is
// Restoring, so a finished or failed restore cannot be used to undelete a
// gateway or rewrite its grants.
func authorizeControlPlaneRestoreGRPC(ctx context.Context, clusterID, method string, req interface{}, gateways GatewayClusterResolver) error {
	switch method {
	case "ListGatewayRestores", "WatchGatewayRestores":
		return nil
	case "GetGatewayRestore":
		r, ok := req.(*pb.GetGatewayRestoreRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireRestoreOnCluster(ctx, gateways, r.GetId(), clusterID, "", notFound)
	case "UpdateGatewayRestoreStatus":
		r, ok := req.(*pb.UpdateGatewayRestoreStatusRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireRestoreOnCluster(ctx, gateways, r.GetId(), clusterID, "", denied)
	case "ReactivateGateway":
		r, ok := req.(*pb.ReactivateGatewayRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireRestoreOnCluster(ctx, gateways, r.GetRestoreId(), clusterID, restorePhaseRestoring, denied)
	case "RestoreServiceAccountClients":
		r, ok := req.(*pb.RestoreServiceAccountClientsRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireRestoreOnCluster(ctx, gateways, r.GetRestoreId(), clusterID, restorePhaseRestoring, denied)
	case "CompleteRestoredServiceAccounts":
		r, ok := req.(*pb.CompleteRestoredServiceAccountsRequest)
		if !ok {
			return unexpectedRequest()
		}
		return requireRestoreOnCluster(ctx, gateways, r.GetRestoreId(), clusterID, restorePhaseRestoring, denied)
	}
	return denied()
}

// requireBackupOnCluster authorizes a control-plane call on a GatewayBackup only
// when the backup is live, its cluster_id is clusterID, and, when phase is set,
// it is in that phase. A resolver error is Unavailable (retryable), never a
// grant.
func requireBackupOnCluster(ctx context.Context, gateways GatewayClusterResolver, backupID, clusterID, phase string, deny func() error) error {
	if gateways == nil {
		return status.Error(codes.Unavailable, "backup registry unavailable; cannot verify the backup's cluster")
	}
	if backupID == "" {
		return status.Error(codes.InvalidArgument, "id is required")
	}
	owner, current, found, err := gateways.GatewayBackupCluster(ctx, backupID)
	if err != nil {
		return status.Error(codes.Unavailable, "backup lookup failed; cannot verify the backup's cluster")
	}
	if !found || owner != clusterID || (phase != "" && current != phase) {
		return deny()
	}
	return nil
}

// requireRestoreOnCluster is requireBackupOnCluster for a GatewayRestore.
func requireRestoreOnCluster(ctx context.Context, gateways GatewayClusterResolver, restoreID, clusterID, phase string, deny func() error) error {
	if gateways == nil {
		return status.Error(codes.Unavailable, "restore registry unavailable; cannot verify the restore's cluster")
	}
	if restoreID == "" {
		return status.Error(codes.InvalidArgument, "restore id is required")
	}
	owner, current, found, err := gateways.GatewayRestoreCluster(ctx, restoreID)
	if err != nil {
		return status.Error(codes.Unavailable, "restore lookup failed; cannot verify the restore's cluster")
	}
	if !found || owner != clusterID || (phase != "" && current != phase) {
		return deny()
	}
	return nil
}

// ciTrustUpdateChangesSpec reports whether an UpdateCITrust request changes any
// CITrust spec field. The control plane's status write-back (SEC-RBAC-27) sets only
// the observed status fields (status_exchange_endpoint, status_workspace,
// status_workflow_hint, status); a request that also sets a spec field - the
// mutable subject predicate or role - is not a status-only write and is denied.
func ciTrustUpdateChangesSpec(r *pb.UpdateCITrustRequest) bool {
	return r.SubjectRef != nil ||
		r.SubjectEnvironment != nil ||
		r.SubjectRefProtected != nil ||
		r.Role != nil ||
		r.SubjectRepository != nil ||
		r.SubjectProjectPath != nil
}

// requireCITrustGatewayOnCluster authorizes a control-plane CITrust status
// write-back only when the gateway the trust references belongs to clusterID
// (SEC-RBAC-27, own-cluster gate). A missing trust or gateway, or a foreign
// cluster, is denied; a resolver error is Unavailable (retryable), never a grant.
func requireCITrustGatewayOnCluster(ctx context.Context, gateways GatewayClusterResolver, ciTrustID, clusterID string) error {
	if gateways == nil {
		return status.Error(codes.Unavailable, "gateway registry unavailable; cannot verify the trust's gateway cluster")
	}
	if ciTrustID == "" {
		return status.Error(codes.InvalidArgument, "id is required")
	}
	owner, found, err := gateways.CITrustGatewayClusterID(ctx, ciTrustID)
	if err != nil {
		return status.Error(codes.Unavailable, "CI trust gateway lookup failed; cannot verify the trust's gateway cluster")
	}
	if !found || owner != clusterID {
		return denied()
	}
	return nil
}

func requireGatewayOnCluster(ctx context.Context, gateways GatewayClusterResolver, gatewayID, clusterID string, deny func() error) error {
	if gateways == nil {
		return status.Error(codes.Unavailable, "gateway registry unavailable; cannot verify the gateway's cluster")
	}
	if gatewayID == "" {
		return status.Error(codes.InvalidArgument, "id is required")
	}
	owner, found, err := gateways.GatewayClusterID(ctx, gatewayID)
	if err != nil {
		return status.Error(codes.Unavailable, "gateway lookup failed; cannot verify the gateway's cluster")
	}
	if !found || owner != clusterID {
		return deny()
	}
	return nil
}

// requireTombstoneGatewayOnCluster authorizes the control plane's
// FinalizeGatewayDeletion (GTW-DEL-10) only when the id resolves, through a lookup
// that includes soft-deleted rows, to a tombstone on clusterID. A live gateway, a
// foreign-cluster tombstone, and an unknown id are all denied; a resolver error is
// Unavailable (retryable), never a grant.
func requireTombstoneGatewayOnCluster(ctx context.Context, gateways GatewayClusterResolver, gatewayID, clusterID string) error {
	if gateways == nil {
		return status.Error(codes.Unavailable, "gateway registry unavailable; cannot verify the gateway's cluster")
	}
	if gatewayID == "" {
		return status.Error(codes.InvalidArgument, "id is required")
	}
	owner, isTombstone, err := gateways.GatewayTombstoneClusterID(ctx, gatewayID)
	if err != nil {
		return status.Error(codes.Unavailable, "gateway lookup failed; cannot verify the gateway's cluster")
	}
	if !isTombstone || owner != clusterID {
		return denied()
	}
	return nil
}

// requireNamespaceOnCluster lets a sandbox-count write through when the live
// gateway backing namespace is on the caller's cluster. With no live gateway
// the write is a no-op in the service, so it is let through as well.
func requireNamespaceOnCluster(ctx context.Context, gateways GatewayClusterResolver, namespace, clusterID string) error {
	if gateways == nil {
		return status.Error(codes.Unavailable, "gateway registry unavailable; cannot verify the gateway's cluster")
	}
	owner, found, err := gateways.NamespaceClusterID(ctx, namespace)
	if err != nil {
		return status.Error(codes.Unavailable, "gateway lookup failed; cannot verify the gateway's cluster")
	}
	if found && owner != clusterID {
		return denied()
	}
	return nil
}

// authorizeUserGRPC applies the HTTP authorization rules (isAuthorized) to a
// caller that is not a control-plane identity. req is nil on a streaming call.
func authorizeUserGRPC(fullMethod string, req interface{}, bindings []BindingSummary) error {
	service, method, ok := splitHypershellMethod(fullMethod)
	if !ok {
		if len(bindings) == 0 {
			return denied()
		}
		return nil
	}
	switch service {
	case "GatewayService":
		switch method {
		case "CreateGateway":
			return allowIf(hasGatewayCreator(bindings))
		case "GetGateway":
			r, ok := req.(*pb.GetGatewayRequest)
			if !ok {
				return unexpectedRequest()
			}
			if !isGatewayAuthorized(http.MethodGet, r.GetId(), bindings) {
				return notFound()
			}
			return nil
		case "UpdateGateway":
			r, ok := req.(*pb.UpdateGatewayRequest)
			if !ok {
				return unexpectedRequest()
			}
			return allowIf(isGatewayAuthorized(http.MethodPatch, r.GetId(), bindings))
		case "DeleteGateway":
			r, ok := req.(*pb.DeleteGatewayRequest)
			if !ok {
				return unexpectedRequest()
			}
			return allowIf(isGatewayAuthorized(http.MethodDelete, r.GetId(), bindings))
		case "ListGateways", "WatchGateways":
			// The HTTP list is filtered to the caller's gateways; the gRPC list
			// and watch are not, so only platform:admin (who sees every gateway
			// over HTTP too) may use them.
			return allowIf(hasPlatformAdmin(bindings))
		}
		// AdjustActiveSandboxCount, SetActiveSandboxCount, SetGatewayVersion,
		// FinalizeGatewayDeletion: control-plane-only methods (SEC-RBAC-09). Only a
		// control-plane identity reports deletion finalization, and only for its
		// own-cluster tombstone; it is denied for every user caller whatever its
		// bindings, and is not a general delete.
		return denied()
	case "ManagedClusterService":
		if isReadMethodName(method) {
			return allowIf(hasDashboardInventoryAccess(bindings, nil))
		}
		return allowIf(hasPlatformAdmin(bindings))
	case "RoleBindingService":
		// Unfiltered by user or gateway; users manage bindings over HTTP.
		return denied()
	case "AgentRuntimeService":
		switch method {
		case "ListAgentRuntimes", "WatchAgentRuntimes":
			// The gRPC list and watch are unfiltered by caller, so only
			// platform:admin (who sees every agent runtime over HTTP too) may use
			// them, mirroring GatewayService.
			return allowIf(hasPlatformAdmin(bindings))
		}
		return denied()
	case "RepositoryService", "SandboxTemplateService", "ProviderSpecService",
		"ProviderBindingService", "InferenceRouteService", "SecretSourceService",
		"AgentWorkspaceService", "WorkspaceMembershipService",
		"CIProviderService", "CITrustService":
		// These kinds are authored over HTTP; their gRPC read methods are unfiltered
		// by caller, so only platform:admin (who sees them all over HTTP too) may read
		// them. Writes over gRPC are denied to every user caller: CIProvider is
		// authored by a ci-federation:admin and CITrust by a gateway owner/admin,
		// both over HTTP (SEC-RBAC-09.08), and the other kinds' writes are the
		// control-plane import reconciler's exclusive path.
		if isReadMethodName(method) {
			return allowIf(hasPlatformAdmin(bindings))
		}
		return denied()
	case "PlatformGatewayPolicyService", "PlatformPolicySettingsService":
		// Policies and the toggle are authored over HTTP (SEC-RBAC-30). The gRPC
		// reads are for the control plane; a user may read them only with the
		// policy administration role. The status write-back is control-plane only.
		if isReadMethodName(method) {
			return allowIf(CanAdministerPlatformPolicies(bindings))
		}
		return denied()
	case "GatewayBackupService", "GatewayRestoreService":
		// Backups and restores are authored over REST by platform:admin
		// (SEC-RBAC-38). Their gRPC record reads are unfiltered by caller, so only
		// platform:admin may use them. The snapshot read and every write are the
		// control plane's alone.
		if method == "GetGatewayBackupSnapshot" {
			return denied()
		}
		if isReadMethodName(method) {
			return allowIf(hasPlatformAdmin(bindings))
		}
		return denied()
	case "PolicyAuditFindingService":
		// Only a registered control plane forwards interceptor findings
		// (SEC-RBAC-32.02); a user or gateway caller never reaches it.
		return denied()
	}
	return denied()
}

func allowIf(ok bool) error {
	if ok {
		return nil
	}
	return denied()
}
