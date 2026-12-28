package rbac

import pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"

// controlPlaneOnlyServices are the gRPC services that only a registered
// control-plane identity may call. PlatformServiceAccountIdentityService feeds
// the identity reconciler of imported platform service accounts (PLAT-PSA-29,
// SEC-RBAC-09): a user caller, a platform:admin included, and a
// bootstrap-allowlisted account that is not a registered control plane are
// refused on every method. Unlike importOnlyServices, these calls carry no
// reconciled-Repository metadata.
var controlPlaneOnlyServices = map[string]struct{}{
	"PlatformServiceAccountIdentityService": {},
}

// IsControlPlaneOnlyMethod reports whether fullMethod belongs to a service that
// only a registered control-plane identity may call (controlPlaneOnlyServices).
func IsControlPlaneOnlyMethod(fullMethod string) bool {
	service, _, ok := splitHypershellMethod(fullMethod)
	if !ok {
		return false
	}
	_, only := controlPlaneOnlyServices[service]
	return only
}

// IsCITrustDeletionCall reports whether the call is one of the control plane's
// CITrust deletion calls (PLAT-CITR-29): ListPendingCITrustRevocations,
// FinalizeCITrustDeletion, or GetCITrust with include_deleted. Only a
// registered control-plane identity may make them; a user caller, a
// platform:admin included, and a bootstrap-allowlisted account that is not a
// registered control plane are refused (SEC-RBAC-27).
func IsCITrustDeletionCall(fullMethod string, req interface{}) bool {
	service, method, ok := splitHypershellMethod(fullMethod)
	if !ok || service != "CITrustService" {
		return false
	}
	switch method {
	case "ListPendingCITrustRevocations", "FinalizeCITrustDeletion":
		return true
	case "GetCITrust":
		r, isGet := req.(*pb.GetCITrustRequest)
		// An unexpected request type is treated as a deletion call, so it is
		// refused rather than read without the include_deleted check.
		return !isGet || r.GetIncludeDeleted()
	}
	return false
}
