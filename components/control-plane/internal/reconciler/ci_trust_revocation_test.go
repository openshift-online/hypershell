package reconciler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/keycloak"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watcher"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// revocationTrustSvc serves the CITrust RPCs of the durable revocation and the
// orphan sweep from a fixed inventory.
type revocationTrustSvc struct {
	pb.CITrustServiceClient
	records     map[string]*pb.CITrust // GetCITrust with include_deleted
	getErr      map[string]error
	live        []*pb.CITrust
	listErr     error
	pending     []*pb.CITrust
	finalized   []string
	finalizeErr error
	gets        []string
}

func (s *revocationTrustSvc) GetCITrust(_ context.Context, req *pb.GetCITrustRequest, _ ...grpc.CallOption) (*pb.GetCITrustResponse, error) {
	if !req.GetIncludeDeleted() {
		return nil, status.Error(codes.InvalidArgument, "test expects include_deleted")
	}
	s.gets = append(s.gets, req.GetId())
	if err := s.getErr[req.GetId()]; err != nil {
		return nil, err
	}
	ct, ok := s.records[req.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "not found")
	}
	return &pb.GetCITrustResponse{CiTrust: ct}, nil
}

func (s *revocationTrustSvc) ListCITrusts(_ context.Context, req *pb.ListCITrustsRequest, _ ...grpc.CallOption) (*pb.ListCITrustsResponse, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return &pb.ListCITrustsResponse{Items: s.live, Metadata: &pb.ListMeta{Page: req.GetPage(), Total: int32(len(s.live))}}, nil
}

func (s *revocationTrustSvc) ListPendingCITrustRevocations(_ context.Context, req *pb.ListPendingCITrustRevocationsRequest, _ ...grpc.CallOption) (*pb.ListPendingCITrustRevocationsResponse, error) {
	if req.GetClusterId() != testClusterID {
		return nil, status.Error(codes.PermissionDenied, "foreign cluster")
	}
	return &pb.ListPendingCITrustRevocationsResponse{Items: s.pending, Metadata: &pb.ListMeta{Total: int32(len(s.pending))}}, nil
}

func (s *revocationTrustSvc) FinalizeCITrustDeletion(_ context.Context, req *pb.FinalizeCITrustDeletionRequest, _ ...grpc.CallOption) (*pb.FinalizeCITrustDeletionResponse, error) {
	if s.finalizeErr != nil {
		return nil, s.finalizeErr
	}
	s.finalized = append(s.finalized, req.GetId())
	return &pb.FinalizeCITrustDeletionResponse{}, nil
}

type revocationGatewaySvc struct {
	pb.GatewayServiceClient
	gateways        map[string]*pb.Gateway
	includedDeleted bool
	getErr          error
}

func (s *revocationGatewaySvc) GetGateway(_ context.Context, req *pb.GetGatewayRequest, _ ...grpc.CallOption) (*pb.GetGatewayResponse, error) {
	s.includedDeleted = req.GetIncludeDeleted()
	if s.getErr != nil {
		return nil, s.getErr
	}
	gw, ok := s.gateways[req.GetId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "gateway not found")
	}
	return &pb.GetGatewayResponse{Gateway: gw}, nil
}

func (s *revocationGatewaySvc) ListGateways(_ context.Context, req *pb.ListGatewaysRequest, _ ...grpc.CallOption) (*pb.ListGatewaysResponse, error) {
	var out []*pb.Gateway
	for _, gw := range s.gateways {
		if gw.GetClusterId() == req.GetClusterId() {
			out = append(out, gw)
		}
	}
	return &pb.ListGatewaysResponse{Items: out, Metadata: &pb.ListMeta{Total: int32(len(out))}}, nil
}

type revocationProviderSvc struct {
	pb.CIProviderServiceClient
	providers []*pb.CIProvider
}

func (s *revocationProviderSvc) GetCIProvider(_ context.Context, req *pb.GetCIProviderRequest, _ ...grpc.CallOption) (*pb.GetCIProviderResponse, error) {
	for _, p := range s.providers {
		if p.GetMetadata().GetId() == req.GetId() {
			return &pb.GetCIProviderResponse{CiProvider: p}, nil
		}
	}
	return nil, status.Error(codes.NotFound, "provider not found")
}

func (s *revocationProviderSvc) ListCIProviders(_ context.Context, _ *pb.ListCIProvidersRequest, _ ...grpc.CallOption) (*pb.ListCIProvidersResponse, error) {
	return &pb.ListCIProvidersResponse{Items: s.providers, Metadata: &pb.ListMeta{Total: int32(len(s.providers))}}, nil
}

func pendingTombstone(id, repo, cluster string) *pb.CITrust {
	return &pb.CITrust{
		Metadata:                  &pb.ObjectReference{Id: id},
		CiProviderId:              "prov-1",
		GatewayId:                 "gw-1",
		SubjectRepository:         strptr(repo),
		Role:                      "openshell-user",
		Deleted:                   true,
		RevocationState:           strptr(ciTrustRevocationPending),
		RevocationClusterId:       strptr(cluster),
		RevocationGatewayClientId: strptr("gw-1"),
		RevocationForge:           strptr("github"),
		RevocationIdpAlias:        strptr("github-actions"),
	}
}

func liveTrust(id, repo, gateway string) *pb.CITrust {
	return &pb.CITrust{
		Metadata:          &pb.ObjectReference{Id: id},
		CiProviderId:      "prov-1",
		GatewayId:         gateway,
		SubjectRepository: strptr(repo),
		Role:              "openshell-user",
	}
}

func newRevocationTestReconciler(kc *fakeCIKeycloak, trusts *revocationTrustSvc) (*CITrustReconciler, *revocationGatewaySvc) {
	gw := &revocationGatewaySvc{gateways: map[string]*pb.Gateway{
		"gw-1": {Metadata: &pb.ObjectReference{Id: "gw-1"}, Namespace: "openshell-abc", ClusterId: testClusterID},
	}}
	return &CITrustReconciler{
		keycloakClient:     kc,
		ciTrustSvc:         trusts,
		ciProviderSvc:      &revocationProviderSvc{providers: []*pb.CIProvider{githubProvider()}},
		gatewaySvc:         gw,
		federationClientID: defaultCIFederationClientID,
		tokenExchangeMode:  keycloak.TokenExchangeModeFGAPv1,
		clusterID:          testClusterID,
		gatewayBaseDomain:  "example.com",
	}, gw
}

// Verifies: PLAT-CITR-28.01, PLAT-CITR-28.03, PLAT-CITR-29.01
func TestCITrustDelete_RevokesInOrderAndFinalizes(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{}
	r, _ := newRevocationTestReconciler(kc, trusts)

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	})
	if err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if want := []string{"mapper", "group", "exchange"}; !slices.Equal(kc.calls, want) {
		t.Errorf("revocation order = %v, want %v", kc.calls, want)
	}
	if !slices.Equal(kc.revokedMappers, []string{"github-actions/citrust-t1"}) {
		t.Errorf("revoked mappers = %v", kc.revokedMappers)
	}
	if !slices.Equal(kc.deletedGroups, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("deleted groups = %v", kc.deletedGroups)
	}
	if !slices.Equal(kc.removedExchange, []string{"gw-1"}) {
		t.Errorf("exchange authorization removed for %v, want gw-1", kc.removedExchange)
	}
	if !slices.Equal(trusts.finalized, []string{"t1"}) {
		t.Errorf("finalized = %v, want [t1]", trusts.finalized)
	}
}

// Verifies: PLAT-CITR-28.02
func TestCITrustDelete_OtherLiveTrustKeepsExchangeAuthorization(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{live: []*pb.CITrust{liveTrust("t2", "acme/tools", "gw-1")}}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if len(kc.removedExchange) != 0 {
		t.Errorf("exchange authorization removed although t2 still references gw-1")
	}
	if !slices.Equal(kc.deletedGroups, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("only t1's group may be removed; got %v", kc.deletedGroups)
	}
	if !slices.Equal(trusts.finalized, []string{"t1"}) {
		t.Errorf("finalized = %v, want [t1]", trusts.finalized)
	}
}

// Verifies: PLAT-CITR-28
func TestCITrustDelete_FailedLiveTrustReadKeepsPending(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{listErr: status.Error(codes.Unavailable, "down")}
	r, _ := newRevocationTestReconciler(kc, trusts)

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	})
	if err == nil {
		t.Fatal("a failed read of the live trusts must fail the revocation")
	}
	if len(kc.removedExchange) != 0 || len(trusts.finalized) != 0 {
		t.Errorf("no shared change and no finalize after a failed read; removed=%v finalized=%v", kc.removedExchange, trusts.finalized)
	}
}

// Verifies: PLAT-CITR-28.04, PLAT-CITR-29.08
func TestCITrustDelete_RemovesWorkspaceMembersNotHeldByOtherTrust(t *testing.T) {
	kc := &fakeCIKeycloak{groupMembers: map[string][]string{
		"gh-acme-citrust-t1": {"s-1", "s-2"},
		"gh-acme-citrust-t2": {"s-2"},
	}}
	trusts := &revocationTrustSvc{live: []*pb.CITrust{liveTrust("t2", "acme/tools", "gw-1")}}
	r, gw := newRevocationTestReconciler(kc, trusts)
	r.workspaceProvisioning = true
	sess := &fakeGatewaySession{}
	r.dialGateway = func(_, _ string, _ bool) (gatewayWorkspaceSession, error) { return sess, nil }

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !slices.Equal(sess.removed, []string{"s-1"}) || sess.removedFrom != "gh-acme" {
		t.Errorf("removed %v from %q, want [s-1] from gh-acme", sess.removed, sess.removedFrom)
	}
	if !gw.includedDeleted {
		t.Error("the workspace step must read the gateway with include_deleted")
	}
	// Members are read before the group is removed.
	membersAt := slices.Index(kc.calls, "members:gh-acme-citrust-t1")
	groupAt := slices.Index(kc.calls, "group")
	if membersAt < 0 || groupAt < 0 || membersAt > groupAt {
		t.Errorf("members must be read before the group is removed; calls = %v", kc.calls)
	}
}

// Verifies: PLAT-CITR-29.05, PLAT-CITR-29.08
func TestCITrustDelete_GoneGatewayIsAbsent(t *testing.T) {
	kc := &fakeCIKeycloak{groupMembers: map[string][]string{"gh-acme-citrust-t1": {"s-1"}}}
	trusts := &revocationTrustSvc{}
	r, gw := newRevocationTestReconciler(kc, trusts)
	r.workspaceProvisioning = true
	delete(gw.gateways, "gw-1")
	r.dialGateway = func(_, _ string, _ bool) (gatewayWorkspaceSession, error) {
		t.Fatal("must not dial a gateway that no longer exists")
		return nil, nil
	}

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !slices.Equal(trusts.finalized, []string{"t1"}) {
		t.Errorf("finalized = %v, want [t1]", trusts.finalized)
	}
}

// Verifies: PLAT-CITR-29.08
func TestCITrustDelete_FailedGatewayReadKeepsPending(t *testing.T) {
	kc := &fakeCIKeycloak{groupMembers: map[string][]string{"gh-acme-citrust-t1": {"s-1"}}}
	trusts := &revocationTrustSvc{}
	r, gw := newRevocationTestReconciler(kc, trusts)
	r.workspaceProvisioning = true
	gw.getErr = status.Error(codes.Unavailable, "api server down")

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err == nil {
		t.Fatal("a failed gateway read must be a retryable error")
	}
	if len(trusts.finalized) != 0 {
		t.Errorf("finalized = %v, want none while the gateway read fails", trusts.finalized)
	}
	if slices.Contains(kc.calls, "group") {
		t.Errorf("the group must stay until its members are removed; calls = %v", kc.calls)
	}
}

// Verifies: PLAT-CITR-29.02
func TestCITrustDelete_NilPayloadIsReadAgain(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{records: map[string]*pb.CITrust{"t1": pendingTombstone("t1", "acme/app", testClusterID)}}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1"}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !slices.Equal(kc.deletedGroups, []string{"gh-acme-citrust-t1"}) || !slices.Equal(trusts.finalized, []string{"t1"}) {
		t.Errorf("nil payload must revoke from the re-read tombstone; groups=%v finalized=%v", kc.deletedGroups, trusts.finalized)
	}
}

// Verifies: PLAT-CITR-29.02
func TestCITrustDelete_FailedReadIsRetryable(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{getErr: map[string]error{"t1": status.Error(codes.Unavailable, "down")}}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1"}); err == nil {
		t.Fatal("a failed tombstone read must return a retryable error")
	}
	if len(kc.calls) != 0 {
		t.Errorf("no Keycloak change after a failed read; calls = %v", kc.calls)
	}
}

// Verifies: PLAT-CITR-29
func TestCITrustDelete_NotFoundOrFinalizedIsComplete(t *testing.T) {
	// A finalized tombstone of another cluster, and a legacy one without a
	// revocation cluster.
	foreign := pendingTombstone("t2", "acme/app", "cluster-other")
	foreign.RevocationState = strptr(ciTrustRevocationFinalized)
	legacy := &pb.CITrust{Metadata: &pb.ObjectReference{Id: "t3"}, GatewayId: "gw-1", Deleted: true,
		RevocationState: strptr(ciTrustRevocationFinalized)}
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{records: map[string]*pb.CITrust{"t2": foreign, "t3": legacy}}
	r, _ := newRevocationTestReconciler(kc, trusts)

	for _, id := range []string{"unknown", "t2", "t3"} {
		if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: id}); err != nil {
			t.Errorf("%s: Handle delete: %v", id, err)
		}
	}
	if len(kc.calls) != 0 || len(trusts.finalized) != 0 {
		t.Errorf("a complete delete changes nothing; calls=%v finalized=%v", kc.calls, trusts.finalized)
	}
}

// A finalized tombstone of this cluster is a trust that was never reported
// realized: whatever a partial realization left is still revoked, a failure
// is retried, and nothing is finalized again.
// Verifies: PLAT-CITR-29.10
func TestCITrustDelete_OwnFinalizedTombstoneIsRevokedNotFinalized(t *testing.T) {
	tomb := pendingTombstone("t1", "acme/app", testClusterID)
	tomb.RevocationState = strptr(ciTrustRevocationFinalized)

	failing := &fakeCIKeycloak{groupErr: errors.New("keycloak 500")}
	r, _ := newRevocationTestReconciler(failing, &revocationTrustSvc{})
	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1", Resource: tomb}); err == nil {
		t.Fatal("a failed step must return an error so the queue retries it")
	}

	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{records: map[string]*pb.CITrust{"t1": tomb}}
	r, _ = newRevocationTestReconciler(kc, trusts)
	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1"}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if !slices.Equal(kc.revokedMappers, []string{"github-actions/citrust-t1"}) || !slices.Equal(kc.deletedGroups, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("a partial realization must be revoked; mappers=%v groups=%v", kc.revokedMappers, kc.deletedGroups)
	}
	if len(trusts.finalized) != 0 {
		t.Errorf("a finalized tombstone is not finalized again; finalized=%v", trusts.finalized)
	}
}

// For a finalized tombstone of this cluster, a failed workspace membership step
// does not keep the group, and with it the gateway role of its members.
// Verifies: PLAT-CITR-29.10
func TestCITrustDelete_OwnFinalizedTombstoneRemovesGroupWhenMembersFail(t *testing.T) {
	tomb := pendingTombstone("t1", "acme/app", testClusterID)
	tomb.RevocationState = strptr(ciTrustRevocationFinalized)
	kc := &fakeCIKeycloak{groupMembers: map[string][]string{"gh-acme-citrust-t1": {"s-1"}}}
	trusts := &revocationTrustSvc{}
	r, gw := newRevocationTestReconciler(kc, trusts)
	r.workspaceProvisioning = true
	gw.getErr = status.Error(codes.Unavailable, "api server down")

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1", Resource: tomb})
	if err == nil {
		t.Fatal("a failed workspace membership step must return an error so the queue retries it")
	}
	if !slices.Equal(kc.deletedGroups, []string{"gh-acme-citrust-t1"}) {
		t.Errorf("the group must be removed even though the members step failed; groups=%v calls=%v", kc.deletedGroups, kc.calls)
	}
	if len(kc.removedExchange) != 1 {
		t.Errorf("the exchange authorization must be removed; exchange=%v", kc.removedExchange)
	}
	if len(trusts.finalized) != 0 {
		t.Errorf("a finalized tombstone is not finalized again; finalized=%v", trusts.finalized)
	}
}

// A finalized tombstone of this cluster whose recorded client id does not
// belong to the gateway: the mapper and group are removed and the delete is
// complete, so the queue does not retry it forever.
// Verifies: PLAT-CITR-29.10
func TestCITrustDelete_OwnFinalizedTombstoneWithForeignClientIDIsComplete(t *testing.T) {
	tomb := pendingTombstone("t1", "acme/app", testClusterID)
	tomb.RevocationState = strptr(ciTrustRevocationFinalized)
	tomb.RevocationGatewayClientId = strptr("realm-management")
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{}
	r, _ := newRevocationTestReconciler(kc, trusts)
	r.workspaceProvisioning = true

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1", Resource: tomb}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if want := []string{"mapper", "group"}; !slices.Equal(kc.calls, want) {
		t.Errorf("calls = %v, want %v", kc.calls, want)
	}
	if len(kc.removedExchange) != 0 || len(trusts.finalized) != 0 {
		t.Errorf("no exchange removal and no finalize; exchange=%v finalized=%v", kc.removedExchange, trusts.finalized)
	}
}

// A recorded client id that does not belong to the gateway does not stop the
// mapper and group removal; the steps that use the gateway client are not run
// and the tombstone stays pending.
// Verifies: PLAT-CITR-28, PLAT-CITR-29.04
func TestCITrustDelete_ForeignClientIDStillRemovesMapperAndGroup(t *testing.T) {
	tomb := pendingTombstone("t1", "acme/app", testClusterID)
	tomb.RevocationGatewayClientId = strptr("realm-management")
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{}
	r, _ := newRevocationTestReconciler(kc, trusts)
	r.workspaceProvisioning = true

	err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{Type: watcher.EventDeleted, ResourceID: "t1", Resource: tomb})
	if err == nil {
		t.Fatal("a foreign client id must keep the tombstone pending")
	}
	if want := []string{"mapper", "group"}; !slices.Equal(kc.calls, want) {
		t.Errorf("calls = %v, want %v", kc.calls, want)
	}
	if len(kc.removedExchange) != 0 || len(trusts.finalized) != 0 {
		t.Errorf("no exchange removal and no finalize; exchange=%v finalized=%v", kc.removedExchange, trusts.finalized)
	}
}

// Verifies: PLAT-CITR-29.07
func TestCITrustDelete_ForeignClusterSkips(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", "cluster-other"),
	}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if len(kc.calls) != 0 || len(trusts.finalized) != 0 {
		t.Errorf("another cluster's revocation must be skipped; calls=%v finalized=%v", kc.calls, trusts.finalized)
	}
}

// Verifies: PLAT-CITR-29.04, PLAT-CITR-28.05
func TestCITrustDelete_FailedStepKeepsPending(t *testing.T) {
	kc := &fakeCIKeycloak{groupErr: errors.New("keycloak 500")}
	trusts := &revocationTrustSvc{}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err == nil {
		t.Fatal("a failed group removal must fail the revocation")
	}
	if len(trusts.finalized) != 0 || len(kc.removedExchange) != 0 {
		t.Errorf("no finalize and no later step after a failure; finalized=%v exchange=%v", trusts.finalized, kc.removedExchange)
	}
}

// Verifies: PLAT-CITR-29
func TestCITrustDelete_FinalizeNotFoundIsSuccess(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{finalizeErr: status.Error(codes.NotFound, "unknown")}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err != nil {
		t.Fatalf("NOT_FOUND at finalization is success, got %v", err)
	}
}

// Verifies: PLAT-CITR-28
func TestCITrustDelete_ExchangeRealizedDuringReadIsKept(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{}
	r, _ := newRevocationTestReconciler(kc, trusts)
	// A trust realized the authorization after the revocation read began.
	r.exchangeLocks.markRealized("gw-1", time.Now().Add(time.Hour))

	if err := r.Handle(t.Context(), watcher.Event[*pb.CITrust]{
		Type: watcher.EventDeleted, ResourceID: "t1", Resource: pendingTombstone("t1", "acme/app", testClusterID),
	}); err != nil {
		t.Fatalf("Handle delete: %v", err)
	}
	if len(kc.removedExchange) != 0 {
		t.Error("an authorization realized during the read must be kept")
	}
}

// Verifies: PLAT-CITR-30.01, PLAT-CITR-30.02, PLAT-CITR-30.03, PLAT-CITR-30.04
func TestCITrustSweepOrphans_ClassifiesAndRecordsEvents(t *testing.T) {
	finalized := pendingTombstone("fin", "acme/app", testClusterID)
	finalized.RevocationState = strptr(ciTrustRevocationFinalized)
	pending := pendingTombstone("pend", "acme/app", testClusterID)
	kc := &fakeCIKeycloak{
		sweepMappers: map[string][]keycloak.CITrustArtifact{"github-actions": {
			{ID: "m-gone", Name: "citrust-gone", TrustID: "gone"},
			{ID: "m-fin", Name: "citrust-fin", TrustID: "fin"},
			{ID: "m-live", Name: "citrust-live", TrustID: "live"},
			{ID: "m-pend", Name: "citrust-pend", TrustID: "pend"},
			{ID: "m-err", Name: "citrust-err", TrustID: "err"},
		}},
		sweepGroups: []keycloak.CITrustArtifact{
			{ID: "g-gone", Name: "gh-acme-citrust-gone", TrustID: "gone"},
			{ID: "g-def", Name: "gh-acme-citrust-def", TrustID: "def"},
		},
		exchangeAttached: map[string]bool{"gw-2": true},
	}
	trusts := &revocationTrustSvc{
		records: map[string]*pb.CITrust{
			"fin":  finalized,
			"pend": pending,
			"live": liveTrust("live", "acme/app", "gw-1"),
			"def":  liveTrust("def", "acme/app", "gw-foreign"),
		},
		getErr:  map[string]error{"err": status.Error(codes.Unavailable, "down")},
		live:    []*pb.CITrust{liveTrust("live", "acme/app", "gw-1")},
		pending: []*pb.CITrust{pending},
	}
	r, gw := newRevocationTestReconciler(kc, trusts)
	gw.gateways["gw-2"] = &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-2"}, ClusterId: testClusterID}
	gw.gateways["gw-3"] = &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-3"}, ClusterId: testClusterID}
	gw.gateways["gw-foreign"] = &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-foreign"}, ClusterId: "cluster-other"}
	client := fake.NewClientset()
	// The fake clientset does not apply GenerateName; name each Event as the
	// API server would.
	created := 0
	client.PrependReactor("create", "events", func(action k8stesting.Action) (bool, runtime.Object, error) {
		created++
		ev := action.(k8stesting.CreateAction).GetObject().(*corev1.Event)
		ev.Name = fmt.Sprintf("%s%d", ev.GenerateName, created)
		return false, nil, nil
	})
	r.SetEventRecorder(client, "hypershell")

	if err := r.SweepOrphans(t.Context()); err != nil {
		t.Fatalf("SweepOrphans: %v", err)
	}
	slices.Sort(kc.deletedMapperIDs)
	if want := []string{"m-fin", "m-gone"}; !slices.Equal(kc.deletedMapperIDs, want) {
		t.Errorf("deleted mappers = %v, want %v", kc.deletedMapperIDs, want)
	}
	if want := []string{"g-gone"}; !slices.Equal(kc.deletedGroupIDs, want) {
		t.Errorf("deleted groups = %v, want %v", kc.deletedGroupIDs, want)
	}
	// gw-1 has a live trust and gw-foreign is another cluster's; gw-2 and gw-3
	// are unreferenced, and only gw-2 had an authorization to remove.
	slices.Sort(kc.removedExchange)
	if want := []string{"gw-2", "gw-3"}; !slices.Equal(kc.removedExchange, want) {
		t.Errorf("exchange removal attempted for %v, want %v", kc.removedExchange, want)
	}

	events, err := client.CoreV1().Events("hypershell").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	kinds := map[string]int{}
	for _, e := range events.Items {
		if e.Reason != "CITrustOrphanRevoked" || e.Type != corev1.EventTypeNormal {
			t.Errorf("event %s/%s, want Normal CITrustOrphanRevoked", e.Type, e.Reason)
		}
		switch e.InvolvedObject.Kind {
		case "Gateway":
			kinds[orphanKindGatewayExchangeAuthorization]++
			if e.InvolvedObject.Name != "gw-2" {
				t.Errorf("exchange event names %q, want gw-2", e.InvolvedObject.Name)
			}
		default:
			kinds[e.InvolvedObject.Name]++
		}
	}
	if kinds["gone"] != 2 || kinds["fin"] != 1 || kinds[orphanKindGatewayExchangeAuthorization] != 1 || len(events.Items) != 4 {
		t.Errorf("events = %v (%d), want 2 for gone, 1 for fin, 1 exchange", kinds, len(events.Items))
	}
}

// Verifies: PLAT-CITR-30
func TestCITrustSweepOrphans_FailedReadKeepsExchangeAuthorizations(t *testing.T) {
	kc := &fakeCIKeycloak{}
	trusts := &revocationTrustSvc{listErr: status.Error(codes.Unavailable, "down")}
	r, gw := newRevocationTestReconciler(kc, trusts)
	gw.gateways["gw-2"] = &pb.Gateway{Metadata: &pb.ObjectReference{Id: "gw-2"}, ClusterId: testClusterID}

	if err := r.SweepOrphans(t.Context()); err == nil {
		t.Fatal("a failed read must be reported")
	}
	if len(kc.removedExchange) != 0 {
		t.Errorf("no exchange authorization may change after a failed read; got %v", kc.removedExchange)
	}
}

// Verifies: PLAT-CITR-29.09, PLAT-CITR-30
func TestCITrustSweepOrphans_LegacyTombstoneRemovedLiveTrustNotRead(t *testing.T) {
	legacy := pendingTombstone("legacy", "acme/app", testClusterID)
	legacy.RevocationState = nil
	kc := &fakeCIKeycloak{
		sweepMappers: map[string][]keycloak.CITrustArtifact{"github-actions": {
			{ID: "m-legacy", Name: "citrust-legacy", TrustID: "legacy"},
			{ID: "m-live", Name: "citrust-live", TrustID: "live"},
		}},
	}
	trusts := &revocationTrustSvc{
		records: map[string]*pb.CITrust{"legacy": legacy},
		// A read of the live trust would be unknown; the live list keeps it
		// without that read.
		getErr: map[string]error{"live": status.Error(codes.Unavailable, "down")},
		live:   []*pb.CITrust{liveTrust("live", "acme/app", "gw-1")},
	}
	r, _ := newRevocationTestReconciler(kc, trusts)

	if err := r.SweepOrphans(t.Context()); err != nil {
		t.Fatalf("SweepOrphans: %v", err)
	}
	if want := []string{"m-legacy"}; !slices.Equal(kc.deletedMapperIDs, want) {
		t.Errorf("deleted mappers = %v, want %v", kc.deletedMapperIDs, want)
	}
	if slices.Contains(trusts.gets, "live") {
		t.Errorf("a trust in the live list must not be read again; reads = %v", trusts.gets)
	}
}

// pagedTrustSvc serves ListCITrusts pages whose total changes between pages.
// With replaceOnRepeat, every read after the first serves a page 2 whose first
// trust was replaced by a new one: the total stays the same.
type pagedTrustSvc struct {
	pb.CITrustServiceClient
	totals          []int32
	replaceOnRepeat bool
	reads           int
}

func (s *pagedTrustSvc) ListCITrusts(_ context.Context, req *pb.ListCITrustsRequest, _ ...grpc.CallOption) (*pb.ListCITrustsResponse, error) {
	if req.GetPage() == 1 {
		s.reads++
	}
	items := make([]*pb.CITrust, req.GetSize())
	for i := range items {
		items[i] = liveTrust(fmt.Sprintf("t%d-%d", req.GetPage(), i), "acme/app", "gw-1")
	}
	if s.replaceOnRepeat && s.reads > 1 && req.GetPage() == 2 {
		items[0] = liveTrust("t-new", "acme/app", "gw-1")
	}
	return &pb.ListCITrustsResponse{Items: items, Metadata: &pb.ListMeta{Page: req.GetPage(), Total: s.totals[req.GetPage()-1]}}, nil
}

// Verifies: PLAT-CITR-28
func TestListLiveCITrusts_ChangedTotalIsIncomplete(t *testing.T) {
	r := &CITrustReconciler{ciTrustSvc: &pagedTrustSvc{totals: []int32{2 * ciTrustListPageSize, 2*ciTrustListPageSize - 1}}}
	if _, err := r.listLiveCITrusts(t.Context()); err == nil {
		t.Fatal("a total that changes between pages must make the read incomplete")
	}
	r = &CITrustReconciler{ciTrustSvc: &pagedTrustSvc{totals: []int32{2 * ciTrustListPageSize, 2 * ciTrustListPageSize}}}
	got, err := r.listLiveCITrusts(t.Context())
	if err != nil || len(got) != 2*ciTrustListPageSize {
		t.Fatalf("stable pages = %d, %v; want %d, nil", len(got), err, 2*ciTrustListPageSize)
	}
}

// A delete and a create between page reads keep the total and can skip a live
// trust; the confirming read of a multi-page list catches the change.
// Verifies: PLAT-CITR-28
func TestListLiveCITrusts_ReplacedTrustWithSameTotalIsIncomplete(t *testing.T) {
	total := int32(2 * ciTrustListPageSize)
	svc := &pagedTrustSvc{totals: []int32{total, total}, replaceOnRepeat: true}
	r := &CITrustReconciler{ciTrustSvc: svc}
	if _, err := r.listLiveCITrusts(t.Context()); err == nil {
		t.Fatal("a list that changed with the same total must make the read incomplete")
	}
	if svc.reads != 2 {
		t.Errorf("reads = %d, want 2 (a multi-page list is confirmed once)", svc.reads)
	}

	single := &revocationTrustSvc{live: []*pb.CITrust{liveTrust("live", "acme/app", "gw-1")}}
	r = &CITrustReconciler{ciTrustSvc: single}
	if got, err := r.listLiveCITrusts(t.Context()); err != nil || len(got) != 1 {
		t.Fatalf("single page = %d, %v; want 1, nil", len(got), err)
	}
}
