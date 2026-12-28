package ciTrusts

import (
	"context"
	"log/slog"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type ciTrustGRPCHandler struct {
	pb.UnimplementedCITrustServiceServer
	service    CITrustService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
	// controlPlaneCaller reports whether the caller of a watch stream is a
	// registered control plane, the only caller whose delete events carry the
	// tombstone (SEC-RBAC-27.08). Nil, when RBAC is not enforced, admits every
	// caller as RBAC off admits the include_deleted read.
	controlPlaneCaller func(ctx context.Context) (bool, error)
}

func NewCITrustGRPCHandler(svc CITrustService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.CITrustServiceServer {
	return &ciTrustGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

func (h *ciTrustGRPCHandler) GetCITrust(ctx context.Context, req *pb.GetCITrustRequest) (*pb.GetCITrustResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	get := h.service.Get
	if req.GetIncludeDeleted() {
		// Only the control plane reaches this (SEC-RBAC-27); it reads a
		// tombstone with its revocation context (PLAT-CITR-29).
		get = h.service.GetIncludingDeleted
	}
	item, svcErr := get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetCITrustResponse{CiTrust: ciTrustToProto(item)}, nil
}

// ListPendingCITrustRevocations lists the revocation-pending tombstones of the
// requested cluster (PLAT-CITR-29). The interceptor admits only the control
// plane of that cluster (SEC-RBAC-27).
func (h *ciTrustGRPCHandler) ListPendingCITrustRevocations(ctx context.Context, req *pb.ListPendingCITrustRevocationsRequest) (*pb.ListPendingCITrustRevocationsResponse, error) {
	if strings.TrimSpace(req.GetClusterId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "cluster_id is required")
	}
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	items, total, svcErr := h.service.ListPendingRevocations(ctx, req.GetClusterId(), int(page-1)*int(size), int(size))
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out := make([]*pb.CITrust, len(items))
	for i := range items {
		out[i] = ciTrustToProto(items[i])
	}
	return &pb.ListPendingCITrustRevocationsResponse{
		Items:    out,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(total)},
	}, nil
}

// FinalizeCITrustDeletion marks a revocation-pending tombstone finalized
// (PLAT-CITR-29): a live CITrust is FAILED_PRECONDITION, an unknown id
// NOT_FOUND, and a finalized tombstone succeeds unchanged.
func (h *ciTrustGRPCHandler) FinalizeCITrustDeletion(ctx context.Context, req *pb.FinalizeCITrustDeletionRequest) (*pb.FinalizeCITrustDeletionResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	if svcErr := h.service.FinalizeDeletion(ctx, req.Id); svcErr != nil {
		if svcErr.Is404() {
			return nil, status.Errorf(codes.NotFound, "CITrust %s not found", req.Id)
		}
		if svcErr.Code == errors.ErrorConflict {
			return nil, status.Error(codes.FailedPrecondition, svcErr.Reason)
		}
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.FinalizeCITrustDeletionResponse{}, nil
}

func (h *ciTrustGRPCHandler) CreateCITrust(ctx context.Context, req *pb.CreateCITrustRequest) (*pb.CreateCITrustResponse, error) {
	if err := grpcutil.ValidateStringField("ci_provider_id", req.CiProviderId, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("gateway_id", req.GatewayId, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("role", req.Role, true); err != nil {
		return nil, err
	}
	// Imported CITrust tenancy (SEC-RBAC-26): on the declarative-import path the
	// trust may be authored ONLY on a gateway owned by the SAME reconciled
	// Repository. With no import context this is a no-op and the human HTTP path
	// (SEC-RBAC-22) is unchanged.
	if err := h.enforceImportGatewayOwnership(ctx, req.GatewayId); err != nil {
		return nil, err
	}
	// PLAT-DATA-11 source path: only an import write sets it, from the request;
	// an invalid path is refused before anything is written.
	sourcePath, pathErr := pkgrbac.ImportSourcePath(ctx, req.SourcePath, nil)
	if pathErr != nil {
		return nil, pathErr
	}
	item := &CITrust{
		Name:                req.GetName(),
		CIProviderID:        req.CiProviderId,
		GatewayID:           req.GatewayId,
		SubjectRepository:   req.SubjectRepository,
		SubjectProjectPath:  req.SubjectProjectPath,
		SubjectRef:          req.SubjectRef,
		SubjectEnvironment:  req.SubjectEnvironment,
		SubjectRefProtected: req.SubjectRefProtected,
		SubjectWorkflowRef:  req.SubjectWorkflowRef,
		SubjectEvents:       eventsFromProto(req.SubjectEvents),
		Role:                req.Role,
		// Import ownership is set server-side from trusted metadata; a client-supplied
		// repository_id is ignored so ownership cannot be forged (SEC-RBAC-26).
		RepositoryID: pkgrbac.ImportOwnershipMark(ctx),
		// PLAT-DATA-11 source commit, from the import metadata only.
		SourceCommitSha: pkgrbac.ImportSourceCommit(ctx, nil),
		SourcePath:      sourcePath,
	}
	created, svcErr := h.service.Create(ctx, item)
	if svcErr != nil {
		return nil, writeErrorToGRPC(svcErr)
	}
	return &pb.CreateCITrustResponse{CiTrust: ciTrustToProto(created)}, nil
}

func (h *ciTrustGRPCHandler) UpdateCITrust(ctx context.Context, req *pb.UpdateCITrustRequest) (*pb.UpdateCITrustResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	// clear_subject_events and subject_events contradict each other
	// (PLAT-DATA-25): refuse the request before anything is read or changed.
	if req.ClearSubjectEvents && req.SubjectEvents != nil {
		return nil, status.Error(codes.InvalidArgument, "clear_subject_events and subject_events are mutually exclusive")
	}
	found, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	// On the import path a reconciler may update ONLY a CITrust its own Repository
	// owns; a trust owned by another Repository or created directly over REST is
	// refused (SEC-RBAC-26). With no import context this is a no-op.
	if err := pkgrbac.EnforceImportOwnership(ctx, found.RepositoryID); err != nil {
		return nil, err
	}
	// PLAT-DATA-11 source commit: an import write stores its metadata commit (nil
	// for a legacy import); a non-import write (the CITrust reconciler's status
	// write-back, a human PATCH) keeps the stored value.
	found.SourceCommitSha = pkgrbac.ImportSourceCommit(ctx, found.SourceCommitSha)
	// PLAT-DATA-11 source path: an import write stores the request's path (validated
	// before any write); a non-import write ignores it and keeps the stored value.
	sourcePath, pathErr := pkgrbac.ImportSourcePath(ctx, req.SourcePath, found.SourcePath)
	if pathErr != nil {
		return nil, pathErr
	}
	found.SourcePath = sourcePath
	if pkgrbac.ImportRepositoryIDFromContext(ctx) != "" {
		// Declarative import is DESIRED STATE: the mutable subject predicate and role
		// are REPLACED wholesale with the manifest's values, so a subject field the
		// manifest omits (nil) is CLEARED rather than left stale (FINDING 1). This is
		// deliberately different from the human sparse-PATCH path below, where nil means
		// "unchanged" (SEC-RBAC-22). Status fields are platform-owned (written by the
		// CITrust reconciler's token-exchange path), so an import never touches them and
		// they stay out of the replace set.
		found.SubjectRepository = req.SubjectRepository
		found.SubjectProjectPath = req.SubjectProjectPath
		found.SubjectRef = req.SubjectRef
		found.SubjectEnvironment = req.SubjectEnvironment
		found.SubjectRefProtected = req.SubjectRefProtected
		found.SubjectWorkflowRef = req.SubjectWorkflowRef
		// The event list is replaced too: a manifest that omits events (nil,
		// or clear_subject_events) clears the stored list (PLAT-CITR-10).
		found.SubjectEvents = eventsFromProto(req.SubjectEvents)
		if req.Role != nil {
			found.Role = *req.Role
		}
		// Role is required on the import update path too, symmetric with CreateCITrust
		// (FINDING 1): a manifest that drops role reaches here as Role="" and the REPLACE
		// above would persist an empty role, silently breaking the Keycloak
		// token-exchange role mapping. Reject it instead of recording false convergence.
		if err := grpcutil.ValidateStringField("role", found.Role, true); err != nil {
			return nil, err
		}
	} else {
		// Human HTTP partial-PATCH (SEC-RBAC-22): nil means "unchanged", so a caller
		// can update one field without clearing the others.
		if req.SubjectRepository != nil {
			found.SubjectRepository = req.SubjectRepository
		}
		if req.SubjectProjectPath != nil {
			found.SubjectProjectPath = req.SubjectProjectPath
		}
		if req.SubjectRef != nil {
			found.SubjectRef = req.SubjectRef
		}
		if req.SubjectEnvironment != nil {
			found.SubjectEnvironment = req.SubjectEnvironment
		}
		if req.SubjectRefProtected != nil {
			found.SubjectRefProtected = req.SubjectRefProtected
		}
		if req.SubjectWorkflowRef != nil {
			found.SubjectWorkflowRef = req.SubjectWorkflowRef
		}
		// A set list replaces the stored list; an unset list keeps it
		// (PLAT-DATA-25). Only the declarative import may clear the list
		// (clear_subject_events, PLAT-CITR-10), the same way a REST PATCH
		// cannot set subject.events to null (PLAT-DATA-25.12).
		if req.ClearSubjectEvents {
			return nil, status.Error(codes.InvalidArgument, "clear_subject_events is set only by the declarative import; send subject_events to replace the list")
		}
		if req.SubjectEvents != nil {
			found.SubjectEvents = eventsFromProto(req.SubjectEvents)
		}
		if req.Role != nil {
			found.Role = *req.Role
		}
	}
	if req.StatusExchangeEndpoint != nil {
		found.StatusExchangeEndpoint = req.StatusExchangeEndpoint
	}
	if req.StatusWorkspace != nil {
		found.StatusWorkspace = req.StatusWorkspace
	}
	if req.StatusWorkflowHint != nil {
		found.StatusWorkflowHint = req.StatusWorkflowHint
	}
	updated, svcErr := h.service.Replace(ctx, found)
	if svcErr != nil {
		return nil, writeErrorToGRPC(svcErr)
	}
	return &pb.UpdateCITrustResponse{CiTrust: ciTrustToProto(updated)}, nil
}

func (h *ciTrustGRPCHandler) DeleteCITrust(ctx context.Context, req *pb.DeleteCITrustRequest) (*pb.DeleteCITrustResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	found, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	// On the import path a reconciler may prune ONLY a CITrust its own Repository
	// owns, so one Repository's import never deletes another Repository's or a
	// REST/hsctl-created trust (SEC-RBAC-26). With no import context this is a no-op.
	if err := pkgrbac.EnforceImportOwnership(ctx, found.RepositoryID); err != nil {
		return nil, err
	}
	if svcErr := h.service.Delete(ctx, req.Id); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteCITrustResponse{}, nil
}

// enforceImportGatewayOwnership implements the imported CITrust tenancy gate
// (SEC-RBAC-26): when the write carries a reconciled-Repository import binding, the
// referenced gateway MUST be owned by that SAME Repository (same repository_id
// ownership mark). A gateway owned by another Repository, by a human, or created
// directly over REST (nil ownership), or a missing gateway, is refused. With no
// import context the check is skipped so the human HTTP tenancy path (SEC-RBAC-22)
// is unchanged.
func (h *ciTrustGRPCHandler) enforceImportGatewayOwnership(ctx context.Context, gatewayID string) error {
	importRepositoryID := pkgrbac.ImportRepositoryIDFromContext(ctx)
	if importRepositoryID == "" {
		return nil
	}
	ownerRepositoryID, found, svcErr := h.service.GatewayRepositoryID(ctx, gatewayID)
	if svcErr != nil {
		return grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if !found || ownerRepositoryID == nil || *ownerRepositoryID != importRepositoryID {
		return status.Error(codes.PermissionDenied, "a repository import may author a CITrust only on a gateway it owns")
	}
	return nil
}

func (h *ciTrustGRPCHandler) ListCITrusts(ctx context.Context, req *pb.ListCITrustsRequest) (*pb.ListCITrustsResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	// Order by id so an update does not move a row between offset pages. A
	// delete and a create between page reads can still skip a row, so the
	// control plane confirms a multi-page read with a second read
	// (PLAT-CITR-28).
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size), OrderBy: []string{"id"}}

	var items []CITrust
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	ptrs := make([]*CITrust, len(items))
	for i := range items {
		ptrs[i] = &items[i]
	}
	if svcErr := h.service.Annotate(ctx, ptrs...); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out := make([]*pb.CITrust, len(items))
	for i := range items {
		out[i] = ciTrustToProto(&items[i])
	}
	return &pb.ListCITrustsResponse{
		Items:    out,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *ciTrustGRPCHandler) WatchCITrusts(_ *pb.WatchCITrustsRequest, stream grpc.ServerStreamingServer[pb.WatchCITrustsResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchCITrustsResponse {
		return &pb.WatchCITrustsResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchCITrusts subscriber connected", "subscriber_id", sub.ID)

	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}
	includeTombstones := h.tombstoneReader(ctx)

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchCITrusts heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchCITrusts subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != ciTrustEventSource {
				continue
			}

			watchEvent := &pb.WatchCITrustsResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}
			if evt.EventType != api.DeleteEventType {
				item, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchCITrusts failed to load CITrust", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				watchEvent.CiTrust = ciTrustToProto(item)
			} else if includeTombstones {
				// The delete event carries the tombstone with its revocation
				// context, read unscoped (PLAT-CITR-29, CTRL-WDEL-01). When the
				// read fails the event is still sent without a payload, and the
				// control plane reads the tombstone again (CTRL-WDEL-02).
				item, svcErr := h.service.GetIncludingDeleted(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchCITrusts failed to load CITrust tombstone", "resource_id", evt.SourceID, "error", svcErr)
				} else if item.IsTombstone() {
					watchEvent.CiTrust = ciTrustToProto(item)
				}
			}
			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchCITrusts send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}

// tombstoneReader reports whether the delete events of the watch stream of ctx
// carry the tombstone: only for a registered control plane, the only caller
// that may read a tombstone (SEC-RBAC-27.08). Every other caller gets a delete
// event without a payload, as before durable deletion. A failed lookup sends no
// payload; a control plane then reads the tombstone again (CTRL-WDEL-02).
func (h *ciTrustGRPCHandler) tombstoneReader(ctx context.Context) bool {
	if h.controlPlaneCaller == nil {
		return true
	}
	ok, err := h.controlPlaneCaller(ctx)
	if err != nil {
		slog.WarnContext(ctx, "WatchCITrusts could not classify the caller; delete events carry no tombstone", "error", err)
		return false
	}
	return ok
}

// writeErrorToGRPC maps a write error. A write that the repository lookup
// refuses is FailedPrecondition whose message starts with
// repository_not_registered (PLAT-DATA-42).
func writeErrorToGRPC(svcErr *errors.ServiceError) error {
	if strings.HasPrefix(svcErr.Reason, NotRegisteredReasonPrefix) {
		return status.Error(codes.FailedPrecondition, svcErr.Reason)
	}
	return grpcutil.ServiceErrorToGRPC(svcErr)
}
