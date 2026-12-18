package psaidentity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"

	pb "github.com/openshift-online/hypershell/components/api-server/pkg/api/grpc/hypershell/v1"
	"github.com/openshift-online/hypershell/components/control-plane/internal/watchframe"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	corelisters "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/util/workqueue"
	"k8s.io/utils/clock"
)

// OrphanGracePeriod is how long an orphan must be seen before it is deleted,
// unless the reconciler saw the account's delete event or deleting status.
const OrphanGracePeriod = 5 * time.Minute

const (
	statusDeleting = "deleting"
	listPageSize   = 100
)

// IdentityAPI is the subset of PlatformServiceAccountIdentityServiceClient that
// the reconciler uses.
type IdentityAPI interface {
	ListImportedPlatformServiceAccounts(ctx context.Context, in *pb.ListImportedPlatformServiceAccountsRequest, opts ...grpc.CallOption) (*pb.ListImportedPlatformServiceAccountsResponse, error)
	WatchImportedPlatformServiceAccounts(ctx context.Context, in *pb.WatchImportedPlatformServiceAccountsRequest, opts ...grpc.CallOption) (grpc.ServerStreamingClient[pb.WatchImportedPlatformServiceAccountsResponse], error)
	ReportPlatformServiceAccountIdentity(ctx context.Context, in *pb.ReportPlatformServiceAccountIdentityRequest, opts ...grpc.CallOption) (*pb.ReportPlatformServiceAccountIdentityResponse, error)
}

// key is one work-queue item: an account ID, or the name of an observed
// ServiceAccount that has no account ID label.
type key struct {
	AccountID string
	SAName    string
}

// Reconciler converges the identity of every imported account. Run it only
// while this replica holds the Lease (RunWithLeaderElection).
type Reconciler struct {
	identity *Identity
	api      IdentityAPI
	kube     kubernetes.Interface
	resync   time.Duration
	clock    clock.Clock
	logger   *slog.Logger
	// watchRetry is the initial backoff of a broken watch stream.
	watchRetry time.Duration

	// runMu serializes Run, so that a new run never resets the queue of a run
	// that has not returned.
	runMu sync.Mutex

	mu              sync.Mutex
	desired         map[string]*pb.ImportedPlatformServiceAccount
	desiredComplete bool
	seenDeleted     map[string]bool
	orphanSince     map[key]time.Time
	clientsComplete bool
	observedClients map[string]bool
	// eventSeq counts applied watch events; changedAt is the eventSeq of the
	// last event of each account. A list keeps the watch state of an account
	// that changed after the list started.
	eventSeq  uint64
	changedAt map[string]uint64

	queue    workqueue.TypedRateLimitingInterface[key]
	lister   corelisters.ServiceAccountLister
	hasSyncd func() bool

	// guard is the namespace self-check (#1294 Decision 24); nil disables it.
	guard *namespaceGuard
}

// Option configures a Reconciler.
type Option func(*Reconciler)

// WithClock injects the clock of the orphan grace period.
func WithClock(c clock.Clock) Option { return func(r *Reconciler) { r.clock = c } }

// WithLogger sets the logger.
func WithLogger(l *slog.Logger) Option { return func(r *Reconciler) { r.logger = l } }

// WithWatchRetry sets the initial backoff of a broken watch stream.
func WithWatchRetry(d time.Duration) Option { return func(r *Reconciler) { r.watchRetry = d } }

// WithNamespaceCheck enables the namespace self-check. It runs at the start
// of every full pass, so at start and at least once per resync interval (at
// most one hour). On drift every desired account reports IdentityReady=False
// with RBACDrift or NamespaceHardeningDrift; before the first complete check no
// account is reported.
func WithNamespaceCheck(checker *NamespaceChecker) Option {
	return func(r *Reconciler) {
		if checker != nil {
			r.guard = &namespaceGuard{checker: checker}
		}
	}
}

// NewReconciler returns a reconciler of the account identities in the
// namespace of identity.
func NewReconciler(identity *Identity, api IdentityAPI, kube kubernetes.Interface, resync time.Duration, opts ...Option) *Reconciler {
	r := &Reconciler{
		identity: identity, api: api, kube: kube, resync: resync,
		clock: clock.RealClock{}, logger: slog.Default(), watchRetry: time.Second,
		desired: map[string]*pb.ImportedPlatformServiceAccount{}, seenDeleted: map[string]bool{},
		orphanSince: map[key]time.Time{}, observedClients: map[string]bool{},
		changedAt: map[string]uint64{},
	}
	for _, opt := range opts {
		opt(r)
	}
	if r.guard != nil {
		r.guard.logger = r.logger
	}
	return r
}

// Run starts the informer, the API watch, and the worker, and returns when ctx
// ends. ctx must be the leader context: it ends before any further write when
// the lease is lost.
func (r *Reconciler) Run(ctx context.Context) error {
	r.runMu.Lock()
	defer r.runMu.Unlock()
	r.reset()
	stop, err := r.startInformer(ctx)
	if err != nil {
		return err
	}
	defer stop()
	defer r.queue.ShutDown()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); r.watchLoop(ctx) }()
	go func() { defer wg.Done(); r.worker(ctx) }()

	cache.WaitForCacheSync(ctx.Done(), r.hasSyncd)
	ticker := time.NewTicker(r.resync)
	defer ticker.Stop()
	for {
		r.FullPass(ctx)
		select {
		case <-ctx.Done():
			r.queue.ShutDown()
			wg.Wait()
			return nil
		case <-ticker.C:
		}
	}
}

// startInformer starts the ServiceAccount informer of the namespace with the
// managed-by label selector. Its events only enqueue keys.
func (r *Reconciler) startInformer(ctx context.Context) (func(), error) {
	factory := informers.NewSharedInformerFactoryWithOptions(r.kube, 0,
		informers.WithNamespace(r.identity.Namespace()),
		informers.WithTweakListOptions(func(o *metav1.ListOptions) { o.LabelSelector = ManagedBySelector }))
	informer := factory.Core().V1().ServiceAccounts()
	r.lister = informer.Lister()
	r.hasSyncd = informer.Informer().HasSynced
	if _, err := informer.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(obj any) { r.enqueueObject(obj) },
		UpdateFunc: func(_, obj any) { r.enqueueObject(obj) },
		DeleteFunc: func(obj any) { r.enqueueObject(obj) },
	}); err != nil {
		return nil, fmt.Errorf("register ServiceAccount informer handler: %w", err)
	}
	factory.Start(ctx.Done())
	return factory.Shutdown, nil
}

func (r *Reconciler) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.desired = map[string]*pb.ImportedPlatformServiceAccount{}
	r.desiredComplete = false
	r.seenDeleted = map[string]bool{}
	r.orphanSince = map[key]time.Time{}
	r.clientsComplete = false
	r.observedClients = map[string]bool{}
	r.eventSeq = 0
	r.changedAt = map[string]uint64{}
	r.queue = workqueue.NewTypedRateLimitingQueueWithConfig(
		workqueue.DefaultTypedControllerRateLimiter[key](),
		workqueue.TypedRateLimitingQueueConfig[key]{Name: "platform-service-account-identity"})
}

func (r *Reconciler) enqueueObject(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	sa, ok := obj.(*corev1.ServiceAccount)
	if !ok {
		return
	}
	r.queue.Add(saKey(sa))
}

func saKey(sa *corev1.ServiceAccount) key {
	if id := sa.Labels[AccountIDLabel]; id != "" {
		return key{AccountID: id}
	}
	return key{SAName: sa.Name}
}

// FullPass refreshes the desired list and the observed clients, converges the
// telemetry scope, and enqueues every desired and every observed account.
func (r *Reconciler) FullPass(ctx context.Context) {
	if r.guard != nil && ctx.Err() == nil {
		r.guard.refresh(ctx)
	}
	if err := r.listDesired(ctx); err != nil {
		r.logger.WarnContext(ctx, "Platform service-account identity: list failed; no orphan is deleted until a complete list", "error", err)
	}
	clients, clientErr := r.identity.Keycloak.ListImportedClients(ctx)
	r.mu.Lock()
	if clientErr != nil {
		r.clientsComplete = false
	} else {
		r.clientsComplete = true
		r.observedClients = map[string]bool{}
		for _, c := range clients {
			r.observedClients[c.AccountID] = true
		}
	}
	keys := make([]key, 0, len(r.desired)+len(r.observedClients))
	for id := range r.desired {
		keys = append(keys, key{AccountID: id})
	}
	for id := range r.observedClients {
		keys = append(keys, key{AccountID: id})
	}
	for id := range r.seenDeleted {
		keys = append(keys, key{AccountID: id})
	}
	r.mu.Unlock()
	if clientErr != nil {
		r.logger.WarnContext(ctx, "Platform service-account identity: list of imported Keycloak clients failed; no orphan is deleted", "error", clientErr)
	}
	if ctx.Err() == nil {
		if err := r.identity.Keycloak.EnsureTelemetryScope(ctx); err != nil {
			r.logger.WarnContext(ctx, "Platform service-account identity: telemetry scope convergence failed", "error", err)
		}
	}
	if r.lister != nil {
		sas, err := r.lister.List(labels.Everything())
		if err != nil {
			r.logger.WarnContext(ctx, "Platform service-account identity: informer list failed", "error", err)
		}
		for _, sa := range sas {
			keys = append(keys, saKey(sa))
		}
	}
	for _, k := range keys {
		r.queue.Add(k)
	}
}

// listDesired reads every page of imported accounts and replaces the desired
// set. On failure the set stays and is marked incomplete.
func (r *Reconciler) listDesired(ctx context.Context) error {
	r.mu.Lock()
	since := r.eventSeq
	r.mu.Unlock()
	all := map[string]*pb.ImportedPlatformServiceAccount{}
	deleting := map[string]bool{}
	for page := int32(1); ; page++ {
		resp, err := r.api.ListImportedPlatformServiceAccounts(ctx, &pb.ListImportedPlatformServiceAccountsRequest{Page: page, Size: listPageSize})
		if err != nil {
			// A failed read is not proof of absence (STD-RCON-08): the watch may
			// have missed an event, so no orphan is deleted until a complete list.
			r.mu.Lock()
			r.desiredComplete = false
			r.mu.Unlock()
			return fmt.Errorf("list imported platform service accounts page %d: %w", page, err)
		}
		for _, account := range resp.GetItems() {
			if account.GetStatus() == statusDeleting {
				deleting[account.GetId()] = true
				continue
			}
			all[account.GetId()] = account
		}
		total := resp.GetMetadata().GetTotal()
		if len(resp.GetItems()) == 0 || len(resp.GetItems()) < listPageSize || (total > 0 && int64(page)*listPageSize >= int64(total)) {
			break
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// A watch event that arrived during the list is newer than the list.
	for id, seq := range r.changedAt {
		if seq <= since {
			continue
		}
		delete(deleting, id)
		if account, ok := r.desired[id]; ok {
			all[id] = account
		} else {
			delete(all, id)
		}
	}
	for id := range r.desired {
		if _, ok := all[id]; !ok {
			r.queueLocked(key{AccountID: id})
		}
	}
	r.desired = all
	for id := range deleting {
		r.seenDeleted[id] = true
	}
	r.desiredComplete = true
	return nil
}

func (r *Reconciler) queueLocked(k key) {
	if r.queue != nil {
		r.queue.Add(k)
	}
}

// watchLoop keeps the desired set current. A broken stream marks the desired
// set incomplete until a fresh list succeeds, and is re-established with
// backoff.
func (r *Reconciler) watchLoop(ctx context.Context) {
	backoff := r.watchRetry
	for ctx.Err() == nil {
		err := r.watchOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		r.desiredComplete = false
		r.mu.Unlock()
		r.logger.WarnContext(ctx, "Platform service-account identity watch ended; re-establishing", "error", err, "backoff", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (r *Reconciler) watchOnce(ctx context.Context) error {
	stream, err := r.api.WatchImportedPlatformServiceAccounts(watchframe.OptIn(ctx), &pb.WatchImportedPlatformServiceAccountsRequest{})
	if err != nil {
		return fmt.Errorf("open watch: %w", err)
	}
	// List after the stream is open so no change falls between them.
	if err := r.listDesired(ctx); err != nil {
		return err
	}
	for {
		event, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return errors.New("watch stream closed")
		}
		if err != nil {
			return fmt.Errorf("receive watch event: %w", err)
		}
		// A heartbeat or an unknown frame changes no desired state, deleted
		// set, or event sequence, and queues nothing (CTRL-WHB-07, CTRL-WHB-08).
		if !watchframe.Admit(ctx, r.logger, "ImportedPlatformServiceAccount", event.GetType(), event.GetResourceId()) {
			continue
		}
		r.applyEvent(event)
	}
}

func (r *Reconciler) applyEvent(event *pb.WatchImportedPlatformServiceAccountsResponse) {
	account := event.GetAccount()
	id := event.GetResourceId()
	if id == "" {
		id = account.GetId()
	}
	if id == "" {
		return
	}
	r.mu.Lock()
	r.eventSeq++
	r.changedAt[id] = r.eventSeq
	switch {
	case event.GetType() == pb.EventType_EVENT_TYPE_DELETED || account.GetStatus() == statusDeleting:
		delete(r.desired, id)
		r.seenDeleted[id] = true
	case account != nil:
		r.desired[id] = account
	}
	r.mu.Unlock()
	r.queue.Add(key{AccountID: id})
}

func (r *Reconciler) worker(ctx context.Context) {
	for {
		k, shutdown := r.queue.Get()
		if shutdown {
			return
		}
		requeueAfter, err := r.reconcileKey(ctx, k)
		switch {
		case err != nil:
			if ctx.Err() == nil {
				r.logger.WarnContext(ctx, "Platform service-account identity reconcile failed; retrying with backoff",
					"account_id", k.AccountID, "service_account", k.SAName, "error", err)
				r.queue.AddRateLimited(k)
			}
		case requeueAfter > 0:
			r.queue.Forget(k)
			r.queue.AddAfter(k, requeueAfter)
		default:
			r.queue.Forget(k)
		}
		r.queue.Done(k)
	}
}

// reconcileKey reconciles one work-queue item.
func (r *Reconciler) reconcileKey(ctx context.Context, k key) (time.Duration, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if k.AccountID == "" {
		return r.collectUnlabeled(ctx, k)
	}
	r.mu.Lock()
	account, desired := r.desired[k.AccountID]
	r.mu.Unlock()
	if desired {
		return 0, r.ensure(ctx, account)
	}
	return r.collect(ctx, k)
}

func (r *Reconciler) ensure(ctx context.Context, account *pb.ImportedPlatformServiceAccount) error {
	r.mu.Lock()
	delete(r.orphanSince, key{AccountID: account.GetId()})
	r.mu.Unlock()
	if r.guard != nil {
		if _, known := r.guard.knownOrRefresh(ctx); !known {
			// The namespace self-check has not completed: converge nothing and
			// report nothing; the account retries with backoff, and each retry
			// may run the check again.
			return errors.New("the namespace self-check has not completed")
		}
	}
	enabled := account.GetDisabledAt() == nil
	result, err := r.identity.Ensure(ctx, Account{ID: account.GetId(), Enabled: enabled})
	var condition *pb.PlatformServiceAccountCondition
	var stepErr *StepError
	switch {
	case err == nil && enabled:
		condition = newCondition("True", ReasonReady, fmt.Sprintf("ServiceAccount %s/%s and client %s match",
			r.identity.Namespace(), ServiceAccountName(account.GetId()), result.ClientID), account.GetGeneration())
	case err == nil:
		condition = newCondition("False", ReasonDisabled, fmt.Sprintf("the account is disabled: client %s is disabled and ServiceAccount %s/%s exists",
			result.ClientID, r.identity.Namespace(), ServiceAccountName(account.GetId())), account.GetGeneration())
	case errors.As(err, &stepErr) && stepErr.Reason != "":
		condition = newCondition("False", stepErr.Reason, stepErr.Message, account.GetGeneration())
	default:
		// Unknown state: no condition change, retry with backoff.
		return err
	}
	if r.guard != nil && condition.GetReason() != ReasonNamespaceUnavailable {
		if drift, _ := r.guard.state(); !drift.OK() {
			condition = newCondition("False", drift.Reason, drift.Message, account.GetGeneration())
		}
	}
	request := &pb.ReportPlatformServiceAccountIdentityRequest{Id: account.GetId(), Condition: condition}
	// Compare with the API record, not with Created, so that a report that
	// failed after a recreate is retried on the next pass.
	recreated := result != nil && (result.ClientUUID != account.GetKeycloakClientUuid() ||
		result.ServiceAccountUserID != account.GetSubject())
	if recreated {
		uuid, subject := result.ClientUUID, result.ServiceAccountUserID
		request.KeycloakClientUuid, request.Subject = &uuid, &subject
	}
	if recreated || conditionChanged(account, condition) {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		resp, reportErr := r.api.ReportPlatformServiceAccountIdentity(ctx, request)
		if reportErr != nil {
			return errors.Join(fmt.Errorf("report IdentityReady for %s: %w", account.GetId(), reportErr), err)
		}
		r.storeReported(account, request, resp)
	}
	// A reported failed step keeps retrying with backoff.
	return err
}

func (r *Reconciler) storeReported(account *pb.ImportedPlatformServiceAccount, request *pb.ReportPlatformServiceAccountIdentityRequest, resp *pb.ReportPlatformServiceAccountIdentityResponse) {
	updated := resp.GetAccount()
	if updated == nil {
		updated = proto.Clone(account).(*pb.ImportedPlatformServiceAccount)
		updated.Conditions = []*pb.PlatformServiceAccountCondition{request.GetCondition()}
		if request.KeycloakClientUuid != nil {
			updated.KeycloakClientUuid = request.GetKeycloakClientUuid()
			updated.Subject = request.GetSubject()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if current, ok := r.desired[account.GetId()]; ok && current == account {
		r.desired[account.GetId()] = updated
	}
}

// MaxConditionMessage is the longest IdentityReady message the API server
// accepts.
const MaxConditionMessage = 1024

func newCondition(status, reason, message string, generation int64) *pb.PlatformServiceAccountCondition {
	return &pb.PlatformServiceAccountCondition{Type: ConditionType, Status: status, Reason: reason,
		Message: truncateMessage(message), ObservedGeneration: generation, LastTransitionTime: timestamppb.Now()}
}

// truncateMessage shortens message to MaxConditionMessage bytes on a rune
// boundary, so that a long error text does not make every report fail.
func truncateMessage(message string) string {
	if len(message) <= MaxConditionMessage {
		return message
	}
	const suffix = "..."
	cut := MaxConditionMessage - len(suffix)
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut] + suffix
}

func conditionChanged(account *pb.ImportedPlatformServiceAccount, c *pb.PlatformServiceAccountCondition) bool {
	for _, stored := range account.GetConditions() {
		if stored.GetType() != ConditionType {
			continue
		}
		return stored.GetStatus() != c.GetStatus() || stored.GetReason() != c.GetReason() ||
			stored.GetMessage() != c.GetMessage() || stored.GetObservedGeneration() != c.GetObservedGeneration()
	}
	return true
}

// canCollect reports whether this pass may delete an orphan: a complete
// desired list, a synced informer, and a complete list of observed clients.
func (r *Reconciler) canCollect() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.desiredComplete && r.clientsComplete && r.hasSyncd != nil && r.hasSyncd()
}

// orphanWait returns how long the orphan k must still wait. It records the
// first time it was seen as an orphan.
func (r *Reconciler) orphanWait(k key) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if k.AccountID != "" && r.seenDeleted[k.AccountID] {
		return 0
	}
	now := r.clock.Now()
	first, ok := r.orphanSince[k]
	if !ok {
		r.orphanSince[k] = now
		return OrphanGracePeriod
	}
	if elapsed := now.Sub(first); elapsed < OrphanGracePeriod {
		return OrphanGracePeriod - elapsed
	}
	return 0
}

var errIncompletePass = errors.New("orphan collection waits for a complete desired list, a synced informer, and a complete client list")

func (r *Reconciler) collect(ctx context.Context, k key) (time.Duration, error) {
	if !r.canCollect() {
		return 0, errIncompletePass
	}
	if wait := r.orphanWait(k); wait > 0 {
		return wait, nil
	}
	if err := r.identity.Remove(ctx, k.AccountID); err != nil {
		return 0, err
	}
	r.mu.Lock()
	delete(r.orphanSince, k)
	delete(r.seenDeleted, k.AccountID)
	delete(r.observedClients, k.AccountID)
	r.mu.Unlock()
	return 0, nil
}

func (r *Reconciler) collectUnlabeled(ctx context.Context, k key) (time.Duration, error) {
	sa, err := r.lister.ServiceAccounts(r.identity.Namespace()).Get(k.SAName)
	if err != nil {
		// Gone from the cache: nothing to collect.
		r.mu.Lock()
		delete(r.orphanSince, k)
		r.mu.Unlock()
		return 0, nil //nolint:nilerr // absent object
	}
	if sa.Labels[AccountIDLabel] != "" {
		r.queue.Add(saKey(sa))
		return 0, nil
	}
	if !r.canCollect() {
		return 0, errIncompletePass
	}
	if wait := r.orphanWait(k); wait > 0 {
		return wait, nil
	}
	if err := r.identity.ServiceAccounts.DeleteObject(ctx, sa); err != nil {
		return 0, err
	}
	r.mu.Lock()
	delete(r.orphanSince, k)
	r.mu.Unlock()
	return 0, nil
}
