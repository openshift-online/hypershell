package rbac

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
