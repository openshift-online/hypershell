package apps

import (
	"crypto/sha256"
	"sync"
)

// A hit requires both the identical desired payload and a fresh read of
// the precise revision returned by a successful apply. Never keep secrets,
// infer ownership or treat an informer snapshot as authority for writes.
type writeMemo struct {
	mu      sync.Mutex
	entries map[string]appliedRevision
}
type appliedRevision struct {
	digest [sha256.Size]byte
	rv     string
}

func (m *writeMemo) unchanged(key string, desired []byte, rv string) bool {
	if rv == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[key] == (appliedRevision{sha256.Sum256(desired), rv})
}
func (m *writeMemo) remember(key string, desired []byte, rv string) {
	if rv == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]appliedRevision)
	}
	// Bound memory even under continuous gateway churn.
	if len(m.entries) >= 16384 {
		for k := range m.entries {
			delete(m.entries, k)
			break
		}
	}
	m.entries[key] = appliedRevision{sha256.Sum256(desired), rv}
}
