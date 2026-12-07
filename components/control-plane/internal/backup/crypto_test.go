package backup

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSealOpenRoundTripAndDigests(t *testing.T) {
	key, err := NewDataKey()
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte(`{"secret":"value"}`)
	aad := NewItemBinding("gw-1", "bk-1", "record").AAD()
	sealed, err := Seal(key, plaintext, aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed.Ciphertext, []byte("value")) {
		t.Fatal("ciphertext contains plaintext")
	}
	if sealed.Size != int64(len(plaintext)) || sealed.SHA256 != SHA256Hex(plaintext) ||
		sealed.CiphertextSize != int64(len(sealed.Ciphertext)) || sealed.CiphertextSHA256 != SHA256Hex(sealed.Ciphertext) {
		t.Fatalf("digests = %+v", sealed)
	}
	got, err := Open(key, sealed.Ciphertext, aad)
	if err != nil || !bytes.Equal(got, plaintext) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if err := VerifyDigest("item", sealed.Ciphertext, sealed.CiphertextSize, sealed.CiphertextSHA256); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRejectsTamperingAndWrongKey(t *testing.T) {
	key, _ := NewDataKey()
	aad := NewItemBinding("gw-1", "bk-1", "record").AAD()
	sealed, _ := Seal(key, []byte("data"), aad)
	tampered := append([]byte(nil), sealed.Ciphertext...)
	tampered[len(tampered)-1] ^= 1
	if _, err := Open(key, tampered, aad); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("tampered Open error = %v, want ErrIntegrity", err)
	}
	other, _ := NewDataKey()
	if _, err := Open(other, sealed.Ciphertext, aad); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("wrong-key Open error = %v, want ErrIntegrity", err)
	}
	if err := VerifyDigest("item", tampered, sealed.CiphertextSize, sealed.CiphertextSHA256); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("VerifyDigest error = %v", err)
	}
	if err := VerifyDigest("item", tampered[1:], sealed.CiphertextSize, sealed.CiphertextSHA256); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("VerifyDigest size error = %v", err)
	}
}

// Verifies: GTW-BKP-07.02
// A sealed item opens only in its own context: the same key and ciphertext
// under the AAD of another gateway, backup, or item name fail the GCM tag.
func TestOpenRejectsAnItemMovedToAnotherContext(t *testing.T) {
	key, _ := NewDataKey()
	own := NewItemBinding("gw-1", "bk-1", "record")
	sealed, err := Seal(key, []byte(`{"id":"gw-1"}`), own.AAD())
	if err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string]ItemBinding{
		"other gateway":        NewItemBinding("gw-2", "bk-1", "record"),
		"other backup":         NewItemBinding("gw-1", "bk-2", "record"),
		"other item":           NewItemBinding("gw-1", "bk-1", "role-bindings"),
		"other format version": {FormatVersion: 1, GatewayID: "gw-1", BackupID: "bk-1", Item: "record"},
	} {
		if _, err := Open(key, sealed.Ciphertext, other.AAD()); !errors.Is(err, ErrIntegrity) {
			t.Errorf("%s: Open error = %v, want ErrIntegrity", name, err)
		}
	}
	if got := string(own.AAD()); got != "3|gw-1|bk-1|record" {
		t.Fatalf("AAD = %q, want 3|gw-1|bk-1|record", got)
	}
	if err := (ItemBinding{FormatVersion: 1, GatewayID: "gw-1", Item: "record"}).Validate(); err == nil {
		t.Fatal("a binding without a backup ID must not validate")
	}
}

func TestSecretFileKEKWrapsAndRereadsTheFile(t *testing.T) {
	dir := t.TempDir()
	write := func(seed byte) {
		k := bytes.Repeat([]byte{seed}, DataKeySize)
		if err := os.WriteFile(filepath.Join(dir, KEKFileName), []byte(base64.StdEncoding.EncodeToString(k)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(1)
	kek := NewSecretFileKEK(dir)
	dataKey, _ := NewDataKey()
	aad := NewItemBinding("gw-1", "bk-1", "record").AAD()
	wrapped, err := kek.Wrap(t.Context(), dataKey, aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(wrapped), dataKey) {
		t.Fatal("wrapped key contains the data key")
	}
	got, err := kek.Unwrap(t.Context(), wrapped, aad)
	if err != nil || !bytes.Equal(got, dataKey) {
		t.Fatalf("Unwrap = %v", err)
	}
	if _, err := kek.Unwrap(t.Context(), wrapped, NewItemBinding("gw-2", "bk-1", "record").AAD()); err == nil {
		t.Fatal("a key wrapped for one gateway must not unwrap under another gateway's aad")
	}
	// A rotated file is read on the next operation.
	write(2)
	if _, err := kek.Unwrap(t.Context(), wrapped, aad); err == nil {
		t.Fatal("a key wrapped under the old KEK must not unwrap under the new one")
	}
}

func TestReadKEKFileRejectsBadKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, KEKFileName)
	for _, content := range []string{"not base64!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadKEKFile(path); err == nil {
			t.Fatalf("ReadKEKFile(%q) succeeded", content)
		}
	}
	if _, err := ReadKEKFile(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("a missing KEK file must fail")
	}
}
