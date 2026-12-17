package apps

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// stateEnabled is the exposure state of a gateway whose exposure
// configuration is deployed.
const stateEnabled = "enabled"

// Activation is the gateway reconciler's evaluation of the configuration-only
// exposure change of one managed gateway (OSG-SVCX-03, OSG-SVCX-04): State is
// enabled when the exposure configuration is deployed, unsupported when it
// cannot be proven configuration-only, and unavailable while a dependency is
// missing; Reason is the stable code of the last two.
type Activation struct {
	State  string
	Reason string
}

// activations caches the latest evaluation per gateway namespace. The gateway
// reconciler writes it; the application Gateway runtime reads it, so an
// activated gateway without a recorded choice is served. The cache is not
// the source of truth: the deployed Helm release is (OSG-SVCX-04). A
// cleared entry (State "") records that the gateway was evaluated and is not
// activated, so it is not derived again.
var activations sync.Map

// ActivationResolver derives whether the exposure configuration of the
// gateway in namespace is deployed, from durable state: the deployed Helm
// release values (servicerouting.ExposureActivated). An error means the
// durable state could not be read.
type ActivationResolver func(ctx context.Context, namespace string) (bool, error)

var (
	resolverMu sync.RWMutex
	resolver   ActivationResolver
)

// SetActivationResolver installs the resolver a restarted controller uses to
// rebuild an activation that is not cached yet. Nil removes it.
func SetActivationResolver(f ActivationResolver) {
	resolverMu.Lock()
	defer resolverMu.Unlock()
	resolver = f
}

func activationResolver() ActivationResolver {
	resolverMu.RLock()
	defer resolverMu.RUnlock()
	return resolver
}

// RecordActivation stores the evaluation of the gateway in namespace.
func RecordActivation(namespace string, a Activation) {
	activations.Store(namespace, a)
}

// ClearActivation records that the gateway in namespace is not activated:
// the gateway is not evaluated (legacy or unknown routing record, a cutover
// in progress, or exposure turned off).
func ClearActivation(namespace string) {
	activations.Store(namespace, Activation{})
}

// ForgetActivation drops every cached evaluation of the gateway in namespace:
// the gateway is deleted.
func ForgetActivation(namespace string) {
	activations.Delete(namespace)
}

// activationOf returns the evaluation of the gateway in namespace, or nil.
func activationOf(namespace string) *Activation {
	v, ok := activations.Load(namespace)
	if !ok {
		return nil
	}
	a, ok := v.(Activation)
	if !ok || a.State == "" {
		return nil
	}
	return &a
}

// ActivationOf returns the recorded evaluation of the gateway in namespace.
func ActivationOf(namespace string) (Activation, bool) {
	a := activationOf(namespace)
	if a == nil {
		return Activation{}, false
	}
	return *a, true
}

// resolveTimeout bounds one durable read of a gateway's activation.
const resolveTimeout = 4 * time.Second

// resumeActivation reports whether the exposure configuration of the gateway
// in namespace is deployed. known is false while that cannot be established:
// after a controller restart nothing is cached, and the durable record could
// not be read yet. Such a gateway is neither served nor withdrawn until a
// later read or the gateway reconciler's evaluation settles it, so a restart
// never repeats a mutation and never serves a route before the application
// Gateway runtime verifies it again. Without a resolver an uncached gateway
// is not activated.
func resumeActivation(ctx context.Context, namespace string) (activated, known bool) {
	if v, ok := activations.Load(namespace); ok {
		a, _ := v.(Activation)
		return a.State == stateEnabled, true
	}
	resolve := activationResolver()
	if resolve == nil {
		return false, true
	}
	call, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	on, err := resolve(call, namespace)
	if err != nil {
		slog.WarnContext(ctx, "Cannot read the deployed service exposure activation; serving and withdrawal wait", "namespace", namespace, "error", err)
		return false, false
	}
	// Only a cache miss is filled: an evaluation the gateway reconciler
	// recorded meanwhile wins.
	derived := Activation{}
	if on {
		derived.State = stateEnabled
	}
	v, _ := activations.LoadOrStore(namespace, derived)
	a, _ := v.(Activation)
	return a.State == stateEnabled, true
}
