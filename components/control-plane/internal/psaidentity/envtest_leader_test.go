package psaidentity

// PLAT-PSA-29.13 on the real coordination.k8s.io/v1 Lease API (envtest).

import (
	"context"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// envReplica is one control-plane replica: its own reconciler, fake Keycloak,
// and fake API server, so that every write is attributable to the replica.
type envReplica struct {
	name   string
	kc     *fakeKeycloak
	api    *fakeAPI
	cancel context.CancelFunc
	// stopped closes when RunWithLeaderElection returned runErr.
	stopped chan struct{}
	runErr  error

	mu         sync.Mutex
	terms      int
	running    bool
	leaderCtx  context.Context
	otherEnded []bool // per term: the other replica's last term had ended at start
}

// stop cancels the replica and waits until RunWithLeaderElection returns.
func (r *envReplica) stop(t *testing.T) error {
	t.Helper()
	r.cancel()
	select {
	case <-r.stopped:
		return r.runErr
	case <-time.After(envWait):
		t.Errorf("%s: RunWithLeaderElection did not return within %s after cancel", r.name, envWait)
		return nil
	}
}

func (r *envReplica) state() (terms int, running bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.terms, r.running
}

// lastLeaderCtx is the leader context of the replica's latest term.
func (r *envReplica) lastLeaderCtx() context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.leaderCtx
}

func leaseHolder(t *testing.T, kube kubernetes.Interface, namespace string) string {
	t.Helper()
	lease, err := kube.CoordinationV1().Leases(namespace).Get(context.Background(), LeaseName, metav1.GetOptions{})
	if err != nil || lease.Spec.HolderIdentity == nil {
		return ""
	}
	return *lease.Spec.HolderIdentity
}

// Two replicas compete for the Lease: only the holder runs the reconciler and
// writes; when the leader stops, the other replica takes over.
// Verifies: PLAT-PSA-29.13
func TestEnvtestOnlyLeaderRunsReconciler(t *testing.T) {
	kube := envClientset(t)
	leaseNS := envCreateNamespace(t, kube, "psa-lease-")
	saNS := envCreateNamespace(t, kube, "psa-")
	cfgFor := func(name string) LeaderConfig {
		return LeaderConfig{Kube: kube, Namespace: leaseNS, Identity: name,
			LeaseDuration: 2 * time.Second, RenewDeadline: 1500 * time.Millisecond, RetryPeriod: 200 * time.Millisecond}
	}

	var replicas []*envReplica
	start := func(name string, other func() *envReplica) *envReplica {
		kc := newFakeKeycloak()
		kc.kube, kc.namespace = kube, saNS
		rep := &envReplica{name: name, kc: kc, api: newFakeAPI(account(testID, 1)), stopped: make(chan struct{})}
		identity := &Identity{ServiceAccounts: &ServiceAccounts{Kube: kube, Namespace: saNS}, Keycloak: kc}
		reconciler := NewReconciler(identity, rep.api, kube, envResync, WithLogger(envDiscardLogger()), WithWatchRetry(50*time.Millisecond))
		ctx, cancel := context.WithCancel(context.Background())
		rep.cancel = cancel
		go func() {
			defer close(rep.stopped)
			rep.runErr = RunWithLeaderElection(ctx, cfgFor(name), func(leaderCtx context.Context) {
				ended := true
				if o := other(); o != nil {
					if octx := o.lastLeaderCtx(); octx != nil {
						ended = octx.Err() != nil
					}
				}
				rep.mu.Lock()
				rep.terms++
				rep.running = true
				rep.leaderCtx = leaderCtx
				rep.otherEnded = append(rep.otherEnded, ended)
				rep.mu.Unlock()
				if err := reconciler.Run(leaderCtx); err != nil {
					t.Errorf("%s: Run returned %v", name, err)
				}
				rep.mu.Lock()
				rep.running = false
				rep.mu.Unlock()
			})
		}()
		replicas = append(replicas, rep)
		return rep
	}
	t.Cleanup(func() {
		for _, rep := range replicas {
			if err := rep.stop(t); err != nil {
				t.Errorf("%s: %v", rep.name, err)
			}
		}
	})

	var a, b *envReplica
	a = start("replica-a", func() *envReplica { return b })
	envEventually(t, "replica-a leads", func() bool { terms, running := a.state(); return terms == 1 && running })
	envWaitReason(t, a.api, testID, ReasonReady)
	if got := leaseHolder(t, kube, leaseNS); got != "replica-a" {
		t.Fatalf("Lease holder %q, want replica-a", got)
	}

	b = start("replica-b", func() *envReplica { return a })
	// Longer than a lease duration: replica-b keeps competing and never runs.
	time.Sleep(3 * cfgFor("").LeaseDuration)
	if terms, _ := b.state(); terms != 0 {
		t.Fatalf("replica-b ran the reconciler %d times while replica-a held the Lease", terms)
	}
	if terms, running := a.state(); terms != 1 || !running {
		t.Fatalf("replica-a terms %d running %t; want one uninterrupted term", terms, running)
	}
	if calls := b.kc.Calls(); len(calls) != 0 {
		t.Fatalf("replica-b made Keycloak calls without the Lease: %v", calls)
	}
	if reports := b.api.Reports(); len(reports) != 0 {
		t.Fatalf("replica-b wrote IdentityReady without the Lease: %v", reports)
	}
	if got := leaseHolder(t, kube, leaseNS); got != "replica-a" {
		t.Fatalf("Lease holder %q, want replica-a", got)
	}

	// The leader stops: it releases the Lease, and replica-b takes over.
	if err := a.stop(t); err != nil {
		t.Fatalf("replica-a: %v", err)
	}
	callsAfterStop := len(a.kc.Calls())
	envEventually(t, "replica-b leads", func() bool { terms, running := b.state(); return terms == 1 && running })
	b.mu.Lock()
	otherEnded := append([]bool(nil), b.otherEnded...)
	b.mu.Unlock()
	if len(otherEnded) != 1 || !otherEnded[0] {
		t.Fatal("replica-b started its term before the term of replica-a ended")
	}
	envEventually(t, "Lease held by replica-b", func() bool { return leaseHolder(t, kube, leaseNS) == "replica-b" })
	envWaitReason(t, b.api, testID, ReasonReady)
	envWaitPasses(t, b.kc, 2)
	if got := len(a.kc.Calls()); got != callsAfterStop {
		t.Fatalf("replica-a made %d Keycloak calls after it stopped", got-callsAfterStop)
	}
	// Both replicas converged on the one ServiceAccount.
	list, err := kube.CoreV1().ServiceAccounts(saNS).List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || !Matches(&list.Items[0], testID) {
		t.Fatalf("want one matching ServiceAccount, got %d", len(list.Items))
	}
}
