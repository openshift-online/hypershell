package authz_test

import (
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// enable_sandbox_updates rides the same platform:admin-only PATCH path as
// target_bundle: it opts one gateway in to OpenShell in-place sandbox updates,
// which changes the workload a stopped sandbox may run, so it is a platform
// trust decision, never a gateway-role one.

// Verifies: SEC-RBAC-36.01, SEC-RBAC-36.02, SEC-RBAC-36.04, SEC-RBAC-36.05, PLAT-DATA-48.01, PLAT-DATA-48.02, PLAT-DATA-48.03, PLAT-DATA-48.04, PLAT-DATA-48.05
func TestRESTGatewayEnableSandboxUpdatesIsPlatformAdminOnly(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newReadFixture(t, h, client)
	outsider := newPrincipal(t, h, "outsider-"+strings.ToLower(api.NewID()), realmRoles("gateway:creator"))
	id := f.gw1.GetId()
	before := getGateway(client, f.owner, id)
	Expect(before.HasEnableSandboxUpdates()).To(BeFalse())

	// Owner, viewer, and a caller with no binding may not opt in, and none of
	// their attempts advances generation.
	for _, p := range []principal{f.owner, f.viewer, outsider} {
		code, body := patchGateway(h, p, id, `{"enable_sandbox_updates":true}`)
		Expect(code).To(Equal(http.StatusForbidden), "%s must not set enable_sandbox_updates: %s", p.name, body)
	}
	after := getGateway(client, f.owner, id)
	Expect(after.GetGeneration()).To(Equal(before.GetGeneration()))
	Expect(after.HasEnableSandboxUpdates()).To(BeFalse())

	// platform:admin opts in: generation advances, observed does not.
	code, body := patchGateway(h, f.admin, id, `{"enable_sandbox_updates":true}`)
	Expect(code).To(Equal(http.StatusOK), "admin opt-in: %s", body)
	after = getGateway(client, f.owner, id)
	Expect(after.GetEnableSandboxUpdates()).To(BeTrue())
	Expect(after.GetGeneration()).To(Equal(before.GetGeneration() + 1))
	Expect(after.GetObservedGeneration()).To(Equal(before.GetObservedGeneration()))

	// Resending the stored value is a no-op.
	code, _ = patchGateway(h, f.admin, id, `{"enable_sandbox_updates":true}`)
	Expect(code).To(Equal(http.StatusOK))
	resend := getGateway(client, f.owner, id)
	Expect(resend.GetGeneration()).To(Equal(after.GetGeneration()))

	// The owner can still rename, and a rename keeps the opt-in.
	code, body = patchGateway(h, f.owner, id, `{"name":"sandbox-updates-rename"}`)
	Expect(code).To(Equal(http.StatusOK), "owner rename: %s", body)
	Expect(getGateway(client, f.owner, id).GetEnableSandboxUpdates()).To(BeTrue())

	// platform:admin disables again: false clears the stored value and advances
	// generation.
	code, body = patchGateway(h, f.admin, id, `{"enable_sandbox_updates":false}`)
	Expect(code).To(Equal(http.StatusOK), "admin disable: %s", body)
	off := getGateway(client, f.owner, id)
	Expect(off.GetEnableSandboxUpdates()).To(BeFalse())
	Expect(off.GetGeneration()).To(Equal(resend.GetGeneration() + 1))

	// A non-admin PATCH body carrying an unknown field is rejected, and a body
	// carrying only the opt-in field cannot smuggle in another platform-managed
	// field.
	code, body = patchGateway(h, f.owner, id, `{"enable_sandbox_updates":true,"phase":"Ready"}`)
	Expect(code).To(Equal(http.StatusBadRequest), "unknown field must be rejected: %s", body)
	code, body = patchGateway(h, f.admin, id, `{"phase":"Ready"}`)
	Expect(code).To(Equal(http.StatusBadRequest), "unknown field must be rejected: %s", body)
}
