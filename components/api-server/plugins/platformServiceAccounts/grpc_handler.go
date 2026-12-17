package platformServiceAccounts

import (
	"context"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server/grpcutil"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// importGRPCHandler serves hypershell.v1.PlatformServiceAccountService, the
// import write path of imported accounts (PLAT-PSA-28). The gRPC authorizer
// admits only the control-plane import identity with the
// x-hypershell-import-repository-id metadata of an existing Repository.
type importGRPCHandler struct {
	pb.UnimplementedPlatformServiceAccountServiceServer
	locate func() (*importService, error)
}

func newImportGRPCHandler(locate func() (*importService, error)) pb.PlatformServiceAccountServiceServer {
	return &importGRPCHandler{locate: locate}
}

func (h *importGRPCHandler) service() (*importService, error) {
	svc, err := h.locate()
	if err != nil || svc == nil {
		return nil, status.Error(codes.Unavailable, "platform service-account import is not available")
	}
	return svc, nil
}

// grpcError returns a nil error interface for a nil refusal.
func grpcError(problem *importError) error {
	if problem == nil {
		return nil
	}
	return problem
}

func (h *importGRPCHandler) ListPlatformServiceAccounts(ctx context.Context, req *pb.ListPlatformServiceAccountsRequest) (*pb.ListPlatformServiceAccountsResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	page, size := grpcutil.NormalizePagination(req.GetPage(), req.GetSize())
	accounts, total, problem := svc.List(ctx, int(page), int(size))
	if problem != nil {
		return nil, grpcError(problem)
	}
	items := make([]*pb.PlatformServiceAccount, 0, len(accounts))
	for i := range accounts {
		items = append(items, accountToProto(&accounts[i]))
	}
	return &pb.ListPlatformServiceAccountsResponse{
		Items: items, Metadata: &pb.ListMeta{Page: page, Size: size, Total: int32(total)},
	}, nil
}

func (h *importGRPCHandler) GetPlatformServiceAccount(ctx context.Context, req *pb.GetPlatformServiceAccountRequest) (*pb.GetPlatformServiceAccountResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	account, problem := svc.Get(ctx, req.GetId())
	if problem != nil {
		return nil, grpcError(problem)
	}
	return &pb.GetPlatformServiceAccountResponse{PlatformServiceAccount: accountToProto(account)}, nil
}

func (h *importGRPCHandler) CreatePlatformServiceAccount(ctx context.Context, req *pb.CreatePlatformServiceAccountRequest) (*pb.CreatePlatformServiceAccountResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	account, problem := svc.Create(ctx, importDeclaration{
		Name: req.GetName(), Description: req.Description, CostCenter: req.CostCenter,
		Owners: append([]string(nil), req.GetOwners()...), FederatedCredentials: credentialsFromProto(req.GetFederatedCredentials()),
		SourcePath: req.SourcePath,
	})
	if problem != nil {
		return nil, grpcError(problem)
	}
	return &pb.CreatePlatformServiceAccountResponse{PlatformServiceAccount: accountToProto(account)}, nil
}

func (h *importGRPCHandler) UpdatePlatformServiceAccount(ctx context.Context, req *pb.UpdatePlatformServiceAccountRequest) (*pb.UpdatePlatformServiceAccountResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	account, problem := svc.Update(ctx, req.GetId(), importDeclaration{
		Description: req.Description, CostCenter: req.CostCenter,
		Owners: append([]string(nil), req.GetOwners()...), FederatedCredentials: credentialsFromProto(req.GetFederatedCredentials()),
		SourcePath: req.SourcePath,
	})
	if problem != nil {
		return nil, grpcError(problem)
	}
	return &pb.UpdatePlatformServiceAccountResponse{PlatformServiceAccount: accountToProto(account)}, nil
}

func (h *importGRPCHandler) DeletePlatformServiceAccount(ctx context.Context, req *pb.DeletePlatformServiceAccountRequest) (*pb.DeletePlatformServiceAccountResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	if problem := svc.Delete(ctx, req.GetId()); problem != nil {
		return nil, grpcError(problem)
	}
	return &pb.DeletePlatformServiceAccountResponse{}, nil
}

func (h *importGRPCHandler) DisablePlatformServiceAccount(ctx context.Context, req *pb.DisablePlatformServiceAccountRequest) (*pb.DisablePlatformServiceAccountResponse, error) {
	svc, err := h.service()
	if err != nil {
		return nil, err
	}
	account, problem := svc.Disable(ctx, req.GetId())
	if problem != nil {
		return nil, grpcError(problem)
	}
	return &pb.DisablePlatformServiceAccountResponse{PlatformServiceAccount: accountToProto(account)}, nil
}
