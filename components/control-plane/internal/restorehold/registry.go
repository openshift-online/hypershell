// Package restorehold is the provisioning hold a gateway restore places on its
// gateway (gateway-backup-restore.spec.md GTW-BKP-11, gateway-deletion-
// finalization.spec.md GTW-DEL-12). While a GatewayRestore is Restoring and
// its steps 1-5 are incomplete, or after it failed past reactivation, gateway
// reconciliation must not provision the gateway.
//
// The restore engine sets and releases holds in process. Because a restart
// loses that state, the first query loads the durable state from the
// GatewayRestore records (Loader) before answering, so a gateway seeded by the
// gateway watch before the restore watch resyncs is still held.
package restorehold

import (
	"context"
	"fmt"
	"sync"
)

// Loader returns the gateways held by restore records, keyed by gateway ID
// with the restore ID as the value.
type Loader func(ctx context.Context) (map[string]string, error)

// Registry is the shared, in-process hold set. The zero value holds nothing
// and needs no loader.
type Registry struct {
	mu      sync.Mutex
	held    map[string]string
	touched map[string]bool
	loaded  bool
	loader  Loader
}

// New returns a Registry that loads durable holds with loader on first use.
func New(loader Loader) *Registry {
	return &Registry{held: map[string]string{}, touched: map[string]bool{}, loader: loader}
}

// Hold places a hold on gatewayID for restoreID.
func (r *Registry) Hold(gatewayID, restoreID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.init()
	r.held[gatewayID] = restoreID
	r.touched[gatewayID] = true
}

// Release removes the hold restoreID placed on gatewayID. A hold placed by
// another restore is kept.
func (r *Registry) Release(gatewayID, restoreID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.init()
	if current, ok := r.held[gatewayID]; ok && current != restoreID {
		return
	}
	delete(r.held, gatewayID)
	r.touched[gatewayID] = true
}

// Held reports whether gatewayID is held and by which restore. The first call
// loads the durable holds; a load failure is returned so the caller retries
// rather than provisioning a gateway that may be held.
func (r *Registry) Held(ctx context.Context, gatewayID string) (string, bool, error) {
	if r == nil {
		return "", false, nil
	}
	if err := r.ensureLoaded(ctx); err != nil {
		return "", false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	restoreID, ok := r.held[gatewayID]
	return restoreID, ok, nil
}

// ensureLoaded runs the loader once. Holds set or released in process before
// the load completes win over the loaded state, which may be older.
func (r *Registry) ensureLoaded(ctx context.Context) error {
	r.mu.Lock()
	r.init()
	if r.loaded || r.loader == nil {
		r.loaded = true
		r.mu.Unlock()
		return nil
	}
	loader := r.loader
	r.mu.Unlock()

	durable, err := loader(ctx)
	if err != nil {
		return fmt.Errorf("load gateway restore holds: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loaded {
		return nil
	}
	for gatewayID, restoreID := range durable {
		if r.touched[gatewayID] {
			continue
		}
		r.held[gatewayID] = restoreID
	}
	r.loaded = true
	return nil
}

func (r *Registry) init() {
	if r.held == nil {
		r.held = map[string]string{}
	}
	if r.touched == nil {
		r.touched = map[string]bool{}
	}
}
