package platformServiceAccounts

import (
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
)

// NewImportGRPCHandlerForTest returns the import write path handler over svc,
// for the integration tests of PLAT-PSA-28.
func NewImportGRPCHandlerForTest(svc Service) pb.PlatformServiceAccountServiceServer {
	return newImportGRPCHandler(func() (*importService, error) { return newImportService(svc) })
}
