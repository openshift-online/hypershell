package ciProviders

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/services"
)

type ciProviderGRPCHandler struct {
	pb.UnimplementedCIProviderServiceServer
	service    CIProviderService
	generic    services.GenericService
	brokerFunc func() *pkgserver.EventBroker
}

func NewCIProviderGRPCHandler(svc CIProviderService, generic services.GenericService, brokerFunc func() *pkgserver.EventBroker) pb.CIProviderServiceServer {
	return &ciProviderGRPCHandler{service: svc, generic: generic, brokerFunc: brokerFunc}
}

func (h *ciProviderGRPCHandler) GetCIProvider(ctx context.Context, req *pb.GetCIProviderRequest) (*pb.GetCIProviderResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	item, svcErr := h.service.Get(ctx, req.Id)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out, err := ciProviderToProto(item)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &pb.GetCIProviderResponse{CiProvider: out}, nil
}

func (h *ciProviderGRPCHandler) CreateCIProvider(ctx context.Context, req *pb.CreateCIProviderRequest) (*pb.CreateCIProviderResponse, error) {
	if err := grpcutil.ValidateStringField("forge", req.Forge, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("issuer", req.Issuer, true); err != nil {
		return nil, err
	}
	if err := grpcutil.ValidateStringField("audience", req.Audience, true); err != nil {
		return nil, err
	}
	item := &CIProvider{
		Forge:    req.Forge,
		Issuer:   req.Issuer,
		JwksUrl:  req.JwksUrl,
		Audience: req.Audience,
	}
	if req.IdpAlias != nil {
		item.IdpAlias = *req.IdpAlias
	}
	created, svcErr := h.service.Create(ctx, item)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out, err := ciProviderToProto(created)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &pb.CreateCIProviderResponse{CiProvider: out}, nil
}

func (h *ciProviderGRPCHandler) UpdateCIProvider(ctx context.Context, req *pb.UpdateCIProviderRequest) (*pb.UpdateCIProviderResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	// The read-merge-write runs under a row lock and writes only the changed
	// columns, so it neither undoes a concurrent REST PATCH of idp_alias nor
	// loses a condition of a concurrent status write.
	updated, svcErr := h.service.UpdateStatus(ctx, req.Id, CIProviderStatusUpdate{
		JwksUrl:        req.JwksUrl,
		StatusIdpAlias: req.StatusIdpAlias,
		Conditions:     conditionsFromProto(req.GetConditions()),
	})
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	out, err := ciProviderToProto(updated)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &pb.UpdateCIProviderResponse{CiProvider: out}, nil
}

// mergeConditionsColumn upserts written conditions by type into the stored
// conditions column (PLAT-DATA-24) and returns the new column value, and
// whether any condition changed. An invalid condition is a validation error
// (InvalidArgument over gRPC); a stored value that does not parse is a general
// error (Internal). The error is always a *errors.ServiceError.
func mergeConditionsColumn(stored string, updates []Condition, now time.Time) (string, bool, error) {
	existing, err := decodeConditions(stored)
	if err != nil {
		return "", false, errors.GeneralError("%s", err)
	}
	merged, err := upsertConditions(existing, updates, now)
	if err != nil {
		return "", false, errors.Validation("%s", err)
	}
	encoded, err := encodeConditions(merged)
	if err != nil {
		return "", false, errors.GeneralError("%s", err)
	}
	return encoded, !conditionsEqual(existing, merged), nil
}

func (h *ciProviderGRPCHandler) DeleteCIProvider(ctx context.Context, req *pb.DeleteCIProviderRequest) (*pb.DeleteCIProviderResponse, error) {
	if err := grpcutil.ValidateRequiredID(req.Id); err != nil {
		return nil, err
	}
	if svcErr := h.service.Delete(ctx, req.Id); svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}
	return &pb.DeleteCIProviderResponse{}, nil
}

func (h *ciProviderGRPCHandler) ListCIProviders(ctx context.Context, req *pb.ListCIProvidersRequest) (*pb.ListCIProvidersResponse, error) {
	page, size := grpcutil.NormalizePagination(req.Page, req.Size)
	listArgs := &services.ListArguments{Page: int(page), Size: int64(size)}

	var items []CIProvider
	paging, svcErr := h.generic.List(ctx, "id", listArgs, &items)
	if svcErr != nil {
		return nil, grpcutil.ServiceErrorToGRPC(svcErr)
	}

	out := make([]*pb.CIProvider, len(items))
	for i := range items {
		item, err := ciProviderToProto(&items[i])
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		out[i] = item
	}
	return &pb.ListCIProvidersResponse{
		Items:    out,
		Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(paging.Total)},
	}, nil
}

func (h *ciProviderGRPCHandler) WatchCIProviders(_ *pb.WatchCIProvidersRequest, stream grpc.ServerStreamingServer[pb.WatchCIProvidersResponse]) error {
	broker := h.brokerFunc()
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchCIProvidersResponse {
		return &pb.WatchCIProvidersResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchCIProviders subscriber connected", "subscriber_id", sub.ID)

	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchCIProviders heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchCIProviders subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != ciProviderEventSource {
				continue
			}

			watchEvent := &pb.WatchCIProvidersResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				ResourceId: evt.SourceID,
			}
			if evt.EventType != api.DeleteEventType {
				item, svcErr := h.service.Get(ctx, evt.SourceID)
				if svcErr != nil {
					slog.WarnContext(ctx, "WatchCIProviders failed to load CIProvider", "resource_id", evt.SourceID, "error", svcErr)
					continue
				}
				presented, err := ciProviderToProto(item)
				if err != nil {
					slog.WarnContext(ctx, "WatchCIProviders failed to present CIProvider", "resource_id", evt.SourceID, "error", err)
					continue
				}
				watchEvent.CiProvider = presented
			}
			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchCIProviders send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}
