package psaidentity

// PLAT-PSA-29 reconciler tests on a real Kubernetes API server (envtest). The
// reconciler runs through its public Run loop; the tests observe the
// ServiceAccounts in the API server, the fake Keycloak, and the conditions
// reported to the fake API server identity service.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	utilrand "k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/util/retry"
	clocktesting "k8s.io/utils/clock/testing"
)

// envOrderKeycloak records, for each client delete, whether the account
// ServiceAccount still existed in the API server, so that a test can prove
// the delete order client first, then ServiceAccount.
type envOrderKeycloak struct {
	*fakeKeycloak
	kube      kubernetes.Interface
	namespace string

	mu         sync.Mutex
	saAtDelete map[string][]bool
}

func (k *envOrderKeycloak) DeleteImportedClient(ctx context.Context, accountID string) error {
	_, err := k.kube.CoreV1().ServiceAccounts(k.namespace).Get(ctx, ServiceAccountName(accountID), metav1.GetOptions{})
	k.mu.Lock()
	k.saAtDelete[accountID] = append(k.saAtDelete[accountID], err == nil)
	k.mu.Unlock()
	return k.fakeKeycloak.DeleteImportedClient(ctx, accountID)
}

func (k *envOrderKeycloak) deletes(accountID string) []bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.saAtDelete[accountID])
}

type envHarness struct {
	t        *testing.T
	ctx      context.Context
	kube     *kubernetes.Clientset
	ns       string
	kc       *fakeKeycloak
	order    *envOrderKeycloak
	api      *fakeAPI
	clock    *clocktesting.FakeClock
	identity *Identity
}

// newEnvHarness prepares a reconciler environment on the shared envtest API
// server. With createNamespace false, the namespace of the account
// ServiceAccounts does not exist.
func newEnvHarness(t *testing.T, createNamespace bool, accounts ...*pb.ImportedPlatformServiceAccount) *envHarness {
	t.Helper()
	kube := envClientset(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var ns string
	if createNamespace {
		ns = envCreateNamespace(t, kube, "psa-")
	} else {
		ns = "psa-missing-" + utilrand.String(8)
	}
	kc := newFakeKeycloak()
	kc.kube, kc.namespace = kube, ns
	order := &envOrderKeycloak{fakeKeycloak: kc, kube: kube, namespace: ns, saAtDelete: map[string][]bool{}}
	return &envHarness{
		t: t, ctx: ctx, kube: kube, ns: ns, kc: kc, order: order, api: newFakeAPI(accounts...),
		clock: clocktesting.NewFakeClock(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)),
		identity: &Identity{ServiceAccounts: &ServiceAccounts{Kube: kube, Namespace: ns}, Keycloak: order,
			ExpectedIssuer: "https://sso.example/realms/hypershell"},
	}
}

// run starts the reconciler's Run loop. The test cleanup cancels it and waits
// until Run returns.
func (h *envHarness) run(opts ...Option) {
	h.t.Helper()
	opts = append([]Option{WithClock(h.clock), WithLogger(envDiscardLogger()), WithWatchRetry(50 * time.Millisecond)}, opts...)
	r := NewReconciler(h.identity, h.api, h.kube, envResync, opts...)
	ctx, cancel := context.WithCancel(h.ctx)
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	h.t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				h.t.Errorf("Run returned %v", err)
			}
		case <-time.After(envWait):
			h.t.Errorf("Run did not return within %s after cancel", envWait)
		}
	})
}

func (h *envHarness) sa(name string) (*corev1.ServiceAccount, error) {
	return h.kube.CoreV1().ServiceAccounts(h.ns).Get(h.ctx, name, metav1.GetOptions{})
}

func (h *envHarness) mustSA(name string) *corev1.ServiceAccount {
	h.t.Helper()
	sa, err := h.sa(name)
	if err != nil {
		h.t.Fatalf("get ServiceAccount %s/%s: %v", h.ns, name, err)
	}
	return sa
}

func (h *envHarness) createSA(name string, labels map[string]string) *corev1.ServiceAccount {
	h.t.Helper()
	sa, err := h.kube.CoreV1().ServiceAccounts(h.ns).Create(h.ctx,
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}, metav1.CreateOptions{})
	if err != nil {
		h.t.Fatalf("create ServiceAccount %s/%s: %v", h.ns, name, err)
	}
	return sa
}

func (h *envHarness) saMissingAt() []string {
	h.kc.mu.Lock()
	defer h.kc.mu.Unlock()
	return slices.Clone(h.kc.saMissingAt)
}

func (h *envHarness) clientCount() int {
	h.kc.mu.Lock()
	defer h.kc.mu.Unlock()
	return len(h.kc.clients)
}

func (h *envHarness) setDeleteErr(err error) {
	h.kc.mu.Lock()
	defer h.kc.mu.Unlock()
	h.kc.deleteErr = err
}

func (h *envHarness) sendEvent(eventType pb.EventType, a *pb.ImportedPlatformServiceAccount) {
	h.t.Helper()
	select {
	case h.api.events <- &pb.WatchImportedPlatformServiceAccountsResponse{Type: eventType, ResourceId: a.GetId(), Account: a}:
	case <-time.After(envWait):
		h.t.Fatal("watch event not consumed")
	}
}

// applyEntry returns the managedFields entry of the control plane's
// server-side apply, or nil.
func applyEntry(sa *corev1.ServiceAccount) *metav1.ManagedFieldsEntry {
	for i := range sa.ManagedFields {
		e := &sa.ManagedFields[i]
		if e.Manager == FieldManager && e.Operation == metav1.ManagedFieldsOperationApply {
			return e
		}
	}
	return nil
}

func managedByManager(sa *corev1.ServiceAccount, manager string) bool {
	for _, e := range sa.ManagedFields {
		if e.Manager == manager {
			return true
		}
	}
	return false
}

// requireApplyOwnsDesiredFields checks that the control plane's apply entry
// owns both labels and automountServiceAccountToken.
func requireApplyOwnsDesiredFields(t *testing.T, sa *corev1.ServiceAccount) {
	t.Helper()
	e := applyEntry(sa)
	if e == nil || e.FieldsV1 == nil {
		t.Fatalf("no managedFields entry with manager %s and operation Apply: %+v", FieldManager, sa.ManagedFields)
	}
	owned := e.FieldsV1.GetRawString()
	for _, field := range []string{`"f:automountServiceAccountToken"`, `"f:` + ManagedByLabel + `"`, `"f:` + AccountIDLabel + `"`} {
		if !strings.Contains(owned, field) {
			t.Fatalf("apply entry of %s does not own %s: %s", FieldManager, field, owned)
		}
	}
}

// Create applies the ServiceAccount with server-side apply, and the client is
// created only after the ServiceAccount exists in the API server.
// Verifies: PLAT-PSA-29.01
func TestEnvtestCreateAppliesServiceAccountBeforeClient(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	h.run()
	c := envWaitReason(t, h.api, testID, ReasonReady)
	if c.GetStatus() != "True" || c.GetObservedGeneration() != 1 {
		t.Fatalf("condition = %+v", c)
	}
	sa := h.mustSA("hs-psa-35gty7example")
	if sa.Labels[ManagedByLabel] != ManagedByValue || sa.Labels[AccountIDLabel] != testID {
		t.Fatalf("labels = %v", sa.Labels)
	}
	if sa.AutomountServiceAccountToken == nil || *sa.AutomountServiceAccountToken {
		t.Fatalf("automountServiceAccountToken = %v, want false", sa.AutomountServiceAccountToken)
	}
	if len(sa.Secrets) != 0 || len(sa.ImagePullSecrets) != 0 {
		t.Fatalf("secrets %v imagePullSecrets %v, want none", sa.Secrets, sa.ImagePullSecrets)
	}
	requireApplyOwnsDesiredFields(t, sa)
	// The fake Keycloak reads the ServiceAccount from the API server at each
	// converge call and records a call that found none.
	if indexOf(h.kc.Calls(), "converge:"+testID) < 0 {
		t.Fatal("client not converged")
	}
	if missing := h.saMissingAt(); len(missing) != 0 {
		t.Fatalf("client converged before the ServiceAccount existed: %v", missing)
	}
	client := h.kc.client(testID)
	if client == nil || !client.enabled {
		t.Fatalf("client = %+v, want an enabled client", client)
	}
	if got := h.api.get(testID).GetKeycloakClientUuid(); got != client.uuid {
		t.Fatalf("reported client UUID %q, want %q", got, client.uuid)
	}
}

// An out-of-band delete or change of the ServiceAccount is repaired with
// server-side apply, and a matching ServiceAccount then gets no write.
// Verifies: PLAT-PSA-29.07, PLAT-PSA-29.16
func TestEnvtestRepairsOutOfBandServiceAccountChanges(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	h.run()
	envWaitReason(t, h.api, testID, ReasonReady)
	name := ServiceAccountName(testID)
	first := h.mustSA(name)
	client := h.kc.client(testID)

	// Deleted out of band (kubectl delete): recreated with the same name and
	// labels; the client is unchanged.
	if err := h.kube.CoreV1().ServiceAccounts(h.ns).Delete(h.ctx, name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	envEventually(t, "ServiceAccount recreated", func() bool {
		sa, err := h.sa(name)
		return err == nil && sa.UID != first.UID && Matches(sa, testID)
	})
	if got := h.kc.client(testID); got == nil || got.uuid != client.uuid {
		t.Fatalf("client changed by a ServiceAccount repair: %+v, was %+v", got, client)
	}
	requireApplyOwnsDesiredFields(t, h.mustSA(name))

	// Changed out of band by another field manager: an Update takes the
	// ownership of the changed fields; the forced apply takes it back.
	const otherManager = "kubectl-edit"
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		sa, err := h.sa(name)
		if err != nil {
			return err
		}
		automount := true
		sa.AutomountServiceAccountToken = &automount
		_, err = h.kube.CoreV1().ServiceAccounts(h.ns).Update(h.ctx, sa, metav1.UpdateOptions{FieldManager: otherManager})
		return err
	})
	if err != nil {
		t.Fatalf("out-of-band update of automountServiceAccountToken: %v", err)
	}
	envEventually(t, "automountServiceAccountToken restored", func() bool {
		sa, err := h.sa(name)
		return err == nil && Matches(sa, testID)
	})

	// The managed-by label changed out of band: the ServiceAccount leaves the
	// informer selector and is still restored.
	err = retry.RetryOnConflict(retry.DefaultRetry, func() error {
		sa, err := h.sa(name)
		if err != nil {
			return err
		}
		sa.Labels[ManagedByLabel] = "someone-else"
		_, err = h.kube.CoreV1().ServiceAccounts(h.ns).Update(h.ctx, sa, metav1.UpdateOptions{FieldManager: otherManager})
		return err
	})
	if err != nil {
		t.Fatalf("out-of-band update of the managed-by label: %v", err)
	}
	envEventually(t, "managed-by label restored", func() bool {
		sa, err := h.sa(name)
		return err == nil && Matches(sa, testID)
	})
	repaired := h.mustSA(name)
	requireApplyOwnsDesiredFields(t, repaired)
	if got := envCondition(h.api, testID); got.GetReason() != ReasonReady {
		t.Fatalf("condition after repair = %+v", got)
	}

	// A matching account gets no Kubernetes write and no condition write.
	reports := len(h.api.Reports())
	envWaitPasses(t, h.kc, 3)
	if after := h.mustSA(name); after.ResourceVersion != repaired.ResourceVersion {
		t.Fatalf("ServiceAccount written without drift: resourceVersion %s -> %s, managedFields %+v",
			repaired.ResourceVersion, after.ResourceVersion, after.ManagedFields)
	}
	if got := len(h.api.Reports()); got != reports {
		t.Fatalf("IdentityReady written without a change: reports %d -> %d", reports, got)
	}
}

// Disable disables the client and keeps the ServiceAccount; enable restores
// the same client and the same ServiceAccount.
// Verifies: PLAT-PSA-29.05
func TestEnvtestDisableKeepsServiceAccount(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	h.run()
	envWaitReason(t, h.api, testID, ReasonReady)
	name := ServiceAccountName(testID)
	sa := h.mustSA(name)
	uuid := h.kc.client(testID).uuid

	disabled := h.api.get(testID)
	disabled.DisabledAt, disabled.Generation = timestamppb.Now(), 2
	h.api.put(disabled)
	h.sendEvent(pb.EventType_EVENT_TYPE_UPDATED, disabled)
	if c := envWaitReason(t, h.api, testID, ReasonDisabled); c.GetStatus() != "False" || c.GetObservedGeneration() != 2 {
		t.Fatalf("condition = %+v", c)
	}
	if c := h.kc.client(testID); c == nil || c.enabled || c.uuid != uuid {
		t.Fatalf("client after disable = %+v, want the same client disabled", c)
	}
	if got := h.mustSA(name); got.UID != sa.UID || got.ResourceVersion != sa.ResourceVersion {
		t.Fatal("disable changed or replaced the ServiceAccount")
	}

	enabled := h.api.get(testID)
	enabled.DisabledAt, enabled.Generation = nil, 3
	h.api.put(enabled)
	h.sendEvent(pb.EventType_EVENT_TYPE_UPDATED, enabled)
	envWaitReason(t, h.api, testID, ReasonReady)
	if c := h.kc.client(testID); c == nil || !c.enabled || c.uuid != uuid {
		t.Fatalf("client after enable = %+v, want the same client %s enabled", c, uuid)
	}
	if got := h.mustSA(name); got.UID != sa.UID {
		t.Fatal("enable replaced the ServiceAccount")
	}
}

// Delete removes the client first and the ServiceAccount only after the
// client is absent; a failed client delete keeps the ServiceAccount.
// Verifies: PLAT-PSA-29.06
func TestEnvtestDeleteRemovesClientThenServiceAccount(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	h.run()
	envWaitReason(t, h.api, testID, ReasonReady)
	name := ServiceAccountName(testID)
	sa := h.mustSA(name)

	h.setDeleteErr(errors.New("keycloak down"))
	h.api.remove(testID)
	h.sendEvent(pb.EventType_EVENT_TYPE_DELETED, account(testID, 1))
	envEventually(t, "a failed client delete retried", func() bool {
		return envCountCalls(h.kc.Calls(), "delete:"+testID) >= 2
	})
	envWaitPasses(t, h.kc, 2)
	if got, err := h.sa(name); err != nil || got.UID != sa.UID {
		t.Fatalf("ServiceAccount deleted although the client delete failed: %v", err)
	}
	if h.kc.client(testID) == nil {
		t.Fatal("fake client removed although its delete failed")
	}

	h.setDeleteErr(nil)
	envEventually(t, "ServiceAccount deleted after the client", func() bool {
		_, err := h.sa(name)
		return apierrors.IsNotFound(err)
	})
	if h.kc.client(testID) != nil {
		t.Fatal("client remains after the delete")
	}
	deletes := h.order.deletes(testID)
	if len(deletes) == 0 || slices.Contains(deletes, false) {
		t.Fatalf("ServiceAccount present at each client delete = %v; the client must be deleted first", deletes)
	}
	// A second delete of absent objects succeeds and changes nothing.
	if err := h.identity.Remove(h.ctx, testID); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

// Injected orphans are collected only after the grace period, client first;
// a ServiceAccount without the managed-by label and a client without the
// origin marker are never touched.
// Verifies: PLAT-PSA-29.09
func TestEnvtestOrphansCollectedAfterGracePeriod(t *testing.T) {
	const ghost = "Ghost1"
	h := newEnvHarness(t, true, account(testID, 1))
	orphan := h.createSA(ServiceAccountName(ghost), map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: ghost})
	stray := h.createSA("stray", map[string]string{ManagedByLabel: ManagedByValue})
	foreign := h.createSA("foreign", nil)
	unmanaged := h.createSA(ServiceAccountName("Ghost2"), map[string]string{AccountIDLabel: "Ghost2"})
	h.kc.clients[ghost] = &fakeClient{uuid: "u-ghost", imported: true, enabled: true}
	h.kc.clients["Rest"] = &fakeClient{uuid: "u-rest", imported: false, enabled: true}
	h.run()
	envWaitReason(t, h.api, testID, ReasonReady)
	// The orphans are seen in the first complete pass; two more passes make
	// sure that the worker has recorded them.
	envWaitPasses(t, h.kc, 2)

	h.clock.Step(OrphanGracePeriod - time.Second)
	envWaitPasses(t, h.kc, 3)
	if _, err := h.sa(orphan.Name); err != nil {
		t.Fatalf("orphan ServiceAccount collected before the grace period: %v", err)
	}
	if _, err := h.sa(stray.Name); err != nil {
		t.Fatalf("unlabeled orphan ServiceAccount collected before the grace period: %v", err)
	}
	if h.kc.client(ghost) == nil {
		t.Fatal("orphan client collected before the grace period")
	}

	h.clock.Step(time.Second)
	envEventually(t, "orphans collected after the grace period", func() bool {
		_, errOrphan := h.sa(orphan.Name)
		_, errStray := h.sa(stray.Name)
		return apierrors.IsNotFound(errOrphan) && apierrors.IsNotFound(errStray) && h.kc.client(ghost) == nil
	})
	if deletes := h.order.deletes(ghost); len(deletes) == 0 || slices.Contains(deletes, false) {
		t.Fatalf("ServiceAccount present at each orphan client delete = %v; the client must be deleted first", deletes)
	}
	for _, kept := range []*corev1.ServiceAccount{foreign, unmanaged} {
		got, err := h.sa(kept.Name)
		if err != nil {
			t.Fatalf("ServiceAccount %s without the managed-by label was deleted: %v", kept.Name, err)
		}
		if got.ResourceVersion != kept.ResourceVersion {
			t.Fatalf("ServiceAccount %s without the managed-by label was changed", kept.Name)
		}
	}
	if h.kc.client("Rest") == nil || slices.Contains(h.kc.Calls(), "delete:Rest") {
		t.Fatal("a client without the origin marker was touched")
	}
	if _, err := h.sa(ServiceAccountName(testID)); err != nil {
		t.Fatalf("desired ServiceAccount removed: %v", err)
	}
}

// The UID precondition of an orphan delete leaves a recreated ServiceAccount
// of the same name in place; an object without the managed-by label is never
// deleted.
// Verifies: PLAT-PSA-29.09
func TestEnvtestDeleteObjectUIDPrecondition(t *testing.T) {
	h := newEnvHarness(t, true)
	labels := map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: "Ghost1"}
	stale := h.createSA(ServiceAccountName("Ghost1"), labels)
	if err := h.kube.CoreV1().ServiceAccounts(h.ns).Delete(h.ctx, stale.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	recreated := h.createSA(stale.Name, labels)
	if recreated.UID == stale.UID {
		t.Fatal("recreated ServiceAccount has the old UID")
	}
	err := h.identity.ServiceAccounts.DeleteObject(h.ctx, stale)
	if err != nil && !apierrors.IsConflict(err) {
		t.Fatalf("stale delete returned %v, want nil or a precondition conflict", err)
	}
	got, getErr := h.sa(stale.Name)
	if getErr != nil || got.UID != recreated.UID {
		t.Fatalf("a delete with a stale UID removed the recreated ServiceAccount: %v", getErr)
	}

	foreign := h.createSA("foreign", map[string]string{AccountIDLabel: "Ghost1"})
	if err := h.identity.ServiceAccounts.DeleteObject(h.ctx, foreign); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sa(foreign.Name); err != nil {
		t.Fatalf("ServiceAccount without the managed-by label deleted: %v", err)
	}

	// The current object is deleted.
	if err := h.identity.ServiceAccounts.DeleteObject(h.ctx, got); err != nil {
		t.Fatal(err)
	}
	if _, err := h.sa(got.Name); !apierrors.IsNotFound(err) {
		t.Fatalf("current ServiceAccount not deleted: %v", err)
	}
}

// After a crash between the ServiceAccount apply and the client create, the
// first full pass creates the client and no second ServiceAccount.
// Verifies: PLAT-PSA-29.10
func TestEnvtestCrashBetweenStepsConverges(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	if changed, err := h.identity.ServiceAccounts.Ensure(h.ctx, testID); err != nil || !changed {
		t.Fatalf("apply the ServiceAccount before the crash: changed %t, err %v", changed, err)
	}
	before := h.mustSA(ServiceAccountName(testID))
	h.run()
	envWaitReason(t, h.api, testID, ReasonReady)
	envWaitPasses(t, h.kc, 2)
	list, err := h.kube.CoreV1().ServiceAccounts(h.ns).List(h.ctx, metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].UID != before.UID {
		t.Fatalf("want the one ServiceAccount %s, got %d objects", before.UID, len(list.Items))
	}
	if list.Items[0].ResourceVersion != before.ResourceVersion {
		t.Fatal("the matching ServiceAccount was written again")
	}
	if n := h.clientCount(); n != 1 {
		t.Fatalf("want one client, got %d", n)
	}
}

// A missing namespace is reported, not created, and no client is converged.
// Verifies: PLAT-PSA-29.11
func TestEnvtestMissingNamespace(t *testing.T) {
	h := newEnvHarness(t, false, account(testID, 1))
	h.run()
	c := envWaitReason(t, h.api, testID, ReasonNamespaceUnavailable)
	if c.GetStatus() != "False" || !strings.Contains(c.GetMessage(), h.ns) {
		t.Fatalf("condition = %+v", c)
	}
	envWaitPasses(t, h.kc, 2)
	if _, err := h.kube.CoreV1().Namespaces().Get(h.ctx, h.ns, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("namespace %s: %v, want NotFound", h.ns, err)
	}
	if indexOf(h.kc.Calls(), "converge:") >= 0 {
		t.Fatal("client converged although the namespace is missing")
	}
}

// A ServiceAccount of the account's name that names another account ID is
// not adopted or changed, and the client is not converged.
// Verifies: PLAT-PSA-29.12
func TestEnvtestServiceAccountConflict(t *testing.T) {
	h := newEnvHarness(t, true, account(testID, 1))
	other := h.createSA(ServiceAccountName(testID), map[string]string{ManagedByLabel: ManagedByValue, AccountIDLabel: "35GtY7Other"})
	h.run()
	c := envWaitReason(t, h.api, testID, ReasonServiceAccountConflict)
	if !strings.Contains(c.GetMessage(), other.Name) {
		t.Fatalf("condition message %q does not name %s", c.GetMessage(), other.Name)
	}
	envWaitPasses(t, h.kc, 2)
	got := h.mustSA(other.Name)
	if got.UID != other.UID || got.ResourceVersion != other.ResourceVersion || got.Labels[AccountIDLabel] != "35GtY7Other" {
		t.Fatalf("conflicting ServiceAccount changed: labels %v", got.Labels)
	}
	if managedByManager(got, FieldManager) {
		t.Fatalf("the control plane took ownership of fields of the conflicting ServiceAccount: %+v", got.ManagedFields)
	}
	if indexOf(h.kc.Calls(), "converge:"+testID) >= 0 {
		t.Fatal("client converged despite the conflict")
	}
}
