package authz_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/onsi/gomega"

	"github.com/openshift-online/hypershell/components/api-server/plugins/ciBroker"
	"github.com/openshift-online/hypershell/components/api-server/test"
)

// The test server runs the production chain: POST on the exact broker path
// skips authentication and reaches the broker, which answers 503 because the
// test environment has no broker settings. Every other method and path near
// it needs normal authentication.
// Verifies: SEC-RBAC-11.01, PLAT-CITR-19.05
func TestCIBrokerRouteOnTheServerChain(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	body := `{"provider":"github-actions","subject_token":"x","audience":"hypershell-api"}`

	do := func(method, path string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, h.RestURL(path), strings.NewReader(body))
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		Expect(err).NotTo(HaveOccurred())
		t.Cleanup(func() { _ = resp.Body.Close() })
		return resp
	}

	resp := do(http.MethodPost, ciBroker.Route)
	Expect(resp.StatusCode).To(Equal(http.StatusServiceUnavailable))
	Expect(resp.Header.Get("Cache-Control")).To(Equal("no-store"))

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, ciBroker.Route},
		{http.MethodPost, ciBroker.Route + "/x"},
		{http.MethodPost, ciBroker.Route + "s"},
	} {
		resp := do(c.method, c.path)
		Expect(resp.StatusCode).To(Equal(http.StatusUnauthorized), "%s %s", c.method, c.path)
	}
}

// The PostgreSQL single-use record accepts a CI token once, even under
// concurrent requests; a release lets the token be accepted again; and the
// purge deletes only records whose exp is more than the skew in the past.
// Verifies: PLAT-CITR-24.02, PLAT-CITR-24.05
func TestCIBrokerUsedTokensInPostgres(t *testing.T) {
	h, _ := test.RegisterIntegration(t)
	used := ciBroker.NewGormUsedTokens(h.DBFactory)
	ctx := context.Background()
	exp := time.Now().Add(time.Minute)

	var accepted, replayed atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			again, err := used.Accept(ctx, "provider-a", "jti-1", exp)
			if err != nil {
				t.Errorf("Accept: %v", err)
				return
			}
			if again {
				replayed.Add(1)
				return
			}
			accepted.Add(1)
		}()
	}
	wg.Wait()
	Expect(accepted.Load()).To(Equal(int32(1)))
	Expect(replayed.Load()).To(Equal(int32(9)))

	// The same jti under another provider is a different record.
	again, err := used.Accept(ctx, "provider-b", "jti-1", exp)
	Expect(err).NotTo(HaveOccurred())
	Expect(again).To(BeFalse())

	Expect(used.Release(ctx, "provider-a", "jti-1")).To(Succeed())
	again, err = used.Accept(ctx, "provider-a", "jti-1", exp)
	Expect(err).NotTo(HaveOccurred())
	Expect(again).To(BeFalse(), "a released token is accepted again")

	// The purge compares exp with the database clock (NOW()), not the clock
	// of the replica that runs it. Read that clock so that the test does not
	// depend on the skew between the test process and the database.
	var now time.Time
	Expect(h.DBFactory.New(ctx).Raw(`SELECT NOW()`).Row().Scan(&now)).To(Succeed())
	for jti, e := range map[string]time.Time{
		"old":    now.Add(-2 * time.Minute),
		"recent": now.Add(-30 * time.Second),
		"future": now.Add(time.Minute),
	} {
		again, err := used.Accept(ctx, "provider-c", jti, e)
		Expect(err).NotTo(HaveOccurred())
		Expect(again).To(BeFalse())
	}
	n, err := used.Purge(ctx, ciBroker.ExpirySkew)
	Expect(err).NotTo(HaveOccurred())
	Expect(n).To(Equal(int64(1)))
	for jti, wantReplayed := range map[string]bool{"old": false, "recent": true, "future": true} {
		again, err := used.Accept(ctx, "provider-c", jti, now.Add(time.Minute))
		Expect(err).NotTo(HaveOccurred())
		Expect(again).To(Equal(wantReplayed), "jti %s", jti)
	}
}
