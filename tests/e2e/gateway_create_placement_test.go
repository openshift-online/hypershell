package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/openshift-online/hypershell/tests/e2e/driver"
)

// nameDriver is a minimal E2EInfraDriver whose only live method is Name(); any
// other call reaches the nil embedded interface and panics, proving the request
// builders under test consult only the driver name.
type nameDriver struct {
	driver.E2EInfraDriver
	name string
}

func (d nameDriver) Name() string { return d.name }

// decodeRequest marshals a create request and decodes it into a generic map so a
// test can assert exactly which wire fields are present.
func decodeRequest(t *testing.T, req gatewayCreateRequest) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal gateway create request: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatalf("unmarshal gateway create request: %v", err)
	}
	return got
}

// placementSelector pulls the placement.selector array out of a decoded create
// request, or nil when placement/selector is absent.
func placementSelector(t *testing.T, got map[string]any) []string {
	t.Helper()
	placement, ok := got["placement"].(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := placement["selector"].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// A non-matrix suite (nil matrixTarget) keeps the driver's requirement selector
// and never sends cluster_id, preserving existing single-cluster and performance
// behavior.
func TestGatewayCreateRequestForSuiteRequirement(t *testing.T) {
	s := &E2ESuite{driver: nameDriver{name: "kind"}}

	req := s.gatewayCreateRequestForSuite("e2e-gw")
	if req.Placement == nil || len(req.Placement.Selector) != 1 || req.Placement.Selector[0] != "provider/kind" {
		t.Fatalf("non-matrix request should carry the Kind capability selector, got %+v", req.Placement)
	}

	got := decodeRequest(t, req)
	if _, ok := got["cluster_id"]; ok {
		t.Fatalf("placement wire payload must not contain cluster_id: %v", got)
	}
	if _, ok := got["placement"]; !ok {
		t.Fatalf("placement wire payload must contain placement: %v", got)
	}
}

// assertLandedOnMatrixCluster is a no-op for a non-matrix suite, passes when the
// gateway landed on the pinned cluster, and fails when it landed on no cluster or
// another one.
// Verifies: E2E-CORE-30.01
func TestAssertLandedOnMatrixCluster(t *testing.T) {
	nonMatrix := &E2ESuite{}
	if err := nonMatrix.assertLandedOnMatrixCluster("cluster-anything"); err != nil {
		t.Fatalf("non-matrix suite must be a no-op, got %v", err)
	}

	s := &E2ESuite{matrixTarget: &matrixTarget{ID: "id-A", Name: "cluster-a"}}
	if err := s.assertLandedOnMatrixCluster("id-A"); err != nil {
		t.Fatalf("landing on the pinned cluster must pass, got %v", err)
	}
	if err := s.assertLandedOnMatrixCluster(""); err == nil {
		t.Fatal("resolving to no cluster must fail")
	}
	err := s.assertLandedOnMatrixCluster("id-B")
	if err == nil {
		t.Fatal("landing on another cluster must fail")
	}
	if !strings.Contains(err.Error(), "id-B") || !strings.Contains(err.Error(), "cluster-a") {
		t.Fatalf("diagnostic must name both clusters, got %q", err.Error())
	}
}

// The P2.4 contract-negative and late-binding probes keep their own request shapes
// and never carry cluster_id, so they exercise the placement-validation path
// regardless of which cluster a matrix suite targets.
func TestContractNegativeProbesNotTargeted(t *testing.T) {
	for _, driverName := range []string{"kind", "openshift"} {
		got := decodeRequest(t, gatewayCreateRequestForDriver("e2e-probe", driverName))
		if _, ok := got["cluster_id"]; ok {
			t.Fatalf("%s placement probe must not carry cluster_id: %v", driverName, got)
		}
	}
}

// sanitizeLabel makes a label or cluster name safe as a gateway-name segment.
func TestSanitizeLabel(t *testing.T) {
	if got := sanitizeLabel("provider/aws"); got != "provider-aws" {
		t.Fatalf("sanitizeLabel(provider/aws) = %q, want provider-aws", got)
	}
}
