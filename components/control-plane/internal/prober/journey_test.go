package prober

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// journeyFleet is a fake API server for journey probe tests. It serves the
// gateway and ManagedCluster lists, the two journey collections, and the
// single-gateway read, and counts the requests to each path.
type journeyFleet struct {
	mu       sync.Mutex
	gateways []Gateway
	clusters []ManagedCluster
	// journeyStatus maps a journey request path to the status it returns; a
	// path that is not present returns 200.
	journeyStatus map[string]int
	// journeyBody is written as the body of every journey response.
	journeyBody string
	// gatewayRead maps a gateway id to the status of its single-gateway read;
	// a 200 returns the gateway from gateways.
	gatewayRead map[string]int
	// onRead, when set, is returned by a 200 single-gateway read instead of
	// the listed gateway.
	onRead *Gateway
	// slow makes every journey request wait until the client gives up.
	slow bool
	// listStatus, when not zero, is the status of the gateway list.
	listStatus int
	requests   map[string]int
}

func (f *journeyFleet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	if f.requests == nil {
		f.requests = map[string]int{}
	}
	f.requests[r.URL.EscapedPath()]++
	f.mu.Unlock()

	path := r.URL.EscapedPath()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case path == "/api/hypershell/v1/gateways":
		if f.listStatus != 0 {
			w.WriteHeader(f.listStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(gatewayListResponse{Items: f.gateways})
	case strings.Contains(path, "managed_clusters"):
		_ = json.NewEncoder(w).Encode(managedClusterListResponse{Items: f.clusters})
	case strings.HasSuffix(path, "/access") || strings.HasSuffix(path, "/service_accounts"):
		if f.slow {
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		if status, ok := f.journeyStatus[path]; ok {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(f.journeyBody))
	default:
		id := strings.TrimPrefix(path, "/api/hypershell/v1/gateways/")
		status, ok := f.gatewayRead[id]
		if !ok {
			status = http.StatusOK
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		if f.onRead != nil && f.onRead.ID == id {
			_ = json.NewEncoder(w).Encode(f.onRead)
			return
		}
		for _, g := range f.gateways {
			if g.ID == id {
				_ = json.NewEncoder(w).Encode(g)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *journeyFleet) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[path]
}

func journeyProber(t *testing.T, f *journeyFleet, timeout time.Duration) *Prober {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &Prober{
		cfg:       &Config{Interval: DefaultInterval, Timeout: timeout, JourneyInterval: DefaultJourneyInterval, Workers: 4},
		metrics:   NewMetrics(),
		apiClient: NewAPIClient(srv.URL, staticToken("t"), 5*time.Second),
	}
}

func day(s string) *time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err) // test fixture only
	}
	return &d
}

func journeyLine(journey string, result Result, cluster, gatewayID string) string {
	return `hypershell_probe_journey_total{gateway_id="` + gatewayID + `",journey="` + journey +
		`",managed_cluster="` + cluster + `",result="` + string(result) + `"} 1`
}

func durationCount(journey, cluster string, n string) string {
	return `hypershell_probe_journey_duration_seconds_count{journey="` + journey + `",managed_cluster="` + cluster + `"} ` + n
}

var twoClusters = []ManagedCluster{{ID: "c-0", Name: "hyp0-spoke0"}, {ID: "c-1", Name: "hyp0-spoke1"}}

// TestCanaryIsOldestRunningGateway covers OBS-PRB-13.01.
func TestCanaryIsOldestRunningGateway(t *testing.T) {
	f := &journeyFleet{
		clusters: twoClusters,
		gateways: []Gateway{
			{ID: "g-a", Phase: "Degraded", ClusterID: "c-0", CreatedAt: day("2026-01-10")},
			{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")},
			{ID: "g-c", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-03-01")},
			{ID: "g-d", Phase: "Running", ClusterID: "c-1", CreatedAt: day("2026-04-01")},
		},
	}

	got := CanaryGateways(f.gateways, f.clusters)
	want := []CanaryTarget{{GatewayID: "g-b", ManagedCluster: "hyp0-spoke0"}, {GatewayID: "g-d", ManagedCluster: "hyp0-spoke1"}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("canaries = %v, want %v", got, want)
	}

	p := journeyProber(t, f, time.Second)
	p.journeyCycle(context.Background())
	for _, id := range []string{"g-b", "g-d"} {
		for _, sub := range []string{"access", "service_accounts"} {
			if n := f.count("/api/hypershell/v1/gateways/" + id + "/" + sub); n != 1 {
				t.Errorf("%s/%s requests = %d, want 1", id, sub, n)
			}
		}
	}
	for _, id := range []string{"g-a", "g-c"} {
		if n := f.count("/api/hypershell/v1/gateways/" + id + "/access"); n != 0 {
			t.Errorf("non-canary %s received %d journey requests", id, n)
		}
	}
}

// TestCanaryExcludesNonRunningDeletingAndUnknown covers OBS-PRB-13.02 and the
// unknown-cluster and tie-break rules of OBS-PRB-13.
func TestCanaryExcludesNonRunningDeletingAndUnknown(t *testing.T) {
	created := day("2026-01-01")
	gateways := []Gateway{
		{ID: "g-prov", Phase: "Provisioning", ClusterID: "c-0", CreatedAt: created},
		{ID: "g-deg", Phase: "Degraded", ClusterID: "c-0", CreatedAt: created},
		{ID: "g-fail", Phase: "Failed", ClusterID: "c-0", CreatedAt: created},
		{ID: "g-del", Phase: "Running", ClusterID: "c-0", CreatedAt: created, DeletedAt: day("2026-05-01")},
		{ID: "g-unknown", Phase: "Running", ClusterID: "c-missing", CreatedAt: created},
		{ID: "g-z", Phase: "Running", ClusterID: "c-1", CreatedAt: created},
		{ID: "g-y", Phase: "Running", ClusterID: "c-1", CreatedAt: created},
	}

	got := CanaryGateways(gateways, twoClusters)
	if len(got) != 1 {
		t.Fatalf("canaries = %v, want only hyp0-spoke1 to have a canary", got)
	}
	if got[0] != (CanaryTarget{GatewayID: "g-y", ManagedCluster: "hyp0-spoke1"}) {
		t.Errorf("canary = %v, want g-y (lowest id breaks the created_at tie)", got[0])
	}

	f := &journeyFleet{clusters: twoClusters, gateways: gateways}
	p := journeyProber(t, f, time.Second)
	p.journeyCycle(context.Background())
	if body := scrape(t, p.metrics); strings.Contains(body, `managed_cluster="hyp0-spoke0"`) {
		t.Errorf("hyp0-spoke0 has no canary but recorded a journey result:\n%s", body)
	}
}

// TestCanarySetRecomputedAndPrunedEachCycle covers OBS-PRB-13.03.
func TestCanarySetRecomputedAndPrunedEachCycle(t *testing.T) {
	gB := Gateway{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}
	gC := Gateway{ID: "g-c", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-03-01")}
	f := &journeyFleet{clusters: twoClusters, gateways: []Gateway{gB, gC}}
	p := journeyProber(t, f, time.Second)

	p.journeyCycle(context.Background())
	if body := scrape(t, p.metrics); !strings.Contains(body, journeyLine(JourneyGatewayAccess, ResultSuccess, "hyp0-spoke0", "g-b")) {
		t.Fatalf("first cycle: want g-b to be the canary.\ngot:\n%s", body)
	}

	f.mu.Lock()
	f.gateways = []Gateway{gC}
	f.mu.Unlock()
	p.journeyCycle(context.Background())

	body := scrape(t, p.metrics)
	if strings.Contains(body, `gateway_id="g-b"`) {
		t.Errorf("series for the former canary g-b were not pruned:\n%s", body)
	}
	if !strings.Contains(body, journeyLine(JourneyGatewayAccess, ResultSuccess, "hyp0-spoke0", "g-c")) {
		t.Errorf("second cycle: want g-c to be the canary.\ngot:\n%s", body)
	}
}

// TestJourneyDurationPrunedWhenClusterLosesCanary checks that the duration
// series of a ManagedCluster with no canary is removed (OBS-PRB-13 metrics).
func TestJourneyDurationPrunedWhenClusterLosesCanary(t *testing.T) {
	f := &journeyFleet{clusters: twoClusters, gateways: []Gateway{
		{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")},
	}}
	p := journeyProber(t, f, time.Second)
	p.journeyCycle(context.Background())
	if body := scrape(t, p.metrics); !strings.Contains(body, durationCount(JourneyGatewayAccess, "hyp0-spoke0", "1")) {
		t.Fatalf("want a duration observation for hyp0-spoke0.\ngot:\n%s", body)
	}

	f.mu.Lock()
	f.gateways = nil
	f.mu.Unlock()
	p.journeyCycle(context.Background())
	if body := scrape(t, p.metrics); strings.Contains(body, "hypershell_probe_journey_") && strings.Contains(body, `managed_cluster="hyp0-spoke0"`) {
		t.Errorf("journey series for hyp0-spoke0 remain after it lost its canary:\n%s", body)
	}
}

// TestJourneySeriesPrunedWhenCanaryClusterRenamed checks that renaming the
// ManagedCluster of a canary that stays the canary removes the counter series
// under the old name (OBS-PRB-13.03).
func TestJourneySeriesPrunedWhenCanaryClusterRenamed(t *testing.T) {
	f := &journeyFleet{clusters: twoClusters, gateways: []Gateway{
		{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")},
	}}
	p := journeyProber(t, f, time.Second)
	p.journeyCycle(context.Background())

	f.mu.Lock()
	f.clusters = []ManagedCluster{{ID: "c-0", Name: "hyp0-spoke0-renamed"}, {ID: "c-1", Name: "hyp0-spoke1"}}
	f.mu.Unlock()
	p.journeyCycle(context.Background())

	body := scrape(t, p.metrics)
	if strings.Contains(body, `managed_cluster="hyp0-spoke0"`) {
		t.Errorf("journey series under the old ManagedCluster name remain:\n%s", body)
	}
	if !strings.Contains(body, journeyLine(JourneyGatewayAccess, ResultSuccess, "hyp0-spoke0-renamed", "g-b")) {
		t.Errorf("want g-b recorded under the new ManagedCluster name.\ngot:\n%s", body)
	}
}

// TestJourneyClassification covers OBS-PRB-13.04, 13.05, and 13.06.
func TestJourneyClassification(t *testing.T) {
	cases := []struct {
		name    string
		journey string
		status  int
		want    Result
	}{
		{"200 is success (13.04)", JourneyGatewayAccess, http.StatusOK, ResultSuccess},
		{"204 is success", JourneyGatewayServiceAccounts, http.StatusNoContent, ResultSuccess},
		{"503 is failure (13.05)", JourneyGatewayServiceAccounts, http.StatusServiceUnavailable, ResultFailure},
		{"401 is failure (13.06)", JourneyGatewayAccess, http.StatusUnauthorized, ResultFailure},
		{"403 is failure (13.06)", JourneyGatewayAccess, http.StatusForbidden, ResultFailure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sub := "access"
			if tc.journey == JourneyGatewayServiceAccounts {
				sub = "service_accounts"
			}
			f := &journeyFleet{
				clusters:      twoClusters,
				gateways:      []Gateway{{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}},
				journeyStatus: map[string]int{"/api/hypershell/v1/gateways/g-b/" + sub: tc.status},
			}
			p := journeyProber(t, f, time.Second)
			p.journeyCycle(context.Background())

			body := scrape(t, p.metrics)
			if !strings.Contains(body, journeyLine(tc.journey, tc.want, "hyp0-spoke0", "g-b")) {
				t.Errorf("want %s result %s.\ngot:\n%s", tc.journey, tc.want, body)
			}
			if !strings.Contains(body, durationCount(tc.journey, "hyp0-spoke0", "1")) {
				t.Errorf("want one duration observation for %s.\ngot:\n%s", tc.journey, body)
			}
		})
	}
}

// TestJourneyTimeoutIsFailureWithTimeoutDuration covers OBS-PRB-13.07.
func TestJourneyTimeoutIsFailureWithTimeoutDuration(t *testing.T) {
	f := &journeyFleet{
		clusters: twoClusters,
		gateways: []Gateway{{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}},
		slow:     true,
	}
	p := journeyProber(t, f, 100*time.Millisecond)
	p.journeyCycle(context.Background())

	body := scrape(t, p.metrics)
	if !strings.Contains(body, journeyLine(JourneyGatewayServiceAccounts, ResultFailure, "hyp0-spoke0", "g-b")) {
		t.Errorf("want a timed-out journey to be a failure.\ngot:\n%s", body)
	}
	want := `hypershell_probe_journey_duration_seconds_sum{journey="gateway_service_accounts",managed_cluster="hyp0-spoke0"} 0.1`
	if !strings.Contains(body, want) {
		t.Errorf("want the per-probe timeout recorded as the duration (%s).\ngot:\n%s", want, body)
	}
}

// TestJourney404ForDeletedCanaryIsSkipped covers OBS-PRB-13.08, for both a
// gateway read that returns 404 and one that returns deleted_at set.
func TestJourney404ForDeletedCanaryIsSkipped(t *testing.T) {
	gB := Gateway{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}
	cases := map[string]func(f *journeyFleet){
		"gateway read 404": func(f *journeyFleet) { f.gatewayRead = map[string]int{"g-b": http.StatusNotFound} },
		"gateway read deleted_at set": func(f *journeyFleet) {
			deleting := gB
			deleting.DeletedAt = day("2026-06-01")
			f.gatewayRead = map[string]int{"g-b": http.StatusOK}
			// The list (taken first) shows g-b live; the re-read finds it deleting.
			f.onRead = &deleting
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := &journeyFleet{
				clusters:      twoClusters,
				gateways:      []Gateway{gB},
				journeyStatus: map[string]int{"/api/hypershell/v1/gateways/g-b/access": http.StatusNotFound},
			}
			setup(f)
			p := journeyProber(t, f, time.Second)
			p.journeyCycle(context.Background())

			body := scrape(t, p.metrics)
			if !strings.Contains(body, journeyLine(JourneyGatewayAccess, ResultSkipped, "hyp0-spoke0", "g-b")) {
				t.Errorf("want result skipped.\ngot:\n%s", body)
			}
			if n := f.count("/api/hypershell/v1/gateways/g-b/access"); n != 1 {
				t.Errorf("access journey sent %d times to g-b in the cycle, want 1", n)
			}
			// Only the service-account journey (200) records a duration.
			if strings.Contains(body, `hypershell_probe_journey_duration_seconds_count{journey="gateway_access"`) {
				t.Errorf("a skipped probe must record no duration observation.\ngot:\n%s", body)
			}
		})
	}
}

// TestJourney404ForExistingCanaryIsFailure covers OBS-PRB-13.09, and a failed
// gateway re-read, which is also a failure.
func TestJourney404ForExistingCanaryIsFailure(t *testing.T) {
	for name, readStatus := range map[string]int{
		"gateway still exists": http.StatusOK,
		"gateway read fails":   http.StatusInternalServerError,
	} {
		t.Run(name, func(t *testing.T) {
			f := &journeyFleet{
				clusters:      twoClusters,
				gateways:      []Gateway{{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}},
				journeyStatus: map[string]int{"/api/hypershell/v1/gateways/g-b/access": http.StatusNotFound},
				gatewayRead:   map[string]int{"g-b": readStatus},
			}
			p := journeyProber(t, f, time.Second)
			p.journeyCycle(context.Background())

			body := scrape(t, p.metrics)
			if !strings.Contains(body, journeyLine(JourneyGatewayAccess, ResultFailure, "hyp0-spoke0", "g-b")) {
				t.Errorf("want result failure.\ngot:\n%s", body)
			}
			if !strings.Contains(body, durationCount(JourneyGatewayAccess, "hyp0-spoke0", "1")) {
				t.Errorf("a failure that sent its request records a duration.\ngot:\n%s", body)
			}
		})
	}
}

// TestJourneyBodyIsNeverLogged covers OBS-PRB-13.10: no part of a journey
// response body reaches a log line or a metric, whether the journey succeeds
// or fails.
func TestJourneyBodyIsNeverLogged(t *testing.T) {
	const secret = "alice@example.com"
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	f := &journeyFleet{
		clusters:      twoClusters,
		gateways:      []Gateway{{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}},
		journeyBody:   `{"items":[{"username":"alice","email":"` + secret + `"}]}`,
		journeyStatus: map[string]int{"/api/hypershell/v1/gateways/g-b/service_accounts": http.StatusInternalServerError},
	}
	p := journeyProber(t, f, time.Second)
	p.journeyCycle(context.Background())

	body := scrape(t, p.metrics)
	if !strings.Contains(body, journeyLine(JourneyGatewayServiceAccounts, ResultFailure, "hyp0-spoke0", "g-b")) {
		t.Fatalf("expected the service-account journey to record a failure.\ngot:\n%s", body)
	}
	for _, leak := range []string{secret, "alice", "username"} {
		if strings.Contains(logs.String(), leak) {
			t.Errorf("log output contains response body content %q:\n%s", leak, logs.String())
		}
		if strings.Contains(body, leak) {
			t.Errorf("metrics contain response body content %q", leak)
		}
	}
}

// TestJourneyListFailureRecordsNothing covers the OBS-PRB-13 rule that a failed
// gateway list records no journey result for the cycle.
func TestJourneyListFailureRecordsNothing(t *testing.T) {
	f := &journeyFleet{
		clusters:   twoClusters,
		gateways:   []Gateway{{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}},
		listStatus: http.StatusServiceUnavailable,
	}
	p := journeyProber(t, f, time.Second)
	p.journeyCycle(context.Background())
	if body := scrape(t, p.metrics); strings.Contains(body, "hypershell_probe_journey_total{") {
		t.Errorf("a failed gateway list must record no journey result:\n%s", body)
	}
}

type failingToken struct{}

func (failingToken) Token(context.Context) (string, error) { return "", errors.New("keycloak down") }

// TestJourneyWithoutTokenIsFailureWithoutDuration covers the OBS-PRB-13 rule
// that no access token is a failure; no request was sent, so no duration is
// recorded.
func TestJourneyWithoutTokenIsFailureWithoutDuration(t *testing.T) {
	gB := Gateway{ID: "g-b", Phase: "Running", ClusterID: "c-0", CreatedAt: day("2026-02-01")}
	srv := httptest.NewServer(&journeyFleet{clusters: twoClusters, gateways: []Gateway{gB}})
	t.Cleanup(srv.Close)
	p := &Prober{
		cfg:       &Config{Interval: DefaultInterval, Timeout: time.Second, Workers: 2},
		metrics:   NewMetrics(),
		apiClient: NewAPIClient(srv.URL, failingToken{}, 5*time.Second),
	}

	p.runJourney(context.Background(), journeys[0], CanaryTarget{GatewayID: "g-b", ManagedCluster: "hyp0-spoke0"})

	body := scrape(t, p.metrics)
	if !strings.Contains(body, journeyLine(JourneyGatewayAccess, ResultFailure, "hyp0-spoke0", "g-b")) {
		t.Errorf("want a failure when no token is available.\ngot:\n%s", body)
	}
	if strings.Contains(body, "hypershell_probe_journey_duration_seconds_count{") {
		t.Errorf("no request was sent, so no duration must be recorded.\ngot:\n%s", body)
	}
}

// TestJourneyPathEscapesGatewayID checks that a gateway id cannot change the
// journey path.
func TestJourneyPathEscapesGatewayID(t *testing.T) {
	if got := journeys[0].path("a/b"); got != "/api/hypershell/v1/gateways/a%2Fb/access" {
		t.Errorf("path = %q, want the gateway id path-escaped", got)
	}
}
