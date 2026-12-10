package gatewayAccess

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/directory"
)

// DirectoryUser is a candidate from the Keycloak realm directory projection
// (GTW-ACC-09). The projection client is shared with the PlatformServiceAccount
// owners API (PLAT-PSA-21), so it lives in pkg/directory.
type DirectoryUser = directory.User

// DirectoryResolver serves the Keycloak realm directory projection maintained by
// the control plane (GTW-ACC-09). Search backs the console "Add users" picker;
// Resolve re-validates a chosen identity against the realm at grant time (GTW-ACC-04).
type DirectoryResolver = directory.Resolver

// ErrDirectoryUnavailable is returned when no directory projection is configured.
var ErrDirectoryUnavailable = directory.ErrUnavailable

// directoryResolverOverride, when set, is the resolver the access facade uses.
// Tests install a fake; when unset the facade builds the resolver from the
// environment.
var directoryResolverOverride DirectoryResolver

// SetDirectoryResolver installs the directory resolver used by the access facade.
func SetDirectoryResolver(r DirectoryResolver) { directoryResolverOverride = r }

// newDirectoryResolverFromEnvironment builds the directory resolver for the
// running environment. Until a control-plane-backed resolver is installed,
// grant-by-directory and directory search fail loudly with
// ErrDirectoryUnavailable rather than silently resolving nothing.
func newDirectoryResolverFromEnvironment() DirectoryResolver {
	if directoryResolverOverride != nil {
		return directoryResolverOverride
	}
	return directory.FromEnvironment()
}
