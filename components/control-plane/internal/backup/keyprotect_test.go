package backup

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func newIAMServer(t *testing.T, calls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:ibm:params:oauth:grant-type:cr-token" ||
			r.Form.Get("cr_token") != "projected-sa-token" || r.Form.Get("profile_id") != "Profile-1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "iam-token", "expires_in": 3600})
	}))
}

// fakeKeyProtect wraps by XOR with a server-held key, binds the wrap to the
// request's aad as Key Protect does, and refuses callers whose token or
// instance does not match.
func newKeyProtectServer(t *testing.T, allowedKey string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer iam-token" || r.Header.Get("Bluemix-Instance") != "inst-1" ||
			r.Header.Get("Content-Type") != "application/vnd.ibm.kms.key_action+json" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/v2/keys/"+allowedKey+"/actions/") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var body struct {
			Plaintext  string   `json:"plaintext"`
			Ciphertext string   `json:"ciphertext"`
			AAD        []string `json:"aad"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		aad := base64.StdEncoding.EncodeToString([]byte(strings.Join(body.AAD, "\x00")))
		xor := func(s string) string {
			b, _ := base64.StdEncoding.DecodeString(s)
			for i := range b {
				b[i] ^= 0x5a
			}
			return base64.StdEncoding.EncodeToString(b)
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/wrap"):
			_ = json.NewEncoder(w).Encode(map[string]string{"ciphertext": xor(body.Plaintext) + "." + aad})
		case strings.HasSuffix(r.URL.Path, "/unwrap"):
			wrapped, boundAAD, _ := strings.Cut(body.Ciphertext, ".")
			if boundAAD != aad {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"plaintext": xor(wrapped)})
		}
	}))
}

func TestKeyProtectWrapUnwrap(t *testing.T) {
	var iamCalls int32
	iam := newIAMServer(t, &iamCalls)
	defer iam.Close()
	kp := newKeyProtectServer(t, "controller-key")
	defer kp.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("projected-sa-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := KeyProtectConfig{URL: kp.URL, InstanceID: "inst-1", KeyID: "controller-key", IAMTokenURL: iam.URL, ProfileID: "Profile-1", TokenFile: tokenFile}
	kek := NewKeyProtectKEK(cfg)
	ctx := context.Background()
	key, _ := NewDataKey()
	aad := NewItemBinding("gw-1", "bk-1", "record").AAD()
	wrapped, err := kek.Wrap(ctx, key, aad)
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	got, err := kek.Unwrap(ctx, wrapped, aad)
	if err != nil || string(got) != string(key) {
		t.Fatalf("unwrap: %v", err)
	}
	// Verifies: GTW-BKP-07.02
	// The wrap is bound to the item's AAD: another item's AAD does not unwrap it.
	if _, err := kek.Unwrap(ctx, wrapped, NewItemBinding("gw-1", "bk-1", "database").AAD()); err == nil {
		t.Fatal("unwrap with another item's aad must fail")
	}
	if n := atomic.LoadInt32(&iamCalls); n != 1 {
		t.Fatalf("IAM token should be cached, got %d exchanges", n)
	}
}

// Verifies: GTW-BKP-07.02
// A wrapped data key cannot be recovered without the root key: Key Protect
// denies a profile without access to the key, and an AES-wrapped key fails to
// open under another KEK.
func TestWrappedKeyNeedsTheKEK(t *testing.T) {
	var iamCalls int32
	iam := newIAMServer(t, &iamCalls)
	defer iam.Close()
	kp := newKeyProtectServer(t, "agent-key")
	defer kp.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	_ = os.WriteFile(tokenFile, []byte("projected-sa-token"), 0o600)
	controller := NewKeyProtectKEK(KeyProtectConfig{URL: kp.URL, InstanceID: "inst-1", KeyID: "controller-key", IAMTokenURL: iam.URL, ProfileID: "Profile-1", TokenFile: tokenFile})
	_, err := controller.Unwrap(context.Background(), "d3JhcHBlZA==", nil)
	if !errors.Is(err, ErrKEKDenied) {
		t.Fatalf("expected ErrKEKDenied, got %v", err)
	}

	key, _ := NewDataKey()
	a := NewStaticKEK(make([]byte, DataKeySize))
	other := make([]byte, DataKeySize)
	other[0] = 1
	aad := NewItemBinding("gw-1", "bk-1", "jwt-key").AAD()
	wrapped, err := a.Wrap(context.Background(), key, aad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewStaticKEK(other).Unwrap(context.Background(), wrapped, aad); err == nil {
		t.Fatal("unwrap with the wrong KEK must fail")
	}
}

func TestIAMTokenErrorCarriesNoBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("secret-detail"))
	}))
	defer srv.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	_ = os.WriteFile(tokenFile, []byte("projected-sa-token"), 0o600)
	s := &IAMTokenSource{URL: srv.URL, ProfileID: "p", TokenFile: tokenFile}
	_, err := s.Token(context.Background())
	if err == nil || strings.Contains(err.Error(), "secret-detail") || strings.Contains(err.Error(), "projected-sa-token") {
		t.Fatalf("unexpected error %v", err)
	}
}

// A network failure reaching Key Protect or IAM stays a net.Error, so the
// restore retries it as transient, and its message carries neither the URL
// (which holds the key ID) nor the instance (GTW-BKP-11 "Restart").
func TestKeyProtectNetworkErrorIsSanitizedAndMatchable(t *testing.T) {
	var iamCalls int32
	iam := newIAMServer(t, &iamCalls)
	defer iam.Close()
	kp := newKeyProtectServer(t, "controller-key-secret-id")
	kpURL := kp.URL
	kp.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("projected-sa-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	kek := NewKeyProtectKEK(KeyProtectConfig{URL: kpURL, InstanceID: "inst-1", KeyID: "controller-key-secret-id", IAMTokenURL: iam.URL, ProfileID: "Profile-1", TokenFile: tokenFile})
	key, _ := NewDataKey()
	_, err := kek.Wrap(context.Background(), key, NewItemBinding("gw-1", "bk-1", "record").AAD())
	if err == nil {
		t.Fatal("wrap against a closed server must fail")
	}
	var ne net.Error
	if !errors.As(err, &ne) {
		t.Fatalf("error %q is not a net.Error", err)
	}
	for _, leak := range []string{kpURL, strings.TrimPrefix(kpURL, "http://"), "controller-key-secret-id", "inst-1", "iam-token"} {
		if strings.Contains(err.Error(), leak) {
			t.Fatalf("error %q leaks %q", err, leak)
		}
	}

	iam.Close()
	tokens := &IAMTokenSource{URL: iam.URL, ProfileID: "p", TokenFile: tokenFile}
	_, err = tokens.Token(context.Background())
	if !errors.As(err, &ne) || strings.Contains(err.Error(), strings.TrimPrefix(iam.URL, "http://")) {
		t.Fatalf("IAM error %q: want a sanitized net.Error", err)
	}
}

// A cancelled request stays matchable as context.Canceled, so it is not
// retried as a network blip.
func TestTransportErrorKeepsContextCancellation(t *testing.T) {
	err := transportError("key protect wrap", &url.Error{Op: "Post", URL: "https://kp.example/api/v2/keys/k1/actions/wrap", Err: context.Canceled})
	var ne net.Error
	if !errors.Is(err, context.Canceled) || errors.As(err, &ne) || strings.Contains(err.Error(), "kp.example") {
		t.Fatalf("error %q", err)
	}
}
