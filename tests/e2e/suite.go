package e2e

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"golang.org/x/sync/errgroup"

	sdktypes "github.com/openshift-online/hypershell/components/sdk-go/types"
	"github.com/openshift-online/hypershell/tests/e2e/apiclient"
	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

// Run modes. perf is retained only as an explicitly invalid value from the former
// shell harness; performance now uses a standalone Go benchmark. long is the
// default so a plain `go test` runs every step.
const (
	modeShort = "short"
	modeLong  = "long"
	modePerf  = "perf"
)

// step tags select which modes a step runs in.
const (
	tagShort = "short" // runs in short and long
	tagLong  = "long"  // runs in long only
)

// E2ESuite is the single testify suite that drives the ordered phase steps P0-P3
// as named subtests. Shared state (tokens, discovered endpoints, seeded ids) is
// established in SetupSuite and reused across steps; TearDownSuite restores GC
// timing and deletes the suite's gateways. Go's native test output is the result
// report.
type E2ESuite struct {
	logger *harness.Logger
	suite.Suite

	driver  driver.E2EInfraDriver
	clients *harness.Clients
	runner  *harness.CommandRunner
	// reporter emits the opt-in structured run stream when E2E_REPORT_JSON=1; it
	// is nil (a no-op) by default, so the suite's behavior is unchanged when the
	// feature is off. It is shared across step clones through an explicit pointer.
	reporter *harness.Reporter

	mode        string
	concurrency int
	ctx         context.Context
	runID       string
	// startedAt bounds log scans (for example the control-plane Unauthenticated
	// check) to activity during this run, ignoring stale pre-run log noise.
	startedAt time.Time

	apiHost      string
	admin        *apiclient.Client
	clusterID    string
	sandboxImage string

	// matrixTarget, when set (by the matrix runner), pins every positive
	// workflow and provisioning create to one cluster: it places by the
	// target's selector (managed-cluster/<name>) and asserts the gateway lands on that cluster (E2E-CORE-30). A plain
	// single-cluster or performance run leaves it nil and keeps the driver's
	// requirement selector. nameSuffix is appended to the run id so each
	// per-cluster suite's gateway names are unique.
	matrixTarget *matrixTarget
	nameSuffix   string

	// primary is the P1 gateway the read-only steps reuse.
	primary driver.GatewayRef
	// primaryRouteAddress is the API-published route_address of the primary gateway
	// (grpcs://host:443), captured in P1.1. P1.4/P1.5 discover the gateway endpoint
	// from it, so route discovery needs no Kubernetes context (E2E-CORE-39).
	primaryRouteAddress string
	// primaryWorkspaceMode is the primary gateway's OpenShell workspace mode,
	// captured when the gateway reaches Running, so sandbox-wait helpers can
	// locate its sandbox pods (managed mode runs them in per-workspace
	// namespaces; see openshell-gateway.spec.md, "Gateway Workspace Mode").
	primaryWorkspaceMode string
	// primaryGatewayToken is the per-gateway admin token acquired in P1.3 for the
	// CLI steps (P1.4/P1.5).
	primaryGatewayToken driver.Token
	// serviceAccounts is set only for E2E_GATEWAY_AUTH=service_account runs and is
	// shared with per-step clones.
	serviceAccounts *gatewayServiceAccountStore
	// primaryLocalName is the CLI's local handle for the primary gateway.
	primaryLocalName string
	// primaryReadyGateway is the primary gateway's Running response (status
	// conditions, workspace mode, route address) recorded during provisioning so
	// P1.1 can assert it without re-provisioning.
	primaryReadyGateway *sdktypes.Gateway
	// primaryProvisionDuration is the measured create-to-Running time (TTR) P1.1
	// logs.
	primaryProvisionDuration time.Duration
	// primaryEndpoint is the discovered primary gateway endpoint recorded during
	// provisioning for P1.4.
	primaryEndpoint string
	// primaryState provisions the shared primary gateway exactly once, whether that
	// happens eagerly at Phase-P1 start or lazily when an isolated step that reads
	// the primary gateway calls ensurePrimaryGateway. It is shared across step
	// clones through an explicit pointer so every step observes the same gateway.
	primaryState  *primaryGatewayState
	gateways      *gatewayTracker
	cliCache      *cliCache
	failures      *failureRecorder
	orphan        *orphanReaper
	gcTimingLease *namespaceGCTimingLease
}

// primaryGatewayState holds the shared primary-gateway provisioning result. A full
// run (eager at Phase-P1 start), a Phase-P1 run, and an isolated step that reads
// the primary gateway all drive provisioning through once, so the gateway is
// created a single time and every step clone reads the same recorded artifacts.
type primaryGatewayState struct {
	once sync.Once

	ref               driver.GatewayRef
	ready             *sdktypes.Gateway
	provisionDuration time.Duration
	workspaceMode     string
	token             driver.Token
	endpoint          string
	localName         string
	routeAddress      string
}

type gatewayTracker struct {
	mu  sync.Mutex
	ids []string
}

type recordedFailure struct {
	stepID  string
	message string
}

// failureRecorder retains the first assertion failure across the main suite and
// parallel step clones so teardown diagnostics cannot displace the cause from the
// end of either the human log or the structured Glass stream.
type failureRecorder struct {
	mu    sync.Mutex
	first *recordedFailure
}

func (r *failureRecorder) record(stepID, message string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil {
		r.first = &recordedFailure{stepID: stepID, message: message}
	}
}

func (r *failureRecorder) get() (recordedFailure, bool) {
	if r == nil {
		return recordedFailure{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil {
		return recordedFailure{}, false
	}
	return *r.first, true
}

type cliCache struct {
	ownerTokens       sync.Map // CLI handle => *ownerTokenExpiry, shared by parallel steps
	mu                sync.Mutex
	caFilePath        string
	cliKubeconfigPath string
	openshiftCLIImage string
}

type orphanReaper struct {
	name   string
	done   <-chan error
	cancel context.CancelFunc
}

func newE2ESuite(d driver.E2EInfraDriver, clients *harness.Clients) *E2ESuite {
	return &E2ESuite{
		driver:       d,
		clients:      clients,
		gateways:     &gatewayTracker{},
		cliCache:     &cliCache{},
		primaryState: &primaryGatewayState{},
		failures:     &failureRecorder{},
	}
}

// SetupSuite establishes the shared state every step depends on: the run id, the
// discovered API host, the admin token and API client, and the seeded cluster id.
// In long mode it shortens the controller's namespace-GC timing for
// the P2.3 orphan-reaper assertion. A failure here fails the run; TearDownSuite
// still runs.
func (s *E2ESuite) SetupSuite() {
	s.ctx = s.T().Context()
	s.startedAt = time.Now()
	s.reporter = harness.NewReporterFromEnv(os.Stdout)
	s.runner = harness.NewCommandRunner(s.T().Logf)
	s.logger = harness.NewLogger(s.T().Logf, harness.ReporterSink(s.reporter)).WithStep("setup", nil)
	s.runner.SetLogger(s.logger)
	defer func() { s.logger = s.logger.WithStep("", s.T().Logf); s.runner.SetLogger(s.logger) }()
	// Report the run and its setup as soon as reporting is enabled, so even a
	// SetupSuite failure is visible as a started run with no terminal record
	// (interpreted as incomplete, never as passed).
	s.reporter.RunStarted(plannedReportSteps())
	s.reporter.StepStarted("setup", "suite-setup")
	setupStartedAt := time.Now()
	defer func() {
		s.reporter.StepFinished("setup", "suite-setup", outcomeFor(s.T()), time.Since(setupStartedAt))
	}()
	s.mode = envOrDefault("E2E_MODE", modeLong)
	s.Require().Truef(validE2EMode(s.mode), "invalid E2E_MODE %q (valid values: %s, %s)", s.mode, modeShort, modeLong)
	s.concurrency = intEnv("E2E_CONCURRENCY", 4)
	if s.concurrency < 1 {
		s.concurrency = 1
	}
	s.runID = strconv.FormatInt(time.Now().Unix()%100000, 10)
	if s.nameSuffix != "" {
		s.runID = s.runID + "-" + s.nameSuffix
	}

	sandboxImage, err := readSandboxImage(filepath.Join(repoRoot(), "OPENSHELL_VERSION"))
	s.Require().NoError(err, "resolve shared e2e and Kind-preload workload image")
	s.sandboxImage = sandboxImage
	s.Logf("sandbox workload image=%s", sandboxImage)

	gatewayAuth, err := resolveGatewayAuth(os.Getenv(envGatewayAuth), s.mode)
	s.Require().NoError(err, "invalid gateway authentication mode")

	s.Logf("e2e mode=%s concurrency=%d driver=%s runID=%s", s.mode, s.concurrency, s.driver.Name(), s.runID)
	if gatewayTLSInsecure(s.driver.Name()) {
		s.Logf("WARNING: OPENSHELL_GATEWAY_INSECURE=true - gateway TLS verification is disabled; use only as a local diagnostic override")
	}
	if gatewayAuth == gatewayAuthServiceAccount {
		s.serviceAccounts = newGatewayServiceAccountStore(gatewayOIDCIssuer(), s.runID)
		s.Logf("gateway auth=%s: gateway service accounts; no token exchange, impersonation, platform:admin, or Keycloak admin credentials", gatewayAuth)
	}

	var apiHost string
	var tok driver.Token
	g, ctx := errgroup.WithContext(s.ctx)
	g.SetLimit(s.concurrency)
	g.Go(func() error {
		var err error
		apiHost, err = s.driver.DiscoverAPIHost(ctx)
		if err != nil {
			return fmt.Errorf("discover API host: %w", err)
		}
		return nil
	})
	if s.mode == modeLong {
		g.Go(func() error {
			for _, credentials := range []driver.Credentials{s.devCreds(), s.platformAdminCreds()} {
				if err := s.driver.CreateTestUser(ctx, credentials.Username, credentials.Password); err != nil {
					return fmt.Errorf("ensure long-mode test user %s: %w", credentials.Username, err)
				}
			}
			return nil
		})
	}
	g.Go(func() error {
		var err error
		tok, err = s.acquireAdminToken(ctx)
		if err != nil {
			return fmt.Errorf("acquire admin OIDC token: %w", err)
		}
		return nil
	})
	if s.mode == modeLong {
		interval := durationSecondsEnv("E2E_GATEWAY_NAMESPACE_GC_INTERVAL", 30*time.Second)
		grace := durationSecondsEnv("E2E_GATEWAY_NAMESPACE_GC_GRACE_PERIOD", 30*time.Second)
		s.runner.Comment("shorten controller namespace-GC timing to interval=%s grace=%s for the P2.3 orphan-reaper assertion", interval, grace)
		g.Go(func() error {
			lease, err := acquireNamespaceGCTiming(ctx, s.driver, interval, grace)
			if err != nil {
				return fmt.Errorf("configure namespace GC timing: %w", err)
			}
			s.gcTimingLease = lease
			return nil
		})
	}
	s.Require().NoError(g.Wait(), "parallel suite setup")
	s.apiHost = apiHost

	api, err := s.driver.APIClient(s.ctx, tok)
	s.Require().NoError(err, "build admin API client")
	s.admin, err = s.renewingAdminClient(api, tok)
	s.Require().NoError(err, "configure admin token renewal")

	// Reap stale e2e gateways leaked by an abnormally terminated prior run before
	// this run starts. Best-effort and non-fatal; see sweepStaleGateways.
	s.sweepStaleGateways(s.ctx)

	clusterID, err := s.discoverSeedIDs(s.ctx)
	s.Require().NoError(err, "discover seeded cluster id")
	s.clusterID = clusterID
	s.Logf("seed ids: cluster=%s", clusterID)

	// Seed the synthetic orphan and start its background reaper here, decoupled
	// from primary-gateway provisioning, so its sweep interval overlaps P1 and P2
	// and P2.3 only joins the result. An isolated P2.3 run self-seeds the reaper
	// (see p2_3DeletionAndGC). startOrphanReaper is a no-op outside long mode.
	if s.mode == modeLong {
		s.startOrphanReaper(s.T())
	}
}

// TearDownSuite restores GC timing, deletes the gateways the suite created, calls
// the driver cleanup hook. It is nil-safe so it can run even when SetupSuite
// failed partway, and it never panics on a cleanup error.
func (s *E2ESuite) TearDownSuite() {
	ctx := context.Background()
	// Emit the terminal run_finished only after cleanup has run, so it observes
	// cleanup errors and never reports passed before teardown completes. The
	// defer guarantees it is the last structured record even if teardown exits
	// early. failedBeforeCleanup isolates a cleanup-introduced failure from an
	// earlier phase failure for the cleanup step's own outcome.
	s.logger = s.logger.WithStep("cleanup", s.T().Logf)
	s.runner.SetLogger(s.logger)
	failedBeforeCleanup := s.T().Failed()
	diagnosticsCollected := false
	defer func() {
		verdict := outcomeFor(s.T())
		if failure, ok := s.failureSummary(); ok {
			s.reporter.RunFinished(verdict, time.Since(s.startedAt), failure)
			return
		}
		s.reporter.RunFinished(verdict, time.Since(s.startedAt))
	}()
	if failedBeforeCleanup {
		s.collectFailureDiagnostics()
		diagnosticsCollected = true
	}

	cleanupStartedAt := time.Now()
	s.reporter.StepStarted("cleanup", "suite-teardown")
	defer func() {
		cleanupOutcome := harness.OutcomePassed
		if s.T().Failed() && !failedBeforeCleanup {
			cleanupOutcome = harness.OutcomeFailed
		}
		s.reporter.StepFinished("cleanup", "suite-teardown", cleanupOutcome, time.Since(cleanupStartedAt))
		// A cleanup-only failure did not exist at the pre-cleanup collection point.
		// Finish the teardown section first, then capture what remains in the
		// independent diagnostics section.
		if s.T().Failed() && !diagnosticsCollected {
			s.collectFailureDiagnostics()
		}
	}()
	if s.orphan != nil && s.orphan.cancel != nil {
		s.orphan.cancel()
	}

	cleanupAPI := s.admin
	if s.driver != nil {
		if tok, err := s.acquireAdminToken(ctx); err == nil {
			if api, err := s.driver.APIClient(ctx, tok); err == nil {
				if renewing, err := s.renewingAdminClient(api, tok); err == nil {
					cleanupAPI = renewing
				}
			}
		}
	}
	// Gateway service accounts are credentials, not resources kept for inspection:
	// they are revoked and deleted, and their local secrets removed, even with
	// E2E_SKIP_CLEANUP=1. This runs before the gateways are deleted because the
	// service-account API lives under the gateway. It also retires the primary
	// gateway's service account here (rather than in P2.3) so that retirement
	// never races with the P2 steps -- notably P2.5 -- that use the primary gateway.
	var saClient gatewayServiceAccountClient
	if cleanupAPI != nil {
		saClient = cleanupAPI.OpenShellGatewayServiceAccounts()
	}
	s.cleanupGatewayServiceAccounts(ctx, saClient)
	if cleanupAPI != nil && os.Getenv("E2E_SKIP_CLEANUP") != "1" {
		g, ctx := errgroup.WithContext(ctx)
		g.SetLimit(max(1, s.concurrency))
		for _, id := range s.gatewayIDs() {
			id := id
			g.Go(func() error {
				return harness.Poll(ctx, 2*time.Second, 2*time.Minute, func(ctx context.Context) (bool, error) {
					err := cleanupAPI.Gateways().Delete(ctx, id)
					if err == nil {
						return true, nil
					}
					var apiErr *sdktypes.APIError
					if errors.As(err, &apiErr) {
						if apiErr.StatusCode == http.StatusNotFound {
							return true, nil
						}
						if apiErr.StatusCode >= http.StatusInternalServerError {
							return false, nil
						}
					}
					return false, fmt.Errorf("delete gateway %s: %w", id, err)
				})
			})
		}
		if err := g.Wait(); err != nil {
			reportingTest{T: s.T(), logger: s.logger, failures: s.failures}.Errorf("gateway cleanup: %v", err)
		}
	}

	if s.gcTimingLease != nil && (!s.T().Failed() || s.driver.Name() != "openshift") {
		if err := s.gcTimingLease.Release(ctx); err != nil {
			reportingTest{T: s.T(), logger: s.logger, failures: s.failures}.Errorf("restore namespace GC timing: %v", err)
		}
	}

	if s.driver != nil {
		if err := s.driver.DeSeedTestUsers(ctx); err != nil {
			reportingTest{T: s.T(), logger: s.logger, failures: s.failures}.Errorf("de-seed test users: %v", err)
		}
	}

}

// TestPhases drives the phase steps in canonical order. P0 and P1 are the
// sequential fail-fast gate (Require); on any gate failure the run stops rather
// than cascading into dependent steps. P2 and P3 use bounded parallel subtests;
// E2E_CONCURRENCY=1 preserves strict canonical order for debugging.
func (s *E2ESuite) TestPhases() {
	// Phase P0 -- preflight gate. Wrapped in a Phase-P0 subtest so a phase or step
	// can be targeted uniformly (TestE2E/TestPhases/Phase-P0[/P0.1-...]). A gate
	// failure FailNows its subtest, which marks this parent failed; the check below
	// stops the run before any dependent phase, preserving the fail-fast semantics.
	s.Run("Phase-P0", func() {
		s.gate("P0.1", "authentication", tagShort, s.p0_1Authentication)
		s.gate("P0.2", "environment-readiness", tagShort, s.p0_2EnvironmentReadiness)
	})
	if s.T().Failed() {
		s.T().FailNow()
	}

	// Phase P1 -- primary gateway up and reachable. The shared primary gateway is
	// provisioned once here (eager for full and Phase-P1 runs); isolated P2/P3
	// steps provision it lazily via ensurePrimaryGateway. The P1 steps are pure
	// functional assertions over that recorded provisioning.
	s.Run("Phase-P1", func() {
		s.ensurePrimaryGateway(s.T())
		s.gate("P1.1", "provisioning", tagShort, s.p1_1Provisioning)
		// P1.2 is the kube-level internal-posture check; it is long-only because short
		// mode is user-facing and SHALL NOT rely on a Kubernetes context (E2E-CORE-39).
		// The route reachability of P1.5 and the sandbox exec of P2.1 functionally prove
		// the Deployment, Service, and route in short mode.
		s.gate("P1.2", "infra-verification", tagLong, s.p1_2InfraVerification)
		s.gate("P1.3", "token-ca-trust", tagShort, s.p1_3TokenAndCATrust)
		s.gate("P1.4", "route-cli-registration", tagShort, s.p1_4RouteAndCLIRegistration)
		s.gate("P1.5", "connectivity", tagShort, s.p1_5Connectivity)
	})
	if s.T().Failed() {
		s.T().FailNow()
	}

	// Phase P2 -- hard behaviors, released in canonical phase order and bounded
	// by the configured concurrency.
	s.Require().NoError(s.refreshAdminToken(), "refresh admin token before P2")
	s.T().Run("Phase-P2", func(t *testing.T) {
		runParallelSubtests(t, s.concurrency, s.p2ParallelSteps())
	})

	// Phase P3 -- read-only verification. The bounded runner makes future P3
	// additions parallel without changing orchestration.
	s.Require().NoError(s.refreshAdminToken(), "refresh admin token before P3")
	s.T().Run("Phase-P3", func(t *testing.T) {
		runParallelSubtests(t, s.concurrency, []parallelSubtest{
			s.parallelStep("P3.1", "admin-inventory-validation", tagLong, (*E2ESuite).p3_1AdminInventory),
		})
	})

	// Phase P4 -- fail-closed (serial). P2.7 corrupts this environment's own copy of the
	// Vault serving CA (never the shared openshell-vault Secret), so the break cannot leak
	// to other environments on a shared cluster. Within this run it still makes Vault
	// unreachable for every gateway this control plane provisions (Vault is a black box
	// with no per-gateway overrides), which would disrupt concurrent provisioning. It
	// therefore runs serially as the final behavior check, after the parallel P2 wave and
	// read-only P3, and restores the CA copy before returning.
	s.Require().NoError(s.refreshAdminToken(), "refresh admin token before P2.7")
	s.step("P2.7", "vault-fail-closed", tagLong, s.p2_7VaultFailClosed)
}

// p2ParallelSteps returns the hard-behavior wave in canonical order. No P2 step
// stops or restarts the control plane, so the steps need no ordering barrier.
func (s *E2ESuite) p2ParallelSteps() []parallelSubtest {
	return []parallelSubtest{
		s.parallelStep("P2.1", "sandbox-lifecycle", tagShort, (*E2ESuite).p2_1SandboxLifecycle),
		s.parallelStep("P2.2", "rbac-enforcement", tagLong, (*E2ESuite).p2_2RBACEnforcement),
		s.parallelStep("P2.3", "deletion-namespace-gc", tagLong, (*E2ESuite).p2_3DeletionAndGC),
		s.parallelStep("P2.4", "managedcluster-lifecycle", tagLong, (*E2ESuite).p2_4ManagedClusterLifecycle),
		s.parallelStep("P2.5", "gateway-access-management", tagLong, (*E2ESuite).p2_5GatewayAccessManagement),
		s.parallelStep("P2.6", "gateway-service-accounts", tagLong, (*E2ESuite).p2_6GatewayServiceAccounts),
		// P2.7 (vault-fail-closed) is NOT here: it makes Vault unreachable for every gateway
		// of this environment, so it runs serially as the final step (see TestPhases, Phase-P4).
		s.parallelStep("P2.8", "gateway-sharing-rolebindings", tagLong, (*E2ESuite).p2_8GatewaySharingRoleBindings),
		s.parallelStep("P2.9", "kata-runtime", tagLong, (*E2ESuite).p2_9KataRuntime),
		s.parallelStep("P2.10", "alerting-signal", tagLong, (*E2ESuite).p2_10AlertingSignal),
		s.parallelStep("P2.11", "cli-ui-parity", tagLong, (*E2ESuite).p2_11CLIUIParity),
		// P2.12 acts as a platform-policy:admin and a gateway user and mutates
		// enforcement state, so it is long-only (E2E-CORE-50).
		s.parallelStep("P2.12", "platform-gateway-policies", tagLong, (*E2ESuite).p2_12PlatformGatewayPolicies),
		// P2.13 grants a PlatformServiceAccount access to the primary gateway and
		// mutates account state, so it is long-only (PLAT-PSA-18).
		s.parallelStep("P2.13", "platform-service-accounts", tagLong, (*E2ESuite).p2_13PlatformServiceAccounts),
	}
}

// gate runs a step on the sequential fail-fast critical path: if it fails, the
// orchestrator stops so dependent steps do not run against a broken precondition.
func (s *E2ESuite) gate(id, slug, tag string, fn func(t *testing.T)) {
	s.Require().NoError(s.refreshAdminToken(), "refresh admin token before %s", id)
	s.step(id, slug, tag, fn)
	if s.T().Failed() {
		s.T().FailNow()
	}
}

// step runs one phase step as a named subtest and applies mode gating. A step not
// in the active mode is skipped rather than silently passed; Go's test output is
// the canonical per-step result report.
func (s *E2ESuite) step(id, slug, tag string, fn func(t *testing.T)) {
	name := id + "-" + slug
	s.Run(name, func() {
		t := s.T()
		started := time.Now()
		s.reporter.StepStarted(id, slug)
		// Report the step outcome on every exit path, including a t.Skipf Goexit, a
		// t.Fatal, and a panic. On panic the step is reported failed and the panic
		// is re-raised so the suite's crash behavior and verdict are unchanged.
		defer func() {
			if r := recover(); r != nil {
				s.logger.WithStep(id, t.Logf).Additionalf("Step panicked: %v", r)
				s.reporter.StepFinished(id, slug, harness.OutcomeFailed, time.Since(started))
				panic(r)
			}
			s.reporter.StepFinished(id, slug, outcomeFor(t), time.Since(started))
		}()
		if !s.modeAllows(tag) {
			s.logger.WithStep(id, t.Logf).Additionalf("step %s is %s-only; mode is %s", id, tag, s.mode)
			t.Skipf("step %s is %s-only; mode is %s", id, tag, s.mode)
			return
		}
		previous := s.logger
		s.logger = previous.WithStep(id, t.Logf)
		s.runner.SetLogger(s.logger)
		defer func() { s.logger = previous; s.runner.SetLogger(previous) }()
		fn(t)
	})
}

func (s *E2ESuite) parallelStep(id, slug, tag string, fn func(*E2ESuite, *testing.T)) parallelSubtest {
	return parallelSubtest{
		name: id + "-" + slug,
		tag:  tag,
		run: func(t *testing.T) {
			started := time.Now()
			s.reporter.StepStarted(id, slug)
			defer func() {
				if r := recover(); r != nil {
					s.logger.WithStep(id, t.Logf).Additionalf("Step panicked: %v", r)
					s.reporter.StepFinished(id, slug, harness.OutcomeFailed, time.Since(started))
					panic(r)
				}
				s.reporter.StepFinished(id, slug, outcomeFor(t), time.Since(started))
			}()
			if !s.modeAllows(tag) {
				s.logger.WithStep(id, t.Logf).Additionalf("step %s is %s-only; mode is %s", id, tag, s.mode)
				t.Skipf("step %s is %s-only; mode is %s", id, tag, s.mode)
				return
			}
			stepSuite := s.cloneForStep(t, id)
			fn(stepSuite, t)
		},
	}
}

// outcomeFor maps a finished subtest's terminal state to a structured step
// outcome. A skipped subtest (including a mode-skipped step) reports skipped, a
// failed one reports failed, and neither can report passed.
func outcomeFor(t *testing.T) string {
	switch {
	case t.Skipped():
		return harness.OutcomeSkipped
	case t.Failed():
		return harness.OutcomeFailed
	default:
		return harness.OutcomePassed
	}
}

// plannedReportSteps is the canonical planned set carried by the run_started
// event, including the synthetic setup and teardown steps so a consumer can
// account for setup and cleanup work. It mirrors the step ids and slugs driven
// by TestPhases; a step that never runs (fail-fast) appears here but emits no
// started/finished pair, which a consumer reads as not-run.
func plannedReportSteps() []harness.PlannedStep {
	return []harness.PlannedStep{
		{StepID: "setup", Name: "suite-setup"},
		{StepID: "P0.1", Name: "authentication"},
		{StepID: "P0.2", Name: "environment-readiness"},
		{StepID: "P1.1", Name: "provisioning"},
		{StepID: "P1.2", Name: "infra-verification"},
		{StepID: "P1.3", Name: "token-ca-trust"},
		{StepID: "P1.4", Name: "route-cli-registration"},
		{StepID: "P1.5", Name: "connectivity"},
		{StepID: "P2.1", Name: "sandbox-lifecycle"},
		{StepID: "P2.2", Name: "rbac-enforcement"},
		{StepID: "P2.3", Name: "deletion-namespace-gc"},
		{StepID: "P2.4", Name: "managedcluster-lifecycle"},
		{StepID: "P2.5", Name: "gateway-access-management"},
		{StepID: "P2.6", Name: "gateway-service-accounts"},
		{StepID: "P2.8", Name: "gateway-sharing-rolebindings"},
		{StepID: "P2.9", Name: "kata-runtime"},
		{StepID: "P2.10", Name: "alerting-signal"},
		{StepID: "P2.11", Name: "cli-ui-parity"},
		{StepID: "P2.12", Name: "platform-gateway-policies"},
		{StepID: "P2.13", Name: "platform-service-accounts"},
		{StepID: "P3.1", Name: "admin-inventory-validation"},
		// P2.7 runs serially last (it makes the cluster Vault unreachable); see TestPhases.
		{StepID: "P2.7", Name: "vault-fail-closed"},
		{StepID: "cleanup", Name: "suite-teardown"},
	}
}

// cloneForStep gives a parallel subtest its own testify context, command logger,
// token, and API client. Cleanup, CLI caches, orphan state, and timing remain
// shared through explicitly synchronized pointers.
func (s *E2ESuite) cloneForStep(t *testing.T, stepID string) *E2ESuite {
	t.Helper()
	logger := s.logger.WithStep(stepID, t.Logf)
	tok, err := s.acquireAdminToken(t.Context())
	if err != nil {
		logger.Additionalf("acquire step admin OIDC token: %v", err)
		t.Fatalf("acquire step admin OIDC token: %v", err)
	}
	api, err := s.driver.APIClient(t.Context(), tok)
	if err != nil {
		logger.Additionalf("build step admin API client: %v", err)
		t.Fatalf("build step admin API client: %v", err)
	}
	api, err = s.renewingAdminClient(api, tok)
	if err != nil {
		t.Fatalf("configure step admin token renewal: %v", err)
	}
	runner := harness.NewCommandRunner(t.Logf)
	// Each parallel step's runner carries its own step id, so concurrent command
	// output is attributed to the correct step rather than guessed.
	runner.SetLogger(logger)
	clone := &E2ESuite{
		logger:                   logger,
		driver:                   s.driver,
		clients:                  s.clients,
		runner:                   runner,
		reporter:                 s.reporter,
		mode:                     s.mode,
		concurrency:              s.concurrency,
		ctx:                      s.ctx,
		runID:                    s.runID,
		startedAt:                s.startedAt,
		apiHost:                  s.apiHost,
		admin:                    api,
		clusterID:                s.clusterID,
		sandboxImage:             s.sandboxImage,
		matrixTarget:             s.matrixTarget,
		nameSuffix:               s.nameSuffix,
		primary:                  s.primary,
		primaryRouteAddress:      s.primaryRouteAddress,
		primaryGatewayToken:      s.primaryGatewayToken,
		primaryLocalName:         s.primaryLocalName,
		primaryWorkspaceMode:     s.primaryWorkspaceMode,
		primaryReadyGateway:      s.primaryReadyGateway,
		primaryProvisionDuration: s.primaryProvisionDuration,
		primaryEndpoint:          s.primaryEndpoint,
		primaryState:             s.primaryState,
		serviceAccounts:          s.serviceAccounts,
		gateways:                 s.gateways,
		cliCache:                 s.cliCache,
		failures:                 s.failures,
		orphan:                   s.orphan,
	}
	clone.SetT(t)
	return clone
}

// Retry one interrupted token POST, never a rejected login or a failed API
// operation. HTTP response errors are not transport errors from Client.Do.
func (s *E2ESuite) acquireAdminToken(ctx context.Context) (driver.Token, error) {
	tok, err := s.driver.AcquireOIDCToken(ctx, s.adminCreds())
	var transport *url.Error
	if ctx.Err() == nil && errors.As(err, &transport) && strings.EqualFold(transport.Op, http.MethodPost) &&
		(errors.Is(transport.Err, io.EOF) || errors.Is(transport.Err, io.ErrUnexpectedEOF)) {
		return s.driver.AcquireOIDCToken(ctx, s.adminCreds())
	}
	return tok, err
}

// refreshAdminToken re-acquires the admin token and rebuilds the admin API client.
// On failure it returns the error and leaves the existing client in place.
func (s *E2ESuite) refreshAdminToken() error {
	if s.driver == nil {
		return fmt.Errorf("infra driver is nil")
	}
	tok, err := s.acquireAdminToken(s.ctx)
	if err != nil {
		return fmt.Errorf("acquire admin token: %w", err)
	}
	api, err := s.driver.APIClient(s.ctx, tok)
	if err != nil {
		return fmt.Errorf("build admin API client: %w", err)
	}
	s.admin, err = s.renewingAdminClient(api, tok)
	return err
}

func (s *E2ESuite) renewingAdminClient(api *apiclient.Client, tok driver.Token) (*apiclient.Client, error) {
	return api.WithRenewal(tok.AccessToken, func(ctx context.Context) (string, error) {
		token, err := s.acquireAdminToken(ctx)
		return token.AccessToken, err
	})
}

// modeAllows reports whether a step with the given tag runs in the active mode.
func (s *E2ESuite) modeAllows(tag string) bool {
	if tag == tagShort {
		return true // short-tagged steps run in every mode
	}
	// long-tagged steps run only in long mode.
	return s.mode == modeLong
}

// longOnly runs a long-only sub-check of a short-tagged step as a named subtest.
// Outside long mode the sub-check is not registered at all (no subtest, no skip
// line), keeping a short run's output focused on what it actually exercised; the
// parent step's short-tagged assertions still run and report normally. A failure
// inside fn fails the subtest and its parent step.
//
// This differs from a mode-gated top-level step (see step/parallelStep), which
// SHALL t.Skip so the per-step pass/fail/skip report and the structured reporter
// account for it (e2e-testing.spec.md, Three-Outcome Reporting). A longOnly check
// is a sub-check within a step, not a reported step, so it carries no such record.
func (s *E2ESuite) longOnly(check string, fn func(t *testing.T)) {
	if !s.modeAllows(tagLong) {
		return
	}
	s.Run(check, func() {
		fn(s.T())
	})
}

func validE2EMode(mode string) bool {
	return mode == modeShort || mode == modeLong
}

// --- shared helpers ---

func (s *E2ESuite) adminCreds() driver.Credentials {
	return driver.Credentials{
		Username: envOrDefault("E2E_OIDC_USERNAME", "admin"),
		Password: envOrDefault("E2E_OIDC_PASSWORD", "admin"),
	}
}

func (s *E2ESuite) devCreds() driver.Credentials {
	return driver.Credentials{
		Username: envOrDefault("E2E_DEV_USERNAME", "developer"),
		Password: envOrDefault("E2E_DEV_PASSWORD", "developer"),
	}
}

func (s *E2ESuite) platformAdminCreds() driver.Credentials {
	return driver.Credentials{
		Username: envOrDefault("E2E_PLATFORM_ADMIN_USERNAME", "platform-admin"),
		Password: envOrDefault("E2E_PLATFORM_ADMIN_PASSWORD", "platform-admin"),
	}
}

// trackGateway records a gateway id for teardown cleanup.
func (s *E2ESuite) trackGateway(id string) {
	s.gateways.mu.Lock()
	defer s.gateways.mu.Unlock()
	s.gateways.ids = append(s.gateways.ids, id)
}

func (s *E2ESuite) gatewayIDs() []string {
	s.gateways.mu.Lock()
	defer s.gateways.mu.Unlock()
	out := make([]string, len(s.gateways.ids))
	copy(out, s.gateways.ids)
	return out
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// gatewayTLSInsecure honors only an explicit diagnostic override; SetupSuite
// logs a warning when it is set. Kind trusts the cluster's cert-manager CA via
// SSL_CERT_FILE (passed into the CLI container by
// scripts/kind/openshell-container.sh); OpenShift's endpoint is publicly trusted.
func gatewayTLSInsecure(_ string) bool {
	return os.Getenv("OPENSHELL_GATEWAY_INSECURE") == "true"
}

func intEnv(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// durationSecondsEnv reads a duration env var where a bare integer means seconds
// (the Bash contract), falling back to def.
func durationSecondsEnv(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	return def
}

// seedDefaults returns the driver-specific default seed cluster name.
func (s *E2ESuite) seedDefaults() (clusterName string) {
	clusterName = "local-kind"
	if s.driver.Name() == "openshift" {
		clusterName = "local-openshift"
	}
	return clusterName
}

// Logf is the single suite diagnostic entry point. The human sink remains the
// owning subtest; the optional reporter receives the same step-scoped message.
func (s *E2ESuite) Logf(format string, args ...any) {
	if s.logger == nil {
		s.T().Logf(format, args...)
		return
	}
	s.logger.Logf(format, args...)
}
func (s *E2ESuite) Log(args ...any) { s.Logf("%s", fmt.Sprintln(args...)) }

// Testify diagnostics must retain their failure semantics and also reach the
// structured sink. FailNow/Helper delegate to the original testing.T unchanged.
type reportingTest struct {
	*testing.T
	logger   *harness.Logger
	failures *failureRecorder
}

func (t reportingTest) Errorf(format string, args ...any) {
	t.Helper()
	message := fmt.Sprintf(format, args...)
	t.logger.Additionalf("%s", message)
	t.failures.record(t.logger.StepID(), message)
	t.T.Errorf("%s", message)
}
func (s *E2ESuite) Assert() *assert.Assertions {
	return assert.New(reportingTest{T: s.T(), logger: s.logger, failures: s.failures})
}
func (s *E2ESuite) Require() *require.Assertions {
	return require.New(reportingTest{T: s.T(), logger: s.logger, failures: s.failures})
}

func (s *E2ESuite) failureSummary() (harness.FailureSummary, bool) {
	failure, ok := s.failures.get()
	if !ok {
		return harness.FailureSummary{}, false
	}
	stepID := failure.stepID
	if stepID == "" {
		stepID = "unknown"
	}
	return harness.FailureSummary{StepID: stepID, Message: conciseFailure(failure.message)}, true
}

const maxFailureSummaryRunes = 800

// conciseFailure keeps the actionable Error and Messages sections from a
// Testify diagnostic while dropping stack paths and the redundant test name.
func conciseFailure(message string) string {
	safe := harness.RedactDiagnostic(message)
	parts := make([]string, 0, 4)
	capturing := false
	for _, line := range strings.Split(safe, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "Error Trace:"):
			capturing = false
		case strings.HasPrefix(line, "Error:"):
			capturing = true
			parts = append(parts, strings.TrimSpace(strings.TrimPrefix(line, "Error:")))
		case strings.HasPrefix(line, "Test:"):
			capturing = false
		case strings.HasPrefix(line, "Messages:"):
			capturing = true
			parts = append(parts, strings.TrimSpace(strings.TrimPrefix(line, "Messages:")))
		case capturing:
			parts = append(parts, line)
		}
	}
	if len(parts) == 0 {
		parts = append(parts, strings.TrimSpace(safe))
	}
	summary := strings.Join(strings.Fields(strings.Join(parts, " | ")), " ")
	runes := []rune(summary)
	if len(runes) > maxFailureSummaryRunes {
		summary = string(runes[:maxFailureSummaryRunes]) + " ...[truncated]"
	}
	return summary
}

// matrixTarget is one cluster the matrix covers and the selector its suite
// places by.
type matrixTarget struct {
	ID   string
	Name string
	// Selector is [managed-cluster/<name>], which targets the cluster directly.
	Selector []string
}
