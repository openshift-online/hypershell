package gateways

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/gatewayhealth"
	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/hypershell/components/api-server/plugins/sandboxEvents"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type gatewayGRPCHandler struct {
	inventory inventoryStore
	pb.UnimplementedGatewayServiceServer
	service           GatewayService
	generic           services.GenericService
	brokerFunc        func() *pkgserver.EventBroker
	clusters          RegisteredClusterLookup
	clusterSubjects   pkgrbac.RegisteredClusterResolver
	dedicatedRoute    dedicatedRouteAuthorizer
	operatorWorkspace operatorWorkspaceAuthorizer
	clusterTargeting  clusterTargetingAuthorizer
	placement         PlacementResolver
	sandboxEvents     sandboxEvents.SandboxEventStore
}

func NewGatewayGRPCHandler(svc GatewayService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker, clusters RegisteredClusterLookup, clusterSubjects pkgrbac.RegisteredClusterResolver, dedicatedRoute dedicatedRouteAuthorizer, operatorWorkspace operatorWorkspaceAuthorizer, clusterTargeting clusterTargetingAuthorizer, placement ...PlacementResolver) pb.GatewayServiceServer {
	h := &gatewayGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc, clusters: clusters, clusterSubjects: clusterSubjects, dedicatedRoute: dedicatedRoute, operatorWorkspace: operatorWorkspace, clusterTargeting: clusterTargeting}
	if len(placement) > 0 {
		h.placement = placement[0]
	}
	return h
}

// markGatewayWriterKind resolves the gateway field-policy writer kind for a gRPC caller
// (import / control-plane / user) and returns a context marked with it, so service.Create
// and service.Replace enforce the default-deny field policy from it (PLAT-DATA-23 /
// SEC-RBAC-18). It is resolved here, in the gateway write handlers, so it holds on every
// gateway write regardless of which authz interceptor chain a deployment installs. The
// control-plane identity is read from the caller's verified subject; import is identified
// by trusted metadata. A resolver failure is surfaced as retryable Unavailable rather than
// downgrading a possible control-plane write to a terminal rejection.
func (h *gatewayGRPCHandler) markGatewayWriterKind(ctx context.Context) (context.Context, error) {
	return pkgrbac.WithResolvedGatewayWriterKind(ctx, h.clusterSubjects)
}

// SetSandboxEventStore installs the swappable event cache after constructing the
// handler. It keeps the long-standing constructor compatible with test callers.
func SetSandboxEventStore(server pb.GatewayServiceServer, store sandboxEvents.SandboxEventStore) {
	if handler, ok := server.(*gatewayGRPCHandler); ok {
		handler.sandboxEvents = store
	}
}

// validateGatewayPhase rejects a phase outside the canonical vocabulary. An
// absent or empty phase is accepted so the field stays optional.
func validateGatewayPhase(phase *string) error {
	if phase == nil || *phase == "" {
		return nil
	}
	if !gatewayhealth.IsValidPhase(*phase) {
		return status.Errorf(codes.InvalidArgument, "phase %q is not a valid gateway phase; allowed: %v", *phase, gatewayhealth.PhaseStrings())
	}
	return nil
}

func (h *gatewayGRPCHandler) GetGateway(ctx context.Context, req *pb.GetGatewayRequest) (*pb.GetGatewayResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	// include_deleted bypasses the soft-delete filter so a caller can re-read a
	// deleting record (deleted_at set). The control plane relies on this to
	// reconcile teardown from the record on a nil-payload delete event
	// (watch-delete-events.spec.md CTRL-WDEL-02, CTRL-WDEL-04).
	get := h.service.Get
	if req.GetIncludeDeleted() {
		get = h.service.GetUnscoped
	}
	gateway, svcErr := get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetGatewayResponse{Gateway: gatewayToProto(gateway)}, nil
}

// gatewayCreateRequestForbiddenField returns the name of a platform-managed or observed
// field set on a gRPC create request, or "" when the request sets only the user-writable
// allowlist (name + placement/cluster_id). It lets the create handler reject a
// non-privileged caller (user or import) that declares a control-plane-owned field, per
// PLAT-DATA-23 / SEC-RBAC-18.
func gatewayCreateRequestForbiddenField(req *pb.CreateGatewayRequest) string {
	switch {
	case req.ExternalDns != nil:
		return "external_dns"
	case req.TlsMode != nil:
		return "tls_mode"
	case req.ServiceType != nil:
		return "service_type"
	case req.Status != nil:
		return "status"
	case req.Phase != nil:
		return "phase"
	case req.Image != nil:
		return "image"
	case req.SupervisorImage != nil:
		return "supervisor_image"
	case len(req.ServerDnsNames) > 0:
		return "server_dns_names"
	case req.Oidc != nil:
		return "oidc"
	case req.Route != nil:
		return "route"
	case req.CredentialDriver != nil:
		return "credential_driver"
	case req.WorkspaceMode != nil && strings.TrimSpace(req.GetWorkspaceMode()) != operatorWorkspaceValue:
		// workspace_mode is create-only user-writable, but "operator" is the only
		// caller-settable value; shared/managed from a caller are rejected here
		// (OSG-OPWS-01.04). An entitled "operator" passes this boundary and is
		// authorized by operatorWorkspace.authorizeCreate below.
		return "workspace_mode"
	}
	return ""
}

func (h *gatewayGRPCHandler) CreateGateway(ctx context.Context, req *pb.CreateGatewayRequest) (*pb.CreateGatewayResponse, error) {
	if err := grpcutil.ValidateStringField("name", req.Name, true); err != nil {
		return nil, err
	}
	ctx, markErr := h.markGatewayWriterKind(ctx)
	if markErr != nil {
		return nil, markErr
	}
	// Default-deny field policy (PLAT-DATA-23 / SEC-RBAC-18): a user or import caller may
	// create a gateway with only name + placement/cluster_id. Any platform-managed or
	// observed field supplied by such a caller is rejected here, at the request boundary,
	// before server-side defaulting (for example the awaiting-placement phase/status)
	// makes caller intent indistinguishable. A control-plane internal write bypasses this.
	// service.Create is the authoritative backstop.
	kind := pkgrbac.GatewayWriterKindFromContext(ctx)
	if !kind.Privileged() {
		if field := gatewayCreateRequestForbiddenField(req); field != "" {
			return nil, status.Errorf(codes.PermissionDenied, "field %q is control-plane-managed and cannot be set by a %s caller", field, kind)
		}
	}
	if err := validateGatewayPhase(req.Phase); err != nil {
		return nil, err
	}
	// additional_ca_bundle is user-writable at create (PLAT-DATA-23 allowlist);
	// validate the PEM framing before anything else.
	if svcErr := validateAdditionalCABundle(req.AdditionalCaBundle); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	// dedicated_route is a create-only, user-writable request flag, but only for a
	// caller holding the platform-wide gateway:dedicated-route-creator entitlement
	// (or platform:admin). The check is body-dependent, so it is enforced here at
	// the create boundary rather than in the gRPC authorization interceptor, which
	// sees the request but not the entitlement's role bindings. A privileged
	// control-plane create (explicit route or not) bypasses it; an import create is
	// rejected by the service funnel with its own message.
	if svcErr := h.dedicatedRoute.authorizeCreate(ctx, req.DedicatedRoute); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	// workspace_mode = operator is a create-only user-writable selection gated by the
	// platform-wide gateway:operator-workspace-creator entitlement (or platform:admin).
	// Body-dependent, so enforced here rather than in the gRPC authorization
	// interceptor; a privileged control-plane create bypasses it, and an import create
	// is rejected by the service funnel with its own message (OSG-OPWS-01 / SEC-RBAC-28).
	if svcErr := h.operatorWorkspace.authorizeCreate(ctx, req.WorkspaceMode); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	// cluster_id is optional: a gateway is either pinned to a cluster (cluster_id)
	// or late-bound by a placement selector. Exactly one must be supplied. See
	// data-model.spec.md, "Gateway Placement and Late Binding".
	clusterID := strings.TrimSpace(req.ClusterId)
	hasCluster := clusterID != ""
	intent := openapi.GatewayPlacementIntent{}
	hasPlacement := false
	if req.Placement != nil {
		if selector := req.Placement.GetCapabilitySelector(); selector != nil {
			intent.Selector = selector.Selector
			intent.ExcludedSelector = selector.ExcludedSelector
			hasPlacement = true
		} else {
			return nil, status.Error(codes.InvalidArgument, "placement intent is empty")
		}
	}
	if hasCluster && hasPlacement {
		return nil, status.Error(codes.InvalidArgument, "provide exactly one of cluster_id or placement, not both")
	}
	if !hasCluster && !hasPlacement {
		return nil, status.Error(codes.InvalidArgument, "a gateway must be created with either a cluster_id (pinned) or a placement selector (late-bound)")
	}

	// Pinning by cluster_id skips the capability checks a selector applies, so a user
	// caller needs gateway:cluster-targeting (platform:admin includes it). The gate
	// runs before the cluster is resolved; a control-plane write bypasses it and an
	// import is denied (SEC-RBAC-34).
	if svcErr := h.clusterTargeting.authorizePin(ctx, hasCluster); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	phase := req.Phase
	statusField := req.Status
	var placementJSON *string
	if hasPlacement {
		// A managed-cluster/<name> token or a required purpose/ label chooses the
		// cluster, so it needs gateway:cluster-targeting. The gate is body-dependent,
		// so it runs here at the create boundary, before the selector is validated or
		// resolved, and rejects other callers with PermissionDenied (SEC-RBAC-33/35).
		if svcErr := h.clusterTargeting.authorizePlacement(ctx, intent); svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		if h.placement == nil {
			return nil, status.Error(codes.FailedPrecondition, "gateway placement resolver is unavailable")
		}
		if svcErr := validatePlacementIntent(&intent); svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		marshaled, marshalErr := marshalPlacement(intent)
		if marshalErr != nil {
			return nil, status.Errorf(codes.Internal, "persist gateway placement: %v", marshalErr)
		}
		placementJSON = marshaled
		resolved, didResolve, svcErr := h.placement(ctx, intent)
		if svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		if didResolve {
			clusterID = resolved
		} else {
			// No eligible cluster yet: create the gateway unplaced (Pending,
			// awaiting placement) rather than fail, and bind it when a matching
			// cluster appears (gateway-provision-placement.spec.md WEB-PLC-07).
			clusterID = ""
			pending := string(gatewayhealth.PhasePending)
			phase = &pending
			awaiting := awaitingPlacementStatus
			statusField = &awaiting
		}
	} else {
		if svcErr := validateClusterReference(ctx, h.clusters, clusterID); svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
	}

	var serverDnsNamesJSON *string
	if len(req.ServerDnsNames) > 0 {
		data, _ := json.Marshal(req.ServerDnsNames)
		s := string(data)
		serverDnsNamesJSON = &s
	}

	// PLAT-DATA-11 source path: only an import write sets it, from the request;
	// an invalid path is refused before anything is written.
	sourcePath, pathErr := pkgrbac.ImportSourcePath(ctx, req.SourcePath, nil)
	if pathErr != nil {
		return nil, pathErr
	}
	gateway := &Gateway{
		Name:            req.Name,
		ClusterId:       clusterID,
		Placement:       placementJSON,
		ExternalDns:     req.ExternalDns,
		TlsMode:         req.TlsMode,
		ServiceType:     req.ServiceType,
		Status:          statusField,
		Phase:           phase,
		Image:           req.Image,
		ServerDnsNames:  serverDnsNamesJSON,
		Oidc:            req.Oidc,
		Route:           req.Route,
		DedicatedRoute:  req.DedicatedRoute,
		WorkspaceMode:   req.WorkspaceMode,                    // platform-managed; the service funnel defaults it to managed
		RepositoryId:    pkgrbac.ImportOwnershipMark(ctx),     // import ownership set server-side; a client-supplied repository_id is ignored
		SourceCommitSha: pkgrbac.ImportSourceCommit(ctx, nil), // PLAT-DATA-11 source commit, from the import metadata only
		SourcePath:      sourcePath,

		// User-writable at create (PLAT-DATA-23 allowlist): user-authored trust
		// material, validated above.
		AdditionalCABundle: req.AdditionalCaBundle,
	}
	result, svcErr := h.service.Create(ctx, gateway)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.CreateGatewayResponse{Gateway: gatewayToProto(result)}, nil
}

func (h *gatewayGRPCHandler) UpdateGateway(ctx context.Context, req *pb.UpdateGatewayRequest) (*pb.UpdateGatewayResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	ctx, markErr := h.markGatewayWriterKind(ctx)
	if markErr != nil {
		return nil, markErr
	}
	if req.Name != nil {
		if err := grpcutil.ValidateStringField("name", *req.Name, false); err != nil {
			return nil, err
		}
	}
	if req.ClusterId != nil {
		if err := grpcutil.ValidateStringField("cluster_id", *req.ClusterId, false); err != nil {
			return nil, err
		}
	}
	if req.ExternalDns != nil {
		if err := grpcutil.ValidateStringField("external_dns", *req.ExternalDns, false); err != nil {
			return nil, err
		}
	}
	if req.TlsMode != nil {
		if err := grpcutil.ValidateStringField("tls_mode", *req.TlsMode, false); err != nil {
			return nil, err
		}
	}
	if req.ServiceType != nil {
		if err := grpcutil.ValidateStringField("service_type", *req.ServiceType, false); err != nil {
			return nil, err
		}
	}
	if req.Status != nil {
		if err := grpcutil.ValidateStringField("status", *req.Status, false); err != nil {
			return nil, err
		}
	}
	if req.Phase != nil {
		// validateGatewayPhase enforces the canonical vocabulary, a strict subset
		// of the generic non-empty/length check, so no separate ValidateStringField
		// call is needed here.
		if err := validateGatewayPhase(req.Phase); err != nil {
			return nil, err
		}
	}
	if svcErr := validateAdditionalCABundle(req.AdditionalCaBundle); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	gateway, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	// In an import context, refuse a write to a gateway owned by a different
	// Repository (or to an unowned one). Outside an import context this is a no-op,
	// so the control-plane health/status write-back path is unaffected.
	if err := pkgrbac.EnforceImportOwnership(ctx, gateway.RepositoryId); err != nil {
		return nil, err
	}
	// PLAT-DATA-11 source commit: an import write stores its metadata commit (nil
	// for a legacy import); a non-import write (the control-plane status
	// write-back) keeps the stored value. It never advances generation.
	gateway.SourceCommitSha = pkgrbac.ImportSourceCommit(ctx, gateway.SourceCommitSha)
	// PLAT-DATA-11 source path: an import write stores the request's path (validated
	// before any write); a non-import write ignores it and keeps the stored value.
	sourcePath, pathErr := pkgrbac.ImportSourcePath(ctx, req.SourcePath, gateway.SourcePath)
	if pathErr != nil {
		return nil, pathErr
	}
	gateway.SourcePath = sourcePath
	if req.Name != nil {
		gateway.Name = *req.Name
	}
	// Only a change of cluster_id is validated (see the REST Patch handler):
	// status write-backs that re-send the stored value are not reassignments.
	if req.ClusterId != nil && *req.ClusterId != gateway.ClusterId {
		// A reassignment is a pin: gate it to gateway:cluster-targeting before the cluster is
		// resolved (SEC-RBAC-34). The service field policy remains the backstop.
		if svcErr := h.clusterTargeting.authorizePin(ctx, true); svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		if svcErr := validateClusterReference(ctx, h.clusters, *req.ClusterId); svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		gateway.ClusterId = *req.ClusterId
	}
	if req.ExternalDns != nil {
		gateway.ExternalDns = req.ExternalDns
	}
	if req.TlsMode != nil {
		gateway.TlsMode = req.TlsMode
	}
	if req.ServiceType != nil {
		gateway.ServiceType = req.ServiceType
	}
	if req.Status != nil {
		gateway.Status = req.Status
	}
	if req.Phase != nil {
		gateway.Phase = req.Phase
	}
	if req.Image != nil {
		gateway.Image = req.Image
	}
	if req.SupervisorImage != nil {
		gateway.SupervisorImage = req.SupervisorImage
	}
	if req.AdditionalCaBundle != nil {
		// User-writable on update (PLAT-DATA-23 allowlist). nil = not provided;
		// an empty string clears the bundle (follow-source removal).
		if svcErr := validateAdditionalCABundle(req.AdditionalCaBundle); svcErr != nil {
			return nil, grpcutil.ServiceErrorToGRPC(svcErr)
		}
		gateway.AdditionalCABundle = req.AdditionalCaBundle
	}
	if len(req.ServerDnsNames) > 0 {
		data, _ := json.Marshal(req.ServerDnsNames)
		s := string(data)
		gateway.ServerDnsNames = &s
	}
	if req.RouteAddress != nil {
		gateway.RouteAddress = req.RouteAddress
	}
	if req.ConsoleAddress != nil {
		gateway.ConsoleAddress = req.ConsoleAddress
	}
	if req.Oidc != nil {
		gateway.Oidc = req.Oidc
	}
	if req.Route != nil {
		gateway.Route = req.Route
	}
	if req.WorkspaceMode != nil {
		// Platform-managed field: the service funnel enforces the vocabulary and
		// immutability, and the field policy rejects a user/import change.
		gateway.WorkspaceMode = req.WorkspaceMode
	}
	if req.CredentialDriver != nil {
		// Platform-managed field: the service funnel rejects any change to the
		// effective driver (OSG-CRED-13), so carry the request through rather
		// than silently dropping it.
		gateway.CredentialDriver = req.CredentialDriver
	}
	if len(req.ProvisioningConditions) > 0 {
		type conditionJSON struct {
			Type            string `json:"type"`
			ConditionStatus string `json:"condition_status"`
			Message         string `json:"message"`
		}
		conditions := make([]conditionJSON, 0, len(req.ProvisioningConditions))
		for _, c := range req.ProvisioningConditions {
			conditions = append(conditions, conditionJSON{
				Type:            c.Type,
				ConditionStatus: conditionStatusFromProto(c.ConditionStatus),
				Message:         c.Message,
			})
		}
		data, _ := json.Marshal(conditions)
		s := string(data)
		gateway.ProvisioningConditions = &s
	}
	// active_sandbox_count is deliberately not settable here: it is
	// control-plane owned and mutated only via AdjustActiveSandboxCount /
	// SetActiveSandboxCount so this whole-row replace cannot clobber it.
	if req.ObservedGeneration != nil {
		gateway.ObservedGeneration = *req.ObservedGeneration
	}
	// deployed_bundle is control-plane-observed (PLAT-DATA-34): the field policy
	// rejects a user or import change of it.
	if req.DeployedBundle != nil {
		gateway.DeployedBundle = req.DeployedBundle
	}
	result, svcErr := h.service.Replace(ctx, gateway)
	if svcErr != nil {
		// The route.certificate immutability conflict is an inherent property of
		// the stored gateway (the opt-in is provision-time only), not a duplicate
		// creation, so present it as FailedPrecondition rather than the framework's
		// blanket 409-to-AlreadyExists mapping (API UX review finding 4).
		if svcErr.Reason == routeCertificateImmutableReason || svcErr.Reason == credentialDriverImmutableReason {
			return nil, status.Error(codes.FailedPrecondition, svcErr.Reason)
		}
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.UpdateGatewayResponse{Gateway: gatewayToProto(result)}, nil
}

// AdjustActiveSandboxCount applies a relative delta to the active_sandbox_count
// of the gateway backing the given namespace. The adjustment is atomic and
// floored at zero. A namespace with no live gateway is a no-op (count 0).
func (h *gatewayGRPCHandler) AdjustActiveSandboxCount(ctx context.Context, req *pb.AdjustActiveSandboxCountRequest) (*pb.AdjustActiveSandboxCountResponse, error) {
	if err := grpcutil.ValidateStringField("namespace", req.Namespace, true); err != nil {
		return nil, err
	}
	count, svcErr := h.service.AdjustActiveSandboxCount(ctx, req.Namespace, int(req.Delta))
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.AdjustActiveSandboxCountResponse{ActiveSandboxCount: int32(count)}, nil
}

// SetActiveSandboxCount sets the active_sandbox_count of the gateway backing the
// given namespace to an absolute observed value (self-heal). The value is
// floored at zero. A namespace with no live gateway is a no-op (count 0).
func (h *gatewayGRPCHandler) SetActiveSandboxCount(ctx context.Context, req *pb.SetActiveSandboxCountRequest) (*pb.SetActiveSandboxCountResponse, error) {
	if err := grpcutil.ValidateStringField("namespace", req.Namespace, true); err != nil {
		return nil, err
	}
	count, svcErr := h.service.SetActiveSandboxCount(ctx, req.Namespace, int(req.Count))
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.SetActiveSandboxCountResponse{ActiveSandboxCount: int32(count)}, nil
}

// ReportSandboxEvents atomically replaces one sandbox's bounded event snapshot.
// A namespace without a live gateway is deliberately a successful no-op so an
// orphaned namespace can never create a cache entry.
func (h *gatewayGRPCHandler) ReportSandboxEvents(ctx context.Context, req *pb.ReportSandboxEventsRequest) (*pb.ReportSandboxEventsResponse, error) {
	if err := grpcutil.ValidateStringField("namespace", req.GetNamespace(), true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("sandbox_name", req.GetSandboxName(), true); err != nil {
		return nil, err
	}
	if h.sandboxEvents == nil {
		return nil, status.Error(codes.Unavailable, "sandbox event store unavailable")
	}
	_, found, svcErr := h.service.ClusterIDByNamespace(ctx, req.GetNamespace())
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if !found {
		return &pb.ReportSandboxEventsResponse{}, nil
	}
	events := make([]sandboxEvents.Event, 0, len(req.GetEvents()))
	for _, value := range req.GetEvents() {
		if value == nil {
			continue
		}
		var first, last *time.Time
		if value.FirstObservedAt != nil {
			if err := value.FirstObservedAt.CheckValid(); err != nil {
				return nil, status.Errorf(codes.InvalidArgument, "first_observed_at: %v", err)
			}
			t := value.FirstObservedAt.AsTime().UTC()
			first = &t
		}
		if value.LastObservedAt != nil {
			if err := value.LastObservedAt.CheckValid(); err != nil {
				return nil, status.Errorf(codes.InvalidArgument, "last_observed_at: %v", err)
			}
			t := value.LastObservedAt.AsTime().UTC()
			last = &t
		}
		events = append(events, sandboxEvents.Event{Type: value.GetType(), Reason: value.GetReason(), Message: value.GetMessage(), FirstObservedAt: first, LastObservedAt: last, Count: value.GetCount(), InvolvedPodName: value.GetInvolvedPodName(), InvolvedPodUID: value.GetInvolvedPodUid()})
	}
	if !h.sandboxEvents.Replace(req.GetNamespace(), req.GetSandboxName(), events) {
		return nil, status.Error(codes.Internal, "replace sandbox event snapshot")
	}
	return &pb.ReportSandboxEventsResponse{}, nil
}

// SetGatewayVersion stores only the last runtime version that the health
// reconciler observed. The dedicated write cannot overwrite unrelated fields.
func (h *gatewayGRPCHandler) SetGatewayVersion(ctx context.Context, req *pb.SetGatewayVersionRequest) (*pb.SetGatewayVersionResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("gateway_version", req.GatewayVersion, true); err != nil {
		return nil, err
	}

	version, svcErr := h.service.SetGatewayVersion(ctx, req.Id, req.GatewayVersion)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.SetGatewayVersionResponse{GatewayVersion: version}, nil
}

func (h *gatewayGRPCHandler) DeleteGateway(ctx context.Context, req *pb.DeleteGatewayRequest) (*pb.DeleteGatewayResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	// Load first so a missing gateway is a clean NotFound (nil-found guard) and so
	// import ownership can be enforced: in an import context a gateway owned by
	// another Repository (or unowned) is refused, so one Repository's prune cannot
	// delete another's gateway. Outside an import context EnforceImportOwnership is a
	// no-op, so per-gateway RBAC delete over gRPC is unaffected.
	gateway, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		// DeleteGateway only requests a deletion; it is not the finalization signal.
		// The control plane reports finalization complete through the dedicated
		// FinalizeGatewayDeletion RPC (GTW-DEL-10), which the control-plane identity
		// is authorized for only on an own-cluster tombstone, so DeleteGateway can
		// stay denied to it. A missing gateway here is therefore a clean NotFound.
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if gateway == nil {
		return nil, status.Errorf(codes.NotFound, "gateway %s not found", req.Id)
	}
	if err := pkgrbac.EnforceImportOwnership(ctx, gateway.RepositoryId); err != nil {
		return nil, err
	}

	if svcErr := h.service.Delete(ctx, req.Id); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteGatewayResponse{}, nil
}

// FinalizeGatewayDeletion is the control plane's finalization-completion signal
// (GTW-DEL-10): once it has reclaimed every Gateway-owned resource for a
// soft-deleted Gateway, it calls this to converge the durable delete window
// (OBS-SLI-01.03) within budget. It finalizes exactly the named Gateway and does
// nothing else; it is NOT a general delete, and the control-plane identity stays
// denied DeleteGateway. Behaviour is resolved from the Gateway's state using an
// unscoped lookup, because a tombstone is not found by the normal lookup:
//   - tombstone (soft-deleted): finalize (idempotent -> success even if already
//     finalized or removed);
//   - live (not soft-deleted): FailedPrecondition, the Gateway is left unaltered;
//   - unknown id: NotFound (the caller treats it as success: another replica
//     finalized first).
func (h *gatewayGRPCHandler) FinalizeGatewayDeletion(ctx context.Context, req *pb.FinalizeGatewayDeletionRequest) (*pb.FinalizeGatewayDeletionResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}

	gateway, svcErr := h.service.GetUnscoped(ctx, req.Id)
	if svcErr != nil {
		if svcErr.Is404() {
			return nil, status.Errorf(codes.NotFound, "gateway %s not found", req.Id)
		}
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if gateway == nil {
		return nil, status.Errorf(codes.NotFound, "gateway %s not found", req.Id)
	}
	if !gateway.DeletedAt.Valid {
		// A live Gateway is finalized only after its deletion has been requested.
		return nil, status.Errorf(codes.FailedPrecondition, "gateway %s is not deleted", req.Id)
	}

	if finErr := h.service.FinalizeDeletion(ctx, req.Id); finErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(finErr)
	}
	return &pb.FinalizeGatewayDeletionResponse{}, nil
}

func (h *gatewayGRPCHandler) ListGateways(ctx context.Context, req *pb.ListGatewaysRequest) (*pb.ListGatewaysResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)

	listArgs := &services.ListArguments{
		Page: int(page),
		Size: int64(size),
	}

	// A managed-cluster control-plane sets cluster_id to its own identity so it
	// only ever lists the gateways it is responsible for provisioning. Filtering
	// server-side keeps foreign gateways off the wire entirely (see WatchGateways,
	// which applies the same cooperative scoping to the event stream).
	//
	// Validate before interpolating into the search DSL: cluster_id is
	// request-supplied, so an unvalidated value (e.g. one containing a quote)
	// could break the filter parse or broaden it. This applies the same field
	// contract the create/update paths enforce on cluster_id.
	if clusterID := req.GetClusterId(); clusterID != "" {
		if err := grpcutil.ValidateStringField("cluster_id", clusterID, false); err != nil {
			return nil, err
		}
		listArgs.Search = fmt.Sprintf("cluster_id = '%s'", clusterID)
	}

	// repository_id is the declarative import reconciler's Repository-scoped read:
	// it restricts the list to gateways owned by that Repository so the reconciler
	// can enumerate and prune them. Validate before interpolating into the search DSL
	// for the same reason cluster_id is validated above. The cluster caller binding
	// exemption that lets this read span clusters is decided in pkg/rbac.
	if repositoryID := req.GetRepositoryId(); repositoryID != "" {
		if err := grpcutil.ValidateStringField("repository_id", repositoryID, false); err != nil {
			return nil, err
		}
		clause := fmt.Sprintf("repository_id = '%s'", repositoryID)
		if listArgs.Search != "" {
			listArgs.Search += " and " + clause
		} else {
			listArgs.Search = clause
		}
	}

	var gateways []Gateway
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &gateways)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	items := make([]*pb.Gateway, len(gateways))
	for i, d := range gateways {
		items[i] = gatewayToProto(&d)
	}

	return &pb.ListGatewaysResponse{
		Items:    items,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *gatewayGRPCHandler) WatchGateways(req *pb.WatchGatewaysRequest, stream grpc.ServerStreamingServer[pb.WatchGatewaysResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	// clusterFilter, when set, scopes this stream to a single managed cluster.
	// The broker fans EVERY gateway out to EVERY subscriber, so without this a
	// control plane would receive (and could act on) other clusters' gateways.
	// For a caller whose JWT subject is a registered ManagedCluster, the gRPC
	// RBAC interceptor has already required cluster_id to equal that cluster's
	// id before this handler subscribes (pkg/rbac cluster caller binding), so
	// the filter is enforced, not cooperative, for control planes.
	clusterFilter := req.GetClusterId()

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchGatewaysResponse {
		return &pb.WatchGatewaysResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchGateways subscriber connected", "subscriber_id", sub.ID)

	// Flush the stream header now that the subscription is live. This turns opening
	// the stream into a real subscription handshake: a client that blocks on the
	// response header (the control-plane watcher does) knows no event can be missed
	// once Header() returns, and can then safely LIST to seed its state without a
	// list-watch gap. Sending an empty header is a no-op for clients that ignore it.
	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchGateways heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchGateways subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}

			if evt.Source != "Gateways" {
				continue
			}

			watchEvent := &pb.WatchGatewaysResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}

			if evt.EventType == api.DeleteEventType {
				gateway, svcErr := h.service.GetUnscoped(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchGateways failed to load soft-deleted gateway", "resource_id", evt.SourceID, "error", svcErr)
					// When a cluster filter is set we cannot attribute an
					// unloadable delete to a cluster, so we must not leak it to a
					// scoped subscriber. Skip it; the spoke's namespace GC still
					// reaps the orphaned namespace.
					if clusterFilter != "" {
						continue
					}
				} else {
					if clusterFilter != "" && gateway.ClusterId != clusterFilter {
						continue
					}
					watchEvent.Gateway = gatewayToProto(gateway)
				}
			} else {
				gateway, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchGateways failed to load gateway", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				if clusterFilter != "" && gateway.ClusterId != clusterFilter {
					continue
				}
				watchEvent.Gateway = gatewayToProto(gateway)
			}

			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchGateways send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
