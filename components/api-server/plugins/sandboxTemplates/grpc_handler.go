package sandboxTemplates

import (
	"context"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	pkgrbac "github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type sandboxTemplateGRPCHandler struct {
	pb.UnimplementedSandboxTemplateServiceServer
	service    SandboxTemplateService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewSandboxTemplateGRPCHandler(svc SandboxTemplateService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.SandboxTemplateServiceServer {
	return &sandboxTemplateGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

func (h *sandboxTemplateGRPCHandler) GetSandboxTemplate(ctx context.Context, req *pb.GetSandboxTemplateRequest) (*pb.GetSandboxTemplateResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	item, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.GetSandboxTemplateResponse{SandboxTemplate: sandboxTemplateToProto(item)}, nil
}

func (h *sandboxTemplateGRPCHandler) CreateSandboxTemplate(ctx context.Context, req *pb.CreateSandboxTemplateRequest) (*pb.CreateSandboxTemplateResponse, error) {
	if err := grpcutil.ValidateStringField("name", req.Name, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("image", req.Image, true); err != nil {
		return nil, err
	}
	// PLAT-DATA-11 source path: only an import write sets it, from the request;
	// an invalid path is refused before anything is written.
	sourcePath, pathErr := pkgrbac.ImportSourcePath(ctx, req.SourcePath, nil)
	if pathErr != nil {
		return nil, pathErr
	}
	item := &SandboxTemplate{
		Name:            req.Name,
		Image:           req.Image,
		NamePrefix:      req.NamePrefix,
		Policy:          req.Policy,
		RepositoryId:    pkgrbac.ImportOwnershipMark(ctx),     // import ownership set server-side; a client-supplied repository_id is ignored
		SourceCommitSha: pkgrbac.ImportSourceCommit(ctx, nil), // PLAT-DATA-11 source commit, from the import metadata only
		SourcePath:      sourcePath,
	}
	created, svcErr := h.service.Create(ctx, item)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.CreateSandboxTemplateResponse{SandboxTemplate: sandboxTemplateToProto(created)}, nil
}

func (h *sandboxTemplateGRPCHandler) UpdateSandboxTemplate(ctx context.Context, req *pb.UpdateSandboxTemplateRequest) (*pb.UpdateSandboxTemplateResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	found, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if err := pkgrbac.EnforceImportOwnership(ctx, found.RepositoryId); err != nil {
		return nil, err
	}
	// PLAT-DATA-11 source commit: an import write stores its metadata commit (nil
	// for a legacy import); a non-import write keeps the stored value.
	found.SourceCommitSha = pkgrbac.ImportSourceCommit(ctx, found.SourceCommitSha)
	// PLAT-DATA-11 source path: an import write stores the request's path (validated
	// before any write); a non-import write ignores it and keeps the stored value.
	sourcePath, pathErr := pkgrbac.ImportSourcePath(ctx, req.SourcePath, found.SourcePath)
	if pathErr != nil {
		return nil, pathErr
	}
	found.SourcePath = sourcePath
	if req.Name != nil {
		found.Name = *req.Name
	}
	if req.Image != nil {
		found.Image = *req.Image
	}
	if req.NamePrefix != nil {
		found.NamePrefix = req.NamePrefix
	}
	if req.Policy != nil {
		found.Policy = req.Policy
	}
	updated, svcErr := h.service.Replace(ctx, found)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.UpdateSandboxTemplateResponse{SandboxTemplate: sandboxTemplateToProto(updated)}, nil
}

func (h *sandboxTemplateGRPCHandler) DeleteSandboxTemplate(ctx context.Context, req *pb.DeleteSandboxTemplateRequest) (*pb.DeleteSandboxTemplateResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	found, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	if found == nil {
		return nil, status.Errorf(codes.NotFound, "sandbox template %s not found", req.Id)
	}
	if err := pkgrbac.EnforceImportOwnership(ctx, found.RepositoryId); err != nil {
		return nil, err
	}
	if svcErr = h.service.Delete(ctx, req.Id); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteSandboxTemplateResponse{}, nil
}

func (h *sandboxTemplateGRPCHandler) ListSandboxTemplates(ctx context.Context, req *pb.ListSandboxTemplatesRequest) (*pb.ListSandboxTemplatesResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size)}

	var items []SandboxTemplate
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	out := make([]*pb.SandboxTemplate, len(items))
	for i := range items {
		out[i] = sandboxTemplateToProto(&items[i])
	}
	return &pb.ListSandboxTemplatesResponse{
		Items:    out,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *sandboxTemplateGRPCHandler) WatchSandboxTemplates(_ *pb.WatchSandboxTemplatesRequest, stream grpc.ServerStreamingServer[pb.WatchSandboxTemplatesResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchSandboxTemplatesResponse {
		return &pb.WatchSandboxTemplatesResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchSandboxTemplates subscriber connected", "subscriber_id", sub.ID)

	// Flush the header once the subscription is live so a client can seed its
	// state with a LIST without a list-watch gap (see gateways WatchGateways).
	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchSandboxTemplates heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchSandboxTemplates subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != sandboxTemplateEventSource {
				continue
			}

			watchEvent := &pb.WatchSandboxTemplatesResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}
			// A delete event carries only the id: the row is soft-deleted and the
			// import reconciler needs just the id to prune. A create/update loads
			// and sends the current object.
			if evt.EventType != api.DeleteEventType {
				item, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchSandboxTemplates failed to load sandbox template", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				watchEvent.SandboxTemplate = sandboxTemplateToProto(item)
			}
			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchSandboxTemplates send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
