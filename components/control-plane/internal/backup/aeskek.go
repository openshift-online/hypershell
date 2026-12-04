package backup

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// KEKFileName is the file the "secret" KEK Secrets carry (GTW-BKP-04).
const KEKFileName = "kek"

// AESKEK wraps data keys with AES-256-GCM under a 32-byte root key (the
// "secret" provider, local and test environments only). The key is loaded for
// every operation, so a rotated mounted file is used without a restart.
type AESKEK struct {
	load func() ([]byte, error)
}

// NewSecretFileKEK returns an AESKEK that reads the base64 key from
// dir/kek on every Wrap and Unwrap.
func NewSecretFileKEK(dir string) *AESKEK {
	path := filepath.Join(dir, KEKFileName)
	return &AESKEK{load: func() ([]byte, error) { return ReadKEKFile(path) }}
}

// NewStaticKEK returns an AESKEK over an in-memory key (tests and the agent,
// which reads its mounted key once per run).
func NewStaticKEK(key []byte) *AESKEK {
	k := append([]byte(nil), key...)
	return &AESKEK{load: func() ([]byte, error) {
		if len(k) != DataKeySize {
			return nil, fmt.Errorf("KEK must be %d bytes, got %d", DataKeySize, len(k))
		}
		return append([]byte(nil), k...), nil
	}}
}

// ReadKEKFile reads and decodes a base64 32-byte KEK file.
func ReadKEKFile(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read KEK file %s: %w", path, err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("KEK file %s is not valid base64", path)
	}
	if len(key) != DataKeySize {
		Zero(key)
		return nil, fmt.Errorf("KEK file %s must decode to %d bytes", path, DataKeySize)
	}
	return key, nil
}

// Wrap seals dataKey under the root key, bound to aad, and returns it base64
// encoded.
func (k *AESKEK) Wrap(_ context.Context, dataKey, aad []byte) (string, error) {
	root, err := k.load()
	if err != nil {
		return "", err
	}
	defer Zero(root)
	sealed, err := Seal(root, dataKey, aad)
	if err != nil {
		return "", fmt.Errorf("wrap data key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(sealed.Ciphertext), nil
}

// Unwrap opens a key produced by Wrap with the same aad.
func (k *AESKEK) Unwrap(_ context.Context, wrapped string, aad []byte) ([]byte, error) {
	root, err := k.load()
	if err != nil {
		return nil, err
	}
	defer Zero(root)
	raw, err := base64.StdEncoding.DecodeString(wrapped)
	if err != nil {
		return nil, fmt.Errorf("wrapped data key is not valid base64")
	}
	key, err := Open(root, raw, aad)
	if err != nil {
		return nil, fmt.Errorf("unwrap data key: %w", err)
	}
	if len(key) != DataKeySize {
		Zero(key)
		return nil, fmt.Errorf("unwrapped data key has the wrong size")
	}
	return key, nil
}
