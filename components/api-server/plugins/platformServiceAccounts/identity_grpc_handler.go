package platformServiceAccounts

import (
	"context"
	"log/slog"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/watchheartbeat"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// identityGRPCHandler serves hypershell.v1.PlatformServiceAccountIdentityService
// (PLAT-PSA-29). The gRPC authorizer admits only a registered control-plane
// identity (SEC-RBAC-09). No message carries a secret or a token.
type identityGRPCHandler struct {
	pb.UnimplementedPlatformServiceAccountIdentityServiceServer
	locate     func() (*identityService, error)
	brokerFunc func() *pkgserver.EventBroker
}

func newIdentityGRPCHandler(locate func() (*identityService, error), brokerFunc func() *pkgserver.EventBroker) pb.PlatformServiceAccountIdentityServiceServer {
	return &identityGRPCHandler{locate: locate, brokerFunc: brokerFunc}
}

func (h *identityGRPCHandler) service() (*identityService, error) {
	svc, err := h.locate()
	if err != nil || svc == nil {
		return nil, status.Error(codes.Unavailable, "platform service-account identity service is not available")
	}
	return svc, nil
}

func (h *identityGRPCHandler) ListImportedPlatformServiceAccounts(ctx context.Context, req *pb.ListImportedPlatformServiceAccountsRequest) (*pb.ListImportedPlatformServiceAccountsResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	page, size := grpcutil.NormalizePagination(req.GetPage(), req.GetSize())
	accounts, total, err := svc.List(ctx, int(page), int(size))
	if err != nil {
		slog.ErrorContext(ctx, "imported platform service accounts could not be listed", "error", err)
		return nil, status.Error(codes.Internal, "the request could not be completed")
	}
	items := make([]*pb.ImportedPlatformServiceAccount, 0, len(accounts))
	for i := range accounts {
		items = append(items, ImportedAccountToProto(&accounts[i]))
	}
	return &pb.ListImportedPlatformServiceAccountsResponse{
		Items: items, Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(total)},
	}, nil
}

func (h *identityGRPCHandler) WatchImportedPlatformServiceAccounts(_ *pb.WatchImportedPlatformServiceAccountsRequest, stream grpc.ServerStreamingServer[pb.WatchImportedPlatformServiceAccountsResponse]) error {
	svc, err := h.service()
	if err != nil {
		return err
	}
	var broker *pkgserver.EventBroker
	if h.brokerFunc != nil {
		broker = h.brokerFunc()
	}
	if broker == nil {
		return status.Error(codes.Unavailable, "event broker not available")
	}

	ctx := stream.Context()
	// Send heartbeats on an opted-in stream (CTRL-WHB-02, CTRL-WHB-03). Every
	// frame sent on stream restarts the heartbeat timer.
	hb := watchheartbeat.Wrap(stream, func() *pb.WatchImportedPlatformServiceAccountsResponse {
		return &pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_HEARTBEAT}
	})
	defer hb.Stop()
	stream = hb

	sub, err := broker.Subscribe(ctx)
	if err != nil {
		return status.Errorf(codes.Unavailable, "failed to subscribe: %v", err)
	}
	slog.DebugContext(ctx, "WatchImportedPlatformServiceAccounts subscriber connected", "subscriber_id", sub.ID)

	// The header marks the subscription as live, so a client can list after
	// it without a list-watch gap.
	if err := stream.SendHeader(nil); err != nil {
		return status.Errorf(codes.Unavailable, "failed to send watch header: %v", err)
	}

	for {
		select {
		case <-hb.C():
			// A heartbeat does no database, broker, or scope work (CTRL-WHB-04).
			if err := hb.SendHeartbeat(); err != nil {
				slog.DebugContext(ctx, "WatchImportedPlatformServiceAccounts heartbeat send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		case <-ctx.Done():
			slog.DebugContext(ctx, "WatchImportedPlatformServiceAccounts subscriber disconnected", "subscriber_id", sub.ID)
			return nil
		case evt, ok := <-sub.Events:
			if !ok {
				return nil
			}
			if evt.Source != EventSource {
				continue
			}
			var account *PlatformServiceAccount
			var loadErr error
			if evt.EventType == api.DeleteEventType {
				// The account as it was before the delete (STD-RCON-07).
				account, loadErr = svc.GetUnscoped(ctx, evt.SourceID)
			} else {
				account, loadErr = svc.Get(ctx, evt.SourceID)
			}
			if loadErr != nil {
				slog.WarnContext(ctx, "WatchImportedPlatformServiceAccounts failed to load the account", "resource_id", evt.SourceID, "error", loadErr)
				continue
			}
			if account == nil {
				// A REST-created account, or an account deleted since the
				// event: the watch carries only imported accounts.
				continue
			}
			watchEvent := &pb.WatchImportedPlatformServiceAccountsResponse{
				Type:       pb.EventType(grpcutil.APIEventTypeToProto(evt.EventType)),
				Account:    ImportedAccountToProto(account),
				ResourceId: evt.SourceID,
			}
			if err := stream.Send(watchEvent); err != nil {
				slog.DebugContext(ctx, "WatchImportedPlatformServiceAccounts send failed", "subscriber_id", sub.ID, "error", err)
				return err
			}
		}
	}
}

func (h *identityGRPCHandler) ReportPlatformServiceAccountIdentity(ctx context.Context, req *pb.ReportPlatformServiceAccountIdentityRequest) (*pb.ReportPlatformServiceAccountIdentityResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	if req.GetCondition() == nil {
		return nil, status.Error(codes.InvalidArgument, "condition is required")
	}
	account, err := svc.Report(ctx, IdentityReport{
		ID:                 req.GetId(),
		Condition:          conditionFromProto(req.GetCondition()),
		KeycloakClientUUID: req.KeycloakClientUuid,
		Subject:            req.Subject,
	})
	if err != nil {
		return nil, err
	}
	return &pb.ReportPlatformServiceAccountIdentityResponse{Account: ImportedAccountToProto(account)}, nil
}

// ImportedAccountToProto presents an imported account to the identity
// reconciler (PLAT-PSA-29). It carries no secret and no token.
func ImportedAccountToProto(account *PlatformServiceAccount) *pb.ImportedPlatformServiceAccount {
	if account == nil {
		return nil
	}
	return &pb.ImportedPlatformServiceAccount{
		Id: account.ID, Status: account.Status, Generation: account.Generation,
		DisabledAt:       timestampOf(account.DisabledAt),
		KeycloakClientId: account.KeycloakClientID, KeycloakClientUuid: account.KeycloakClientUUID,
		Conditions: ConditionsToProto(account.Conditions),
		Subject:    account.Subject,
	}
}

// ConditionsToProto presents the conditions list; it is never nil.
func ConditionsToProto(conditions Conditions) []*pb.PlatformServiceAccountCondition {
	out := make([]*pb.PlatformServiceAccountCondition, 0, len(conditions))
	for _, condition := range conditions {
		out = append(out, &pb.PlatformServiceAccountCondition{
			Type: condition.Type, Status: condition.Status, Reason: condition.Reason, Message: condition.Message,
			LastTransitionTime: timestamppb.New(condition.LastTransitionTime),
			ObservedGeneration: condition.ObservedGeneration,
		})
	}
	return out
}

// conditionFromProto reads a reported condition. last_transition_time is set
// by the API server, so the request value is ignored.
func conditionFromProto(in *pb.PlatformServiceAccountCondition) Condition {
	return Condition{
		Type: in.GetType(), Status: in.GetStatus(), Reason: in.GetReason(), Message: in.GetMessage(),
		ObservedGeneration: in.GetObservedGeneration(),
	}
}
