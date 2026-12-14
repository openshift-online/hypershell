package platformServiceAccounts

import (
	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	pkgserver "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"
)

// NewImportGRPCHandlerForTest returns the import write path handler over svc,
// for the integration tests of PLAT-PSA-28.
func NewImportGRPCHandlerForTest(svc Service) pb.PlatformServiceAccountServiceServer {
	return newImportGRPCHandler(func() (*importService, error) { return newImportService(svc) })
}

// NewIdentityGRPCHandlerForTest returns the identity reconciler handler over
// svc and broker, for the integration tests of PLAT-PSA-29.
func NewIdentityGRPCHandlerForTest(svc Service, broker func() *pkgserver.EventBroker) pb.PlatformServiceAccountIdentityServiceServer {
	return newIdentityGRPCHandler(func() (*identityService, error) { return newIdentityService(svc) }, broker)
}
