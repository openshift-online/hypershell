package repositories

import (
	"context"
	"slices"

	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/api-server/plugins/roleBindings"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// caller is the identity of a REST caller for the access rules of
// PLAT-DATA-41.
type caller struct {
	username string
	admin    bool
}

// accessResolver resolves the caller of a REST request. A nil resolver means
// that RBAC is not enforced (authentication off): the caller then has
// platform:admin rights, as the middleware gate allows every request.
type accessResolver struct {
	bindings rbac.RoleBindingLookup
}

func newAccessResolver(envServices *environments.Services) *accessResolver {
	if !rbac.Enforced() || envServices == nil {
		return nil
	}
	return &accessResolver{bindings: roleBindings.Service(envServices)}
}

func (a *accessResolver) resolve(ctx context.Context) (caller, *errors.ServiceError) {
	c := caller{username: callerUsername(ctx)}
	if a == nil {
		c.admin = true
		return c, nil
	}
	userID := rbac.GetUserIDFromContext(ctx)
	if userID == "" || c.username == "" {
		return caller{}, errors.Forbidden("no authenticated caller identity")
	}
	if a.bindings == nil {
		return caller{}, errors.GeneralError("repository authorization is unavailable")
	}
	bindings, err := a.bindings.FindBindingsByUserID(ctx, userID)
	if err != nil {
		return caller{}, errors.GeneralError("unable to resolve caller access: %s", err)
	}
	c.admin = rbac.IsPlatformAdmin(bindings)
	return c, nil
}

func (c caller) isOwner(r *Repository) bool {
	return c.username != "" && slices.Contains(repoverify.ParseOwners(r.Owners), c.username)
}

func (c caller) isRegistrant(r *Repository) bool {
	return c.username != "" && c.username == r.Registrant
}

// sees reports whether r is visible to the caller: the registrant, an
// owner, or a platform:admin (PLAT-DATA-41, "Visible registrations"). No
// other role makes a registration visible.
func (c caller) sees(r *Repository) bool {
	return c.admin || visibleWithoutAdmin(c.username, r)
}

// visibleWithoutAdmin reports whether username is the registrant of r or one
// element of its owners. Both comparisons are exact, byte for byte: "bob"
// does not match the owner "bobby". An empty username matches nothing, so a
// registration with an empty registrant and no owners (PLAT-DATT-01) is
// visible only to a platform:admin.
func visibleWithoutAdmin(username string, r *Repository) bool {
	if username == "" || r == nil {
		return false
	}
	return username == r.Registrant || slices.Contains(repoverify.ParseOwners(r.Owners), username)
}

// canPatch: an owner or a platform:admin (PLAT-DATA-41).
func (c caller) canPatch(r *Repository) bool { return c.admin || c.isOwner(r) }

// canRequestVerification: an owner, the registrant, or a platform:admin.
func (c caller) canRequestVerification(r *Repository) bool {
	return c.admin || c.isOwner(r) || c.isRegistrant(r)
}

// canDelete: an owner or a platform:admin; the registrant only while the
// registration has no owners.
func (c caller) canDelete(r *Repository) bool {
	if c.admin || c.isOwner(r) {
		return true
	}
	return c.isRegistrant(r) && len(repoverify.ParseOwners(r.Owners)) == 0
}

// seesChallenge: the registrant or an owner (PLAT-DATA-41, "Challenge
// visibility"); a platform:admin also while the registration has an empty
// registrant and no owners (PLAT-DATT-01).
func (c caller) seesChallenge(r *Repository) bool {
	if c.isRegistrant(r) || c.isOwner(r) {
		return true
	}
	return c.admin && r.Registrant == "" && len(repoverify.ParseOwners(r.Owners)) == 0
}
