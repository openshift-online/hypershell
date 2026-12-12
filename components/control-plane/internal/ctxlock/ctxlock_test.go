package ctxlock

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Verifies: GTW-ACC-18
func TestLockEndsAtTheCallerDeadline(t *testing.T) {
	var mutex Mutex
	if err := mutex.Lock(t.Context()); err != nil {
		t.Fatalf("first Lock() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	err := mutex.Lock(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Lock() error = %v, want DeadlineExceeded", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("second Lock() returned after %s, want the 50ms deadline", elapsed)
	}
	mutex.Unlock()
	if err := mutex.Lock(t.Context()); err != nil {
		t.Fatalf("Lock() after Unlock() error = %v", err)
	}
	mutex.Unlock()
}

func TestLockRefusesAnEndedContext(t *testing.T) {
	var mutex Mutex
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := mutex.Lock(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Lock() error = %v, want Canceled", err)
	}
	if err := mutex.Lock(t.Context()); err != nil {
		t.Fatalf("Lock() error = %v, want the mutex free", err)
	}
	mutex.Unlock()
}

func TestLockSerializesHolders(t *testing.T) {
	var mutex Mutex
	counter := 0
	done := make(chan struct{})
	for range 20 {
		go func() {
			defer func() { done <- struct{}{} }()
			if err := mutex.Lock(t.Context()); err != nil {
				t.Errorf("Lock() error = %v", err)
				return
			}
			counter++
			mutex.Unlock()
		}()
	}
	for range 20 {
		<-done
	}
	if counter != 20 {
		t.Fatalf("counter = %d, want 20", counter)
	}
}

func TestUnlockOfAFreeMutexDoesNotBlock(t *testing.T) {
	var mutex Mutex
	done := make(chan struct{})
	go func() {
		mutex.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Unlock() of a free mutex blocked")
	}
	if err := mutex.Lock(t.Context()); err != nil {
		t.Fatalf("Lock() after a misused Unlock() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := mutex.Lock(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second Lock() error = %v, want the mutex still held", err)
	}
	mutex.Unlock()
}
