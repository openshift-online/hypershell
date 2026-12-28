package reconciler

import (
	"context"
	"testing"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const testClusterID = "cluster-local"

// fakeCIKeycloak records the federation specs it is asked to realize/revoke and
// can be told to fail, so reconciler behavior is tested without a live Keycloak.
type fakeCIKeycloak struct {
	ensured      []keycloak.CIFederationSpec
	ensureErr    error
	adminToken   string
	adminErr     error
	groupMembers map[string][]string
	membersErr   error
	mintedFor    []string

	// Revocation and sweep state (PLAT-CITR-28, PLAT-CITR-30).
	calls             []string
	revokedMappers    []string
	deletedGroups     []string
	removedExchange   []string
	groupErr          error
	missingClients    map[string]bool
	sweepMappers      map[string][]keycloak.CITrustArtifact
	sweepGroups       []keycloak.CITrustArtifact
	deletedMapperIDs  []string
	deletedGroupIDs   []string
	exchangeAttached  map[string]bool
	removeExchangeErr error
}

func (f *fakeCIKeycloak) EnsureCIFederation(_ context.Context, spec keycloak.CIFederationSpec) error {
	f.ensured = append(f.ensured, spec)
	return f.ensureErr
}

func (f *fakeCIKeycloak) RevokeCITrustMapper(_ context.Context, idpAlias, trustID string) (bool, error) {
	f.calls = append(f.calls, "mapper")
	if idpAlias == "" {
		return false, nil
	}
	f.revokedMappers = append(f.revokedMappers, idpAlias+"/citrust-"+trustID)
	return true, nil
}

func (f *fakeCIKeycloak) DeleteCITrustGroup(_ context.Context, groupName string) (bool, error) {
	f.calls = append(f.calls, "group")
	if f.groupErr != nil {
		return false, f.groupErr
	}
	f.deletedGroups = append(f.deletedGroups, groupName)
	return true, nil
}

func (f *fakeCIKeycloak) GatewayClientExists(_ context.Context, gatewayClientID string) (bool, error) {
	return !f.missingClients[gatewayClientID], nil
}

func (f *fakeCIKeycloak) RemoveGatewayExchangeAuthorization(_ context.Context, _ keycloak.TokenExchangeMode, _, gatewayClientID string) (bool, error) {
	f.calls = append(f.calls, "exchange")
	if f.removeExchangeErr != nil {
		return false, f.removeExchangeErr
	}
	f.removedExchange = append(f.removedExchange, gatewayClientID)
	if f.exchangeAttached != nil {
		attached := f.exchangeAttached[gatewayClientID]
		delete(f.exchangeAttached, gatewayClientID)
		return attached, nil
	}
	return true, nil
}

func (f *fakeCIKeycloak) ListCITrustMappers(_ context.Context, idpAlias string) ([]keycloak.CITrustArtifact, error) {
	return f.sweepMappers[idpAlias], nil
}

func (f *fakeCIKeycloak) ListCITrustGroups(_ context.Context) ([]keycloak.CITrustArtifact, error) {
	return f.sweepGroups, nil
}

func (f *fakeCIKeycloak) DeleteIdpMapper(_ context.Context, _, mapperID string) error {
	f.deletedMapperIDs = append(f.deletedMapperIDs, mapperID)
	return nil
}

func (f *fakeCIKeycloak) DeleteGroup(_ context.Context, groupID string) error {
	f.deletedGroupIDs = append(f.deletedGroupIDs, groupID)
	return nil
}

func (f *fakeCIKeycloak) Issuer() string { return "https://keycloak.example.com/realms/hypershell" }

func (f *fakeCIKeycloak) MintGatewayAdminToken(_ context.Context, gatewayClientID string) (string, error) {
	f.mintedFor = append(f.mintedFor, gatewayClientID)
	if f.adminErr != nil {
		return "", f.adminErr
	}
	if f.adminToken == "" {
		return "admin-token", nil
	}
	return f.adminToken, nil
}

func (f *fakeCIKeycloak) ListGroupMemberSubjects(_ context.Context, groupName string) ([]string, error) {
	f.calls = append(f.calls, "members:"+groupName)
	if f.membersErr != nil {
		return nil, f.membersErr
	}
	return f.groupMembers[groupName], nil
}

// Minimal gRPC service fakes: embed the generated client interface (nil method
// set) and override only the calls the reconciler makes.
type fakeCIProviderSvc struct {
	pb.CIProviderServiceClient
	provider *pb.CIProvider
	notFound bool
}

func (f *fakeCIProviderSvc) GetCIProvider(_ context.Context, _ *pb.GetCIProviderRequest, _ ...grpc.CallOption) (*pb.GetCIProviderResponse, error) {
	if f.notFound {
		return nil, status.Error(codes.NotFound, "ci provider not found")
	}
	return &pb.GetCIProviderResponse{CiProvider: f.provider}, nil
}

type fakeCITrustSvc struct {
	pb.CITrustServiceClient
	updated *pb.UpdateCITrustRequest
}

func (f *fakeCITrustSvc) UpdateCITrust(_ context.Context, req *pb.UpdateCITrustRequest, _ ...grpc.CallOption) (*pb.UpdateCITrustResponse, error) {
	f.updated = req
	return &pb.UpdateCITrustResponse{}, nil
}

type fakeGatewaySvc struct {
	pb.GatewayServiceClient
	gateway  *pb.Gateway
	notFound bool
}

func (f *fakeGatewaySvc) GetGateway(_ context.Context, _ *pb.GetGatewayRequest, _ ...grpc.CallOption) (*pb.GetGatewayResponse, error) {
	if f.notFound {
		return nil, status.Error(codes.NotFound, "gateway not found")
	}
	return &pb.GetGatewayResponse{Gateway: f.gateway}, nil
}

func strptr(s string) *string { return &s }

func newCITrustTestReconciler(kc ciFederationKeycloak, provider *pb.CIProvider, gw *fakeGatewaySvc, trustSvc *fakeCITrustSvc) *CITrustReconciler {
	return &CITrustReconciler{
		keycloakClient:     kc,
		ciTrustSvc:         trustSvc,
		ciProviderSvc:      &fakeCIProviderSvc{provider: provider},
		gatewaySvc:         gw,
		federationClientID: defaultCIFederationClientID,
		clusterID:          testClusterID,
		brokerURL:          testBrokerURL,
	}
}

// testBrokerURL is the CI token broker URL the test reconciler publishes.
const testBrokerURL = "https://api.example.com/api/hypershell/v1/ci/token"

func githubProvider() *pb.CIProvider {
	return &pb.CIProvider{
		Metadata:       &pb.ObjectReference{Id: "prov-1"},
		Name:           "github-actions",
		Forge:          "github",
		Issuer:         "https://token.actions.githubusercontent.com",
		Audience:       "openshell-fleet",
		StatusIdpAlias: strptr("github-actions"),
	}
}

func githubTrust() *pb.CITrust {
	return &pb.CITrust{
		Metadata:          &pb.ObjectReference{Id: "trust-1"},
		CiProviderId:      "prov-1",
		GatewayId:         "gw-1",
		SubjectRepository: strptr("acme/app"),
		Role:              "openshell-user",
	}
}

func localGateway() *fakeGatewaySvc {
	return &fakeGatewaySvc{gateway: &pb.Gateway{
		Metadata:  &pb.ObjectReference{Id: "gw-1"},
		Name:      "prod",
		ClusterId: testClusterID,
	}}
}

func TestCITrustUpsert_RealizesFederationAndWritesStatus(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trustSvc := &fakeCITrustSvc{}
	r := newCITrustTestReconciler(kc, githubProvider(), localGateway(), trustSvc)

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type:       watcher.EventCreated,
		ResourceID: "trust-1",
		Resource:   githubTrust(),
	})
	if err != nil {
		t.Fatalf("Handle upsert: %v", err)
	}

	if len(kc.ensured) != 1 {
		t.Fatalf("EnsureCIFederation calls = %d, want 1", len(kc.ensured))
	}
	spec := kc.ensured[0]
	if spec.IdpAlias != "github-actions" {
		t.Errorf("IdpAlias = %q, want the adopted github-actions alias", spec.IdpAlias)
	}
	if spec.GatewayClientID != "gw-1" {
		t.Errorf("GatewayClientID = %q, want the gateway ID gw-1", spec.GatewayClientID)
	}
	if spec.Workspace != "gh-acme" {
		t.Errorf("Workspace = %q, want gh-acme", spec.Workspace)
	}
	if spec.Subject.RepositoryOwner != "acme" {
		t.Errorf("RepositoryOwner = %q, want acme", spec.Subject.RepositoryOwner)
	}

	if trustSvc.updated == nil {
		t.Fatal("status was not written")
	}
	if got := trustSvc.updated.GetStatusWorkspace(); got != "gh-acme" {
		t.Errorf("status.workspace = %q, want gh-acme", got)
	}
	if got := trustSvc.updated.GetStatusExchangeEndpoint(); got != testBrokerURL {
		t.Errorf("status.exchange_endpoint = %q, want the CI token broker URL %q", got, testBrokerURL)
	}
	if trustSvc.updated.GetStatusWorkflowHint() == "" {
		t.Error("status.workflow_hint should be set")
	}
}

// TestCITrustUpsert_PropagatesConfiguredMode locks PLAT-CITR-08: the control plane
// selects the token-exchange authorization mode by configuration, and the reconciler
// carries that configured mode onto every CIFederationSpec it realizes, with no code
// change between modes.
func TestCITrustUpsert_PropagatesConfiguredMode(t *testing.T) {
	for _, mode := range []keycloak.TokenExchangeMode{
		keycloak.TokenExchangeModeFGAPv1,
		keycloak.TokenExchangeModeV2Attribute,
	} {
		t.Run(string(mode), func(t *testing.T) {
			kc := &fakeCIKeycloak{}
			r := newCITrustTestReconciler(kc, githubProvider(), localGateway(), &fakeCITrustSvc{})
			r.tokenExchangeMode = mode

			err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
				Type:       watcher.EventCreated,
				ResourceID: "trust-1",
				Resource:   githubTrust(),
			})
			if err != nil {
				t.Fatalf("Handle upsert: %v", err)
			}
			if len(kc.ensured) != 1 {
				t.Fatalf("EnsureCIFederation calls = %d, want 1", len(kc.ensured))
			}
			if kc.ensured[0].Mode != mode {
				t.Errorf("spec.Mode = %q, want the configured %q", kc.ensured[0].Mode, mode)
			}
		})
	}
}

func TestCITrustUpsert_SkipsForeignCluster(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trustSvc := &fakeCITrustSvc{}
	gw := &fakeGatewaySvc{gateway: &pb.Gateway{
		Metadata:  &pb.ObjectReference{Id: "gw-1"},
		Name:      "prod",
		ClusterId: "some-other-cluster",
	}}
	r := newCITrustTestReconciler(kc, githubProvider(), gw, trustSvc)

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type:       watcher.EventUpdated,
		ResourceID: "trust-1",
		Resource:   githubTrust(),
	})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(kc.ensured) != 0 {
		t.Errorf("foreign-cluster gateway must not be reconciled; got %d ensure calls", len(kc.ensured))
	}
	if trustSvc.updated != nil {
		t.Error("foreign-cluster gateway must not get a status write")
	}
}

func TestCITrustUpsert_GatewayNotFoundIsRetryable(t *testing.T) {
	kc := &fakeCIKeycloak{}
	gw := &fakeGatewaySvc{notFound: true}
	r := newCITrustTestReconciler(kc, githubProvider(), gw, &fakeCITrustSvc{})

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type:       watcher.EventCreated,
		ResourceID: "trust-1",
		Resource:   githubTrust(),
	})
	if err == nil {
		t.Fatal("expected an error so the resync retries when the gateway is absent")
	}
	if len(kc.ensured) != 0 {
		t.Error("no federation should be realized when the gateway is absent")
	}
}

func TestCITrustUpsert_KeycloakClientNotReadyIsRetryable(t *testing.T) {
	kc := &fakeCIKeycloak{ensureErr: &keycloak.ClientNotFoundError{ClientID: "prod-gw-1"}}
	r := newCITrustTestReconciler(kc, githubProvider(), localGateway(), &fakeCITrustSvc{})

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type:       watcher.EventCreated,
		ResourceID: "trust-1",
		Resource:   githubTrust(),
	})
	if err == nil {
		t.Fatal("expected a retryable error when the gateway keycloak client is not ready")
	}
}

// TestCITrustUpsert_CrossGatewayAndCrossRepoIsolation proves the end-to-end
// wiring preserves per-trust isolation (finding 1): two CITrusts under the same
// owner - one for a different repo, one on a different gateway - each resolve to a
// distinct Keycloak group, so neither can inherit the other's role. The shared
// per-owner workspace label is reported in status for legibility, but it is never
// the group the role binds to.
func TestCITrustUpsert_CrossGatewayAndCrossRepoIsolation(t *testing.T) {
	ensure := func(t *testing.T, trustID, repo, gatewayID, gatewayName, cluster, role string) keycloak.CIFederationSpec {
		t.Helper()
		kc := &fakeCIKeycloak{}
		gw := &fakeGatewaySvc{gateway: &pb.Gateway{
			Metadata:  &pb.ObjectReference{Id: gatewayID},
			Name:      gatewayName,
			ClusterId: cluster,
		}}
		r := newCITrustTestReconciler(kc, githubProvider(), gw, &fakeCITrustSvc{})
		trust := &pb.CITrust{
			Metadata:          &pb.ObjectReference{Id: trustID},
			CiProviderId:      "prov-1",
			GatewayId:         gatewayID,
			SubjectRepository: strptr(repo),
			Role:              role,
		}
		if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
			Type:       watcher.EventCreated,
			ResourceID: trustID,
			Resource:   trust,
		}); err != nil {
			t.Fatalf("Handle(%s): %v", trustID, err)
		}
		if len(kc.ensured) != 1 {
			t.Fatalf("ensure calls for %s = %d, want 1", trustID, len(kc.ensured))
		}
		return kc.ensured[0]
	}

	// Same owner, different repositories, same gateway.
	low := ensure(t, "trust-low", "acme/low", "gw-1", "prod", testClusterID, "openshell-user")
	high := ensure(t, "trust-high", "acme/high", "gw-1", "prod", testClusterID, "openshell-admin")
	// Same owner and repository, but a different gateway (distinct CITrust).
	gwA := ensure(t, "trust-gw-a", "acme/app", "gw-a", "edge-a", testClusterID, "openshell-user")
	gwB := ensure(t, "trust-gw-b", "acme/app", "gw-b", "edge-b", testClusterID, "openshell-user")

	// All share the per-owner workspace label (informational).
	for _, s := range []keycloak.CIFederationSpec{low, high, gwA, gwB} {
		if s.Workspace != "gh-acme" {
			t.Errorf("workspace label = %q, want gh-acme", s.Workspace)
		}
	}
	// But every trust binds its role onto a distinct group.
	groups := map[string]string{}
	for _, s := range []keycloak.CIFederationSpec{low, high, gwA, gwB} {
		if prev, dup := groups[s.GroupName()]; dup {
			t.Errorf("trust %s and %s share group %q; isolation lost", prev, s.TrustID, s.GroupName())
		}
		groups[s.GroupName()] = s.TrustID
	}
}

func TestDeriveWorkspace(t *testing.T) {
	cases := []struct {
		forge, repo, project, want string
	}{
		{"github", "Acme/App", "", "gh-acme"},
		{"gitlab", "", "Acme/group/app", "gl-acme"},
		{"forgejo", "Acme/App", "", "fj-acme"},
		{"other", "", "", "ci-other"},
	}
	for _, tc := range cases {
		if got := deriveWorkspace(tc.forge, tc.repo, tc.project); got != tc.want {
			t.Errorf("deriveWorkspace(%q,%q,%q) = %q, want %q", tc.forge, tc.repo, tc.project, got, tc.want)
		}
	}
}

// A renamed gateway keeps the client it was provisioned with, so the exchange
// audience is the stored client ID, not one built from the new name.
// Verifies: OSG-KCLK-02.07, OSG-KCLT-01.01
func TestCITrustUpsert_RenamedGatewayUsesStoredClientID(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trustSvc := &fakeCITrustSvc{}
	gw := localGateway()
	oidc := `{"client_id":"old-name-gw-1","audience":"old-name-gw-1"}`
	gw.gateway.Oidc = &oidc
	r := newCITrustTestReconciler(kc, githubProvider(), gw, trustSvc)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type:       watcher.EventCreated,
		ResourceID: "trust-1",
		Resource:   githubTrust(),
	}); err != nil {
		t.Fatalf("Handle upsert: %v", err)
	}
	if len(kc.ensured) != 1 {
		t.Fatalf("EnsureCIFederation calls = %d, want 1", len(kc.ensured))
	}
	if got := kc.ensured[0].GatewayClientID; got != "old-name-gw-1" {
		t.Errorf("GatewayClientID = %q, want the stored client old-name-gw-1", got)
	}
}

// A trust whose stored status already matches the computed status must not be
// written again: each write emits a watch event, so an unchanged write loops.
// Keycloak federation still runs on every pass so drift is repaired.
// Verifies: STD-RCON-02.01
func TestCITrustUpsert_WritesStatusOnlyWhenChanged(t *testing.T) {
	kc := &fakeCIKeycloak{}
	first := &fakeCITrustSvc{}
	r := newCITrustTestReconciler(kc, githubProvider(), localGateway(), first)
	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventCreated, ResourceID: "trust-1", Resource: githubTrust()}); err != nil {
		t.Fatalf("first Handle: %v", err)
	}
	if first.updated == nil {
		t.Fatal("first reconcile must write status")
	}

	converged := githubTrust()
	converged.StatusExchangeEndpoint = strptr(first.updated.GetStatusExchangeEndpoint())
	converged.StatusWorkspace = strptr(first.updated.GetStatusWorkspace())
	converged.StatusWorkflowHint = strptr(first.updated.GetStatusWorkflowHint())

	second := &fakeCITrustSvc{}
	r.ciTrustSvc = second
	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventUpdated, ResourceID: "trust-1", Resource: converged}); err != nil {
		t.Fatalf("second Handle: %v", err)
	}
	if second.updated != nil {
		t.Errorf("unchanged status was written again: %+v", second.updated)
	}
	if len(kc.ensured) != 2 {
		t.Errorf("EnsureCIFederation calls = %d, want 2 (federation runs every pass)", len(kc.ensured))
	}

	stale := githubTrust()
	stale.StatusExchangeEndpoint = converged.StatusExchangeEndpoint
	stale.StatusWorkspace = strptr("gh-old")
	stale.StatusWorkflowHint = converged.StatusWorkflowHint
	third := &fakeCITrustSvc{}
	r.ciTrustSvc = third
	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventUpdated, ResourceID: "trust-1", Resource: stale}); err != nil {
		t.Fatalf("third Handle: %v", err)
	}
	if third.updated.GetStatusWorkspace() != "gh-acme" {
		t.Errorf("stale status not repaired: workspace = %q", third.updated.GetStatusWorkspace())
	}
}
