package gateways

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/pkg/api/openapi"
	"github.com/openshift-online/hypershell/components/api-server/pkg/rbac"
	"github.com/openshift-online/hypershell/components/api-server/test"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/api"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/environments"
)

// serviceCountFixture creates gateways with a service inventory directly in
// the database and lists them through the gateway list handler.
type serviceCountFixture struct {
	t       *testing.T
	prefix  string
	cluster string
	handler gatewayHandler
	ids     map[string]string
}

// inventory describes one gateway's exposure state and controller report.
type inventory struct {
	managed  bool
	state    string
	pending  bool
	live     int
	expired  int
	stale    bool
	noReport bool
	// disconnected reports the inventory from a disconnected controller.
	disconnected bool
	// pulse records a current fleet lease heartbeat for the gateway.
	pulse bool
}

func newServiceCountFixture(t *testing.T, bindings serviceTestBindings) *serviceCountFixture {
	t.Helper()
	test.RegisterIntegration(t)
	env := environments.Environment()
	sessionFactory := &env.Database.SessionFactory
	prefix := "svc-order-" + strings.ToLower(api.NewID())
	cluster := prefix + "-cluster"
	t.Setenv(serviceClustersEnv, cluster)
	return &serviceCountFixture{
		t:       t,
		prefix:  prefix,
		cluster: cluster,
		ids:     map[string]string{},
		handler: gatewayHandler{
			generic:       newGatewayListService(sessionFactory),
			inventory:     inventoryStore{sessionFactory},
			enforceRBAC:   bindings != nil,
			bindingLookup: bindings,
		},
	}
}

// gateway creates the named gateway with inv and returns its ID.
func (f *serviceCountFixture) gateway(name string, inv inventory) string {
	f.t.Helper()
	env := environments.Environment()
	writeCtx := rbac.WithGatewayWriterKind(context.Background(), rbac.GatewayWriterControlPlane)
	gw, err := Service(&env.Services).Create(writeCtx, &Gateway{Name: f.prefix + "-" + name, ClusterId: f.cluster})
	Expect(err).To(BeNil())
	f.ids[name] = gw.ID
	f.report(name, inv)
	return gw.ID
}

// report replaces the exposure state and inventory of the named gateway.
func (f *serviceCountFixture) report(name string, inv inventory) {
	f.t.Helper()
	g := environments.Environment().Database.SessionFactory.New(context.Background())
	mode := "managed"
	if !inv.managed {
		mode = "shared"
	}
	observed := 1
	if inv.pending {
		observed = 0
	}
	Expect(g.Exec(`UPDATE gateways SET workspace_mode = ?, service_discovery_enabled = ?, service_exposure_state = ?,
		service_exposure_generation = 1, observed_service_exposure_generation = ? WHERE id = ?`,
		mode, inv.state != "disabled", inv.state, observed, f.ids[name]).Error).To(Succeed())
	Expect(g.Exec(`DELETE FROM gateway_services WHERE gateway_id = ?`, f.ids[name]).Error).To(Succeed())
	if inv.noReport {
		return
	}
	now := time.Now()
	items := []serviceItem{}
	for i := 0; i < inv.live+inv.expired; i++ {
		expires := now.Add(time.Hour).Unix()
		if i >= inv.live {
			expires = now.Add(-time.Minute).Unix()
		}
		items = append(items, serviceItem{ID: fmt.Sprintf("%s-%d", name, i), Name: fmt.Sprintf("svc-%d", i), Expires: expires})
	}
	encoded, err := json.Marshal(items)
	Expect(err).NotTo(HaveOccurred())
	seen := now
	if inv.stale {
		seen = now.Add(-time.Minute)
	}
	Expect(g.Exec(`INSERT INTO gateway_services (gateway_id, connected, seen, items) VALUES (?, ?, ?, ?)`,
		f.ids[name], !inv.disconnected, seen, string(encoded)).Error).To(Succeed())
	if inv.pulse {
		pulses, err := json.Marshal(map[string]time.Time{f.ids[name]: now})
		Expect(err).NotTo(HaveOccurred())
		Expect(g.Exec(`INSERT INTO gateway_service_leases AS l (cluster_id, pulses) VALUES (?, ?::jsonb)
			ON CONFLICT (cluster_id) DO UPDATE SET pulses = l.pulses || EXCLUDED.pulses`, f.cluster, string(pulses)).Error).To(Succeed())
	}
}

// inIDOrder returns ids in the gateway ID order of the database. The list
// tiebreak compares IDs with the database collation, which can differ from
// byte order for mixed-case IDs (for example en_US), so the expected order
// comes from the database too.
func (f *serviceCountFixture) inIDOrder(ids []string) []string {
	f.t.Helper()
	var ordered []string
	g := environments.Environment().Database.SessionFactory.New(context.Background())
	Expect(g.Raw(`SELECT id FROM gateways WHERE id IN ? ORDER BY id`, ids).Scan(&ordered).Error).To(Succeed())
	Expect(ordered).To(HaveLen(len(ids)))
	return ordered
}

// list requests the gateway list with the query parameters in params.
func (f *serviceCountFixture) list(params url.Values) (*httptest.ResponseRecorder, openapi.GatewayList) {
	f.t.Helper()
	ctx := context.WithValue(context.Background(), rbac.ContextUserIDKey, "service-count-caller")
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/hypershell/v1/gateways?"+params.Encode(), nil)
	w := httptest.NewRecorder()
	f.handler.List(w, req)
	var page openapi.GatewayList
	if w.Code == http.StatusOK {
		Expect(json.Unmarshal(w.Body.Bytes(), &page)).To(Succeed())
	}
	return w, page
}

// ordered lists the gateways of this fixture in orderBy and returns their
// short names and counts in response order.
func (f *serviceCountFixture) ordered(orderBy string, extra url.Values) ([]string, []string, openapi.GatewayList) {
	f.t.Helper()
	params := url.Values{"search": {"name ilike '" + f.prefix + "-%'"}, "orderBy": {orderBy}}
	for k, v := range extra {
		params[k] = v
	}
	w, page := f.list(params)
	Expect(w.Code).To(Equal(http.StatusOK), w.Body.String())
	names, counts := []string{}, []string{}
	for _, item := range page.Items {
		names = append(names, strings.TrimPrefix(item.GetName(), f.prefix+"-"))
		count := "-"
		if item.ExposedServiceCount != nil {
			count = fmt.Sprint(*item.ExposedServiceCount)
		}
		counts = append(counts, count)
	}
	return names, counts, page
}

// Numeric order, before pagination and after search, with omitted counts last
// in both directions.
//
// Verifies: OSG-SVCX-16, OSG-SVCX-16.05, STD-API-03
func TestGatewayListOrdersByExposedServiceCount(t *testing.T) {
	RegisterTestingT(t)
	f := newServiceCountFixture(t, nil)
	f.gateway("team-a", inventory{managed: true, state: "enabled", live: 10, expired: 3})
	f.gateway("team-b", inventory{managed: true, state: "disabled"})
	f.gateway("team-c", inventory{managed: true, state: "enabled", live: 2})
	f.gateway("team-d", inventory{managed: true, state: "enabled", live: 7, stale: true})
	f.gateway("other", inventory{managed: true, state: "enabled", live: 5})

	search := url.Values{"search": {"name ilike '" + f.prefix + "-team%'"}}
	names, counts, page := f.ordered("exposed_service_count asc", search)
	Expect(names).To(Equal([]string{"team-b", "team-c", "team-a", "team-d"}))
	Expect(counts).To(Equal([]string{"0", "2", "10", "-"}))
	Expect(page.GetTotal()).To(BeEquivalentTo(4))

	names, counts, _ = f.ordered("exposed_service_count desc", search)
	Expect(names).To(Equal([]string{"team-a", "team-c", "team-b", "team-d"}))
	Expect(counts).To(Equal([]string{"10", "2", "0", "-"}))
}

// A fleet lease heartbeat keeps an older full report fresh, as it does for
// the gateway services inventory, so the list counts and orders that gateway.
//
// Verifies: OSG-SVCX-16
func TestGatewayListCountsInventoryKeptFreshByLeaseHeartbeat(t *testing.T) {
	RegisterTestingT(t)
	f := newServiceCountFixture(t, nil)
	f.gateway("pulsed", inventory{managed: true, state: "enabled", live: 4, stale: true, pulse: true})
	f.gateway("stale", inventory{managed: true, state: "enabled", live: 9, stale: true})
	f.gateway("fresh", inventory{managed: true, state: "enabled", live: 1})

	names, counts, _ := f.ordered("exposed_service_count desc", nil)
	Expect(names).To(Equal([]string{"pulsed", "fresh", "stale"}))
	Expect(counts).To(Equal([]string{"4", "1", "-"}))

	names, counts, _ = f.ordered("name asc", nil)
	Expect(names).To(Equal([]string{"fresh", "pulsed", "stale"}))
	Expect(counts).To(Equal([]string{"1", "4", "-"}))
}

// Ordered by exposed_service_count, the counts on the page come from the
// statement that orders the page, not from a second read, so a page is always
// in the order of the counts it shows.
//
// Verifies: OSG-SVCX-16
func TestGatewayListReadsSortedCountsFromTheOrderStatement(t *testing.T) {
	RegisterTestingT(t)
	f := newServiceCountFixture(t, nil)
	f.gateway("big", inventory{managed: true, state: "enabled", live: 12})
	f.gateway("small", inventory{managed: true, state: "enabled", live: 3})
	f.gateway("unknown", inventory{managed: true, state: "enabled", noReport: true})

	// Without an inventory store only the list statement can supply counts.
	f.handler.inventory = inventoryStore{}
	names, counts, _ := f.ordered("exposed_service_count desc", nil)
	Expect(names).To(Equal([]string{"big", "small", "unknown"}))
	Expect(counts).To(Equal([]string{"12", "3", "-"}))

	// Another order reads the page counts separately.
	names, counts, _ = f.ordered("name asc", nil)
	Expect(names).To(Equal([]string{"big", "small", "unknown"}))
	Expect(counts).To(Equal([]string{"-", "-", "-"}))
}

// Every reason for an omitted count sorts as unknown, after every count, in
// gateway ID order; a later term orders equal counts before the ID tiebreak.
//
// Verifies: OSG-SVCX-16, STD-API-02
func TestGatewayListOrdersOmittedCountsLast(t *testing.T) {
	RegisterTestingT(t)
	f := newServiceCountFixture(t, nil)
	f.gateway("counted", inventory{managed: true, state: "enabled", live: 1})
	f.gateway("legacy", inventory{managed: true, state: exposureLegacyRouting, live: 1})
	omitted := []string{
		f.gateway("pending", inventory{managed: true, state: "enabled", live: 4, pending: true}),
		f.gateway("shared", inventory{managed: false, state: "enabled", live: 4}),
		f.gateway("unreported", inventory{managed: true, state: "enabled", noReport: true}),
		f.gateway("enabling", inventory{managed: true, state: "enabling", live: 4}),
		f.gateway("disconnected", inventory{managed: true, state: "enabled", live: 4, disconnected: true}),
	}
	omitted = f.inIDOrder(omitted)
	byID := map[string]string{}
	for name, id := range f.ids {
		byID[id] = name
	}
	want := []string{}
	for _, id := range omitted {
		want = append(want, byID[id])
	}
	for _, direction := range []string{"asc", "desc"} {
		names, counts, _ := f.ordered("exposed_service_count "+direction, nil)
		Expect(names[2:]).To(Equal(want), direction)
		Expect(names[:2]).To(ConsistOf("legacy", "counted"), direction)
		Expect(counts).To(Equal([]string{"1", "1", "-", "-", "-", "-", "-"}), direction)

		// A later term orders equal counts, and the unknown counts, before
		// the gateway ID tiebreak.
		names, _, _ = f.ordered("exposed_service_count "+direction+", name desc", nil)
		Expect(names).To(Equal([]string{"legacy", "counted", "unreported", "shared", "pending", "enabling", "disconnected"}), direction)
	}

	// A search on the joined creator groups by gateway; the order still works.
	names, _, _ := f.ordered("exposed_service_count desc", url.Values{
		"search": {"name ilike '" + f.prefix + "-%' or gateway_creators.username ilike '" + f.prefix + "%'"},
	})
	Expect(names).To(HaveLen(7))
	Expect(names[:2]).To(ConsistOf("counted", "legacy"))
}

// Equal counts keep one gateway ID order across pages, in both directions.
//
// Verifies: OSG-SVCX-16.06, WEB-API-01, WEB-GLIS-02.13
func TestGatewayListExposedServiceCountTiesAcrossPages(t *testing.T) {
	RegisterTestingT(t)
	f := newServiceCountFixture(t, nil)
	ids := []string{}
	for i := 0; i < 25; i++ {
		ids = append(ids, f.gateway(fmt.Sprintf("tie-%02d", i), inventory{managed: true, state: "enabled", live: 3}))
	}
	ids = f.inIDOrder(ids)
	for _, direction := range []string{"desc", "asc"} {
		got := []string{}
		for _, pageNumber := range []string{"1", "2"} {
			_, _, page := f.ordered("exposed_service_count "+direction, url.Values{"size": {"20"}, "page": {pageNumber}})
			Expect(page.GetTotal()).To(BeEquivalentTo(25))
			for _, item := range page.Items {
				Expect(item.GetExposedServiceCount()).To(BeEquivalentTo(3))
				got = append(got, item.GetId())
			}
		}
		Expect(got).To(Equal(ids), direction)
	}
}

// Verifies: OSG-SVCX-16.07
func TestGatewayListRejectsInvalidExposedServiceCountOrder(t *testing.T) {
	RegisterTestingT(t)
	f := newServiceCountFixture(t, nil)
	w, _ := f.list(url.Values{"orderBy": {"exposed_service_count sideways"}})
	Expect(w.Code).To(Equal(http.StatusBadRequest))
	body, err := io.ReadAll(w.Body)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(body)).To(ContainSubstring("orderBy"))
}

// A count the caller cannot receive sorts as unknown and its row order does
// not change when the hidden count changes.
//
// Verifies: SEC-RBAC-40, SEC-RBAC-40.06, WEB-GLIS-02.14
func TestGatewayListSortDisclosesNoHiddenCount(t *testing.T) {
	RegisterTestingT(t)
	ownedID := ""
	bindings := serviceTestBindings{{Scope: "platform", RoleName: "platform:admin"}}
	f := newServiceCountFixture(t, bindings)
	ownedID = f.gateway("gw-own", inventory{managed: true, state: "enabled", live: 4})
	hidden := []string{
		f.gateway("gw-a", inventory{managed: true, state: "enabled", live: 9}),
		f.gateway("gw-b", inventory{managed: true, state: "enabled", live: 0}),
	}
	f.handler.bindingLookup = append(bindings, rbac.BindingSummary{Scope: "gateway", RoleName: "gateway:owner", GatewayID: &ownedID})
	hidden = f.inIDOrder(hidden)
	want := []string{"gw-own"}
	for _, id := range hidden {
		for name, candidate := range f.ids {
			if candidate == id {
				want = append(want, name)
			}
		}
	}
	check := func() {
		for _, direction := range []string{"desc", "asc"} {
			names, counts, _ := f.ordered("exposed_service_count "+direction, nil)
			Expect(names).To(Equal(want), direction)
			Expect(counts).To(Equal([]string{"4", "-", "-"}), direction)
		}
	}
	check()
	f.report("gw-a", inventory{managed: true, state: "enabled", live: 0})
	f.report("gw-b", inventory{managed: true, state: "enabled", live: 30})
	check()
}
