package ciTrusts

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"gorm.io/gorm"
)

// A tombstone without a revocation state predates durable deletion, or was
// written by an older API server during a rolling update; the control plane
// sees it as finalized, so the orphan sweep removes its artifacts.
// Verifies: PLAT-CITR-29.09
func TestCITrustToProto_TombstoneWithoutStateIsFinalized(t *testing.T) {
	trust := &CITrust{Name: "ct"}
	trust.DeletedAt = gorm.DeletedAt{Valid: true}
	got := ciTrustToProto(trust)
	if !got.GetDeleted() || got.GetRevocationState() != RevocationStateFinalized {
		t.Errorf("deleted=%v state=%q, want true, %q", got.GetDeleted(), got.GetRevocationState(), RevocationStateFinalized)
	}
	pending := RevocationStatePending
	trust.RevocationState = &pending
	if got := ciTrustToProto(trust); got.GetRevocationState() != RevocationStatePending {
		t.Errorf("state = %q, want pending", got.GetRevocationState())
	}
	live := &CITrust{Name: "live", RevocationState: &pending}
	if got := ciTrustToProto(live); got.GetDeleted() || got.RevocationState != nil {
		t.Errorf("a live trust must carry no revocation context: %+v", got)
	}
}

type countingRevocationDao struct {
	RevocationDao
	rows []PendingRevocationCount
	err  error
}

func (d countingRevocationDao) CountPendingRevocations(ctx context.Context) ([]PendingRevocationCount, error) {
	if _, ok := ctx.Deadline(); !ok {
		return nil, context.DeadlineExceeded
	}
	return d.rows, d.err
}

// Verifies: PLAT-CITR-29.04
func TestRevocationCollector_ExportsPendingByCluster(t *testing.T) {
	c := newRevocationCollector(countingRevocationDao{rows: []PendingRevocationCount{
		{ClusterID: "c-1", Count: 2}, {ClusterID: "c-2", Count: 1},
	}})
	want := `
# HELP hypershell_ci_trust_revocations_pending Number of deleted CITrusts whose access revocation is pending, by revocation cluster.
# TYPE hypershell_ci_trust_revocations_pending gauge
hypershell_ci_trust_revocations_pending{cluster_id="c-1"} 2
hypershell_ci_trust_revocations_pending{cluster_id="c-2"} 1
`
	if err := testutil.CollectAndCompare(c, strings.NewReader(want)); err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewPedanticRegistry()
	reg.MustRegister(newRevocationCollector(countingRevocationDao{err: context.Canceled}))
	if _, err := reg.Gather(); err == nil {
		t.Error("a failed count must surface as a collection error, not a zero gauge")
	}
}

// sweepCountingDao counts the deleted-gateway sweep passes.
type sweepCountingDao struct {
	RevocationDao
	passes atomic.Int32
}

func (d *sweepCountingDao) TombstoneTrustsOfDeletedGateways(ctx context.Context) (int64, error) {
	if _, ok := ctx.Deadline(); !ok {
		return 0, errors.New("the sweep pass must have a deadline")
	}
	d.passes.Add(1)
	return 1, nil
}

// The deleted-gateway sweep runs at each tick and stops with its context.
// Verifies: PLAT-CITR-29
func TestDeletedGatewaySweepLoop_RunsAndStops(t *testing.T) {
	dao := &sweepCountingDao{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		runDeletedGatewaySweepLoop(ctx, dao, time.Millisecond)
		close(done)
	}()
	deadline := time.After(5 * time.Second)
	for dao.passes.Load() < 2 {
		select {
		case <-deadline:
			t.Fatalf("passes = %d, want at least 2", dao.passes.Load())
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep loop must exit when its context is cancelled")
	}
}

// GatewayKeycloakClientID reads the persisted client_id and falls back to the
// gateway id for every value that is not an object with a non-empty string
// client_id, so a malformed value never blocks a delete (PLAT-CITR-13,
// PLAT-CITR-29).
func TestGatewayKeycloakClientID_FallsBackToTheGatewayID(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := map[string]struct {
		oidc *string
		want string
	}{
		"nil":             {nil, "gw-1"},
		"empty":           {str(""), "gw-1"},
		"json null":       {str("null"), "gw-1"},
		"no client_id":    {str(`{"issuer":"x"}`), "gw-1"},
		"empty client_id": {str(`{"client_id":""}`), "gw-1"},
		"client_id":       {str(`{"client_id":"kc-1"}`), "kc-1"},
		"string value":    {str(`"kc-1"`), "gw-1"},
		"array value":     {str(`["kc-1"]`), "gw-1"},
		"number id":       {str(`{"client_id":5}`), "gw-1"},
		"not json":        {str(`{client_id`), "gw-1"},
		"other key case":  {str(`{"CLIENT_ID":"kc-1"}`), "gw-1"},
		"null client_id":  {str(`{"client_id":null}`), "gw-1"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := GatewayKeycloakClientID("gw-1", tc.oidc); got != tc.want {
				t.Errorf("GatewayKeycloakClientID = %q, want %q", got, tc.want)
			}
		})
	}
}

// sourceDao answers the revocation source of a delete.
type sourceDao struct {
	CITrustDao
	src RevocationSource
}

func (d sourceDao) RevocationSource(context.Context, string, string) (RevocationSource, error) {
	return d.src, nil
}

// A delete records a pending tombstone only for a trust that a control plane
// reported realized on a gateway with a cluster; otherwise the tombstone is
// finalized, with the same revocation context (PLAT-CITR-29.10).
// Verifies: PLAT-CITR-29.10
func TestRevocationContext_FinalizedUnlessRealizedOnACluster(t *testing.T) {
	realized := func() *CITrust {
		endpoint := "/api/hypershell/v1/ci/token"
		return &CITrust{GatewayID: "gw-1", CIProviderID: "cip-1", StatusExchangeEndpoint: &endpoint}
	}
	empty := ""
	cases := map[string]struct {
		trust   *CITrust
		cluster string
		want    string
	}{
		"realized on a cluster":        {realized(), "cluster-1", RevocationStatePending},
		"realized without a cluster":   {realized(), "", RevocationStateFinalized},
		"never realized":               {&CITrust{GatewayID: "gw-1", CIProviderID: "cip-1"}, "cluster-1", RevocationStateFinalized},
		"empty status is not realized": {&CITrust{GatewayID: "gw-1", CIProviderID: "cip-1", StatusWorkspace: &empty}, "cluster-1", RevocationStateFinalized},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := &sqlCITrustService{dao: sourceDao{src: RevocationSource{
				GatewayFound: true, ClusterID: tc.cluster, Oidc: nil,
				ForgeFound: true, Forge: "github", IdpAlias: "github-actions-1",
			}}}
			rc, err := s.revocationContext(context.Background(), tc.trust)
			if err != nil {
				t.Fatal(err)
			}
			if rc.State != tc.want {
				t.Errorf("state = %q, want %q", rc.State, tc.want)
			}
			if rc.ClusterID != tc.cluster || rc.GatewayClientID != "gw-1" || rc.Forge != "github" || rc.IdpAlias != "github-actions-1" {
				t.Errorf("context = %+v, want the full revocation context", rc)
			}
		})
	}
}

// Only a registered control plane gets the tombstone on a delete event; every
// other caller, and a failed classification, gets no payload (SEC-RBAC-27.08).
// Without RBAC (nil classifier) every caller gets it.
// Verifies: SEC-RBAC-27.08
func TestWatchTombstoneReader_OnlyForControlPlanes(t *testing.T) {
	cases := map[string]struct {
		classify func(context.Context) (bool, error)
		want     bool
	}{
		"rbac off":      {nil, true},
		"control plane": {func(context.Context) (bool, error) { return true, nil }, true},
		"user":          {func(context.Context) (bool, error) { return false, nil }, false},
		"lookup fails":  {func(context.Context) (bool, error) { return true, errors.New("db down") }, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := &ciTrustGRPCHandler{controlPlaneCaller: tc.classify}
			if got := h.tombstoneReader(context.Background()); got != tc.want {
				t.Errorf("tombstoneReader = %v, want %v", got, tc.want)
			}
		})
	}
}
