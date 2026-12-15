package apps

import "sync"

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

// activations holds the latest evaluation per gateway namespace. The gateway
// reconciler writes it; the application Gateway runtime reads it, so an
// activated gateway without a recorded choice is served.
var activations sync.Map

// RecordActivation stores the evaluation of the gateway in namespace.
func RecordActivation(namespace string, a Activation) {
	activations.Store(namespace, a)
}

// ClearActivation forgets the evaluation of the gateway in namespace: the
// gateway is not evaluated (legacy or unknown routing record, a cutover in
// progress, or exposure turned off).
func ClearActivation(namespace string) {
	activations.Delete(namespace)
}

// activationOf returns the evaluation of the gateway in namespace, or nil.
func activationOf(namespace string) *Activation {
	v, ok := activations.Load(namespace)
	if !ok {
		return nil
	}
	a, ok := v.(Activation)
	if !ok {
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

// activated reports whether the exposure configuration of the gateway in
// namespace is deployed.
func activated(namespace string) bool {
	a := activationOf(namespace)
	return a != nil && a.State == stateEnabled
}
