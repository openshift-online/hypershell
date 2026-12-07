// Package directory reads the Keycloak realm directory projection that the
// control plane maintains (GTW-ACC-09). The gateway access facade and the
// PlatformServiceAccount owners API both use it, so it lives outside either
// plugin and neither plugin imports the other (PLAT-PSA-21, PLAT-PSA-22).
package directory

import (
	"context"
	"errors"
	"log"
	"os"
)

// SearchLimit caps the candidates of one directory search. Every directory
// search endpoint uses the same cap (GTW-ACC-09, PLAT-PSA-21).
const SearchLimit = 50

// User is a candidate from the Keycloak realm directory projection.
// Subject is the Keycloak user's `sub` (its user UUID).
type User struct {
	Username string
	Name     string
	Email    string
	Subject  string
}

// Resolver serves the Keycloak realm directory projection maintained by the
// control plane. The API server never reads the Keycloak admin Secret; it reads
// this projection. Search backs the console pickers; Resolve re-validates a
// chosen identity against the realm at write time (GTW-ACC-04, PLAT-PSA-22).
type Resolver interface {
	// Search returns realm candidates whose username or name match query
	// (case-insensitive substring), bounded by limit.
	Search(ctx context.Context, query string, limit int) ([]User, error)
	// Resolve returns the realm user for an exact username. found is false when
	// no such user exists in the realm.
	Resolve(ctx context.Context, username string) (user User, found bool, err error)
	ResolveMany(ctx context.Context, usernames []string) ([]User, error)
}

// ErrUnavailable is returned by the unconfigured resolver so callers can
// surface a clear "directory not available" error rather than a nil panic.
var ErrUnavailable = errors.New("keycloak directory projection is not configured")

// ErrSearchFailed wraps a failed search of a configured directory.
var ErrSearchFailed = errors.New("directory search failed")

// Search runs one directory search with the shared cap and returns the
// candidates in the order the directory returned them. The error is
// ErrUnavailable when no directory is configured and wraps ErrSearchFailed for
// any other failure; callers map both to 503 Service Unavailable.
func Search(ctx context.Context, resolver Resolver, query string) ([]User, error) {
	if resolver == nil {
		return nil, ErrUnavailable
	}
	candidates, err := resolver.Search(ctx, query, SearchLimit)
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			return nil, ErrUnavailable
		}
		return nil, errors.Join(ErrSearchFailed, err)
	}
	if candidates == nil {
		candidates = []User{}
	}
	return candidates, nil
}

// override, when set, is the resolver FromEnvironment returns. Tests install a
// fake here.
var override Resolver

// SetOverride installs the resolver that FromEnvironment returns. Pass nil to
// remove it.
func SetOverride(r Resolver) { override = r }

// FromEnvironment builds the directory resolver for the running environment.
// Until a control-plane-backed resolver is configured, directory reads fail
// loudly with ErrUnavailable rather than silently resolving nothing.
func FromEnvironment() Resolver {
	if override != nil {
		return override
	}
	// The directory projection rides the same in-cluster control-plane channel as
	// the service-account provisioner, so it reuses that address.
	address := os.Getenv("HYPERSHELL_SERVICE_ACCOUNT_PROVISIONER_ADDR")
	if address == "" {
		return Unconfigured{}
	}
	resolver, err := newGRPCResolver(address)
	if err != nil {
		log.Printf("WARN keycloak directory resolver is not available: %v", err)
		return Unconfigured{}
	}
	return resolver
}

// Unconfigured is used when no control-plane directory endpoint is
// configured. It fails loudly rather than silently resolving nothing.
type Unconfigured struct{}

func (Unconfigured) Search(context.Context, string, int) ([]User, error) {
	return nil, ErrUnavailable
}

func (Unconfigured) Resolve(context.Context, string) (User, bool, error) {
	return User{}, false, ErrUnavailable
}

func (Unconfigured) ResolveMany(context.Context, []string) ([]User, error) {
	return nil, ErrUnavailable
}
