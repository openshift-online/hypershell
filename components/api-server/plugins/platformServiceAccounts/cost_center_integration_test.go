package platformServiceAccounts_test

import (
	"context"
	"testing"

	. "github.com/onsi/gomega"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	psa "github.com/openshift-online/hypershell/components/api-server/plugins/platformServiceAccounts"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// series returns the label sets of one metric family from the default registry.
func series(name string) []map[string]string {
	families, err := prometheus.DefaultGatherer.Gather()
	Expect(err).NotTo(HaveOccurred())
	var out []map[string]string
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			out = append(out, labelsOf(metric))
		}
	}
	return out
}

func labelsOf(metric *dto.Metric) map[string]string {
	labels := map[string]string{}
	for _, pair := range metric.GetLabel() {
		labels[pair.GetName()] = pair.GetValue()
	}
	Expect(metric.GetGauge().GetValue()).To(Equal(1.0))
	return labels
}

func costCentersOf(ownerID string) []string {
	var centers []string
	for _, labels := range series("hypershell_platform_service_account_info") {
		Expect(labels).To(HaveLen(2), "only owner_id and cost_center")
		if labels["owner_id"] == ownerID {
			centers = append(centers, labels["cost_center"])
		}
	}
	return centers
}

// Verifies: PLAT-PSA-14.01, PLAT-PSA-14.02, PLAT-PSA-14.03
func TestCostCenterMetricFollowsTheDatabase(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	env := environments.Environment()
	psa.RegisterCostCenterMetrics(&env.Database.SessionFactory)
	_ = gateways.Service(&env.Services) // registers the billing-owner metric
	dana := w.human("psa-cc-dana", true)

	costCenter := "cc-1042"
	created, problem := w.service.Create(ctx, dana, psa.CreateInput{Name: "cc-fleet-bot", CostCenter: &costCenter})
	Expect(problem).To(BeNil())
	account := created.Account
	accountUser := *account.UserID

	// The account owns gw-auto, as the gateway create path does for its caller.
	gatewayID := w.gateway("gw-cc-auto")
	Expect(w.bindings.CreateGatewayOwnerBinding(ctx, accountUser, gatewayID)).To(Succeed())

	// 14.01: the billing owner of gw-auto is the account user.
	var billingOwner string
	for _, labels := range series("hypershell_gateway_billing_owner_info") {
		if labels["gateway_id"] == gatewayID {
			billingOwner = labels["owner_id"]
		}
	}
	Expect(billingOwner).To(Equal(accountUser))

	// 14.02: the cost-center series joins on the same owner_id.
	Expect(costCentersOf(billingOwner)).To(Equal([]string{"cc-1042"}))

	// 14.03: an owner changes the cost center; the next scrape follows.
	next := "cc-2000"
	_, problem = w.service.Update(ctx, dana, account.ID, psa.UpdateInput{CostCenter: &next})
	Expect(problem).To(BeNil())
	Expect(costCentersOf(accountUser)).To(Equal([]string{"cc-2000"}))

	// A cleared cost center emits no series.
	empty := ""
	_, problem = w.service.Update(ctx, dana, account.ID, psa.UpdateInput{CostCenter: &empty})
	Expect(problem).To(BeNil())
	Expect(costCentersOf(accountUser)).To(BeEmpty())
}
