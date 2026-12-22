package e2e

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	sdktypes "github.com/openshift-online/hypershell/components/sdk-go/types"
	"github.com/openshift-online/hypershell/tests/e2e/apiclient"
	"github.com/openshift-online/hypershell/tests/e2e/driver"
	"github.com/openshift-online/hypershell/tests/e2e/harness"
)

// discoverSeedIDs resolves the seeded managed-cluster id the suite provisions
// gateways against, selecting by E2E_SEED_CLUSTER_NAME (driver-specific default)
// and requiring a registered cluster (non-empty oidc_subject).
func (s *E2ESuite) discoverSeedIDs(ctx context.Context) (clusterID string, err error) {
	clusterName := envOrDefault("E2E_SEED_CLUSTER_NAME", s.seedDefaults())

	clusters, err := s.admin.ManagedClusters().List(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("list managed clusters: %w", err)
	}
	for _, c := range clusters.Items {
		if clusterID != "" {
			break
		}
		if c.OidcSubject == "" {
			continue // not registered
		}
		if c.Name == clusterName {
			clusterID = c.ID
			break
		}
		if clusterID == "" {
			clusterID = c.ID // first registered as fallback
		}
	}
	if clusterID == "" {
		return "", fmt.Errorf("no registered managed cluster found (wanted %q; re-seed with `make %s-seed`)", clusterName, s.driver.Name())
	}
	return clusterID, nil
}

// --- Phase P0: preflight gate ---

// p0_1Authentication asserts the OIDC-authenticated API path: an unauthenticated
// call is 401 and the admin token is accepted. Long mode also checks that the BFF
// OIDC endpoints honor their contract and the control plane has no
// Unauthenticated gRPC errors.
// Verifies: E2E-CORE-33.01, E2E-CORE-33.02, E2E-CORE-33.04
func (s *E2ESuite) p0_1Authentication(t *testing.T) {
	// Unauthenticated API request is rejected with 401.
	s.runner.Comment("curl -s -o /dev/null -w '%%{http_code}' %s/api/hypershell/v1/gateways  # expect 401", s.apiHost)
	status, _, err := s.rawGet(s.apiHost+"/api/hypershell/v1/gateways", "")
	s.Require().NoError(err, "unauthenticated API probe")
	s.Assert().Equal(http.StatusUnauthorized, status, "unauthenticated API call must be 401")

	// Authenticated API request is accepted.
	s.runner.Show("GET %s/api/hypershell/v1/gateways  # with admin bearer", s.apiHost)
	_, err = s.admin.Gateways().List(t.Context(), nil)
	s.Require().NoError(err, "authenticated API call must succeed")

	s.longOnly("bff-oidc-contract", func(t *testing.T) {
		consoleHost, err := s.driver.DiscoverConsoleHost(t.Context())
		s.Require().NoError(err, "discover console host")
		s.assertBFFSession(consoleHost)
		s.assertBFFLogin(t, consoleHost)
	})

	s.longOnly("controller-grpc-auth", func(t *testing.T) {
		s.assertNoUnauthenticatedControllerLogs(t)
	})
}

func (s *E2ESuite) assertBFFSession(consoleHost string) {
	s.runner.Show("GET %s/auth/session  # expect {\"authenticated\":false}", consoleHost)
	status, body, err := s.rawGet(consoleHost+"/auth/session", "")
	if !s.Assert().NoError(err, "BFF /auth/session") {
		return
	}
	s.Assert().Equal(http.StatusOK, status, "BFF /auth/session status")
	s.Assert().Contains(string(body), "\"authenticated\":false", "BFF /auth/session body")
}

// Verifies: E2E-CORE-33.03
func (s *E2ESuite) assertBFFLogin(t *testing.T, consoleHost string) {
	s.runner.Show("GET %s/auth/login  # expect 302 to Keycloak with PKCE", consoleHost)
	client := &http.Client{
		Transport:     http.DefaultTransport,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, consoleHost+"/auth/login", nil)
	s.Require().NoError(err)
	resp, err := client.Do(req)
	if !s.Assert().NoError(err, "BFF /auth/login") {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	s.Assert().Equal(http.StatusFound, resp.StatusCode, "BFF /auth/login must 302")
	s.Assert().Contains(resp.Header.Get("Location"), "code_challenge_method=S256", "PKCE challenge method in redirect")
}

// Verifies: E2E-CORE-33.05
func (s *E2ESuite) assertNoUnauthenticatedControllerLogs(t *testing.T) {
	// Scope to logs produced since the run started: a long-idle cluster accumulates
	// benign token-expiry/recovery warnings that are not a failure of the watch
	// under test.
	logs, err := s.podLogsSince(t.Context(), s.driver.PlatformNamespace(), "app=hypershell-controller", s.startedAt)
	s.Require().NoError(err, "read controller logs")
	s.Assert().NotContains(logs, "Unauthenticated", "control plane gRPC watch must have no Unauthenticated errors since the run started")
}

// p0_2EnvironmentReadiness asserts the seed ids resolved (done in SetupSuite).
// Long mode also asserts the platform dependencies are healthy.
func (s *E2ESuite) p0_2EnvironmentReadiness(t *testing.T) {
	s.logger.Additionalf("verify seeded managed cluster and platform API dependencies")
	s.Assert().NotEmpty(s.clusterID, "seeded cluster id")
	s.longOnly("platform-dependencies", s.assertPlatformDependencies)
}

func (s *E2ESuite) assertPlatformDependencies(t *testing.T) {
	ctx := t.Context()

	// Platform dependencies are verified by their served API groups rather than
	// namespace-pinned deployments, so the check is portable across Kind and
	// OpenShift (which place these operators in different namespaces). Keycloak
	// health is already proven by P0.1 having acquired a token against it.
	for _, group := range []string{"gateway.networking.k8s.io", "cert-manager.io", "agents.x-k8s.io"} {
		served, err := s.clients.ServesAPIGroup(group)
		s.Require().NoErrorf(err, "query API group %s", group)
		s.Assert().Truef(served, "platform dependency API group %s must be served", group)
	}

	nps, err := s.clients.Kube.NetworkingV1().NetworkPolicies(s.driver.PlatformNamespace()).List(ctx, metav1.ListOptions{})
	s.Require().NoError(err, "list network policies")
	s.Assert().GreaterOrEqual(len(nps.Items), 1, "platform namespace should have baseline NetworkPolicies")
	for _, name := range []string{"hypershell-api-server", "hypershell-controller"} {
		deployment, err := s.clients.Kube.AppsV1().Deployments(s.driver.PlatformNamespace()).Get(ctx, name, metav1.GetOptions{})
		s.Require().NoErrorf(err, "get platform Deployment %s", name)
		desired := int32(1)
		if deployment.Spec.Replicas != nil {
			desired = *deployment.Spec.Replicas
		}
		s.Assert().Equalf(desired, deployment.Status.AvailableReplicas, "platform Deployment %s is available", name)
	}
}

// --- Phase P1: primary gateway up and reachable ---

// gatewayWorkspaceModes is the workspace-mode vocabulary the API server accepts
// (shared, managed, operator; see field_policy.go gatewayWorkspaceModes, with
// managed the create-time default). P1.1 asserts the primary gateway reports one
// of these.
var gatewayWorkspaceModes = []string{"shared", "managed", "operator"}

// ensurePrimaryGateway provisions the shared primary gateway exactly once and
// records its artifacts on the suite (or step clone), so every step that reads the
// primary gateway -- the P1 assertion steps and the P2/P3 steps that reuse it --
// sees the same ready gateway, token, endpoint, and CLI handle. It is idempotent:
// a full or Phase-P1 run provisions eagerly at Phase-P1 start, while an isolated
// step provisions lazily on first call. Safe for concurrent step clones because
// provisioning runs under primaryState.once.
func (s *E2ESuite) ensurePrimaryGateway(t *testing.T) {
	t.Helper()
	st := s.primaryState
	st.once.Do(func() { st.provision(s, t) })
	// Copy the shared result into this suite/clone so the existing readers
	// (s.primary, s.primaryGatewayToken, s.primaryLocalName, ...) work unchanged.
	s.primary = st.ref
	s.primaryReadyGateway = st.ready
	s.primaryProvisionDuration = st.provisionDuration
	s.primaryWorkspaceMode = st.workspaceMode
	s.primaryGatewayToken = st.token
	s.primaryEndpoint = st.endpoint
	s.primaryLocalName = st.localName
	s.primaryRouteAddress = st.routeAddress
}

// provision creates (or adopts) the primary gateway, waits for one API response
// that shows it fully ready (see primaryGatewayReadiness), acquires its per-gateway token, discovers
// its endpoint, and registers it with the CLI, recording each artifact on st. It
// runs under primaryState.once, so a provisioning failure (a testify FailNow)
// stops the calling step.
func (st *primaryGatewayState) provision(s *E2ESuite, t *testing.T) {
	t.Helper()
	start := time.Now()

	var created *sdktypes.Gateway
	if adoptID := os.Getenv("E2E_PRIMARY_GATEWAY_ID"); adoptID != "" {
		// Fast local iteration: adopt an already-running gateway and leave it in
		// place. It is never tracked for deletion, so TearDownSuite keeps it.
		s.Logf("adopting existing primary gateway %s (E2E_PRIMARY_GATEWAY_ID); it will not be deleted in teardown", adoptID)
		gw, err := s.admin.Gateways().Get(t.Context(), adoptID)
		s.Require().NoError(err, "get adopted primary gateway %s", adoptID)
		created = gw
	} else {
		prefix := envOrDefault("E2E_GATEWAY_NAME", "e2e-gw")
		if s.matrixTarget != nil {
			prefix = envOrDefault("E2E_MANAGED_GATEWAY_PREFIX", prefix)
		}
		name := fmt.Sprintf("%s-%s", prefix, s.runID)
		created = s.createGateway(t, name)
		s.trackGateway(created.ID)
	}
	st.ref = driver.GatewayRef{Name: created.Name, Namespace: created.Namespace, ID: created.ID}

	// One bounded poll accepts a single API response that is Running, has
	// observed its current generation, has complete provisioning conditions, and
	// publishes a route address. Checking all four on the same response keeps a
	// phase flip (a second reconcile pass, a pod restart) from slipping between
	// two separate waits (HYPERSHELL-492).
	readyTimeout := durationSecondsEnv("E2E_PROVISION_TIMEOUT", 180*time.Second) +
		durationSecondsEnv("E2E_CONDITIONS_SETTLE_TIMEOUT", 60*time.Second)
	running, last, err := waitPrimaryGatewayReady(t.Context(), 5*time.Second, readyTimeout, func(ctx context.Context) (*sdktypes.Gateway, error) {
		return s.admin.Gateways().Get(ctx, created.ID)
	})
	if err != nil {
		s.dumpGatewayDiagnostics(t, created.ID, last)
		s.Require().NoError(err, "primary gateway %s never became ready", created.ID)
	}
	st.ref.Namespace = running.Namespace
	st.ref.ClientID = s.requireGatewayClientID(running)
	st.workspaceMode = running.WorkspaceMode
	st.ready = running
	st.provisionDuration = time.Since(start)
	st.routeAddress = running.RouteAddress
	s.Logf("primary gateway %s (%s) ready: phase=%s generation=%d observed_generation=%d namespace=%s route=%s after %s",
		running.Name, running.ID, running.Phase, running.Generation, running.ObservedGeneration, running.Namespace, running.RouteAddress, st.provisionDuration)

	// Per-gateway token (the P1.3 artifact): a token exchange in identity mode, a
	// client_credentials token in service_account mode.
	tok := s.requireGatewayToken(t, t.Context(), st.ref, "acquire primary gateway token with openshell-admin role")
	s.Require().NotEmpty(tok.AccessToken, "primary gateway token")
	st.token = tok

	// Endpoint discovery + CLI registration (the P1.4 artifacts). The endpoint is
	// derived from the API-published route_address, so no per-cluster kube context
	// is required; short mode and the matrix register the CLI too (E2E-CORE-39).
	endpoint, err := gatewayEndpointFromRouteAddress(running.RouteAddress)
	s.Require().NoError(err, "derive primary gateway endpoint from route_address")
	st.endpoint = endpoint
	st.localName = s.registerGateway(t, st.ref, endpoint, tok.AccessToken)
}

// p1_1Provisioning asserts the shared primary gateway (created in setup via
// ensurePrimaryGateway) reached Running with its current generation observed,
// complete provisioning conditions, and a route address, all in one API
// response, plus a valid workspace mode, and logs the recorded provisioning duration (TTR). The
// gateway itself is created in setup, not here, so this step runs in isolation.
// Verifies: E2E-CORE-13.02
func (s *E2ESuite) p1_1Provisioning(t *testing.T) {
	s.ensurePrimaryGateway(t)
	s.Require().NotNil(s.primaryReadyGateway, "primary gateway provisioned in setup")
	// primaryReadyGateway is the one response that met every readiness check, so
	// phase, generation, conditions, and route all describe the same moment.
	s.Require().NoError(primaryGatewayReadiness(s.primaryReadyGateway), "primary gateway ready in one API response")
	s.Assert().Containsf(gatewayWorkspaceModes, s.primaryWorkspaceMode, "primary gateway workspace mode %q is valid", s.primaryWorkspaceMode)
	s.Logf("primary gateway %s (%s) provisioned to Running in %s (TTR)", s.primary.Name, s.primary.ID, s.primaryProvisionDuration)
}

// p1_2InfraVerification inspects the primary gateway's Kubernetes resources:
// Deployment, Service, server TLS secret, cert-manager Certificates, database
// credentials, and NetworkPolicy posture. The step is registered long-only, so
// every check here runs only in long mode.
// Verifies: E2E-CORE-13.04
func (s *E2ESuite) p1_2InfraVerification(t *testing.T) {
	s.ensurePrimaryGateway(t)
	s.logger.Additionalf("verify gateway deployment, service, TLS, and database configuration")
	ctx := t.Context()
	ns := s.primary.Namespace
	s.Require().NotEmpty(ns, "primary gateway namespace")

	var readyReplicas int32
	var clusterIP string
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(s.concurrency)
	g.Go(func() error {
		dep, err := s.clients.Kube.AppsV1().Deployments(ns).Get(gctx, "openshell-gateway", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get gateway deployment: %w", err)
		}
		readyReplicas = dep.Status.ReadyReplicas
		return nil
	})
	g.Go(func() error {
		svc, err := s.clients.Kube.CoreV1().Services(ns).Get(gctx, "openshell-gateway", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get gateway service: %w", err)
		}
		clusterIP = svc.Spec.ClusterIP
		return nil
	})
	s.Require().NoError(g.Wait(), "parallel gateway workload verification")
	s.Assert().GreaterOrEqual(int(readyReplicas), 1, "gateway deployment ready replicas")
	s.Assert().NotEmpty(clusterIP, "gateway service ClusterIP")

	s.assertGatewayInfraDetails(t, ns)
}

// assertGatewayInfraDetails checks the gateway's TLS, database credentials,
// config, and NetworkPolicy posture.
//
// TLS is provisioned by cert-manager Certificates (openshell-gateway-server),
// not a certgen Job; the populated server-TLS secret is the Certificate's
// output and the evidence the issuance succeeded.
func (s *E2ESuite) assertGatewayInfraDetails(t *testing.T, ns string) {
	var tlsCert, tlsKey []byte
	var databaseSecret map[string][]byte
	var managedNetworkPolicies int
	var caReady, serverReady bool
	g, ctx := errgroup.WithContext(t.Context())
	g.SetLimit(s.concurrency)
	g.Go(func() error {
		secret, err := s.clients.Kube.CoreV1().Secrets(ns).Get(ctx, "openshell-server-tls", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get gateway TLS secret openshell-server-tls: %w", err)
		}
		tlsCert = secret.Data["tls.crt"]
		tlsKey = secret.Data["tls.key"]
		return nil
	})
	g.Go(func() error {
		if _, err := s.clients.Kube.CoreV1().ConfigMaps(ns).Get(ctx, "openshell-gateway-config", metav1.GetOptions{}); err != nil {
			return fmt.Errorf("get gateway config ConfigMap: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		secret, err := s.clients.Kube.CoreV1().Secrets(ns).Get(ctx, "openshell-gateway-db-uri", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get gateway database credentials: %w", err)
		}
		databaseSecret = secret.Data
		return nil
	})
	g.Go(func() error {
		policies, err := s.clients.Kube.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{LabelSelector: "hypershell.redhat.io/managed=true"})
		if err != nil {
			return fmt.Errorf("list managed gateway NetworkPolicies: %w", err)
		}
		managedNetworkPolicies = len(policies.Items)
		return nil
	})
	g.Go(func() error {
		certificates := s.clients.Dynamic.Resource(schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}).Namespace(ns)
		ca, err := certificates.Get(ctx, "openshell-gateway-ca", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get gateway CA Certificate: %w", err)
		}
		server, err := certificates.Get(ctx, "openshell-gateway-server", metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("get gateway server Certificate: %w", err)
		}
		caReady = certificateReady(ca)
		serverReady = certificateReady(server)
		return nil
	})
	s.Require().NoError(g.Wait(), "parallel gateway infrastructure verification")
	s.Assert().NotEmpty(tlsCert, "server TLS cert populated")
	s.Assert().NotEmpty(tlsKey, "server TLS key populated")
	s.Require().NoError(validateGatewayDatabaseSecret(databaseSecret), "gateway database TLS credentials")
	s.Assert().Zero(managedNetworkPolicies, "control plane must not create managed gateway NetworkPolicies")
	s.Assert().True(caReady, "gateway CA Certificate Ready")
	s.Assert().True(serverReady, "gateway server Certificate Ready")

	// HYPERSHELL-369: no credential_driver -> the flat vault default, and both e2e
	// environments stand up a stand-in Vault (scripts/cluster/vault.sh). Reaching this
	// phase (provisioned + Running) already proves the two-stage fail-closed probes and
	// serving-CA propagation succeeded; assert the wiring explicitly. Use a fresh context:
	// the errgroup's ctx above is canceled once g.Wait() returns. See
	// specs/platform/openshell-gateway-credentials.spec.md (End-to-End Vault Coverage).
	vaultCtx := t.Context()
	cfg, err := s.clients.Kube.CoreV1().ConfigMaps(ns).Get(vaultCtx, "openshell-gateway-config", metav1.GetOptions{})
	s.Require().NoError(err, "get gateway config ConfigMap")
	s.Assert().Contains(cfg.Data["gateway.toml"], "[openshell.credential_drivers.vault]", "gateway.toml selects the vault credential driver")
	_, caErr := s.clients.Kube.CoreV1().ConfigMaps(ns).Get(vaultCtx, "openshell-gateway-vault-ca", metav1.GetOptions{})
	s.Assert().NoError(caErr, "vault serving CA mirrored into the tenant namespace")
	_, kekErr := s.clients.Kube.CoreV1().Secrets(ns).Get(vaultCtx, "openshell-gateway-credential-kek", metav1.GetOptions{})
	s.Assert().True(apierrors.IsNotFound(kekErr), "no KEK secret is provisioned for a vault-backed gateway")
}

func validateGatewayDatabaseSecret(data map[string][]byte) error {
	if string(data["sslmode"]) != "verify-full" {
		return fmt.Errorf("sslmode is %q, want verify-full", string(data["sslmode"]))
	}
	uri := string(data["uri"])
	if !strings.Contains(uri, "sslmode=verify-full") || !strings.Contains(uri, "sslrootcert=") {
		return fmt.Errorf("database URI does not request sslmode=verify-full with an sslrootcert")
	}
	if len(data["sslrootcert"]) > 0 {
		return fmt.Errorf("database credentials unexpectedly contain sslrootcert")
	}
	return nil
}

func certificateReady(certificate *unstructured.Unstructured) bool {
	conditions, found, err := unstructured.NestedSlice(certificate.Object, "status", "conditions")
	if err != nil || !found {
		return false
	}
	for _, item := range conditions {
		condition, ok := item.(map[string]any)
		if ok && condition["type"] == "Ready" && condition["status"] == "True" {
			return true
		}
	}
	return false
}

// p1_3TokenAndCATrust asserts the per-gateway token acquired during setup is
// present (CA trust is installed process-wide for the SDK and consumed by the CLI
// via SSL_CERT_FILE in P1.4/P1.5) and exercises the per-gateway OAuth device
// authorization path. It reads the setup-recorded token rather than acquiring one,
// so it runs in isolation.
func (s *E2ESuite) p1_3TokenAndCATrust(t *testing.T) {
	s.ensurePrimaryGateway(t)
	clientID := s.primary.ClientID
	s.Require().NotEmpty(s.primaryGatewayToken.AccessToken, "primary gateway token acquired in setup")
	s.longOnly("device-authorization", func(t *testing.T) {
		if s.driver.Name() != "kind" {
			t.Skipf("device authorization check runs on kind only; driver is %s", s.driver.Name())
		}
		s.Require().NoError(s.driver.ValidateGatewayDeviceAuthorization(t.Context(), clientID), "per-gateway OAuth device authorization with PKCE")
	})
}

// p1_4RouteAndCLIRegistration asserts the gateway endpoint was discovered and the
// CLI handle registered during setup, so the route-discovery + CLI-registration
// outcome is verified without redoing it. The endpoint is derived from the
// API-published route_address, so it needs no Kubernetes context and runs in short
// mode (E2E-CORE-39).
func (s *E2ESuite) p1_4RouteAndCLIRegistration(t *testing.T) {
	s.ensurePrimaryGateway(t)
	s.Assert().NotEmpty(s.primaryEndpoint, "primary gateway endpoint discovered in setup")
	s.Require().NotEmpty(s.primaryLocalName, "primary gateway registered with the CLI in setup")
	s.Logf("primary gateway endpoint: %s (CLI handle %s)", s.primaryEndpoint, s.primaryLocalName)
}

// p1_5Connectivity verifies the openshell CLI connects and reports status over the
// trusted TLS established for the primary gateway in setup. Reaching the gateway over
// its route proves route discovery, the Service, and the Deployment are functional
// without a kube context (E2E-CORE-39).
func (s *E2ESuite) p1_5Connectivity(t *testing.T) {
	s.ensurePrimaryGateway(t)
	s.Require().NotEmpty(s.primaryLocalName, "primary gateway registered with the CLI")
	s.cliStatusConnected(t, s.primaryLocalName, durationSecondsEnv("E2E_CONNECT_TIMEOUT", 90*time.Second))
}

// --- Phase P2 / P3 ---

// p2_1SandboxLifecycle creates a sandbox via the CLI and execs into it (the CLI
// `exec id -u` success is the user-facing readiness proof), deletes it, verifies the
// gateway's active_sandbox_count tracks create/delete through the API, and confirms
// each sandbox is fully deleted from the gateway store within a time bound. It owns
// its own gateway so the count assertion is isolated, and discovers the gateway
// endpoint from the API-published route_address, so the user-facing path needs no
// Kubernetes context (E2E-CORE-39). Long mode adds the pod-level readiness wait before
// the CLI exec (E2E-CORE-13.05). On kind it checks that gateway_sandbox_total counts
// the managed gateway's workspace sandboxes under its gateway namespace (OBS-CPL-13).
// Verifies: E2E-CORE-13.05, E2E-CORE-13.06, E2E-CORE-14.01, E2E-CORE-14.02, OBS-CPL-13
func (s *E2ESuite) p2_1SandboxLifecycle(t *testing.T) {
	ctx := t.Context()

	gw := s.createGateway(t, "e2e-sbx-"+s.runID)
	s.trackGateway(gw.ID)
	running := s.waitGatewayRunning(t, gw.ID)
	ref := driver.GatewayRef{Name: running.Name, Namespace: running.Namespace, ID: running.ID, ClientID: s.requireGatewayClientID(running)}
	endpoint, err := gatewayEndpointFromRouteAddress(running.RouteAddress)
	s.Require().NoError(err, "derive sandbox gateway endpoint from API route_address")

	tok := s.requireGatewayToken(t, ctx, ref, "sandbox gateway admin token")
	local := s.registerGateway(t, ref, endpoint, tok.AccessToken)
	s.cliStatusConnected(t, local, durationSecondsEnv("E2E_CONNECT_TIMEOUT", 90*time.Second))

	sandboxTimeout := durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second)
	// Sandbox names have a 19-char maximum, so use a short unique token rather than
	// the full run id (which carries a capability suffix under the matrix runner).
	name := fmt.Sprintf("sb-%06d", time.Now().UnixNano()%1000000)
	names := []string{name}
	if s.modeAllows(tagLong) {
		names = append(names, fmt.Sprintf("sb-%06d", (time.Now().UnixNano()+1)%1000000))
	}
	// `sandbox create` streams while the sandbox image pulls and can return a stream
	// error ("missing grpc-status") even though the sandbox was created. Mirror the
	// Bash suite: treat create as best-effort and rely on the CLI exec (long mode:
	// the pod reaching Running first) as the success signal rather than the command's
	// exit status. Long mode starts both creates together to exercise the atomic
	// concurrent-count path.
	//
	// These sandboxes use the fleet default resources. The canary's
	// no-collateral check (a sandbox above 1 CPU without the reserved prefix)
	// runs on its own sandbox in policyCanaryChecks and needs only admission,
	// so this step never waits for a node with more than 1 CPU free.
	created := s.runSandboxCLIConcurrently(t, local, "create", names)
	s.Require().Falsef(isPolicyRejection(created[0].output),
		"sandbox %s (no reserved prefix, default resources) was rejected by a platform policy:\n%s",
		name, created[0].output)

	// The pod-level readiness wait is a kube-level check; it runs only in long mode
	// and is verified BEFORE the CLI exec (E2E-CORE-13.05). Short mode has no
	// pod-level wait and instead polls the CLI exec to eventual readiness below.
	s.longOnly("sandbox-pod-running", func(t *testing.T) {
		g, waitCtx := errgroup.WithContext(t.Context())
		g.SetLimit(max(1, min(s.concurrency, len(names))))
		for _, sandboxName := range names {
			sandboxName := sandboxName
			g.Go(func() error {
				if err := s.waitPodRunning(waitCtx, sandboxPodNamespace(running.WorkspaceMode, running.Namespace, "default"), sandboxPodName(running.WorkspaceMode, "default", sandboxName), sandboxTimeout); err != nil {
					return fmt.Errorf("sandbox pod %s Running: %w", sandboxName, err)
				}
				return nil
			})
		}
		s.Require().NoError(g.Wait(), "sandbox pods Running")
	})

	// The CLI `sandbox exec id -u` success is the user-facing readiness proof: it is
	// polled to eventual readiness in short mode (no pod-level wait), and returns
	// quickly in long mode where the pod is already Running. `id -u` is used rather
	// than `whoami` because a rootless sandbox UID with no /etc/passwd entry (e.g. on
	// Kind) makes `whoami` exit non-zero even though the exec reached the container,
	// while `id -u` reports the numeric UID and exits 0 on every environment.
	var userID string
	s.Require().NoError(pollNoCtx(sandboxTimeout, 5*time.Second, func() bool {
		out, err := s.cli(t, local, "sandbox", "exec", "-n", name, "--", "id", "-u")
		if err != nil {
			return false
		}
		userID = out
		return true
	}), "sandbox exec id -u readiness")
	s.Assert().NotEmpty(strings.TrimSpace(stripANSI(userID)), "id -u output")

	// OBS-CPL-13: the control plane attributes the sandboxes in this managed
	// gateway's workspace namespace to its gateway namespace in
	// gateway_sandbox_total. Checked before the policy canary creates its own
	// sandbox on this gateway, so the gauge counts exactly these sandboxes.
	s.Run("sandbox-total-metric", func() {
		s.assertGatewaySandboxTotal(s.T(), running.WorkspaceMode, running.Namespace, len(names))
	})

	s.longOnly("workspace-listing", func(t *testing.T) {
		out, err := s.cli(t, local, "sandbox", "exec", "-n", name, "--", "ls", "-la", "/workspace")
		if err != nil && strings.Contains(out, "No such file or directory") {
			s.Log("sandbox image has no /workspace directory; using its default working directory")
		} else {
			s.Require().NoError(err, "sandbox workspace listing")
			s.Assert().NotEmpty(strings.TrimSpace(stripANSI(out)), "workspace listing")
		}
	})

	// Long mode proves concurrent increments are not lost (0 -> 2) and concurrent
	// decrements converge cleanly (2 -> 0). Short mode retains the single-sandbox
	// 0 -> 1 -> 0 lifecycle.
	s.pollActiveSandboxCount(t, gw.ID, int32(len(names)))
	s.runSandboxCLIConcurrently(t, local, "delete", names)
	s.pollActiveSandboxCount(t, gw.ID, 0)

	// active_sandbox_count tracks sandbox PODS, so it can reach 0 while a sandbox is
	// still wedged in the gateway's object store (phase Deleting) - the exact failure
	// mode of openshift-online/hypershell#827. Short mode must therefore confirm each
	// sandbox is FULLY deleted (gone from `openshell sandbox list`) within a time bound.
	s.waitSandboxesFullyDeleted(t, local, names, durationSecondsEnv("E2E_SANDBOX_DELETE_TIMEOUT", 120*time.Second))

	// E2E-CORE-49: release the lifecycle pods before the canary requests
	// another default-sized sandbox on shared CI workers. Check its cleanup
	// independently, so a failed canary cannot obscure the lifecycle count.
	s.policyCanaryChecks(t, running, local)
	s.pollActiveSandboxCount(t, gw.ID, 0)

	// The CLI is done with this gateway: retire its service account (a no-op in
	// identity mode).
	s.retireGatewayServiceAccount(ref)
}

// waitSandboxesFullyDeleted polls `openshell sandbox list` until none of the given
// sandbox names remain, failing after timeout. This is the regression guard for
// openshift-online/hypershell#827: active_sandbox_count tracks sandbox pods, so it can
// reach 0 while a sandbox is still wedged in the gateway's object store (phase Deleting,
// object-store finalization failed). The CLI list reflects that store, so a wedged
// sandbox stays visible here until it is truly finalized.
func (s *E2ESuite) waitSandboxesFullyDeleted(t *testing.T, local string, names []string, timeout time.Duration) {
	t.Helper()
	var remaining []string
	err := pollNoCtx(timeout, 5*time.Second, func() bool {
		out, err := s.cli(t, local, "sandbox", "list", "--names")
		if err != nil {
			s.Logf("sandbox list (awaiting full deletion) returned an error (continuing): %v", err)
			return false
		}
		listed := make(map[string]struct{})
		for _, line := range strings.Split(stripANSI(out), "\n") {
			if n := strings.TrimSpace(line); n != "" {
				listed[n] = struct{}{}
			}
		}
		remaining = remaining[:0]
		for _, n := range names {
			if _, ok := listed[n]; ok {
				remaining = append(remaining, n)
			}
		}
		return len(remaining) == 0
	})
	s.Require().NoErrorf(err, "sandboxes not fully deleted within %s (still present: %v); active_sandbox_count tracks pods, this check reads the gateway store - openshift-online/hypershell#827", timeout, remaining)
}

// sandboxCLIResult is the combined output and final error of one sandbox's CLI
// steps.
type sandboxCLIResult struct {
	output string
	err    error
}

// runSandboxCLIConcurrently runs the CLI steps of action for each sandbox
// concurrently. It returns each sandbox's result in names order.
func (s *E2ESuite) runSandboxCLIConcurrently(t *testing.T, local, action string, names []string) []sandboxCLIResult {
	t.Helper()
	results := make([]sandboxCLIResult, len(names))
	g, _ := errgroup.WithContext(t.Context())
	g.SetLimit(max(1, min(s.concurrency, len(names))))
	for i, sandboxName := range names {
		i, sandboxName := i, sandboxName
		g.Go(func() error {
			steps := sandboxCLISteps(action, sandboxName, s.sandboxImage)
			outputs := make([]string, 0, len(steps))
			for j, args := range steps {
				out, err := s.cli(t, local, args...)
				outputs = append(outputs, out)
				// Only the final command decides the result; an earlier step (the
				// stop before a delete) is best-effort, so its error is only logged.
				if j < len(steps)-1 {
					if err != nil {
						s.Logf("sandbox %s %s: %q returned an error (continuing): %v", action, sandboxName, args, err)
					}
					continue
				}
				results[i].err = err
			}
			results[i].output = strings.Join(outputs, "\n")
			return nil
		})
	}
	s.Require().NoError(g.Wait(), "run concurrent sandbox %s commands", action)
	for i, sandboxName := range names {
		if results[i].err != nil {
			s.Logf("sandbox %s %s returned an error (state will be verified): %v\n%s", action, sandboxName, results[i].err, results[i].output)
		}
	}
	return results
}

// sandboxCLISteps returns the openshell CLI invocations that perform action on
// one sandbox. A delete stops the sandbox first: `sandbox stop` shuts the
// sandbox and supervisor processes down in order, while a bare `sandbox delete`
// leaves the pods to Kubernetes, whose SIGTERM those processes ignore, so every
// delete waits out the 30s termination grace period and the gateway route
// answers it with "upstream request timeout" after 15s.
func sandboxCLISteps(action, name, image string) [][]string {
	switch action {
	case "create":
		return [][]string{{"sandbox", "create", "--from", image, "--name", name}}
	case "delete":
		return [][]string{{"sandbox", "stop", name}, {"sandbox", "delete", name}}
	default:
		return [][]string{{"sandbox", action, name}}
	}
}

func (s *E2ESuite) deleteSandboxAndWaitForCount(t *testing.T, local, name, gatewayID string, want int32) {
	s.runSandboxCLIConcurrently(t, local, "delete", []string{name})
	s.pollActiveSandboxCount(t, gatewayID, want)
}

// p2_2RBACEnforcement checks the developer vs platform-admin boundary at the API:
// the developer may list gateways; gateway-create follows whether the caller's
// own token carries gateway:creator (E2E-CORE-15); platform-admin holds the
// elevated permissions including gateway delete. The developer sandbox-create
// positive case needs the CLI and lands with the CLI wave.
// Verifies: E2E-CORE-15.02, E2E-CORE-15.03, E2E-CORE-15.04, E2E-CORE-15.05
func (s *E2ESuite) p2_2RBACEnforcement(t *testing.T) {
	ctx := t.Context()
	devAPI := s.apiClientForCreds(t, s.devCreds())

	// Developer may list gateways.
	st, body, err := devAPI.RawJSON(ctx, http.MethodGet, "/gateways", nil)
	s.Require().NoError(err, "developer GET /gateways")
	s.Assert().Equalf(http.StatusOK, st, "developer must list gateways (body: %s)", string(body))
	var devList sdktypes.GatewayList
	s.Require().NoErrorf(json.Unmarshal(body, &devList), "decode developer gateway list (body: %s)", string(body))
	s.Assert().Equal("GatewayList", devList.Kind, "developer gateway list kind")

	// Developer gateway-create: follows whether the developer's own token carries
	// gateway:creator (the shared developer seed omits it on every environment so the
	// denial path is exercised consistently, CICD-CRED-13). This probe tests the
	// gateway:creator permission, not cluster targeting, so it uses the driver's
	// requirement selector and does not assert which cluster it resolved to.
	createBody := gatewayCreateRequestForDriver("e2e-dev-create-"+s.runID, s.driver.Name())
	st, body, err = devAPI.RawJSON(ctx, http.MethodPost, "/gateways", createBody)
	s.Require().NoError(err, "developer POST /gateways")
	if s.tokenHasRealmRole(t, s.devCreds(), "gateway:creator") {
		s.Assert().Truef(st == http.StatusCreated || st == http.StatusOK, "with gateway:creator, developer create should succeed, got %d (%s)", st, string(body))
		var created sdktypes.Gateway
		if json.Unmarshal(body, &created) == nil && created.ID != "" {
			_ = s.admin.Gateways().Delete(ctx, created.ID) // clean up
		}
	} else {
		s.Assert().Equalf(http.StatusForbidden, st, "without gateway:creator, developer create must be 403 (body: %s)", string(body))
		s.deleteUnexpectedlyCreatedGateway(ctx, st, body)
	}

	// Platform-admin holds elevated permissions, including gateway delete.
	s.Require().NoError(s.driver.AssignRealmRole(ctx, s.platformAdminCreds().Username, "platform:admin"), "grant platform:admin")
	padminAPI := s.apiClientForCreds(t, s.platformAdminCreds())
	st, body, err = padminAPI.RawJSON(ctx, http.MethodGet, "/gateways", nil)
	s.Require().NoError(err, "platform-admin GET /gateways")
	s.Assert().Equalf(http.StatusOK, st, "platform-admin must list gateways (body: %s)", string(body))
	platformCreate := s.gatewayCreateRequestForSuite("e2e-padmin-create-" + s.runID)
	st, body, err = padminAPI.RawJSON(ctx, http.MethodPost, "/gateways", platformCreate)
	s.Require().NoError(err, "platform-admin POST /gateways")
	if s.tokenHasRealmRole(t, s.platformAdminCreds(), "gateway:creator") {
		s.Require().Truef(st == http.StatusCreated || st == http.StatusOK, "platform-admin gateway create should follow its token's gateway:creator role, got %d (%s)", st, string(body))
		var platformCreated sdktypes.Gateway
		s.Require().NoError(json.Unmarshal(body, &platformCreated), "decode platform-admin-created gateway")
		if platformCreated.ID != "" {
			s.Assert().NoError(s.assertLandedOnMatrixCluster(platformCreated.ClusterID), "platform-admin-created gateway must land on the matrix cluster")
			s.trackGateway(platformCreated.ID)
		}
	} else {
		s.Assert().Equalf(http.StatusForbidden, st, "platform-admin without gateway:creator cannot create gateways (body: %s)", string(body))
		s.deleteUnexpectedlyCreatedGateway(ctx, st, body)
	}

	victim := s.createGateway(t, "e2e-padmin-del-"+s.runID)
	// Track the victim before deleting it so a graceful teardown reaps it if the
	// test aborts between create and delete. Deleting an already-deleted gateway in
	// teardown is a no-op (404 is treated as success).
	s.trackGateway(victim.ID)
	st, body, err = padminAPI.RawJSON(ctx, http.MethodDelete, "/gateways/"+victim.ID, nil)
	s.Require().NoError(err, "platform-admin DELETE gateway")
	s.Assert().Truef(st == http.StatusNoContent || st == http.StatusOK || st == http.StatusAccepted, "platform-admin gateway delete should succeed, got %d (%s)", st, string(body))
}

// p2_3DeletionAndGC validates both namespace-GC paths: deleting a gateway reaps
// its managed namespace, and the periodic reaper deletes a synthetic orphan
// namespace and emits a GarbageCollected Event. The orphan path is long-only and
// relies on the shortened GC timing SetupSuite applied.
// Verifies: E2E-CORE-16.01, E2E-CORE-16.02, E2E-CORE-16.03, E2E-CORE-16.04, E2E-CORE-16.05
func (s *E2ESuite) p2_3DeletionAndGC(t *testing.T) {
	ctx := t.Context()

	// The orphan reaper is normally seeded in SetupSuite (long mode) so its sweep
	// interval overlaps P1 and P2. Seed it here too, so an isolated P2.3 run -- where
	// setup did not start it -- still has an orphan to assert against. The primary
	// gateway's service account is NOT retired here (TearDownSuite retires it, so it
	// never races with P2.5's use of the primary gateway).
	if s.orphan == nil {
		s.startOrphanReaper(t)
	}

	// Delete-driven reap: create an own gateway, delete it, assert its namespace GCs.
	gw := s.createGateway(t, "e2e-del-"+s.runID)
	// Track it before the delete so a graceful teardown reaps it if the test aborts
	// mid-delete. A redundant teardown delete after this step's own delete is a
	// no-op (404 is treated as success).
	s.trackGateway(gw.ID)
	ns := s.waitGatewayNamespace(t, gw.ID)
	s.Require().NotEmpty(ns, "gateway namespace")
	s.runner.Show("DELETE /gateways/%s  # then expect namespace %s to be garbage-collected", gw.ID, ns)
	// The delete-path service-account cleanup barrier (deletion_cleanup.go) holds a
	// per-gateway lock across the Keycloak cleanup call; under concurrent phase load
	// it can transiently report 503 "cleanup is unavailable" even though no
	// service accounts exist for this gateway. That status is the server's own
	// retry signal, so poll it rather than failing the phase on a transient lock
	// contention/provisioner hiccup.
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 30*time.Second, func(ctx context.Context) (bool, error) {
		status, body, err := s.admin.RawJSON(ctx, http.MethodDelete, "/gateways/"+gw.ID, nil)
		if err != nil {
			return false, err
		}
		switch status {
		case http.StatusNoContent, http.StatusOK, http.StatusAccepted:
			return true, nil
		case http.StatusServiceUnavailable:
			s.Logf("delete gateway %s returned 503 (service-account cleanup busy); retrying: %s", gw.ID, body)
			return false, nil
		default:
			return false, fmt.Errorf("delete gateway status %d: %s", status, body)
		}
	}), "delete gateway")
	s.Require().NoError(harness.Poll(ctx, time.Second, durationSecondsEnv("E2E_GC_TIMEOUT", 180*time.Second), func(ctx context.Context) (bool, error) {
		status, _, err := s.admin.RawJSON(ctx, http.MethodGet, "/gateways/"+gw.ID, nil)
		return err == nil && status == http.StatusNotFound, nil
	}), "deleted gateway API record reaches 404")
	s.Require().NoError(s.waitNamespaceGone(ctx, ns, durationSecondsEnv("E2E_GC_TIMEOUT", 180*time.Second)), "managed namespace garbage-collected after delete")

	// Periodic-reaper path: SetupSuite seeded the orphan and started this wait in
	// the background (an isolated P2.3 run self-seeded it above), overlapping the
	// sweep interval with P1 and the P2 fan-out.
	s.longOnly("orphan-reaper", func(t *testing.T) {
		s.Require().NotNil(s.orphan, "background orphan reaper was started")
		select {
		case err := <-s.orphan.done:
			s.Require().NoError(err, "orphan namespace reaped by the periodic GC")
		case <-t.Context().Done():
			s.Require().NoError(t.Context().Err(), "wait for background orphan reaper")
		}
		s.assertGarbageCollectedEvent(t, s.orphan.name)
	})
}

// p2_4ManagedClusterLifecycle validates ManagedCluster registration and the
// control-plane identity rules via the REST API: the seeded cluster is registered,
// /registration is idempotent for the registrar and rejects non-registrars (403)
// and name collisions (409). It then exercises the gateway-create placement contract
// (PLAT-DATA-02, PLAT-CLUS-09): an invalid placement (400), an unknown
// cluster_id (400), a cluster_id naming a manually created placeholder cluster
// with no registered control plane (400), an empty cluster_id with no placement (400), and a late-bound
// placement selector with no cluster_id (accepted). These contract-negative and
// late-binding probes carry their own request shapes and are never pinned to a
// matrix target, so a late-bound create need not resolve to the suite's cluster.
// It also checks that the gRPC WatchGateways stream rejects unauthorized and
// revoked identities.
// Verifies: E2E-CORE-18.01, E2E-CORE-18.02, E2E-CORE-18.03, E2E-CORE-18.04, E2E-CORE-18.05
func (s *E2ESuite) p2_4ManagedClusterLifecycle(t *testing.T) {
	ctx := t.Context()
	defClusterName := s.seedDefaults()
	clusterName := envOrDefault("E2E_SEED_CLUSTER_NAME", defClusterName)

	// 12a: the seeded cluster is registered (non-empty oidc_subject, fresh last_seen).
	seeded, err := s.admin.ManagedClusters().Get(ctx, s.clusterID)
	s.Require().NoError(err, "get seeded managed cluster")
	s.Assert().NotEmpty(seeded.OidcSubject, "registered cluster has oidc_subject")
	s.Assert().Equal(clusterName, seeded.Name, "seeded cluster name")
	s.Require().NotNil(seeded.LastSeenAt, "registered cluster has last_seen_at")
	// A registered control plane heartbeats roughly every 60s, so its last_seen_at is
	// recent. This is a registration-liveness assertion for the seeded cluster, not a
	// matrix health gate (the matrix applies no last_seen_at window; see E2E-CORE-30).
	s.Assert().WithinDuration(time.Now(), *seeded.LastSeenAt, 5*time.Minute, "registered cluster is fresh")
	lastSeenBefore := *seeded.LastSeenAt
	// Every registration carries the complete capability set (PLAT-CLUS-07);
	// replaying the seeded cluster's own set keeps the heartbeat a no-op for it.
	s.Require().NotEmpty(seeded.Capabilities, "registered cluster has capabilities")
	registration := func(name string) map[string]any {
		return map[string]any{"name": name, "capabilities": seeded.Capabilities}
	}

	// Registrar identity (client-credentials for the control-plane client).
	regTok, err := s.driver.AcquireClientCredentialsToken(ctx,
		envOrDefault("E2E_REGISTRAR_CLIENT_ID", "hypershell-control-plane"),
		envOrDefault("E2E_REGISTRAR_CLIENT_SECRET", "control-plane-secret"))
	s.Require().NoError(err, "acquire registrar client-credentials token")
	regAPI, err := s.driver.APIClient(ctx, regTok)
	s.Require().NoError(err, "registrar API client")

	// 12b: registration is idempotent and returns the same cluster_id.
	for i := range 2 {
		st, body, err := regAPI.RawJSON(ctx, http.MethodPost, "/managed_clusters/registration", registration(clusterName))
		s.Require().NoErrorf(err, "registration call %d", i+1)
		s.Require().Equalf(http.StatusOK, st, "registration call %d must be 200 (body: %s)", i+1, string(body))
		var reg struct {
			ClusterID string `json:"cluster_id"`
		}
		s.Require().NoError(json.Unmarshal(body, &reg), "parse registration response")
		s.Assert().Equal(s.clusterID, reg.ClusterID, "registration returns the seeded cluster id")
	}
	s.Require().NoError(harness.Poll(ctx, time.Second, 30*time.Second, func(ctx context.Context) (bool, error) {
		current, err := s.admin.ManagedClusters().Get(ctx, s.clusterID)
		return err == nil && current.LastSeenAt != nil && current.LastSeenAt.After(lastSeenBefore), nil
	}), "idempotent registration advances last_seen_at")

	// 12c: a non-registrar (admin) is forbidden from registering.
	st, body, err := s.admin.RawJSON(ctx, http.MethodPost, "/managed_clusters/registration", registration(clusterName))
	s.Require().NoError(err, "admin registration attempt")
	s.Assert().Equalf(http.StatusForbidden, st, "non-registrar registration must be 403 (body: %s)", string(body))

	// 12d: the registrar registering a different name collides (409).
	collisionName := "e2e-wrong-name-" + s.runID
	st, body, err = regAPI.RawJSON(ctx, http.MethodPost, "/managed_clusters/registration", registration(collisionName))
	s.Require().NoError(err, "registrar name-collision attempt")
	s.Assert().Equalf(http.StatusConflict, st, "registrar name collision must be 409 (body: %s)", string(body))
	clusters, err := s.admin.ManagedClusters().List(ctx, nil)
	s.Require().NoError(err, "list clusters after rejected collision")
	for _, cluster := range clusters.Items {
		s.Assert().NotEqual(collisionName, cluster.Name, "rejected registration creates no cluster record")
	}

	// 12e: an unsupported placement intent is rejected. The selector list is
	// schema-valid (present and non-empty) but carries an invalid capability label,
	// so the request passes OpenAPI request validation and reaches the
	// placement-validation path regardless of which cluster the suite targets; the
	// probe is never pinned to the matrix target.
	invalidPlacement := gatewayCreateRequestForDriver("e2e-invalid-placement-"+s.runID, s.driver.Name())
	invalidPlacement.Placement = &gatewayPlacementIntent{Selector: []string{"not-a-capability-label"}}
	st, body, err = s.admin.RawJSON(ctx, http.MethodPost, "/gateways", invalidPlacement)
	s.Require().NoError(err, "gateway create with invalid placement")
	s.Assert().Equalf(http.StatusBadRequest, st, "invalid placement must be 400 (body: %s)", string(body))
	s.Assert().Containsf(strings.ToLower(string(body)), "capability label", "400 reason should name the selector validation (body: %s)", string(body))

	// 12f: a cluster_id that references no registered ManagedCluster is rejected
	// (PLAT-CLUS-09). The user-facing cluster_id create path still exists on the API;
	// this contract-negative probe sends a raw body with its own unregistered
	// cluster_id (never the matrix target) so the rejection path is exercised
	// regardless of which cluster the suite targets.
	unregistered := map[string]any{
		"name":       "e2e-bad-cluster-" + s.runID,
		"cluster_id": "unregistered-" + s.runID,
	}
	st, body, err = s.admin.RawJSON(ctx, http.MethodPost, "/gateways", unregistered)
	s.Require().NoError(err, "gateway create with unregistered cluster_id")
	s.Assert().Equalf(http.StatusBadRequest, st, "unregistered cluster_id must be 400 (body: %s)", string(body))
	s.Assert().Containsf(strings.ToLower(string(body)), "cluster_id", "400 reason should name cluster_id (body: %s)", string(body))
	s.deleteUnexpectedlyCreatedGateway(ctx, st, body)

	// 12f (placeholder): a ManagedCluster created by hand through POST
	// /managed_clusters has no oidc_subject, so no control plane owns it. A gateway
	// pinned to it is rejected like an unknown id (E2E-CORE-18.05). The record has
	// no capabilities, so no placement selector can match it while it exists, and
	// the suite deletes it afterwards.
	placeholder, err := s.admin.ManagedClusters().Create(ctx, &sdktypes.ManagedCluster{
		Name:             "e2e-placeholder-" + s.runID,
		KubeconfigSecret: "e2e-placeholder-" + s.runID,
	})
	s.Require().NoError(err, "create placeholder managed cluster")
	s.Require().Empty(placeholder.OidcSubject, "manually created cluster has no oidc_subject")
	placeholderDeleted := false
	deletePlaceholder := func() {
		if placeholderDeleted {
			return
		}
		placeholderDeleted = true
		s.Assert().NoError(s.admin.ManagedClusters().Delete(context.WithoutCancel(ctx), placeholder.ID),
			"delete placeholder managed cluster")
	}
	// Runs only if a Require below stops the step before the inline delete.
	defer deletePlaceholder()
	pinnedToPlaceholder := map[string]any{
		"name":       "e2e-placeholder-gw-" + s.runID,
		"cluster_id": placeholder.ID,
	}
	st, body, err = s.admin.RawJSON(ctx, http.MethodPost, "/gateways", pinnedToPlaceholder)
	s.Require().NoError(err, "gateway create pinned to placeholder cluster")
	s.Assert().Equalf(http.StatusBadRequest, st, "placeholder cluster_id must be 400 (body: %s)", string(body))
	s.Assert().Containsf(strings.ToLower(string(body)), "cluster_id", "400 reason should name cluster_id (body: %s)", string(body))
	s.Assert().Containsf(strings.ToLower(string(body)), "registered control plane", "400 reason should say the cluster has no registered control plane (body: %s)", string(body))
	s.deleteUnexpectedlyCreatedGateway(ctx, st, body)
	deletePlaceholder()
	_, err = s.admin.ManagedClusters().Get(ctx, placeholder.ID)
	s.Assert().Errorf(err, "placeholder managed cluster %s is gone after delete", placeholder.ID)

	// 12g: a request with an empty cluster_id and no placement supplies neither side
	// of the exactly-one-of contract and is rejected (PLAT-DATA-02). The explicit
	// empty-string cluster_id is sent as-is rather than being injected with the
	// matrix target.
	unbound := map[string]any{
		"name":       "e2e-unbound-" + s.runID,
		"cluster_id": "",
	}
	st, body, err = s.admin.RawJSON(ctx, http.MethodPost, "/gateways", unbound)
	s.Require().NoError(err, "gateway create with empty cluster_id and no placement")
	s.Assert().Equalf(http.StatusBadRequest, st, "empty cluster_id with no placement must be 400 (body: %s)", string(body))
	s.Assert().Containsf(strings.ToLower(string(body)), "cluster_id", "400 reason should name cluster_id (body: %s)", string(body))
	s.deleteUnexpectedlyCreatedGateway(ctx, st, body)

	// 12h: a placement selector with no cluster_id is the late-binding shape; the
	// API server accepts it and binds server-side (PLAT-DATA-02). A matrix suite must
	// NOT inject its target here, and a successful late-bound response is not required
	// to resolve to the suite's pinned cluster, so this probe keeps the driver's
	// placement shape and asserts only that the create is accepted.
	lateBound := gatewayCreateRequestForDriver("e2e-late-bound-"+s.runID, s.driver.Name())
	st, body, err = s.admin.RawJSON(ctx, http.MethodPost, "/gateways", lateBound)
	s.Require().NoError(err, "late-bound gateway create with placement selector")
	s.Assert().Truef(st == http.StatusCreated || st == http.StatusOK, "placement selector with no cluster_id must be accepted (body: %s)", string(body))
	var lateCreated sdktypes.Gateway
	if json.Unmarshal(body, &lateCreated) == nil && lateCreated.ID != "" {
		s.trackGateway(lateCreated.ID)
	}

	if envOrDefault("E2E_MULTICLUSTER", "0") == "1" {
		secondName := os.Getenv("E2E_SEED_CLUSTER_NAME_2")
		s.Require().NotEmpty(secondName, "E2E_MULTICLUSTER=1 requires E2E_SEED_CLUSTER_NAME_2")
		found := false
		for _, cluster := range clusters.Items {
			if cluster.Name == secondName && cluster.OidcSubject != "" {
				found = true
				break
			}
		}
		s.Assert().True(found, "second managed cluster %q is registered and selectable", secondName)
	}
	s.assertManagedClusterGRPCIdentity(t)

	// E2E-COV-06: deleting a registered ManagedCluster detaches its gateways until
	// the control plane re-registers, which restores the same cluster_id. Runs only
	// under E2E_MULTICLUSTER=1 against a real second cluster.
	t.Run("delete-and-re-register", func(t *testing.T) {
		s.assertManagedClusterDeleteAndReRegister(t)
	})
}

// waitDisruptiveGate blocks until gate exists, which is how
// tests/e2e/run-parallel.sh signals that every concurrently running suite other
// than this one has exited and the shared controller may be stopped or
// restarted. It mirrors e2e_wait_disruptive_gate in lib.sh: after timeout it
// reports false so the caller can warn and proceed rather than hang the run.
func waitDisruptiveGate(ctx context.Context, gate string, timeout, interval time.Duration) (bool, error) {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := os.Stat(gate); err == nil {
			return true, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("check disruptive gate %s: %w", gate, err)
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(interval):
		}
	}
}

// p3_1AdminInventory verifies the admin-only /users boundary (non-admin 403,
// opaque 404 on a singleton Get) and rejection of an unknown gateway phase write
// by the primary gateway's owner.
// Password-grant runs compare the developer and platform-admin users; brokered
// client-credentials runs compare the privileged hypershell-e2e service account
// and the unprivileged hypershell-control-plane service account.
// Verifies: E2E-CORE-21.01, E2E-CORE-21.02, PLAT-USR-03.02, PLAT-USR-03.04
func (s *E2ESuite) p3_1AdminInventory(t *testing.T) {
	s.ensurePrimaryGateway(t)
	ctx := t.Context()

	privilegedLabel := "platform-admin"
	// The primary gateway's creator owns it. Its owner binding authorizes PATCH,
	// while platform:admin is intentionally inventory-only for gateway mutation.
	phaseValidationAPI := s.admin
	unprivilegedLabel := "developer"
	unprivilegedAPI := s.apiClientForCreds(t, s.devCreds())
	s.Require().NoError(s.driver.AssignRealmRole(ctx, s.platformAdminCreds().Username, "platform:admin"), "grant platform:admin")
	privilegedAPI := s.apiClientForCreds(t, s.platformAdminCreds())

	s.runner.Show("GET /users  # as %s, expect 403", unprivilegedLabel)
	st, body, err := unprivilegedAPI.RawJSON(ctx, http.MethodGet, "/users", nil)
	s.Require().NoErrorf(err, "%s GET /users", unprivilegedLabel)
	s.Assert().Equalf(http.StatusForbidden, st, "%s GET /users must be 403 (body: %s)", unprivilegedLabel, string(body))

	s.runner.Show("GET /users?size=1  # as %s, expect 200", privilegedLabel)
	st, body, err = privilegedAPI.RawJSON(ctx, http.MethodGet, "/users?size=1", nil)
	s.Require().NoErrorf(err, "%s GET /users", privilegedLabel)
	s.Require().Equalf(http.StatusOK, st, "%s GET /users must be 200 (body: %s)", privilegedLabel, string(body))
	var userList struct {
		Total int `json:"total"`
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	s.Require().NoError(json.Unmarshal(body, &userList), "parse user list")
	s.Assert().GreaterOrEqual(userList.Total, 1, "user list total")

	if len(userList.Items) > 0 {
		id := userList.Items[0].ID
		s.runner.Show("GET /users/%s  # as %s, expect opaque 404", id, unprivilegedLabel)
		st, _, err = unprivilegedAPI.RawJSON(ctx, http.MethodGet, "/users/"+id, nil)
		s.Require().NoErrorf(err, "%s GET /users/{id}", unprivilegedLabel)
		s.Assert().Equalf(http.StatusNotFound, st, "%s singleton user Get must be opaque 404", unprivilegedLabel)
	}

	s.runner.Show("PATCH /gateways/%s {\"phase\":\"Bogus-e2e-phase\"}  # as gateway owner, expect 400", s.primary.ID)
	before, err := phaseValidationAPI.Gateways().Get(ctx, s.primary.ID)
	s.Require().NoError(err, "get gateway before rejected phase write")
	st, body, err = phaseValidationAPI.RawJSON(ctx, http.MethodPatch, "/gateways/"+s.primary.ID, map[string]string{"phase": "Bogus-e2e-phase"})
	s.Require().NoErrorf(err, "gateway owner patch gateway phase")
	s.Assert().Equalf(http.StatusBadRequest, st, "unknown phase write must be 400 (body: %s)", string(body))
	s.Assert().Containsf(strings.ToLower(string(body)), "phase", "400 reason should name the phase field (body: %s)", string(body))
	after, err := phaseValidationAPI.Gateways().Get(ctx, s.primary.ID)
	s.Require().NoError(err, "get gateway after rejected phase write")
	s.Assert().Equal(before.Phase, after.Phase, "rejected phase write leaves stored phase unchanged")
}

// --- low-level helpers ---

// gatewayPlacementIntent is the client-selected placement intent. The API server
// resolves it to a registered managed-cluster id during gateway creation. The
// intent is a capability-label selector list (GatewayPlacementIntent,
// openapi.gateways.yaml).
type gatewayPlacementIntent struct {
	Selector []string `json:"selector,omitempty"`
}

// gatewayCreateRequest contains only the user-writable fields accepted by
// GatewayCreateRequest: a name and a placement selector. Every other gateway field
// (route, oidc, credential_driver, image, ...) is platform-managed and
// control-plane-only; the strict create endpoint rejects a user caller that supplies
// one (data-model.spec.md, PLAT-DATA-23). The matrix pins a gateway to one cluster
// with the managed-cluster/<name> selector (E2E-CORE-30, PLAT-DATA-31). The
// cluster_id create path still exists on the API and is exercised by the P2.4
// contract-negative probe via a raw request body.
type gatewayCreateRequest struct {
	Name      string                  `json:"name"`
	Placement *gatewayPlacementIntent `json:"placement,omitempty"`
}

// gatewayCreateRequestForDriver builds the infra-specific late-bound create payload
// used by functional and performance e2e tests. Kind resolves the local development
// control plane; OpenShift resolves an available public AWS control plane. It
// carries only name + placement, like any user create: the control plane supplies
// route (always routed), the per-gateway Keycloak OIDC client, and the
// credential driver (the flat vault default) during reconcile.
func gatewayCreateRequestForDriver(name, driverName string) gatewayCreateRequest {
	placement := &gatewayPlacementIntent{Selector: []string{"network/public", "provider/aws"}}
	if driverName == "kind" {
		placement = &gatewayPlacementIntent{Selector: []string{"provider/kind"}}
	}
	return gatewayCreateRequest{
		Name:      name,
		Placement: placement,
	}
}

// gatewayCreateRequestForSuite builds the positive-create payload for this suite. A
// matrix suite (matrixTarget set) pins every positive-workflow gateway to its one
// cluster by the target's selector. A plain single-cluster or performance run
// keeps the driver's requirement selector, preserving its existing late-binding
// behavior.
func (s *E2ESuite) gatewayCreateRequestForSuite(name string) gatewayCreateRequest {
	if s.matrixTarget != nil {
		return gatewayCreateRequest{
			Name:      name,
			Placement: &gatewayPlacementIntent{Selector: slices.Clone(s.matrixTarget.Selector)},
		}
	}
	return gatewayCreateRequestForDriver(name, s.driver.Name())
}

// assertLandedOnMatrixCluster reports whether a positive matrix create landed on
// the suite's pinned cluster. For a non-matrix suite (nil matrixTarget) it is a
// no-op, so placement-based runs are unaffected (E2E-CORE-30).
func (s *E2ESuite) assertLandedOnMatrixCluster(resolvedClusterID string) error {
	if s.matrixTarget == nil {
		return nil
	}
	if resolvedClusterID == "" {
		return fmt.Errorf("gateway pinned to cluster %q resolved to no cluster", s.matrixTarget.Name)
	}
	if resolvedClusterID != s.matrixTarget.ID {
		return fmt.Errorf("gateway pinned to cluster %q (id %s) landed on cluster %q", s.matrixTarget.Name, s.matrixTarget.ID, resolvedClusterID)
	}
	return nil
}

// primaryGatewayReadiness reports why one gateway API response is not yet a
// ready primary gateway, or nil when it is. Every check reads the same response:
// phase is Running, the controller has observed the current generation, the
// provisioning conditions are complete, and the route address is published.
func primaryGatewayReadiness(gw *sdktypes.Gateway) error {
	if gw == nil {
		return fmt.Errorf("no gateway response")
	}
	if gw.Phase != "Running" {
		return fmt.Errorf("phase is %q, want Running", gw.Phase)
	}
	if gw.Generation <= 0 {
		return fmt.Errorf("generation is %d, want > 0", gw.Generation)
	}
	if gw.ObservedGeneration != gw.Generation {
		return fmt.Errorf("observed_generation %d does not match generation %d", gw.ObservedGeneration, gw.Generation)
	}
	if err := validateProvisioningConditions(gw.ProvisioningConditions); err != nil {
		return fmt.Errorf("provisioning conditions not complete: %w", err)
	}
	if strings.TrimSpace(gw.RouteAddress) == "" {
		return fmt.Errorf("route_address is empty")
	}
	return nil
}

// waitPrimaryGatewayReady polls get until one response passes
// primaryGatewayReadiness and returns that exact response. On timeout it
// returns the last response it saw and an error naming its phase, generation,
// observed_generation, route state, and the reason it was not ready. A failed
// get is treated as transient and polled again.
func waitPrimaryGatewayReady(ctx context.Context, interval, timeout time.Duration, get func(context.Context) (*sdktypes.Gateway, error)) (*sdktypes.Gateway, *sdktypes.Gateway, error) {
	var last *sdktypes.Gateway
	var reason error
	var ready *sdktypes.Gateway
	err := harness.Poll(ctx, interval, timeout, func(ctx context.Context) (bool, error) {
		gw, err := get(ctx)
		if err != nil {
			reason = fmt.Errorf("get gateway: %w", err)
			return false, nil
		}
		last = gw
		if reason = primaryGatewayReadiness(gw); reason != nil {
			return false, nil
		}
		ready = gw
		return true, nil
	})
	if err != nil {
		return nil, last, fmt.Errorf("%w; %s", err, describeGatewayReadiness(last, reason))
	}
	return ready, ready, nil
}

// describeGatewayReadiness summarizes the last observed gateway state for a
// readiness timeout message.
func describeGatewayReadiness(gw *sdktypes.Gateway, reason error) string {
	if gw == nil {
		return fmt.Sprintf("no gateway response observed (last error: %v)", reason)
	}
	route := "set"
	if strings.TrimSpace(gw.RouteAddress) == "" {
		route = "empty"
	}
	return fmt.Sprintf("last phase=%q generation=%d observed_generation=%d route_address=%s; not ready: %v",
		gw.Phase, gw.Generation, gw.ObservedGeneration, route, reason)
}

func validateProvisioningConditions(conditions []map[string]any) error {
	if len(conditions) == 0 {
		return fmt.Errorf("provisioning_conditions is empty")
	}
	required := map[string]bool{
		"EnvironmentReady": false,
		"DatabaseReady":    false,
		"GatewayDeployed":  false,
		"GatewayHealthy":   false,
	}
	for _, condition := range conditions {
		typeName, _ := condition["type"].(string)
		status, _ := condition["condition_status"].(string)
		if _, ok := required[typeName]; ok {
			required[typeName] = true
		}
		if status != "Complete" {
			return fmt.Errorf("provisioning condition %q is %q, want Complete", typeName, status)
		}
	}
	for typeName, present := range required {
		if !present {
			return fmt.Errorf("required provisioning condition %q is missing", typeName)
		}
	}
	return nil
}

// createGateway provisions a gateway via the create endpoint with only the
// user-writable fields (name + placement). The control plane supplies the
// platform-managed workload fields during reconcile: route (always routed)
// makes it create the gateway's GRPCRoute, and the per-gateway Keycloak OIDC
// client lets the gateway validate the CLI's bearer token. namespace is
// server-derived and must not be sent. It uses the raw helper rather than the
// SDK's Create, which also serializes server-managed fields (for example the
// readOnly namespace) that the strict create endpoint rejects.
func (s *E2ESuite) createGateway(t *testing.T, name string) *sdktypes.Gateway {
	body := s.gatewayCreateRequestForSuite(name)
	s.runner.Show("POST %s/api/hypershell/v1/gateways  # name=%s placement=%+v", s.apiHost, name, body.Placement)
	status, resp, err := s.admin.RawJSON(t.Context(), http.MethodPost, "/gateways", body)
	s.Require().NoError(err, "create gateway request")
	s.Require().Equalf(http.StatusCreated, status, "create gateway status (body: %s)", string(resp))

	var created sdktypes.Gateway
	s.Require().NoError(json.Unmarshal(resp, &created), "unmarshal created gateway")
	s.Require().NotEmpty(created.ID, "created gateway id")
	// A matrix suite must land every positive create on its pinned cluster; a
	// mismatch stops the gateway's workflow immediately. The resolved cluster_id
	// is a server-assigned read, not a user-supplied value.
	s.Require().NoError(s.assertLandedOnMatrixCluster(created.ClusterID), "positive gateway create must land on the matrix cluster")
	return &created
}

// apiClientForCreds acquires an OIDC token for creds and returns an API client
// carrying it.
func (s *E2ESuite) apiClientForCreds(t *testing.T, creds driver.Credentials) *apiclient.Client {
	tok, err := s.driver.AcquireOIDCToken(t.Context(), creds)
	s.Require().NoErrorf(err, "acquire token for %s", creds.Username)
	api, err := s.driver.APIClient(t.Context(), tok)
	s.Require().NoErrorf(err, "build API client for %s", creds.Username)
	return api
}

// waitGatewayRunning polls the gateway until it reaches Running or the provision
// timeout elapses, returning the last observed gateway.
func (s *E2ESuite) waitGatewayRunning(t *testing.T, id string) *sdktypes.Gateway {
	timeout := durationSecondsEnv("E2E_PROVISION_TIMEOUT", 180*time.Second)
	var last *sdktypes.Gateway
	err := harness.Poll(t.Context(), 5*time.Second, timeout, func(ctx context.Context) (bool, error) {
		gw, err := s.admin.Gateways().Get(ctx, id)
		if err != nil {
			return false, nil // transient
		}
		last = gw
		return gw.Phase == "Running", nil
	})
	if err != nil {
		s.dumpGatewayDiagnostics(t, id, last)
		phase := "<unknown>"
		if last != nil {
			phase = last.Phase
		}
		s.Require().NoError(err, "gateway %s never reached Running (last phase %s)", id, phase)
	}
	return last
}

// waitGatewayNamespace waits only until reconciliation has assigned and created
// the managed namespace. Deletion/GC coverage does not need to pay for the rest
// of gateway provisioning before it can exercise namespace finalization.
func (s *E2ESuite) waitGatewayNamespace(t *testing.T, id string) string {
	timeout := durationSecondsEnv("E2E_PROVISION_TIMEOUT", 180*time.Second)
	var namespace string
	err := harness.Poll(t.Context(), 3*time.Second, timeout, func(ctx context.Context) (bool, error) {
		gw, err := s.admin.Gateways().Get(ctx, id)
		if err != nil || gw.Namespace == "" {
			return false, nil
		}
		namespace = gw.Namespace
		_, err = s.clients.Kube.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		return true, nil
	})
	s.Require().NoError(err, "gateway %s never received a managed namespace", id)
	return namespace
}

// dumpGatewayDiagnostics logs the gateway's phase, status, route state, and
// provisioning conditions plus recent controller logs, so a provisioning
// timeout or a gateway_not_ready service-account error is debuggable from the
// run. Status is the field service-account creation actually gates on
// (components/api-server/plugins/serviceAccounts/service.go readyGateway), so
// it must be visible even when Phase already reads Running.
func (s *E2ESuite) dumpGatewayDiagnostics(t *testing.T, id string, gw *sdktypes.Gateway) {
	if gw != nil {
		s.Logf("DIAG gateway %s phase=%q status=%q namespace=%q route=%q routeAddress=%q conditions=%v",
			id, gw.Phase, gw.Status, gw.Namespace, gw.Route, gw.RouteAddress, gw.ProvisioningConditions)
	}
	if logs, err := s.podLogs(context.Background(), s.driver.PlatformNamespace(), "app=hypershell-controller", 40); err == nil {
		s.Logf("DIAG controller logs (tail):\n%s", logs)
	}
}

// gatewayEndpointFromRouteAddress derives the CLI gateway endpoint from the
// API-published route_address (the control plane writes grpcs://host:443), so route
// discovery needs no Kubernetes context (E2E-CORE-39). The CLI dials TLS, so the
// grpcs scheme maps to the https endpoint the CLI metadata records; an https address
// passes through unchanged.
func gatewayEndpointFromRouteAddress(routeAddress string) (string, error) {
	addr := strings.TrimSpace(routeAddress)
	if addr == "" {
		return "", fmt.Errorf("gateway route_address is empty: the API has not published a route for this gateway")
	}
	if rest, ok := strings.CutPrefix(addr, "grpcs://"); ok {
		return "https://" + rest, nil
	}
	if strings.HasPrefix(addr, "https://") {
		return addr, nil
	}
	return "", fmt.Errorf("unexpected gateway route_address %q: want a grpcs:// or https:// address", addr)
}

// rawGet issues an unauthenticated-or-bearer GET through the CA-trusting default
// transport and returns the status and body.
func (s *E2ESuite) rawGet(url, token string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, nil
}

// podLogsSince returns logs from the first pod matching selector in ns produced
// since the given time.
func (s *E2ESuite) podLogsSince(ctx context.Context, ns, selector string, since time.Time) (string, error) {
	pods, err := s.clients.Kube.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return "", fmt.Errorf("list pods %s in %s: %w", selector, ns, err)
	}
	if len(pods.Items) == 0 {
		return "", fmt.Errorf("no pods match %s in %s", selector, ns)
	}
	sinceTime := metav1.NewTime(since)
	req := s.clients.Kube.CoreV1().Pods(ns).GetLogs(pods.Items[0].Name, &corev1.PodLogOptions{SinceTime: &sinceTime})
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("stream logs: %w", err)
	}
	defer func() { _ = stream.Close() }()
	var b strings.Builder
	if _, err := io.Copy(&b, io.LimitReader(stream, 1<<20)); err != nil {
		return "", fmt.Errorf("read logs: %w", err)
	}
	return b.String(), nil
}

// podLogs returns the tail of logs from the first pod matching selector in ns.
func (s *E2ESuite) podLogs(ctx context.Context, ns, selector string, tail int64) (string, error) {
	pods, err := s.clients.Kube.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: selector})
	if err != nil {
		return "", fmt.Errorf("list pods %s in %s: %w", selector, ns, err)
	}
	if len(pods.Items) == 0 {
		return "", fmt.Errorf("no pods match %s in %s", selector, ns)
	}
	tailLines := tail
	req := s.clients.Kube.CoreV1().Pods(ns).GetLogs(pods.Items[0].Name, &corev1.PodLogOptions{TailLines: &tailLines})
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", fmt.Errorf("stream logs: %w", err)
	}
	defer func() { _ = stream.Close() }()
	var b strings.Builder
	if _, err := io.Copy(&b, io.LimitReader(stream, 1<<20)); err != nil {
		return "", fmt.Errorf("read logs: %w", err)
	}
	return b.String(), nil
}

// jwtRealmRoles decodes the realm_access.roles claim from a JWT without
// verifying its signature: the suite already trusts the issuing driver, and
// the claim is not available any other way now that the API server merges no
// default role of its own (SEC-RBAC-13).
func jwtRealmRoles(token string) ([]string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("malformed JWT: expected 3 segments, got %d", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode JWT payload: %w", err)
	}
	var claims struct {
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("unmarshal JWT claims: %w", err)
	}
	return claims.RealmAccess.Roles, nil
}

// tokenHasRealmRole reports whether creds' current OIDC token carries role in
// its realm_access.roles claim (E2E-CORE-15): the expected create-gateway
// result follows the caller's own token, not API server Deployment
// configuration.
func (s *E2ESuite) tokenHasRealmRole(t *testing.T, creds driver.Credentials, role string) bool {
	tok, err := s.driver.AcquireOIDCToken(t.Context(), creds)
	s.Require().NoErrorf(err, "acquire token for %s", creds.Username)
	rolesList, err := jwtRealmRoles(tok.AccessToken)
	s.Require().NoErrorf(err, "decode realm roles for %s", creds.Username)
	for _, r := range rolesList {
		if r == role {
			return true
		}
	}
	return false
}

// deleteUnexpectedlyCreatedGateway removes a gateway that a create call made
// even though RBAC should have denied it. The caller has already recorded the
// failure; this only leaves a clean state. A non-2xx status is a no-op.
func (s *E2ESuite) deleteUnexpectedlyCreatedGateway(ctx context.Context, status int, body []byte) {
	if status < 200 || status > 299 {
		return
	}
	var created sdktypes.Gateway
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		s.Logf("WARN gateway was created despite RBAC denial but its id could not be read: %v", err)
		return
	}
	s.trackGateway(created.ID)
	s.Assert().NoErrorf(s.admin.Gateways().Delete(ctx, created.ID), "delete gateway %s created despite RBAC denial", created.ID)
}

// waitNamespaceGone polls until the namespace no longer exists.
func (s *E2ESuite) waitNamespaceGone(ctx context.Context, ns string, timeout time.Duration) error {
	return harness.Poll(ctx, 5*time.Second, timeout, func(ctx context.Context) (bool, error) {
		_, err := s.clients.Kube.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return true, nil
		}
		return false, nil
	})
}

// deleteGatewayAndWaitGC deletes gatewayID, waits for the API record to reach a
// 404, and (when ns is non-empty) waits for its managed namespace to be
// garbage-collected. Shared by every phase that owns and tears down a gateway
// beyond the primary.
func (s *E2ESuite) deleteGatewayAndWaitGC(t *testing.T, gatewayID, ns string) {
	ctx := t.Context()
	s.runner.Show("DELETE /gateways/%s  # then expect namespace %s to be garbage-collected", gatewayID, ns)
	// The delete-path service-account cleanup barrier (deletion_cleanup.go) holds a
	// per-gateway lock across the Keycloak cleanup call; under concurrent phase load
	// it can transiently report 503 "cleanup is unavailable" even though no
	// service accounts exist for this gateway. That status is the server's own
	// retry signal, so poll it rather than failing the phase on a transient lock
	// contention/provisioner hiccup.
	s.Require().NoError(harness.Poll(ctx, 2*time.Second, 30*time.Second, func(ctx context.Context) (bool, error) {
		status, body, err := s.admin.RawJSON(ctx, http.MethodDelete, "/gateways/"+gatewayID, nil)
		if err != nil {
			return false, err
		}
		switch status {
		case http.StatusNoContent, http.StatusOK, http.StatusAccepted:
			return true, nil
		case http.StatusServiceUnavailable:
			s.Logf("delete gateway %s returned 503 (service-account cleanup busy); retrying: %s", gatewayID, body)
			return false, nil
		default:
			return false, fmt.Errorf("delete gateway status %d: %s", status, body)
		}
	}), "delete gateway")
	s.Require().NoError(harness.Poll(ctx, time.Second, durationSecondsEnv("E2E_GC_TIMEOUT", 180*time.Second), func(ctx context.Context) (bool, error) {
		status, _, err := s.admin.RawJSON(ctx, http.MethodGet, "/gateways/"+gatewayID, nil)
		return err == nil && status == http.StatusNotFound, nil
	}), "deleted gateway API record reaches 404")
	if ns != "" {
		s.Require().NoError(s.waitNamespaceGone(ctx, ns, durationSecondsEnv("E2E_GC_TIMEOUT", 180*time.Second)), "managed namespace garbage-collected after delete")
	}
}

// seedOrphanNamespace creates a synthetic managed namespace that the periodic GC
// reaper should delete: it carries the managed labels and a back-dated
// gc-eligible-since annotation so it is immediately eligible.
func (s *E2ESuite) seedOrphanNamespace(t *testing.T) string {
	name := "openshell-e2e-orphan-" + s.runID
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: name,
			Labels: map[string]string{
				"hypershell.redhat.io/managed":  "true",
				"app.kubernetes.io/managed-by":  "hypershell-control-plane",
				"hypershell.redhat.io/instance": s.driver.PlatformNamespace(),
			},
			Annotations: map[string]string{
				"hypershell.redhat.io/gc-eligible-since": time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339),
			},
		},
	}
	s.runner.Show("kubectl create namespace %s  # synthetic orphan for GC reaper", name)
	_, err := s.clients.Kube.CoreV1().Namespaces().Create(t.Context(), ns, metav1.CreateOptions{})
	if apierrors.IsAlreadyExists(err) {
		return name
	}
	s.Require().NoError(err, "seed orphan namespace")
	return name
}

// startOrphanReaper seeds the long-mode synthetic orphan as soon as the primary
// gateway gate passes and waits for its deletion in the background. P2.3 joins
// the buffered result, so the periodic sweep interval is off the critical path.
func (s *E2ESuite) startOrphanReaper(t *testing.T) {
	if !s.modeAllows(tagLong) || s.orphan != nil {
		return
	}
	name := s.seedOrphanNamespace(t)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(s.ctx)
	s.orphan = &orphanReaper{name: name, done: done, cancel: cancel}
	timeout := durationSecondsEnv("E2E_ORPHAN_GC_TIMEOUT", 90*time.Second)
	go func() {
		done <- s.waitNamespaceGone(ctx, name, timeout)
	}()
}

// assertGarbageCollectedEvent asserts a GarbageCollected Event was recorded for the
// reaped orphan namespace in the platform namespace.
func (s *E2ESuite) assertGarbageCollectedEvent(t *testing.T, orphan string) {
	ns := s.driver.PlatformNamespace()
	err := harness.Poll(t.Context(), 3*time.Second, 30*time.Second, func(ctx context.Context) (bool, error) {
		events, err := s.clients.Kube.CoreV1().Events(ns).List(ctx, metav1.ListOptions{
			FieldSelector: "involvedObject.name=" + orphan + ",reason=GarbageCollected",
		})
		if err != nil {
			return false, nil
		}
		return len(events.Items) > 0, nil
	})
	s.Assert().NoError(err, "GarbageCollected Event for orphan namespace %s", orphan)
}

// sandboxPodNamespace returns the namespace a gateway's sandbox pods run in
// for the given workspace, derived from the gateway's workspace mode
// (openshell-gateway.spec.md, "Gateway Workspace Mode"). Shared mode keeps
// every sandbox in the gateway namespace; managed mode gives each workspace its
// own openshell-{gateway_id}-{workspace} namespace, where gateway_id is the
// hexadecimal suffix of the gateway's API-assigned namespace.
func sandboxPodNamespace(mode, gatewayNamespace, workspace string) string {
	if mode == "managed" {
		return "openshell-" + strings.TrimPrefix(gatewayNamespace, "openshell-") + "-" + workspace
	}
	return gatewayNamespace
}

// sandboxPodName returns the sandbox pod name a gateway creates for a sandbox,
// derived from the gateway's workspace mode: shared mode prefixes the pod name
// with the workspace ({workspace}--{name}); managed and operator modes use the
// plain sandbox name inside the workspace's own namespace.
func sandboxPodName(mode, workspace, name string) string {
	if mode == "managed" || mode == "operator" {
		return name
	}
	return workspace + "--" + name
}

// waitPodRunning waits for the requested workload image, not just a supervisor
// pod that happens to share the sandbox name.
func (s *E2ESuite) waitPodRunning(ctx context.Context, ns, substr string, timeout time.Duration) error {
	err := harness.Poll(ctx, 5*time.Second, timeout, func(ctx context.Context) (bool, error) {
		pods, err := s.clients.Kube.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return false, nil
		}
		for _, p := range pods.Items {
			if strings.Contains(p.Name, substr) && p.Status.Phase == corev1.PodRunning {
				for _, container := range p.Spec.Containers {
					if container.Image == s.sandboxImage {
						return true, nil
					}
				}
			}
		}
		return false, nil
	})
	if err != nil {
		return fmt.Errorf("wait for sandbox pod %q with workload image %q: %w", substr, s.sandboxImage, err)
	}
	return nil
}

// prometheusPort is the HTTP port of the kind cluster Prometheus pod.
const prometheusPort = 9090

// gatewaySandboxTotalQuery returns the PromQL for the provisioned-sandbox count
// of one gateway namespace, with the replica copies deduplicated before the sum
// (control-plane-observability.spec.md OBS-CPL-13).
func gatewaySandboxTotalQuery(gatewayNamespace string) string {
	return fmt.Sprintf(`sum(max by (hypershell_cluster_id, gateway_namespace) (gateway_sandbox_total{gateway_namespace=%q}))`, gatewayNamespace)
}

// promInstantValue returns the value of the single sample of a Prometheus
// instant-query response. It reports false when the result is empty, which
// means the series is not exported yet.
func promInstantValue(body []byte) (string, bool, error) {
	var resp struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Value []interface{} `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", false, fmt.Errorf("decode Prometheus query response: %w", err)
	}
	if resp.Status != "success" {
		return "", false, fmt.Errorf("prometheus query status %q: %s", resp.Status, string(body))
	}
	if len(resp.Data.Result) == 0 {
		return "", false, nil
	}
	if len(resp.Data.Result) != 1 || len(resp.Data.Result[0].Value) != 2 {
		return "", false, fmt.Errorf("unexpected Prometheus query result: %s", string(body))
	}
	value, ok := resp.Data.Result[0].Value[1].(string)
	if !ok {
		return "", false, fmt.Errorf("unexpected Prometheus sample value: %s", string(body))
	}
	return value, true, nil
}

// assertGatewaySandboxTotal polls the kind cluster Prometheus until
// gateway_sandbox_total for gatewayNamespace reports want (OBS-CPL-13). The
// control plane exports the gauge from its sandbox attention tick, and the
// series reaches Prometheus through the OTel collector scrape, so it is polled
// rather than read once. It runs on kind only, where the overlay deploys that
// Prometheus in the platform namespace, and for a managed mode gateway, whose
// sandboxes run in workspace namespaces.
func (s *E2ESuite) assertGatewaySandboxTotal(t *testing.T, workspaceMode, gatewayNamespace string, want int) {
	t.Helper()
	if s.driver.Name() != "kind" {
		t.Skipf("gateway_sandbox_total check reads the kind cluster Prometheus; driver is %s", s.driver.Name())
	}
	if workspaceMode != "managed" {
		t.Skipf("gateway_sandbox_total check covers a managed mode gateway; gateway workspace mode is %q", workspaceMode)
	}
	ctx := t.Context()
	namespace := s.driver.PlatformNamespace()
	pods, err := s.clients.Kube.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{LabelSelector: "app.kubernetes.io/name=prometheus"})
	s.Require().NoError(err, "list Prometheus pods")
	podName := ""
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodRunning {
			podName = pod.Name
			break
		}
	}
	s.Require().NotEmptyf(podName, "a Running Prometheus pod in %s", namespace)

	forwardCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	address, closeForward, err := s.clients.PortForwardPod(forwardCtx, namespace, podName, prometheusPort)
	s.Require().NoError(err, "port-forward the Prometheus pod")
	defer closeForward()

	query := gatewaySandboxTotalQuery(gatewayNamespace)
	wantValue := fmt.Sprint(want)
	last := "no series"
	timeout := durationSecondsEnv("E2E_METRICS_TIMEOUT", 300*time.Second)
	err = harness.Poll(ctx, 10*time.Second, timeout, func(context.Context) (bool, error) {
		status, body, err := s.rawGet("http://"+address+"/api/v1/query?query="+url.QueryEscape(query), "")
		if err != nil || status != http.StatusOK {
			last = fmt.Sprintf("query error: status %d: %v", status, err)
			return false, nil
		}
		value, found, err := promInstantValue(body)
		if err != nil {
			return false, err
		}
		if found {
			last = value
		}
		return found && value == wantValue, nil
	})
	s.Require().NoErrorf(err, "%s never reported %d within %s (last: %s)", query, want, timeout, last)
}

// pollActiveSandboxCount polls the gateway's active_sandbox_count until it reaches
// want. The count is advisory and may lag, so it is polled rather than read once.
func (s *E2ESuite) pollActiveSandboxCount(t *testing.T, gatewayID string, want int32) {
	timeout := durationSecondsEnv("E2E_SANDBOX_TIMEOUT", 120*time.Second)
	err := harness.Poll(t.Context(), 5*time.Second, timeout, func(ctx context.Context) (bool, error) {
		gw, err := s.admin.Gateways().Get(ctx, gatewayID)
		if err != nil {
			return false, fmt.Errorf("get gateway %s active_sandbox_count: %w", gatewayID, err)
		}
		return gw.ActiveSandboxCount == want, nil
	})
	s.Require().NoErrorf(err, "gateway %s active_sandbox_count never reached %d within %s", gatewayID, want, timeout)
}
