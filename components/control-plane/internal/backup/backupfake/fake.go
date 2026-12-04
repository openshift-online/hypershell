// Package backupfake provides in-memory backup ports for tests.
package backupfake

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
)

// Store is an in-memory backup.ObjectStore. Fail lets a test inject an error
// for an operation and key ("put:<key>", "get:<key>", "delete:<key>").
type Store struct {
	mu      sync.Mutex
	Objects map[string][]byte
	Fail    map[string]error
	Puts    []string
	Deletes []string
	// Gets and Presigns record every key read or pre-signed, in order.
	Gets     []string
	Presigns []string
}

// NewStore returns an empty Store.
func NewStore() *Store {
	return &Store{Objects: map[string][]byte{}, Fail: map[string]error{}}
}

func (s *Store) fail(op, key string) error {
	if err, ok := s.Fail[op+":"+key]; ok {
		return err
	}
	return nil
}

func (s *Store) Put(_ context.Context, key string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail("put", key); err != nil {
		return err
	}
	s.Objects[key] = append([]byte(nil), data...)
	s.Puts = append(s.Puts, key)
	return nil
}

func (s *Store) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Gets = append(s.Gets, key)
	if err := s.fail("get", key); err != nil {
		return nil, err
	}
	data, ok := s.Objects[key]
	if !ok {
		return nil, fmt.Errorf("get %s: %w", key, backup.ErrObjectNotFound)
	}
	return append([]byte(nil), data...), nil
}

func (s *Store) Head(_ context.Context, key string) (backup.ObjectInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.Objects[key]
	if !ok {
		return backup.ObjectInfo{}, fmt.Errorf("head %s: %w", key, backup.ErrObjectNotFound)
	}
	return backup.ObjectInfo{Size: int64(len(data))}, nil
}

func (s *Store) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail("delete", key); err != nil {
		return err
	}
	delete(s.Objects, key)
	s.Deletes = append(s.Deletes, key)
	return nil
}

func (s *Store) List(_ context.Context, prefix string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k := range s.Objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func (s *Store) PresignGet(_ context.Context, key string, ttl time.Duration) (string, error) {
	s.mu.Lock()
	s.Presigns = append(s.Presigns, key)
	s.mu.Unlock()
	return fmt.Sprintf("https://store.test/%s?method=GET&ttl=%d", key, int(ttl.Seconds())), nil
}

func (s *Store) PresignPut(_ context.Context, key string, ttl time.Duration) (string, error) {
	s.mu.Lock()
	s.Presigns = append(s.Presigns, key)
	s.mu.Unlock()
	return fmt.Sprintf("https://store.test/%s?method=PUT&ttl=%d", key, int(ttl.Seconds())), nil
}

// Keys returns the stored keys in order.
func (s *Store) Keys() []string {
	keys, _ := s.List(context.Background(), "")
	return keys
}

var _ backup.ObjectStore = (*Store)(nil)

// KEK returns a static AES KEK over a fixed test key.
func KEK(seed byte) backup.KEK {
	key := make([]byte, backup.DataKeySize)
	for i := range key {
		key[i] = seed + byte(i)
	}
	return backup.NewStaticKEK(key)
}
