package authz_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
)

// allowedPodLabels returns the gateway's stored allowlist as the REST response
// presents it, or nil when the field is absent.
func allowedPodLabels(gw *openapi.Gateway) []string {
	if len(gw.GetAllowedPodLabels()) == 0 {
		return nil
	}
	return gw.GetAllowedPodLabels()
}

// allowed_pod_labels takes target_bundle's write path: only a platform:admin
// caller may set or clear it, through REST PATCH, and a change advances
// generation so the gateway re-renders. A caller that holds a gateway binding
// but not platform:admin is refused, and an invalid list is rejected at the
// boundary.
// Verifies: PLAT-DATA-37.01, PLAT-DATA-37.02, PLAT-DATA-37.04, PLAT-DATA-37.05, SEC-RBAC-36.04, SEC-RBAC-36.05
func TestRESTGatewayAllowedPodLabelsIsPlatformAdminOnly(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newReadFixture(t, h, client)
	outsider := newPrincipal(t, h, "outsider-"+strings.ToLower(api.NewID()), realmRoles("gateway:creator"))
	id := f.gw1.GetId()
	before := getGateway(client, f.owner, id)
	Expect(allowedPodLabels(before)).To(BeNil(), "a new gateway must inherit the deployment-wide setting")

	// The gateway's owner reaches the field policy, which rejects the change and
	// names the field: the write path is platform:admin only.
	code, body := patchGateway(h, f.owner, id, `{"allowed_pod_labels":["openclaw.dev/*"]}`)
	Expect(code).To(Equal(http.StatusForbidden), "owner must not set allowed_pod_labels: %s", body)
	Expect(body).To(ContainSubstring("allowed_pod_labels"), "the rejection names the field")

	// A caller with no edit right on the gateway is refused earlier, by the
	// router's authorization gate.
	for _, p := range []principal{f.viewer, outsider} {
		code, body := patchGateway(h, p, id, `{"allowed_pod_labels":["openclaw.dev/*"]}`)
		Expect(code).To(Equal(http.StatusForbidden), "%s must not set allowed_pod_labels: %s", p.name, body)
	}
	Expect(getGateway(client, f.owner, id).GetGeneration()).To(Equal(before.GetGeneration()))

	// An invalid list and an over-long list are rejected at the boundary, naming
	// the field, and leave the stored value alone.
	for _, body := range []string{
		`{"allowed_pod_labels":["*"]}`,
		`{"allowed_pod_labels":["openclaw.dev/*","OpenClaw.dev/*"]}`,
	} {
		code, respBody := patchGateway(h, f.admin, id, body)
		Expect(code).To(Equal(http.StatusBadRequest), "invalid list %s: %s", body, respBody)
		Expect(respBody).To(ContainSubstring("allowed_pod_labels"))
	}
	Expect(allowedPodLabels(getGateway(client, f.owner, id))).To(BeNil())

	// platform:admin sets the list: generation advances, observed does not.
	code, body = patchGateway(h, f.admin, id, `{"allowed_pod_labels":[" openclaw.dev/* ","app.kubernetes.io/name","openclaw.dev/*"]}`)
	Expect(code).To(Equal(http.StatusOK), "admin set allowed_pod_labels: %s", body)
	after := getGateway(client, f.owner, id)
	Expect(allowedPodLabels(after)).To(Equal([]string{"openclaw.dev/*", "app.kubernetes.io/name"}), "trimmed and de-duplicated")
	Expect(after.GetGeneration()).To(Equal(before.GetGeneration() + 1))
	Expect(after.GetObservedGeneration()).To(Equal(before.GetObservedGeneration()))

	// Resending the same list is a no-op.
	code, _ = patchGateway(h, f.admin, id, `{"allowed_pod_labels":["openclaw.dev/*","app.kubernetes.io/name"]}`)
	Expect(code).To(Equal(http.StatusOK))
	Expect(getGateway(client, f.owner, id).GetGeneration()).To(Equal(after.GetGeneration()))

	// An empty list clears it and advances generation again, returning the
	// gateway to the deployment-wide setting.
	code, body = patchGateway(h, f.admin, id, `{"allowed_pod_labels":[]}`)
	Expect(code).To(Equal(http.StatusOK), "admin clear allowed_pod_labels: %s", body)
	cleared := getGateway(client, f.owner, id)
	Expect(allowedPodLabels(cleared)).To(BeNil())
	Expect(cleared.GetGeneration()).To(Equal(after.GetGeneration() + 1))

	// The other gateway on the control plane was never touched.
	other := getGateway(client, f.owner, f.gw2.GetId())
	Expect(allowedPodLabels(other)).To(BeNil())
	Expect(other.GetGeneration()).To(Equal(f.gw2.GetGeneration()))
}

// The list is one gateway's own state: setting it on one gateway leaves the
// other gateway's stored field and generation alone, which is what makes only
// one pod roll.
// Verifies: OSG-CORE-21.07
func TestRESTGatewayAllowedPodLabelsScopesToOneGateway(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newReadFixture(t, h, client)
	otherBefore := getGateway(client, f.owner, f.gw2.GetId())

	code, body := patchGateway(h, f.admin, f.gw1.GetId(), `{"allowed_pod_labels":["openclaw.dev/*"]}`)
	Expect(code).To(Equal(http.StatusOK), "admin set allowed_pod_labels: %s", body)

	Expect(allowedPodLabels(getGateway(client, f.owner, f.gw1.GetId()))).To(Equal([]string{"openclaw.dev/*"}))
	otherAfter := getGateway(client, f.owner, f.gw2.GetId())
	Expect(allowedPodLabels(otherAfter)).To(BeNil())
	Expect(otherAfter.GetGeneration()).To(Equal(otherBefore.GetGeneration()), fmt.Sprintf("gateway %s generation moved", f.gw2.GetId()))
}
