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
	sealed, err := Seal(key, plaintext)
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
	got, err := Open(key, sealed.Ciphertext)
	if err != nil || !bytes.Equal(got, plaintext) {
		t.Fatalf("Open = %q, %v", got, err)
	}
	if err := VerifyDigest("item", sealed.Ciphertext, sealed.CiphertextSize, sealed.CiphertextSHA256); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRejectsTamperingAndWrongKey(t *testing.T) {
	key, _ := NewDataKey()
	sealed, _ := Seal(key, []byte("data"))
	tampered := append([]byte(nil), sealed.Ciphertext...)
	tampered[len(tampered)-1] ^= 1
	if _, err := Open(key, tampered); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("tampered Open error = %v, want ErrIntegrity", err)
	}
	other, _ := NewDataKey()
	if _, err := Open(other, sealed.Ciphertext); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("wrong-key Open error = %v, want ErrIntegrity", err)
	}
	if err := VerifyDigest("item", tampered, sealed.CiphertextSize, sealed.CiphertextSHA256); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("VerifyDigest error = %v", err)
	}
	if err := VerifyDigest("item", tampered[1:], sealed.CiphertextSize, sealed.CiphertextSHA256); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("VerifyDigest size error = %v", err)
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
	wrapped, err := kek.Wrap(t.Context(), dataKey)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains([]byte(wrapped), dataKey) {
		t.Fatal("wrapped key contains the data key")
	}
	got, err := kek.Unwrap(t.Context(), wrapped)
	if err != nil || !bytes.Equal(got, dataKey) {
		t.Fatalf("Unwrap = %v", err)
	}
	// A rotated file is read on the next operation.
	write(2)
	if _, err := kek.Unwrap(t.Context(), wrapped); err == nil {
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
