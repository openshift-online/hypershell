package gateways_test

import (
	"fmt"
	"net/http"
	"testing"

	. "github.com/onsi/gomega"
	"gopkg.in/resty.v1"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// A bundle with correct PEM markers around something that is not a certificate
// is rejected on create and update, and the stored bundle stays as it was.
// Verifies: OSG-ACA-01.03
func TestGatewayRejectsUnparseableAdditionalCABundle(t *testing.T) {
	h, client := test.RegisterIntegration(t)

	ctx := h.NewAuthenticatedContext(h.NewRandAccount())
	registerTestCluster(t)
	request := func(body map[string]any) *resty.Request {
		return resty.R().
			SetHeader("Content-Type", "application/json").
			SetHeader("Authorization", fmt.Sprintf("Bearer %s", ctx.Value(openapi.ContextAccessToken))).
			SetBody(body)
	}
	const junk = "-----BEGIN CERTIFICATE-----\nbm90LWEtY2VydA==\n-----END CERTIFICATE-----\n"
	expectRejected := func(resp *resty.Response, err error) {
		t.Helper()
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.StatusCode()).To(Equal(http.StatusBadRequest))
		Expect(string(resp.Body())).To(ContainSubstring("additional_ca_bundle certificate 1 is not a valid X.509 certificate"))
		Expect(string(resp.Body())).NotTo(ContainSubstring("bm90LWEtY2VydA"))
	}

	placement := map[string]any{"selector": managedGatewayCreateRequest("x").Placement.Selector}
	expectRejected(request(map[string]any{
		"name": "junk-ca", "placement": placement, "additional_ca_bundle": junk,
	}).Post(h.RestURL("/gateways")))
	expectNoGatewayNamed(ctx, client, "junk-ca")

	input := managedGatewayCreateRequest("good-ca")
	input.SetAdditionalCaBundle(gateways.TestAdditionalCACertificate)
	created, _, err := client.DefaultAPI.CreateGateway(ctx).GatewayCreateRequest(input).Execute()
	Expect(err).NotTo(HaveOccurred())

	expectRejected(request(map[string]any{"additional_ca_bundle": junk}).
		Patch(h.RestURL("/gateways/" + created.GetId())))
	stored, _, err := client.DefaultAPI.GetGateway(ctx, created.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(stored.GetAdditionalCaBundle()).To(Equal(gateways.TestAdditionalCACertificate))
}
