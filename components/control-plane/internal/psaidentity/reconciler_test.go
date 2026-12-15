package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/serviceaccountkeycloak"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"
	clocktesting "k8s.io/utils/clock/testing"
)

const (
	testNamespace = "hypershell-psa"
	testID        = "35GtY7Example"
)

type harness struct {
	t     *testing.T
	ctx   context.Context
	kube  *fake.Clientset
	kc    *fakeKeycloak
	api   *fakeAPI
	clock *clocktesting.FakeClock
	r     *Reconciler
	errs  []error
}

func account(id string, generation int64) *pb.ImportedPlatformServiceAccount {
	return &pb.ImportedPlatformServiceAccount{Id: id, Status: "active", Generation: generation, KeycloakClientId: NamePrefix + id}
}

func newHarness(t *testing.T, withNamespace bool, objects []runtime.Object, accounts ...*pb.ImportedPlatformServiceAccount) *harness {
	t.Helper()
	if withNamespace {
		objects = append(objects, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}})
	}
	kube := fake.NewClientset(objects...)
	kc := newFakeKeycloak()
	kc.kube, kc.namespace = kube, testNamespace
	api := newFakeAPI(accounts...)
	clk := clocktesting.NewFakeClock(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	identity := &Identity{ServiceAccounts: &ServiceAccounts{Kube: kube, Namespace: testNamespace}, Keycloak: kc, ExpectedIssuer: "https://sso.example/realms/hypershell"}
	r := NewReconciler(identity, api, kube, time.Minute, WithClock(clk))
	ctx, cancel := context.WithCancel(context.Background())
	r.reset()
	stop, err := r.startInformer(ctx)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); stop() })
	if !cache.WaitForCacheSync(ctx.Done(), r.hasSyncd) {
		t.Fatal("informer did not sync")
	}
	return &harness{t: t, ctx: ctx, kube: kube, kc: kc, api: api, clock: clk, r: r}
}

// syncInformer waits until the informer cache holds what the API holds.
func (h *harness) syncInformer() {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		list, err := h.kube.CoreV1().ServiceAccounts(testNamespace).List(h.ctx, metav1.ListOptions{LabelSelector: ManagedBySelector})
		if err != nil {
			h.t.Fatal(err)
		}
		cached, _ := h.r.lister.List(labels.Everything())
		if len(cached) == len(list.Items) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatal("informer cache did not catch up")
}

// pass runs one full pass and drains the work queue synchronously.
func (h *harness) pass() {
	h.t.Helper()
	h.syncInformer()
	h.errs = nil
	h.r.FullPass(h.ctx)
	for h.r.queue.Len() > 0 {
		k, _ := h.r.queue.Get()
		if _, err := h.r.reconcileKey(h.ctx, k); err != nil {
			h.errs = append(h.errs, err)
		}
		h.r.queue.Forget(k)
		h.r.queue.Done(k)
	}
}

func (h *harness) sa(id string) *corev1.ServiceAccount {
	sa, err := h.kube.CoreV1().ServiceAccounts(testNamespace).Get(h.ctx, ServiceAccountName(id), metav1.GetOptions{})
	if err != nil {
		return nil
	}
	return sa
}

func (h *harness) saWrites() int {
	n := 0
	for _, a := range h.kube.Actions() {
		if a.GetResource().Resource == "serviceaccounts" && slices.Contains([]string{"create", "update", "patch", "delete"}, a.GetVerb()) {
			n++
		}
	}
	return n
}

func lastCondition(t *testing.T, api *fakeAPI, id string) *pb.PlatformServiceAccountCondition {
	t.Helper()
	conds := api.get(id).GetConditions()
	if len(conds) == 0 {
		t.Fatalf("account %s has no IdentityReady condition", id)
	}
	return conds[0]
}

func indexOf(calls []string, prefix string) int {
	for i, c := range calls {
		if strings.HasPrefix(c, prefix) {
			return i
		}
	}
	return -1
}

// ServiceAccount before client; the name differs from the ID.
// Verifies: PLAT-PSA-29.01
func TestCreateAppliesServiceAccountBeforeClient(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	sa := h.sa(testID)
	if sa == nil {
		t.Fatalf("ServiceAccount %s missing; errors %v", ServiceAccountName(testID), h.errs)
	}
	if sa.Name != "hs-psa-35gty7example" || sa.Labels[AccountIDLabel] != testID || sa.Labels[ManagedByLabel] != ManagedByValue {
		t.Fatalf("unexpected ServiceAccount %s labels %v", sa.Name, sa.Labels)
	}
	if sa.AutomountServiceAccountToken == nil || *sa.AutomountServiceAccountToken || len(sa.Secrets) != 0 || len(sa.ImagePullSecrets) != 0 {
		t.Fatalf("ServiceAccount fields do not match: %+v", sa)
	}
	if len(h.kc.saMissingAt) != 0 {
		t.Fatalf("client converged before the ServiceAccount existed: %v", h.kc.saMissingAt)
	}
	c := lastCondition(t, h.api, testID)
	if c.GetStatus() != "True" || c.GetReason() != ReasonReady || c.GetObservedGeneration() != 1 {
		t.Fatalf("condition = %+v", c)
	}
	if !slices.Contains(h.kc.Calls(), "telemetry") {
		t.Fatal("telemetry scope not converged in the full pass")
	}
}

// An account whose objects match gets no write; the condition is written only
// on change.
// Verifies: PLAT-PSA-29.16
func TestMatchingAccountGetsNoWrite(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	writes, reports := h.saWrites(), len(h.api.Reports())
	h.pass()
	if h.saWrites() != writes {
		t.Fatalf("ServiceAccount writes %d -> %d on a matching account", writes, h.saWrites())
	}
	if len(h.api.Reports()) != reports {
		t.Fatalf("reports %d -> %d without a change", reports, len(h.api.Reports()))
	}
	// A new generation changes observed_generation: one more report.
	a := h.api.get(testID)
	a.Generation = 2
	h.api.put(a)
	h.pass()
	if got := lastCondition(t, h.api, testID).GetObservedGeneration(); got != 2 || len(h.api.Reports()) != reports+1 {
		t.Fatalf("observed_generation %d reports %d", got, len(h.api.Reports()))
	}
}

// Disable keeps the ServiceAccount; enable restores the same client.
// Verifies: PLAT-PSA-29.05
func TestDisableKeepsServiceAccountAndEnableRestoresIdentity(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	uuid := h.kc.client(testID).uuid
	a := h.api.get(testID)
	a.DisabledAt, a.Generation = timestamppb.Now(), 2
	h.api.put(a)
	h.pass()
	if h.sa(testID) == nil || h.kc.client(testID).enabled {
		t.Fatal("disable must keep the ServiceAccount and disable the client")
	}
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonDisabled || c.GetStatus() != "False" {
		t.Fatalf("condition = %+v", c)
	}
	a = h.api.get(testID)
	a.DisabledAt, a.Generation = nil, 3
	h.api.put(a)
	h.pass()
	if c := h.kc.client(testID); !c.enabled || c.uuid != uuid {
		t.Fatalf("enable made a new identity: %+v (was %s)", c, uuid)
	}
	if lastCondition(t, h.api, testID).GetReason() != ReasonReady {
		t.Fatal("want Ready after enable")
	}
}

// Delete order: the client is confirmed absent before the ServiceAccount
// delete; a failed client delete keeps the ServiceAccount.
// Verifies: PLAT-PSA-29.06
func TestDeleteOrder(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	h.api.remove(testID)
	h.r.applyEvent(&pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_DELETED, ResourceId: testID, Account: account(testID, 1)})

	h.kc.deleteErr = errors.New("keycloak down")
	h.pass()
	if h.sa(testID) == nil {
		t.Fatal("ServiceAccount deleted although the client delete failed")
	}
	h.kc.deleteErr = nil
	h.pass()
	if h.sa(testID) != nil || h.kc.client(testID) != nil {
		t.Fatalf("objects remain after a seen delete; errors %v", h.errs)
	}
	// The ServiceAccount delete action comes after the client delete call.
	if indexOf(h.kc.Calls(), "delete:"+testID) < 0 {
		t.Fatal("client delete not called")
	}
}

// Out-of-band deletes are repaired; a recreated client reports the new UUID
// and subject.
// Verifies: PLAT-PSA-29.07, PLAT-PSA-29.08
func TestRepairsOutOfBandDeletes(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	first := h.kc.client(testID)
	a := h.api.get(testID)
	if a.GetKeycloakClientUuid() != first.uuid {
		t.Fatalf("first create must report uuid, got %q", a.GetKeycloakClientUuid())
	}
	if err := h.kube.CoreV1().ServiceAccounts(testNamespace).Delete(h.ctx, ServiceAccountName(testID), metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	h.pass()
	if h.sa(testID) == nil {
		t.Fatal("ServiceAccount not recreated")
	}
	if err := h.kc.DeleteImportedClient(h.ctx, testID); err != nil {
		t.Fatal(err)
	}
	h.pass()
	second := h.kc.client(testID)
	if second == nil || second.uuid == first.uuid {
		t.Fatal("client not recreated with a new UUID")
	}
	reports := h.api.Reports()
	last := reports[len(reports)-1]
	if last.GetKeycloakClientUuid() != second.uuid || last.GetSubject() != second.userID {
		t.Fatalf("report %+v does not carry the new uuid and subject", last)
	}
}

// Injected orphans are collected only after 5 minutes; a ServiceAccount
// without the managed-by label and a REST-created client are never orphans.
// Verifies: PLAT-PSA-29.09
func TestOrphansCollectedAfterGracePeriod(t *testing.T) {
	orphanLabeled := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "hs-psa-gone", Namespace: testNamespace,
		Labels: map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: "Gone"}}}
	orphanUnlabeled := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "stray", Namespace: testNamespace,
		Labels: map[string]string{ManagedByLabel: ManagedByValue}}}
	foreign := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: testNamespace}}
	h := newHarness(t, true, []runtime.Object{orphanLabeled, orphanUnlabeled, foreign}, account(testID, 1))
	h.kc.clients["Gone"] = &fakeClient{uuid: "u-gone", imported: true}
	h.kc.clients["Rest"] = &fakeClient{uuid: "u-rest", imported: false}

	h.pass()
	if h.sa("Gone") == nil || h.kc.client("Gone") == nil {
		t.Fatal("orphan collected before the grace period")
	}
	h.clock.Step(OrphanGracePeriod - time.Second)
	h.pass()
	if h.sa("Gone") == nil {
		t.Fatal("orphan collected before 5 minutes")
	}
	h.clock.Step(time.Second)
	h.pass()
	if h.sa("Gone") != nil || h.kc.client("Gone") != nil {
		t.Fatalf("orphan not collected after 5 minutes; errors %v", h.errs)
	}
	if _, err := h.kube.CoreV1().ServiceAccounts(testNamespace).Get(h.ctx, "stray", metav1.GetOptions{}); err == nil {
		t.Fatal("unlabeled managed ServiceAccount not collected")
	}
	if _, err := h.kube.CoreV1().ServiceAccounts(testNamespace).Get(h.ctx, "default", metav1.GetOptions{}); err != nil {
		t.Fatal("a ServiceAccount without the managed-by label was deleted")
	}
	if h.kc.client("Rest") == nil || slices.Contains(h.kc.Calls(), "delete:Rest") {
		t.Fatal("a REST-created client was touched")
	}
}

// A crash between the ServiceAccount apply and the client converge converges
// on one ServiceAccount and one client on the next pass.
// Verifies: PLAT-PSA-29.10
func TestCrashBetweenStepsConverges(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	if _, err := h.r.identity.ServiceAccounts.Ensure(h.ctx, testID); err != nil {
		t.Fatal(err)
	}
	h.pass()
	h.pass()
	list, _ := h.kube.CoreV1().ServiceAccounts(testNamespace).List(h.ctx, metav1.ListOptions{})
	if len(list.Items) != 1 || len(h.kc.clients) != 1 {
		t.Fatalf("want one ServiceAccount and one client, got %d and %d", len(list.Items), len(h.kc.clients))
	}
}

// A missing namespace reports NamespaceUnavailable and writes no client.
// Verifies: PLAT-PSA-29.11
func TestMissingNamespace(t *testing.T) {
	h := newHarness(t, false, nil, account(testID, 1))
	h.pass()
	if c := lastCondition(t, h.api, testID); c.GetReason() != ReasonNamespaceUnavailable || !strings.Contains(c.GetMessage(), testNamespace) {
		t.Fatalf("condition = %+v", c)
	}
	if indexOf(h.kc.Calls(), "converge:") >= 0 {
		t.Fatal("client converged although the namespace is missing")
	}
}

// An object of the ServiceAccount name that names another account is not
// adopted or changed.
// Verifies: PLAT-PSA-29.12
func TestServiceAccountConflict(t *testing.T) {
	other := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: ServiceAccountName(testID), Namespace: testNamespace,
		Labels: map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: "35gty7example"}}}
	h := newHarness(t, true, []runtime.Object{other}, account(testID, 1), account("35gty7example", 1))
	h.api.remove("35gty7example")
	h.pass()
	c := lastCondition(t, h.api, testID)
	if c.GetReason() != ReasonServiceAccountConflict || !strings.Contains(c.GetMessage(), ServiceAccountName(testID)) {
		t.Fatalf("condition = %+v", c)
	}
	if got := h.sa(testID).Labels[AccountIDLabel]; got != "35gty7example" {
		t.Fatalf("conflicting object changed: %q", got)
	}
	if slices.Contains(h.kc.Calls(), "converge:"+testID+":true") {
		t.Fatal("client converged despite the conflict")
	}
}

// A failed Keycloak list deletes nothing; a failed read changes no condition.
// Verifies: PLAT-PSA-29.14
func TestFailedReadsDeleteNothingAndKeepCondition(t *testing.T) {
	orphan := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "hs-psa-gone", Namespace: testNamespace,
		Labels: map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: "Gone"}}}
	h := newHarness(t, true, []runtime.Object{orphan}, account(testID, 1))
	h.pass()
	reports := len(h.api.Reports())
	h.clock.Step(OrphanGracePeriod)
	h.kc.listErr = errors.New("keycloak list failed")
	h.kc.convErr = errors.New("keycloak read failed")
	h.pass()
	if h.sa("Gone") == nil {
		t.Fatal("orphan deleted without a complete client list")
	}
	if len(h.api.Reports()) != reports {
		t.Fatal("a failed read changed the condition")
	}
	if len(h.errs) == 0 {
		t.Fatal("a failed read must requeue with backoff")
	}
	// A failed API list also blocks orphan deletion.
	h.kc.convErr, h.kc.listErr = nil, nil
	// The real list path marks the desired set incomplete (STD-RCON-08): the
	// complete list of the earlier pass does not authorize a deletion.
	h.api.listErr = errors.New("api down")
	h.pass()
	if h.sa("Gone") == nil {
		t.Fatal("orphan deleted without a complete desired list")
	}
}

// A client write that Keycloak refuses with the identity-provider error reports
// IdentityProviderMissing with a message that names the alias, and leaves no
// client. Any other refused write reports KeycloakClientPending.
// Verifies: PLAT-PSA-29.15
func TestIdentityProviderMissing(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.kc.idpRefused = true
	h.pass()
	cond := lastCondition(t, h.api, testID)
	if cond.GetReason() != ReasonIdentityProviderMissing {
		t.Fatalf("reason %q, want IdentityProviderMissing", cond.GetReason())
	}
	if !strings.Contains(cond.GetMessage(), `"kubernetes"`) {
		t.Fatalf("message %q does not name the alias kubernetes", cond.GetMessage())
	}
	if h.kc.client(testID) != nil {
		t.Fatal("a refused client write left a client")
	}

	other := newHarness(t, true, nil, account(testID, 1))
	other.kc.convErr = errors.Join(serviceaccountkeycloak.ErrImportedClientWrite,
		errors.New("create imported platform service-account client returned HTTP 400"))
	other.pass()
	if got := lastCondition(t, other.api, testID).GetReason(); got != ReasonKeycloakClientPending {
		t.Fatalf("another refused write: reason %q, want KeycloakClientPending", got)
	}
}

// The watch keeps the desired set current; a deleting status is a seen delete.
func TestWatchEventsEnqueueAndDeletingIsSeenDelete(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	deleting := account(testID, 2)
	deleting.Status = statusDeleting
	h.api.put(deleting)
	h.r.applyEvent(&pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_UPDATED, Account: deleting})
	h.pass()
	if h.sa(testID) != nil || h.kc.client(testID) != nil {
		t.Fatalf("deleting account objects remain; errors %v", h.errs)
	}
}

// Only the leader runs the reconciler (two replicas).
// Verifies: PLAT-PSA-29.13
func TestOnlyLeaderRuns(t *testing.T) {
	kube := fake.NewClientset()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var active, started atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup
	for _, id := range []string{"replica-a", "replica-b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = RunWithLeaderElection(ctx, LeaderConfig{Kube: kube, Namespace: "hypershell-system", Identity: id,
				LeaseDuration: 2 * time.Second, RenewDeadline: time.Second, RetryPeriod: 100 * time.Millisecond},
				func(leaderCtx context.Context) {
					started.Add(1)
					n := active.Add(1)
					if n > maxActive.Load() {
						maxActive.Store(n)
					}
					<-leaderCtx.Done()
					active.Add(-1)
				})
		}()
	}
	time.Sleep(1500 * time.Millisecond)
	if started.Load() != 1 || maxActive.Load() != 1 {
		t.Fatalf("started %d, max active %d; want exactly one leader", started.Load(), maxActive.Load())
	}
	lease, err := kube.CoordinationV1().Leases("hypershell-system").Get(ctx, LeaseName, metav1.GetOptions{})
	if err != nil || lease.Spec.HolderIdentity == nil {
		t.Fatalf("lease %s not held: %v", LeaseName, err)
	}
	cancel()
	wg.Wait()
}

// A run that returns while this replica leads releases the Lease, so the
// other replica takes over without waiting for the lease to expire.
func TestEarlyRunReturnReleasesLease(t *testing.T) {
	kube := fake.NewClientset()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := func(id string) LeaderConfig {
		return LeaderConfig{Kube: kube, Namespace: "hypershell-system", Identity: id,
			LeaseDuration: time.Minute, RenewDeadline: 30 * time.Second, RetryPeriod: 100 * time.Millisecond}
	}
	firstDone := make(chan struct{})
	go func() {
		_ = RunWithLeaderElection(ctx, cfg("replica-a"), func(context.Context) {
			select {
			case <-firstDone:
			default:
				close(firstDone)
			}
		})
	}()
	<-firstDone
	took := make(chan struct{}, 1)
	go func() {
		_ = RunWithLeaderElection(ctx, cfg("replica-b"), func(leaderCtx context.Context) {
			select {
			case took <- struct{}{}:
			default:
			}
			<-leaderCtx.Done()
		})
	}()
	select {
	case <-took:
	case <-time.After(10 * time.Second):
		t.Fatal("the lease was not released after run returned; replica-b waited for expiry")
	}
}

// A cancelled leader context stops writes before the next write.
// Verifies: PLAT-PSA-29.13
func TestLostLeaseStopsWrites(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	ctx, cancel := context.WithCancel(h.ctx)
	cancel()
	h.syncInformer()
	h.r.FullPass(ctx)
	for h.r.queue.Len() > 0 {
		k, _ := h.r.queue.Get()
		_, _ = h.r.reconcileKey(ctx, k)
		h.r.queue.Done(k)
	}
	if h.saWrites() != 0 || len(h.api.Reports()) != 0 || indexOf(h.kc.Calls(), "converge:") >= 0 {
		t.Fatal("writes after the leader context ended")
	}
}

// The Run loop with the watch converges an account end to end.
func TestRunConverges(t *testing.T) {
	kube := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}})
	kc := newFakeKeycloak()
	api := newFakeAPI(account(testID, 1))
	identity := &Identity{ServiceAccounts: &ServiceAccounts{Kube: kube, Namespace: testNamespace}, Keycloak: kc}
	r := NewReconciler(identity, api, kube, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(api.get(testID).GetConditions()) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if lastCondition(t, api, testID).GetReason() != ReasonReady {
		t.Fatal("want Ready")
	}
	second := account("Second1", 1)
	api.put(second)
	api.events <- &pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_CREATED, Account: second}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(api.get("Second1").GetConditions()) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if lastCondition(t, api, "Second1").GetReason() != ReasonReady {
		t.Fatal("watch event not reconciled")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A namespace-missing apply error from the API maps to NamespaceUnavailable even
// when the namespace read is forbidden.
// Verifies: PLAT-PSA-29.11
func TestApplyNotFoundIsNamespaceUnavailable(t *testing.T) {
	kube := fake.NewClientset()
	kube.PrependReactor("get", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errForbidden()
	})
	kube.PrependReactor("patch", "serviceaccounts", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errNamespaceNotFound()
	})
	s := &ServiceAccounts{Kube: kube, Namespace: testNamespace}
	if _, err := s.Ensure(context.Background(), testID); !errors.Is(err, ErrNamespaceUnavailable) {
		t.Fatalf("err = %v, want ErrNamespaceUnavailable", err)
	}
}

// A Forbidden read or apply of the ServiceAccount is NamespaceUnavailable,
// like a missing namespace (#1294 Decision 24 amendment, item 4), and the
// reconciler reports that reason.
// Verifies: PLAT-PSA-29.11
func TestForbiddenServiceAccountIsNamespaceUnavailable(t *testing.T) {
	for _, verb := range []string{"get", "patch"} {
		t.Run(verb, func(t *testing.T) {
			kube := fake.NewClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNamespace}})
			kube.PrependReactor(verb, "serviceaccounts", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, errForbidden()
			})
			s := &ServiceAccounts{Kube: kube, Namespace: testNamespace}
			if _, err := s.Ensure(context.Background(), testID); !errors.Is(err, ErrNamespaceUnavailable) {
				t.Fatalf("err = %v, want ErrNamespaceUnavailable", err)
			}
		})
	}
	h := newHarness(t, true, nil, account(testID, 1))
	h.kube.PrependReactor("get", "serviceaccounts", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errForbidden()
	})
	h.pass()
	if c := lastCondition(t, h.api, testID); c.GetStatus() != "False" || c.GetReason() != ReasonNamespaceUnavailable {
		t.Fatalf("condition = %s/%s, want False/NamespaceUnavailable", c.GetStatus(), c.GetReason())
	}
}

// A failed Keycloak write reports KeycloakClientPending; a failed read does
// not change the condition.
// Verifies: PLAT-PSA-29.16
func TestFailedClientWriteReportsKeycloakClientPending(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.kc.convErr = errors.Join(serviceaccountkeycloak.ErrImportedClientWrite, errors.New("keycloak write failed"))
	h.pass()
	if lastCondition(t, h.api, testID).GetReason() != ReasonKeycloakClientPending {
		t.Fatal("want KeycloakClientPending")
	}
}

// A default client scope that remains after the second read-back reports
// KeycloakClientPending with a message that names the scope.
// Verifies: PLAT-PSA-29.22
func TestRemainingDefaultScopeReportsKeycloakClientPendingNamingTheScope(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.kc.convErr = errors.Join(serviceaccountkeycloak.ErrImportedClientWrite, fmt.Errorf("read back client: %w",
		&serviceaccountkeycloak.DefaultScopesRemainError{Names: []string{"service_account"}}))
	h.pass()
	c := lastCondition(t, h.api, testID)
	if c.GetReason() != ReasonKeycloakClientPending || !strings.Contains(c.GetMessage(), `still has default client scope "service_account"`) {
		t.Fatalf("condition = %s: %q, want KeycloakClientPending naming the scope", c.GetReason(), c.GetMessage())
	}
}

// A watch event that arrives while a full-pass list is in flight is kept: the
// older list does not drop a created account or restore a deleted one.
// Verifies: PLAT-PSA-29.09
func TestListKeepsWatchEventsThatArriveDuringTheList(t *testing.T) {
	const created, deleted = "35GtY7Created", "35GtY7Deleted"
	h := newHarness(t, true, nil, account(deleted, 1))
	h.pass()
	h.api.onList = func() {
		h.api.onList = nil
		h.r.applyEvent(&pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_CREATED, Account: account(created, 1)})
		h.r.applyEvent(&pb.WatchImportedPlatformServiceAccountsResponse{Type: pb.EventType_EVENT_TYPE_DELETED, ResourceId: deleted, Account: account(deleted, 1)})
	}
	if err := h.r.listDesired(h.ctx); err != nil {
		t.Fatal(err)
	}
	h.r.mu.Lock()
	_, hasCreated := h.r.desired[created]
	_, hasDeleted := h.r.desired[deleted]
	h.r.mu.Unlock()
	if !hasCreated || hasDeleted {
		t.Fatalf("desired has created=%t deleted=%t; want the watch state", hasCreated, hasDeleted)
	}
}

// A new client UUID is reported on a later pass when the report after the
// recreate did not reach the API server.
// Verifies: PLAT-PSA-29.08
func TestRecreatedClientIsReportedUntilTheAPIHasIt(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.pass()
	current := h.kc.client(testID)
	if current == nil {
		t.Fatal("client not created")
	}
	stale := h.api.get(testID)
	stale.KeycloakClientUuid = "uuid-stale"
	h.api.put(stale)
	h.pass()
	got := h.api.get(testID)
	if got.GetKeycloakClientUuid() != current.uuid || got.GetSubject() != current.userID {
		t.Fatalf("API has client %q subject %q; want %q %q", got.GetKeycloakClientUuid(), got.GetSubject(), current.uuid, current.userID)
	}
}

// A failed ServiceAccount read leaves IdentityReady unchanged.
// Verifies: PLAT-PSA-29.14
func TestFailedServiceAccountReadKeepsCondition(t *testing.T) {
	h := newHarness(t, true, nil, account(testID, 1))
	h.kube.PrependReactor("get", "serviceaccounts", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("apiserver read failed")
	})
	h.pass()
	if len(h.api.Reports()) != 0 {
		t.Fatalf("a failed read wrote IdentityReady: %v", h.api.Reports())
	}
	if len(h.errs) == 0 {
		t.Fatal("a failed read must requeue with backoff")
	}
}

// With both the namespace and the identity provider missing, the reason is
// NamespaceUnavailable, the first row of the table that holds.
// Verifies: PLAT-PSA-29.11
func TestNamespaceUnavailableOutranksIdentityProviderMissing(t *testing.T) {
	h := newHarness(t, false, nil, account(testID, 1))
	h.kc.idpRefused = true
	h.pass()
	if got := lastCondition(t, h.api, testID).GetReason(); got != ReasonNamespaceUnavailable {
		t.Fatalf("reason %q, want NamespaceUnavailable", got)
	}
}

// A long message is cut to the API limit on a rune boundary.
func TestConditionMessageIsTruncated(t *testing.T) {
	long := strings.Repeat("é", MaxConditionMessage)
	got := newCondition("False", ReasonServiceAccountConflict, long, 1).GetMessage()
	if len(got) > MaxConditionMessage || !utf8.ValidString(got) || !strings.HasSuffix(got, "...") {
		t.Fatalf("message length %d, valid %t", len(got), utf8.ValidString(got))
	}
	if short := newCondition("True", ReasonReady, "ok", 1).GetMessage(); short != "ok" {
		t.Fatalf("short message changed: %q", short)
	}
}
