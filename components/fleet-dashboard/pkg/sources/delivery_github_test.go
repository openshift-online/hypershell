package sources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// checkRunsServer serves total check runs of commit "c1", newest first with
// ids counting down, in pages. The oldest run is the api build. failPage
// answers 502; repeat makes each later page start with the previous page's
// last run, as when a run is created between two reads.
func checkRunsServer(t *testing.T, total, failPage int, repeat bool, calls *int) *GitHubDelivery {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		per, _ := strconv.Atoi(q.Get("per_page"))
		if r.URL.Path != "/repos/app/repo/commits/c1/check-runs" || q.Get("filter") != "latest" || page < 1 || per < 1 {
			t.Errorf("unexpected request %s", r.URL)
		}
		if page == failPage {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		start := (page - 1) * per
		if repeat && page > 1 {
			start--
		}
		runs := []map[string]any{}
		for i := start; i < min(start+per, total); i++ {
			name := "E2E / job " + strconv.Itoa(i)
			if i == total-1 {
				name = "Konflux / api-on-push"
			}
			runs = append(runs, map[string]any{"id": total - i, "name": name, "status": "completed", "conclusion": "success"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": total, "check_runs": runs})
	}))
	t.Cleanup(srv.Close)
	return NewGitHubDelivery(srv.URL, "app/repo", "", "", "", "")
}

func TestCheckRunsReadsEveryPage(t *testing.T) {
	// Verifies: FLT-DLV-12.03
	for _, tc := range []struct {
		name         string
		total, calls int
		repeat       bool
	}{
		{name: "one page", total: 76, calls: 1},
		{name: "exactly one full page", total: 100, calls: 1},
		{name: "build on the second page", total: 110, calls: 2},
		{name: "two full pages", total: 200, calls: 2},
		{name: "a run repeats across pages", total: 110, calls: 2, repeat: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			runs, err := checkRunsServer(t, tc.total, 0, tc.repeat, &calls).CheckRuns(context.Background(), "c1")
			if err != nil {
				t.Fatalf("CheckRuns: %v", err)
			}
			if len(runs) != tc.total || calls != tc.calls {
				t.Errorf("read %d runs in %d calls, want %d in %d", len(runs), calls, tc.total, tc.calls)
			}
			if builds, _ := classifyChecks(runs); len(builds) != 1 || builds[0].component != "api" {
				t.Errorf("builds = %+v, want the api build", builds)
			}
		})
	}
}

func TestCheckRunsFailsRatherThanPartial(t *testing.T) {
	// Verifies: FLT-DLV-12.03
	for _, tc := range []struct {
		name            string
		total, failPage int
	}{
		{name: "second page fails", total: 110, failPage: 2},
		{name: "more runs than the page limit", total: checkRunsPerPage*checkRunsMaxPages + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			runs, err := checkRunsServer(t, tc.total, tc.failPage, false, &calls).CheckRuns(context.Background(), "c1")
			if err == nil || runs != nil {
				t.Errorf("got %d runs and err %v, want an error and no partial list", len(runs), err)
			}
		})
	}
}
