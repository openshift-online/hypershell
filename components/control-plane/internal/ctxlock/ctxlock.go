// Package ctxlock provides a mutex whose Lock ends at the caller's context.
// The control plane holds some locks while it calls Keycloak; a call of the
// access facade that waits for such a lock must still end at its own deadline
// (gateway-access-management.spec.md, GTW-ACC-18).
package ctxlock

import (
	"context"
	"log/slog"
	"sync"
)

// Mutex is a mutual exclusion lock whose Lock gives up when the context ends.
// The zero value is an unlocked mutex. A Mutex must not be copied after first
// use.
type Mutex struct {
	once sync.Once
	ch   chan struct{}
}

func (m *Mutex) slot() chan struct{} {
	m.once.Do(func() { m.ch = make(chan struct{}, 1) })
	return m.ch
}

// Lock takes the mutex, or returns the context's error when the context ends
// first. On error the mutex is not held.
func (m *Mutex) Lock(ctx context.Context) error {
	slot := m.slot()
	// A context that has already ended never takes the lock.
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case slot <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Unlock releases the mutex. It must only be called after a successful Lock.
// Unlock of a mutex that is not held changes nothing and reports the misuse;
// it never blocks.
func (m *Mutex) Unlock() {
	select {
	case <-m.slot():
	default:
		slog.Error("ctxlock: Unlock of a mutex that is not held")
	}
}
