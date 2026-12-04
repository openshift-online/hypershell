// Package backup holds the ports, crypto, and configuration shared by the
// gateway backup and restore engines and the backup agent
// (specs/platform/gateway-backup-restore.spec.md, GTW-BKP-04 to GTW-BKP-07).
//
// Plaintext item data and unwrapped data keys exist only in process memory:
// nothing in this package writes them to disk, logs, events, or errors.
package backup

import (
	"context"
	"errors"
	"time"
)

// ErrObjectNotFound reports that an object key does not exist in the backup
// store. Get and Head wrap it; callers test with errors.Is.
var ErrObjectNotFound = errors.New("backup object not found")

// ObjectInfo describes one stored object.
type ObjectInfo struct {
	Size int64
}

// ObjectStore is the backup store port (GTW-BKP-04): an S3-compatible bucket.
// The production adapter re-reads the mounted HMAC credentials for each call,
// so a rotated credential is used without a restart.
type ObjectStore interface {
	// Put writes data at key, replacing any existing object.
	Put(ctx context.Context, key string, data []byte) error
	// Get returns the object at key, or an error wrapping ErrObjectNotFound.
	Get(ctx context.Context, key string) ([]byte, error)
	// Head returns the object's size, or an error wrapping ErrObjectNotFound.
	Head(ctx context.Context, key string) (ObjectInfo, error)
	// Delete removes the object at key. An absent object is not an error.
	Delete(ctx context.Context, key string) error
	// List returns every key under prefix.
	List(ctx context.Context, prefix string) ([]string, error)
	// PresignGet returns a URL that allows GET of exactly key for ttl.
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	// PresignPut returns a URL that allows PUT of exactly key for ttl.
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// KEK wraps and unwraps data keys with a root key (GTW-BKP-07): Key Protect
// wrap/unwrap for "keyprotect", AES-256-GCM with the mounted key for "secret".
// The wrapped form is an opaque string stored in the manifest. aad is the
// item's additional authenticated data (ItemBinding.AAD); Unwrap must be given
// the aad Wrap was given, so a wrapped key moved to another item fails.
type KEK interface {
	Wrap(ctx context.Context, dataKey, aad []byte) (string, error)
	Unwrap(ctx context.Context, wrapped string, aad []byte) ([]byte, error)
}

// MaxPresignTTL is the longest a pre-signed URL handed to the backup agent may
// be valid (GTW-BKP-06).
const MaxPresignTTL = 15 * time.Minute

// ItemContentType is the type recorded for every item of format_version 1.
const ItemContentType = "application/json"
