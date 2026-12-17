package authz_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/plugins/gateways"
	"github.com/openshift-online/hypershell/components/api-server/plugins/platformGatewayPolicies"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

func rolloutRows(t *testing.T, policyID string) map[string]time.Time {
	t.Helper()
	g2 := environments.Environment().Database.SessionFactory.New(context.Background())
	var rows []struct {
		GatewayID string
		UpdatedAt time.Time
	}
	Expect(g2.Raw(`SELECT gateway_id, updated_at FROM platform_gateway_policy_gateway_status WHERE policy_id = ?`, policyID).
		Scan(&rows).Error).To(Succeed())
	out := map[string]time.Time{}
	for _, r := range rows {
		out[r.GatewayID] = r.UpdatedAt
	}
	return out
}

func softDeleteGateway(t *testing.T, id string) {
	t.Helper()
	dao := gateways.NewGatewayDao(&environments.Environment().Database.SessionFactory)
	Expect(dao.Delete(context.Background(), id)).To(Succeed())
}

// Verifies: PLAT-PGP-22.01, PLAT-PGP-22.02, PLAT-PGP-22.03, PLAT-PGP-22.04, GTW-DEL-11.01, PLAT-DATA-35.01, PLAT-DATA-35.03, PLAT-PGP-23.01, PLAT-PGP-23.03, SEC-RBAC-30.05, PLAT-PGP-24.02, STD-API-02.01, STD-API-03.01
func TestPolicyRolloutEntriesTrackLiveGateways(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	spoke := registerSpoke(t, h, client)
	owner := newPrincipal(t, h, "pgr-owner-"+short(), realmRoles("gateway:creator"))
	gwG := createGateway(t, client, owner, spoke.clusterID)
	gwH := createGateway(t, client, owner, spoke.clusterID)
	gwK := createGateway(t, client, owner, spoke.clusterID)
	policyAdmin := newPrincipal(t, h, "pgr-admin-"+short(), nil)
	grantPolicyAdmin(t, h, client, policyAdmin)
	grantGatewayRole(t, client, policyAdmin, *gwG.Id, "gateway:viewer")

	p1, _, err := createPolicy(t, client, policyAdmin, "rollout-one", cpuMaxCedar)
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
	p2, _, err := createPolicy(t, client, policyAdmin, "rollout-two", cpuMaxCedar)
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))

	cp := pb.NewPlatformGatewayPolicyServiceClient(spoke.conn)
	write := func(policyID string, ids ...string) {
		entries := []*pb.PlatformGatewayPolicyGatewayStatus{}
		for _, id := range ids {
			entries = append(entries, &pb.PlatformGatewayPolicyGatewayStatus{GatewayId: id, Condition: "Applied", Revision: "rev-1", AppliedRevision: "rev-1", EffectiveMode: "audit"})
		}
		resp, err := cp.UpdatePlatformGatewayPolicyStatus(context.Background(), &pb.UpdatePlatformGatewayPolicyStatusRequest{Id: policyID, GatewayStatuses: entries})
		Expect(err).NotTo(HaveOccurred())
		Expect(resp.GetPlatformGatewayPolicy().GetGatewayStatuses()).To(BeEmpty(), "policy messages carry no rollout entries")
	}
	write(p1.GetId(), *gwG.Id, *gwH.Id, *gwK.Id)
	write(p2.GetId(), *gwG.Id)
	Expect(rolloutRows(t, p1.GetId())).To(HaveLen(3))

	// An unchanged write leaves updated_at and the policy record unchanged.
	before := rolloutRows(t, p1.GetId())
	policyBefore, _, err := client.DefaultAPI.GetPlatformGatewayPolicy(policyAdmin.rest, p1.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred())
	write(p1.GetId(), *gwG.Id)
	Expect(rolloutRows(t, p1.GetId())[*gwG.Id]).To(Equal(before[*gwG.Id]))
	policyAfter, _, err := client.DefaultAPI.GetPlatformGatewayPolicy(policyAdmin.rest, p1.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(policyAfter.GetUpdatedAt()).To(Equal(policyBefore.GetUpdatedAt()))
	Expect(policyAfter.Status.Rollout.GetTotal()).To(Equal(int32(3)))

	// The name is joined only for the gateway the caller may read, and a
	// search for an unreadable name matches nothing.
	list, _, err := client.DefaultAPI.ListPlatformGatewayPolicyGateways(policyAdmin.rest, p1.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
	Expect(list.GetTotal()).To(Equal(int32(3)))
	for _, row := range list.GetItems() {
		if row.GetGatewayId() == *gwG.Id {
			Expect(row.GetGatewayName()).To(Equal(gwG.GetName()))
		} else {
			Expect(row.HasGatewayName()).To(BeFalse())
		}
	}
	Expect(list.GetItems()[0].GetGatewayId()).To(Equal(*gwG.Id), "rows with an omitted name sort after the others")
	hidden, _, err := client.DefaultAPI.ListPlatformGatewayPolicyGateways(policyAdmin.rest, p1.GetId()).
		Search("gateway_name = '" + gwH.GetName() + "'").Execute()
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
	Expect(hidden.GetItems()).To(BeEmpty())
	_, resp, err := client.DefaultAPI.ListPlatformGatewayPolicyGateways(policyAdmin.rest, p1.GetId()).Size(101).Execute()
	Expect(err).To(HaveOccurred())
	Expect(statusOf(resp)).To(Equal(http.StatusBadRequest))

	// Deleting G removes its rows from every policy; H keeps its row.
	softDeleteGateway(t, *gwG.Id)
	Expect(rolloutRows(t, p1.GetId())).NotTo(HaveKey(*gwG.Id))
	Expect(rolloutRows(t, p1.GetId())).To(HaveKey(*gwH.Id))
	Expect(rolloutRows(t, p2.GetId())).To(BeEmpty())

	// A late write for the deleted gateway is ignored without failing H.
	write(p1.GetId(), *gwG.Id, *gwH.Id)
	Expect(rolloutRows(t, p1.GetId())).NotTo(HaveKey(*gwG.Id))

	// Excluding K removes its row in the update, and a later write is ignored.
	_, _, err = client.DefaultAPI.UpdatePlatformGatewayPolicy(policyAdmin.rest, p1.GetId()).PlatformGatewayPolicyPatchRequest(openapi.PlatformGatewayPolicyPatchRequest{
		Target: &openapi.PlatformGatewayPolicyTarget{All: openapi.PtrBool(true), Exclude: []string{*gwK.Id}},
	}).Execute()
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
	Expect(rolloutRows(t, p1.GetId())).NotTo(HaveKey(*gwK.Id))
	write(p1.GetId(), *gwK.Id)
	Expect(rolloutRows(t, p1.GetId())).NotTo(HaveKey(*gwK.Id))
	got, _, err := client.DefaultAPI.GetPlatformGatewayPolicy(policyAdmin.rest, p1.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(got.Status.Rollout.GetTotal()).To(Equal(int32(1)))

	// Impact excludes a deleted gateway's findings.
	_, err = reportFinding(t, spoke, *gwK.Id, "evt-"+short(), "rollout-two", "would_reject", time.Now().UTC())
	Expect(err).NotTo(HaveOccurred())
	softDeleteGateway(t, *gwK.Id)
	impact, _, err := client.DefaultAPI.GetPlatformGatewayPolicyEnforcementImpact(policyAdmin.rest, p2.GetId()).Execute()
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
	Expect(impact.GetAffectedGateways()).To(Equal(int32(0)))
	Expect(impact.GetTopGateways()).To(BeEmpty())
	_, _, err = client.DefaultAPI.GetPlatformGatewayPoliciesEnforcementImpact(policyAdmin.rest).Execute()
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
}

// Verifies: PLAT-DATA-35.02
func TestRolloutMigrationDropsEntriesOfDeletedGateways(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	spoke := registerSpoke(t, h, client)
	owner := newPrincipal(t, h, "pgm-owner-"+short(), realmRoles("gateway:creator"))
	live := createGateway(t, client, owner, spoke.clusterID)
	gone := createGateway(t, client, owner, spoke.clusterID)
	policyAdmin := newPrincipal(t, h, "pgm-admin-"+short(), nil)
	grantPolicyAdmin(t, h, client, policyAdmin)
	p, _, err := createPolicy(t, client, policyAdmin, "legacy-status", cpuMaxCedar)
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
	softDeleteGateway(t, *gone.Id)

	g2 := environments.Environment().Database.SessionFactory.New(context.Background())
	legacy := `{"gateways":{"` + *live.Id + `":{"gateway_id":"` + *live.Id + `","condition":"Applied","non_compliant_sandboxes":["a","b"]},` +
		`"` + *gone.Id + `":{"gateway_id":"` + *gone.Id + `","condition":"Pending"},` +
		`"never-existed":{"gateway_id":"never-existed","condition":"Applied"}}}`
	Expect(g2.Exec(`UPDATE platform_gateway_policies SET status = ?::jsonb WHERE id = ?`, legacy, p.GetId()).Error).To(Succeed())

	Expect(platformGatewayPolicies.MigrateRolloutTable(g2)).To(Succeed())
	rows := rolloutRows(t, p.GetId())
	Expect(rows).To(HaveLen(1))
	Expect(rows).To(HaveKey(*live.Id))
	var status string
	Expect(g2.Raw(`SELECT status::text FROM platform_gateway_policies WHERE id = ?`, p.GetId()).Scan(&status).Error).To(Succeed())
	Expect(status).NotTo(ContainSubstring("gateways"))

	Expect(platformGatewayPolicies.MigrateRolloutTable(g2)).To(Succeed(), "the migration is idempotent")
	Expect(rolloutRows(t, p.GetId())).To(Equal(rows))
}

// Verifies: PLAT-PGP-16.02
func TestPolicyRolloutNonCompliantCountIsStoredIndependentlyOfNames(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	spoke := registerSpoke(t, h, client)
	owner := newPrincipal(t, h, "pgnc-owner-"+short(), realmRoles("gateway:creator"))
	gw := createGateway(t, client, owner, spoke.clusterID)
	policyAdmin := newPrincipal(t, h, "pgnc-admin-"+short(), nil)
	grantPolicyAdmin(t, h, client, policyAdmin)

	policy, _, err := createPolicy(t, client, policyAdmin, "noncompliant-count", cpuMaxCedar)
	Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))

	cp := pb.NewPlatformGatewayPolicyServiceClient(spoke.conn)
	write := func(count int32, names []string) {
		_, err := cp.UpdatePlatformGatewayPolicyStatus(context.Background(), &pb.UpdatePlatformGatewayPolicyStatusRequest{
			Id: policy.GetId(),
			GatewayStatuses: []*pb.PlatformGatewayPolicyGatewayStatus{{
				GatewayId: *gw.Id, Condition: "Applied", Revision: "rev-1", AppliedRevision: "rev-1", EffectiveMode: "enforce",
				NonCompliantSandboxCount: count, NonCompliantSandboxes: names,
			}},
		})
		Expect(err).NotTo(HaveOccurred())
	}
	row := func() *openapi.PlatformGatewayPolicyGatewayStatus {
		list, _, err := client.DefaultAPI.ListPlatformGatewayPolicyGateways(policyAdmin.rest, policy.GetId()).Execute()
		Expect(err).NotTo(HaveOccurred(), test.APIErrorReason(err))
		Expect(list.GetItems()).To(HaveLen(1))
		return &list.GetItems()[0]
	}
	names := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("sandbox-%02d", i)
		}
		return out
	}

	// 25 non-compliant sandboxes: the control plane sends count 25 and a
	// sample of 20 names; the count is presented as written.
	write(25, names(20))
	got := row()
	Expect(got.GetNonCompliantSandboxCount()).To(Equal(int32(25)))
	Expect(got.GetNonCompliantSandboxes()).To(Equal(names(20)))

	// A count change alone is stored even when the sample is unchanged.
	write(40, names(20))
	Expect(row().GetNonCompliantSandboxCount()).To(Equal(int32(40)))

	// More than 20 names are trimmed to the sample; the count is kept.
	write(30, names(25))
	got = row()
	Expect(got.GetNonCompliantSandboxCount()).To(Equal(int32(30)))
	Expect(got.GetNonCompliantSandboxes()).To(HaveLen(20))

	// A writer that predates the count field (count 0 with names) reports at
	// least the number of names it sent.
	write(0, names(3))
	Expect(row().GetNonCompliantSandboxCount()).To(Equal(int32(3)))
}
