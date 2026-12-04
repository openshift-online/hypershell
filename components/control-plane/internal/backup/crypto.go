package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/openshift-online/hypershell/components/api-server/pkg/backupcontract"
)

// DataKeySize is the size of an AES-256 data key in bytes.
const DataKeySize = 32

// ErrIntegrity reports a size, digest, or GCM tag mismatch. The message never
// carries plaintext.
var ErrIntegrity = errors.New("integrity check failed")

// NewDataKey returns a fresh random AES-256 data key.
func NewDataKey() ([]byte, error) {
	key := make([]byte, DataKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate data key: %w", err)
	}
	return key, nil
}

// Zero overwrites b so a data key or plaintext does not linger in memory longer
// than needed.
func Zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// SHA256Hex returns the lowercase hex sha256 of b.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Sealed is one AES-256-GCM sealed item with the digests the manifest records
// (GTW-BKP-05). Ciphertext is nonce || GCM ciphertext and tag.
type Sealed struct {
	Ciphertext       []byte
	Size             int64
	SHA256           string
	CiphertextSize   int64
	CiphertextSHA256 string
}

// Seal encrypts plaintext under dataKey with AES-256-GCM and a random nonce.
// aad is authenticated but not encrypted: Open must be given the same aad
// (see ItemBinding.AAD).
func Seal(dataKey, plaintext, aad []byte) (*Sealed, error) {
	aead, err := newGCM(dataKey)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	ciphertext := aead.Seal(nonce, nonce, plaintext, aad)
	return &Sealed{
		Ciphertext:       ciphertext,
		Size:             int64(len(plaintext)),
		SHA256:           SHA256Hex(plaintext),
		CiphertextSize:   int64(len(ciphertext)),
		CiphertextSHA256: SHA256Hex(ciphertext),
	}, nil
}

// Open decrypts ciphertext produced by Seal and checks the GCM tag over the
// ciphertext and aad. A different aad, for example the context of another
// gateway, backup, or item, fails like a tampered ciphertext.
func Open(dataKey, ciphertext, aad []byte) ([]byte, error) {
	aead, err := newGCM(dataKey)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < aead.NonceSize()+aead.Overhead() {
		return nil, fmt.Errorf("%w: ciphertext too short", ErrIntegrity)
	}
	nonce, body := ciphertext[:aead.NonceSize()], ciphertext[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, body, aad)
	if err != nil {
		return nil, fmt.Errorf("%w: GCM tag mismatch", ErrIntegrity)
	}
	return plaintext, nil
}

// ItemBinding is the context one sealed item belongs to. Its AAD binds the
// item's ciphertext and the wrap of its data key to it (GTW-BKP-07).
type ItemBinding struct {
	FormatVersion int
	GatewayID     string
	BackupID      string
	Item          string
}

// NewItemBinding returns the binding of item in backup backupID of gateway
// gatewayID under this release's manifest format_version.
func NewItemBinding(gatewayID, backupID, item string) ItemBinding {
	return ItemBinding{FormatVersion: backupcontract.FormatVersion, GatewayID: gatewayID, BackupID: backupID, Item: item}
}

// AAD returns the additional authenticated data of the binding.
func (b ItemBinding) AAD() []byte {
	return []byte(backupcontract.ItemAAD(b.FormatVersion, b.GatewayID, b.BackupID, b.Item))
}

// Validate reports a binding with an empty part, which would make the AAD
// ambiguous.
func (b ItemBinding) Validate() error {
	if b.FormatVersion <= 0 || b.GatewayID == "" || b.BackupID == "" || b.Item == "" {
		return errors.New("item binding needs format_version, gateway ID, backup ID, and item name")
	}
	return nil
}

// VerifyDigest checks that data has the expected size and sha256. what names
// the checked object for the error message.
func VerifyDigest(what string, data []byte, size int64, sha string) error {
	if int64(len(data)) != size {
		return fmt.Errorf("%w: %s size %d does not match the manifest (%d)", ErrIntegrity, what, len(data), size)
	}
	if got := SHA256Hex(data); got != sha {
		return fmt.Errorf("%w: %s sha256 does not match the manifest", ErrIntegrity, what)
	}
	return nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != DataKeySize {
		return nil, fmt.Errorf("AES-256 key must be %d bytes, got %d", DataKeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init AES: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init GCM: %w", err)
	}
	return aead, nil
}
