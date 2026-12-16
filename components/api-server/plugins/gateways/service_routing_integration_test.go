package gateways_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	. "github.com/onsi/gomega"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// legacyRoutingFixture is a managed gateway with gateway-mediated service
// routing (routing record legacy) whose controller reports a fresh inventory
// and every cutover precondition met.
type legacyRoutingFixture struct {
	t      *testing.T
	db     *gorm.DB
	cp     pb.GatewayServiceClient
	api    *openapi.DefaultAPIService
	ctx    context.Context
	id     string
	report *pb.SyncServicesRequest
}

// routingRow is the stored routing record and cutover of one gateway.
type routingRow struct {
	Routing     sql.NullString
	Phase       sql.NullString
	Reason      sql.NullString
	RequestedBy sql.NullString
	RequestedAt sql.NullTime
	ExposureGen int64
}

// newLegacyRoutingFixture creates a managed gateway and reproduces one created
// before the routing record existed: the migration leaves the record absent on
// existing rows (OSG-SVXT-01), and a new managed gateway stores it disabled,
// which the one-way trigger then holds. The trigger is disabled only inside
// the seeding transaction. The controller then establishes legacy and reports
// a fresh inventory with every cutover precondition met.
func newLegacyRoutingFixture(t *testing.T, h *test.Helper, client *openapi.APIClient, name string) *legacyRoutingFixture {
	t.Helper()
	cp, cluster := newControlPlaneGatewayClient(t, h)
	t.Setenv("HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS", cluster)
	created, err := cp.CreateGateway(t.Context(), &pb.CreateGatewayRequest{Name: name, ClusterId: cluster})
	Expect(err).NotTo(HaveOccurred())
	id := created.Gateway.Metadata.Id
	db := h.Env().Database.SessionFactory.New(context.Background())
	Expect(db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("ALTER TABLE gateways DISABLE TRIGGER gateways_service_routing_one_way").Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE gateways SET gateway_service_routing = NULL WHERE id = ?", id).Error; err != nil {
			return err
		}
		return tx.Exec("ALTER TABLE gateways ENABLE TRIGGER gateways_service_routing_one_way").Error
	})).To(Succeed())

	established, err := cp.ReportServiceRouting(t.Context(), &pb.ReportServiceRoutingRequest{
		Namespace: created.Gateway.Namespace, GatewayServiceRouting: "legacy",
		ExposureState: "legacy_routing", ExposureReason: "cutover_available",
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(established.GetGatewayServiceRouting()).To(Equal("legacy"))

	const domain = "apps.example.test"
	f := &legacyRoutingFixture{
		t: t, db: db, cp: cp, api: client.DefaultAPI, ctx: h.NewAuthenticatedContext(h.NewRandAccount()), id: id,
		report: &pb.SyncServicesRequest{
			Namespace: created.Gateway.Namespace, Domain: domain, Connected: true,
			ExposureState: "legacy_routing", ExposureReason: "cutover_available", ObservedExposureGeneration: 1,
			Services: []*pb.SandboxService{{
				Host: "abcdefghijklmnop." + domain, Workspace: "default", Sandbox: "demo", Name: "web", Version: "1",
				ExpiresUnix: time.Now().Add(time.Hour).Unix(), LegacyUrl: "https://gw.example.test/web",
			}},
		},
	}
	f.sync()
	return f
}

// sync reports the fixture's current inventory.
func (f *legacyRoutingFixture) sync() {
	f.t.Helper()
	_, err := f.cp.SyncServices(f.t.Context(), f.report)
	Expect(err).NotTo(HaveOccurred())
}

// review reads the cutover review of GET /gateways/{id}/services.
func (f *legacyRoutingFixture) review() openapi.ServiceRoutingCutoverReview {
	f.t.Helper()
	inventory, _, err := f.api.GetGatewayServices(f.ctx, f.id).Execute()
	Expect(err).NotTo(HaveOccurred())
	Expect(inventory.Cutover).NotTo(BeNil(), "a legacy gateway carries a cutover review")
	return *inventory.Cutover
}

// cutover confirms the cutover with version and returns the HTTP status, the
// accepted phase, and the stable reason code of a rejection.
func (f *legacyRoutingFixture) cutover(version string) (int, string, string) {
	f.t.Helper()
	reply, resp, err := f.api.CutoverServiceRouting(f.ctx, f.id).ServiceRoutingCutoverRequest(openapi.ServiceRoutingCutoverRequest{Version: version, Confirm: true}).Execute()
	Expect(resp).NotTo(BeNil(), "cutover request failed: %v", err)
	if err != nil {
		var apiErr *openapi.GenericOpenAPIError
		if errors.As(err, &apiErr) {
			var body struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(apiErr.Body(), &body)
			return resp.StatusCode, "", body.Code
		}
		return resp.StatusCode, "", ""
	}
	return resp.StatusCode, reply.Phase, ""
}

// stored reads the routing record and cutover columns directly.
func (f *legacyRoutingFixture) stored() routingRow {
	f.t.Helper()
	var row routingRow
	Expect(f.db.Raw(`SELECT gateway_service_routing, service_routing_cutover_phase, service_routing_cutover_reason,
 service_routing_cutover_requested_by, service_routing_cutover_requested_at, service_exposure_generation
 FROM gateways WHERE id = ?`, f.id).Row().Scan(&row.Routing, &row.Phase, &row.Reason, &row.RequestedBy, &row.RequestedAt, &row.ExposureGen)).To(Succeed())
	return row
}

// A confirmation with a review version from before a service was added is
// 409 cutover_review_stale, and nothing is recorded: no phase, no requester,
// no exposure generation change, and the record stays legacy.
// Verifies: OSG-SVXT-02.03
func TestCutoverWithStaleReviewRecordsNothing(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newLegacyRoutingFixture(t, h, client, "cutover-stale-review")
	review := f.review()
	Expect(review.Allowed).To(BeTrue(), "review = %+v", review)
	before := f.stored()

	f.report.Services = append(f.report.Services, &pb.SandboxService{
		Host: "bcdefghijklmnopq." + f.report.Domain, Workspace: "default", Sandbox: "demo", Name: "docs", Version: "1",
		ExpiresUnix: time.Now().Add(time.Hour).Unix(), LegacyUrl: "https://gw.example.test/docs",
	})
	f.sync()
	Expect(f.review().Version).NotTo(Equal(review.Version), "an added service changes the review version")

	code, _, reason := f.cutover(review.Version)
	Expect(code).To(Equal(http.StatusConflict))
	Expect(reason).To(Equal("cutover_review_stale"))
	after := f.stored()
	Expect(after.Routing.String).To(Equal("legacy"))
	Expect(after.Phase.Valid).To(BeFalse(), "a stale confirmation records no phase")
	Expect(after.RequestedBy.Valid).To(BeFalse())
	Expect(after.RequestedAt.Valid).To(BeFalse())
	Expect(after.ExposureGen).To(Equal(before.ExposureGen))
}

// The same confirmation sent twice is 202 both times and records one cutover:
// the exposure generation advances once and the request time is kept. The
// controller's requested to switching report commits the record disabled in
// the same write, a later confirmation stays 202, and the one-way trigger
// then refuses a raw change of the record back to legacy or absent.
// Verifies: OSG-SVXT-02.06, OSG-SVXT-02.01, OSG-SVXT-01.06
func TestRepeatedCutoverConfirmationRecordsOnce(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	f := newLegacyRoutingFixture(t, h, client, "cutover-repeated")
	review := f.review()
	Expect(review.Allowed).To(BeTrue(), "review = %+v", review)
	before := f.stored()

	code, phase, reason := f.cutover(review.Version)
	Expect(code).To(Equal(http.StatusAccepted), "reason %s", reason)
	Expect(phase).To(Equal("requested"))
	first := f.stored()
	Expect(first.Phase.String).To(Equal("requested"))
	Expect(first.Routing.String).To(Equal("legacy"), "the API records intent; the controller commits disabled")
	Expect(first.RequestedAt.Valid).To(BeTrue())
	Expect(first.ExposureGen).To(Equal(before.ExposureGen + 1))

	code, phase, reason = f.cutover(review.Version)
	Expect(code).To(Equal(http.StatusAccepted), "reason %s", reason)
	Expect(phase).To(Equal("requested"))
	second := f.stored()
	Expect(second.ExposureGen).To(Equal(first.ExposureGen), "a repeated confirmation records no second cutover")
	Expect(second.RequestedAt.Time.Equal(first.RequestedAt.Time)).To(BeTrue())

	switching, err := f.cp.ReportServiceRouting(t.Context(), &pb.ReportServiceRoutingRequest{Namespace: f.report.Namespace, CutoverPhase: "switching"})
	Expect(err).NotTo(HaveOccurred())
	Expect(switching.GetGatewayServiceRouting()).To(Equal("disabled"))
	Expect(switching.GetCutoverPhase()).To(Equal("switching"))
	committed := f.stored()
	Expect(committed.Routing.String).To(Equal("disabled"))
	Expect(committed.Phase.String).To(Equal("switching"))

	code, phase, _ = f.cutover(review.Version)
	Expect(code).To(Equal(http.StatusAccepted))
	Expect(phase).To(Equal("switching"))
	Expect(f.stored().ExposureGen).To(Equal(first.ExposureGen))

	// A controller report cannot move the record back.
	_, err = f.cp.ReportServiceRouting(t.Context(), &pb.ReportServiceRoutingRequest{Namespace: f.report.Namespace, GatewayServiceRouting: "legacy"})
	Expect(status.Code(err)).To(Equal(codes.FailedPrecondition), "report legacy after disabled: %v", err)
	// Neither can any other writer: the trigger rejects a raw UPDATE.
	Expect(f.db.Exec("UPDATE gateways SET gateway_service_routing = 'legacy' WHERE id = ?", f.id).Error).To(HaveOccurred(), "disabled to legacy must fail")
	Expect(f.db.Exec("UPDATE gateways SET gateway_service_routing = NULL WHERE id = ?", f.id).Error).To(HaveOccurred(), "disabled to absent must fail")
	Expect(f.stored().Routing.String).To(Equal("disabled"))
}

// Turning service exposure off on a legacy gateway stores the record disabled
// and ends a requested or blocked cutover in the same write.
// Verifies: OSG-SVXT-04.01
func TestOptOutEndsLegacyRoutingAndPendingCutover(t *testing.T) {
	h, client := test.RegisterIntegration(t)
	for _, phase := range []string{"requested", "blocked"} {
		f := newLegacyRoutingFixture(t, h, client, "opt-out-"+phase)
		code, _, reason := f.cutover(f.review().Version)
		Expect(code).To(Equal(http.StatusAccepted), "reason %s", reason)
		if phase == "blocked" {
			_, err := f.cp.ReportServiceRouting(t.Context(), &pb.ReportServiceRoutingRequest{Namespace: f.report.Namespace, CutoverPhase: "blocked", CutoverReason: "application_ingress_not_configured"})
			Expect(err).NotTo(HaveOccurred())
		}
		pending := f.stored()
		Expect(pending.Routing.String).To(Equal("legacy"))
		Expect(pending.Phase.String).To(Equal(phase))

		off, _, err := f.api.UpdateGateway(f.ctx, f.id).GatewayPatchRequest(openapi.GatewayPatchRequest{ServiceDiscoveryEnabled: openapi.PtrBool(false)}).Execute()
		Expect(err).NotTo(HaveOccurred())
		Expect(off.GetGatewayServiceRouting()).To(Equal("disabled"), "phase %s", phase)
		Expect(off.HasServiceRoutingCutoverPhase()).To(BeFalse(), "phase %s", phase)
		stored := f.stored()
		Expect(stored.Routing.String).To(Equal("disabled"), "phase %s", phase)
		Expect(stored.Phase.Valid).To(BeFalse(), "phase %s", phase)
		Expect(stored.Reason.Valid).To(BeFalse(), "phase %s", phase)
	}
}
