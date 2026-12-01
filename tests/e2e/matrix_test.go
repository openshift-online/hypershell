package e2e

import (
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

// TestMatrix is the managed-cluster matrix runner (E2E-CORE-30). It runs the
// new release once on each cluster an operator chose for it, so the release gate
// covers cluster configurations the single-cluster gate never reaches: a spoke
// on another cluster, a different runtime, a different network.
//
// It reads GET /managed_clusters and keeps the registered clusters (non-empty
// oidc_subject). E2E_MATRIX_REQUIRED_CAPABILITY=<label> keeps only the clusters
// that opt in by advertising <label>. It then runs the E2ESuite in short mode
// exactly once per covered cluster, in parallel up to E2E_CONCURRENCY. Each
// suite pins its positive-workflow and provisioning gateways to its cluster with
// the platform-admin identity selector managed-cluster/<name> (PLAT-DATA-31),
// together with every capability label the cluster advertises, and asserts the
// gateway lands on exactly that cluster. Because the API rejects a named
// cluster that does not satisfy the other labels, each suite also checks that
// the cluster's advertised labels resolve. The suite count equals the covered
// cluster count, and no cluster is run twice.
//
// Short mode is user-facing and kube-free, so the matrix needs no Kubernetes context
// for any cluster and applies no last_seen_at health gate; it enumerates only
// registered clusters as a structural placement-eligibility precondition, not a
// health judgment (E2E-CORE-30.04, E2E-CORE-39).
// Verifies: E2E-CORE-30.01, E2E-CORE-30.02, E2E-CORE-30.03, E2E-CORE-30.04, E2E-CORE-30.05
func TestMatrix(t *testing.T) {
	// The matrix always runs short mode (the kube-free depth), uniformly across
	// hub and spokes.
	t.Setenv("E2E_MODE", modeShort)

	clients, err := harness.NewClients()
	if err != nil {
		t.Fatalf("build Kubernetes clients: %v", err)
	}
	d, err := driver.Resolve(t.Context(), clients, os.Getenv("E2E_INFRA_DRIVER"))
	if err != nil {
		t.Fatalf("resolve infra driver: %v", err)
	}

	ctx := t.Context()
	adminTok, err := d.AcquireOIDCToken(ctx, driver.Credentials{
		Username: envOrDefault("E2E_OIDC_USERNAME", "admin"),
		Password: envOrDefault("E2E_OIDC_PASSWORD", "admin"),
	})
	if err != nil {
		t.Fatalf("acquire admin token: %v", err)
	}
	api, err := d.APIClient(ctx, adminTok)
	if err != nil {
		t.Fatalf("build API client: %v", err)
	}
	list, err := api.ManagedClusters().List(ctx, nil)
	if err != nil {
		t.Fatalf("list managed clusters: %v", err)
	}

	// Only REGISTERED clusters (non-empty oidc_subject) are covered: an
	// unregistered cluster has no control plane to reconcile a gateway, and the
	// identity selector rejects it. This is a structural precondition, NOT a
	// health judgment: no last_seen_at gate is applied.
	//
	// E2E_MATRIX_REQUIRED_CAPABILITY, when set, narrows the matrix to the clusters
	// that opt in by advertising that label (E2E-CORE-30.05), so a cluster that is
	// not release quality (an experimental spoke) stays out of the gate. Unset
	// keeps the whole registered fleet.
	required := strings.TrimSpace(os.Getenv("E2E_MATRIX_REQUIRED_CAPABILITY"))
	clusters := make([]matrixCluster, 0, len(list.Items))
	for _, c := range list.Items {
		clusters = append(clusters, matrixCluster{ID: c.ID, Name: c.Name, OidcSubject: c.OidcSubject, Capabilities: c.Capabilities})
	}
	fleet := buildMatrixFleet(clusters, required)
	if required != "" {
		t.Logf("matrix limited to clusters advertising %s: %d of %d registered cluster(s) opted in", required, len(fleet.targets), fleet.registered)
	}
	if len(fleet.targets) == 0 {
		if required != "" {
			t.Fatalf("no registered managed cluster advertises %s (registered=%d of %d)", required, fleet.registered, len(list.Items))
		}
		t.Fatalf("no registered managed cluster (registered=%d of %d)", fleet.registered, len(list.Items))
	}

	concurrency := intEnv("E2E_CONCURRENCY", 4)
	if concurrency < 1 {
		concurrency = 1
	}

	var mu sync.Mutex
	outcomes := map[string]string{}
	// exercised records the clusters the matrix actually ran a suite for, so the
	// run can assert that every covered cluster ran once (E2E-CORE-30.02).
	exercised := map[string]bool{}

	sem := make(chan struct{}, concurrency)
	for _, target := range fleet.targets {
		target := target
		t.Run(target.Name, func(t *testing.T) {
			if concurrency > 1 {
				t.Parallel()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-t.Context().Done():
					return
				}
			}

			s := newE2ESuite(d, clients)
			// Pin positive creates to this one cluster and assert each gateway
			// lands on it (E2E-CORE-30). The suite runs short mode, so it never
			// opens a per-cluster kube context.
			s.matrixTarget = &target
			s.nameSuffix = sanitizeLabel(target.Name)

			mu.Lock()
			exercised[target.Name] = true
			mu.Unlock()

			suite.Run(t, s)

			mu.Lock()
			if t.Failed() {
				outcomes[target.Name] = "FAIL"
			} else {
				outcomes[target.Name] = "PASS"
			}
			mu.Unlock()
		})
	}

	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		var b strings.Builder
		b.WriteString("\n==================== E2E MATRIX (per cluster) ====================\n")
		for _, target := range fleet.targets {
			res := outcomes[target.Name]
			if res == "" {
				res = "UNKNOWN"
			}
			b.WriteString("  " + target.Name + " [" + strings.Join(target.Selector, ", ") + "]: " + res + "\n")
		}
		b.WriteString("  cost: " + strconv.Itoa(len(fleet.targets)) + " suite(s) for " + strconv.Itoa(len(fleet.targets)) + " covered cluster(s)\n")
		b.WriteString("==================================================================\n")
		t.Log(b.String())

		// Full cluster coverage: every covered cluster ran exactly one suite. This
		// guards against a cluster being silently dropped (for example a panic
		// before suite.Run), so a green matrix cannot hide an untested cluster
		// (E2E-CORE-30.02).
		var missing []string
		for _, target := range fleet.targets {
			if !exercised[target.Name] {
				missing = append(missing, target.Name)
			}
		}
		if len(missing) > 0 {
			t.Errorf("matrix did not run every covered cluster; missing: %s", strings.Join(missing, ", "))
		}
	})
}

// sanitizeLabel makes a cluster name or label safe as part of a gateway name
// (provider/aws -> provider-aws).
func sanitizeLabel(label string) string {
	r := strings.NewReplacer("/", "-", ".", "-", ":", "-", " ", "-", "_", "-")
	return strings.ToLower(r.Replace(label))
}

// managedClusterSelectorPrefix is the platform-admin identity selector namespace
// that pins a placement to one cluster by name (PLAT-DATA-31).
const managedClusterSelectorPrefix = "managed-cluster/"

// matrixCluster is the slice of a ManagedCluster the matrix enumerates.
type matrixCluster struct {
	ID           string
	Name         string
	OidcSubject  string
	Capabilities []string
}

// matrixFleet is the set of clusters the matrix covers.
type matrixFleet struct {
	// targets holds one entry per covered cluster, sorted by name: at
	// E2E_CONCURRENCY=1 the suites run sequentially in this order.
	targets []matrixTarget
	// registered counts clusters with a non-empty oidc_subject.
	registered int
}

// buildMatrixFleet picks the clusters the matrix covers (E2E-CORE-30): every
// registered cluster, or with a non-empty required label only those that
// advertise it (E2E-CORE-30.05). Each covered cluster gets exactly one target.
func buildMatrixFleet(clusters []matrixCluster, required string) matrixFleet {
	var fleet matrixFleet
	for _, c := range clusters {
		if c.OidcSubject == "" {
			continue
		}
		fleet.registered++
		if required != "" && !slices.Contains(c.Capabilities, required) {
			continue
		}
		fleet.targets = append(fleet.targets, matrixTarget{ID: c.ID, Name: c.Name, Selector: matrixSelector(c)})
	}
	sort.Slice(fleet.targets, func(i, j int) bool { return fleet.targets[i].Name < fleet.targets[j].Name })
	return fleet
}

// matrixSelector pins a placement to the cluster by name and requires every
// label it advertises. The required opt-in label is one of them. The API
// rejects a named cluster that does not satisfy the other labels (PLAT-DATA-31),
// so the suite also proves the cluster's advertised labels resolve.
func matrixSelector(c matrixCluster) []string {
	labels := slices.Clone(c.Capabilities)
	sort.Strings(labels)
	labels = slices.Compact(labels)
	return append(labels, managedClusterSelectorPrefix+c.Name)
}
