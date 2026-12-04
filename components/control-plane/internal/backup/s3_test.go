package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeS3 is a minimal path-style S3 server that verifies SigV4 header
// signatures against the credentials it currently accepts.
type fakeS3 struct {
	mu      sync.Mutex
	t       *testing.T
	bucket  string
	creds   s3Credentials
	objects map[string][]byte
	pageMax int
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	ts, err := time.Parse(sigV4TimeFormat, r.Header.Get("X-Amz-Date"))
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	headers := map[string]string{
		"host":                 r.Host,
		"x-amz-date":           r.Header.Get("X-Amz-Date"),
		"x-amz-content-sha256": r.Header.Get("X-Amz-Content-Sha256"),
	}
	want := authorizationHeader(f.creds, ts, "us-test-1", r.Method, r.URL.EscapedPath(), r.URL.Query(), headers, r.Header.Get("X-Amz-Content-Sha256"))
	if r.Header.Get("Authorization") != want || (len(body) > 0 && SHA256Hex(body) != r.Header.Get("X-Amz-Content-Sha256")) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<Error><Code>SignatureDoesNotMatch</Code></Error>")
		return
	}
	prefix := "/" + f.bucket
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		f.list(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefix+"/")
	switch r.Method {
	case http.MethodPut:
		f.objects[key] = body
	case http.MethodGet, http.MethodHead:
		data, ok := f.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	case http.MethodDelete:
		if _, ok := f.objects[key]; !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeS3) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var keys []string
	for k := range f.objects {
		if strings.HasPrefix(k, q.Get("prefix")) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	start := 0
	if tok := q.Get("continuation-token"); tok != "" {
		_, _ = fmt.Sscan(tok, &start)
	}
	end := start + f.pageMax
	truncated := end < len(keys)
	if !truncated {
		end = len(keys)
	}
	var b strings.Builder
	b.WriteString("<ListBucketResult>")
	for _, k := range keys[start:end] {
		b.WriteString("<Contents><Key>" + k + "</Key></Contents>")
	}
	fmt.Fprintf(&b, "<IsTruncated>%t</IsTruncated>", truncated)
	if truncated {
		fmt.Fprintf(&b, "<NextContinuationToken>%d</NextContinuationToken>", end)
	}
	b.WriteString("</ListBucketResult>")
	_, _ = io.WriteString(w, b.String())
}

func writeCreds(t *testing.T, dir string, c s3Credentials) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, StoreAccessKeyIDFile), []byte(c.accessKeyID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StoreSecretAccessKeyFile), []byte(c.secretAccessKey), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestS3StoreRoundTrip(t *testing.T) {
	creds := s3Credentials{accessKeyID: "AK1", secretAccessKey: "SK1"}
	f := &fakeS3{t: t, bucket: "backups", creds: creds, objects: map[string][]byte{}, pageMax: 2}
	srv := httptest.NewServer(f)
	defer srv.Close()
	dir := t.TempDir()
	writeCreds(t, dir, creds)
	s, err := NewS3Store(srv.URL, "us-test-1", "backups", dir, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	key := "gateways/g1/b1/items/record.enc"
	if err := s.Put(ctx, key, []byte("ciphertext")); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, err := s.Get(ctx, key)
	if err != nil || string(got) != "ciphertext" {
		t.Fatalf("get: %q %v", got, err)
	}
	info, err := s.Head(ctx, key)
	if err != nil || info.Size != int64(len("ciphertext")) {
		t.Fatalf("head: %+v %v", info, err)
	}
	if _, err := s.Get(ctx, "missing"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	if _, err := s.Head(ctx, "missing"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("head missing: %v", err)
	}
	for i := 0; i < 4; i++ {
		if err := s.Put(ctx, fmt.Sprintf("gateways/g1/b1/items/x%d.enc", i), []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Put(ctx, "gateways/g2/other", []byte("x"))
	keys, err := s.List(ctx, "gateways/g1/")
	if err != nil || len(keys) != 5 {
		t.Fatalf("list: %v %v", keys, err)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatalf("delete absent: %v", err)
	}

	// Rotation: the server accepts only the new credential; the store must
	// re-read the mounted files and keep working without a restart.
	rotated := s3Credentials{accessKeyID: "AK2", secretAccessKey: "SK2"}
	f.mu.Lock()
	f.creds = rotated
	f.mu.Unlock()
	err = s.Put(ctx, "k", []byte("v"))
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "SK1") {
		t.Fatalf("expected 403 before rotation, got %v", err)
	}
	writeCreds(t, dir, rotated)
	if err := s.Put(ctx, "k", []byte("v")); err != nil {
		t.Fatalf("put after rotation: %v", err)
	}
}

func TestS3PresignScope(t *testing.T) {
	dir := t.TempDir()
	writeCreds(t, dir, s3Credentials{accessKeyID: "AK", secretAccessKey: "SK"})
	s, err := NewS3Store("https://s3.example.test", "us-test-1", "b", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) }
	ctx := context.Background()
	raw, err := s.PresignPut(ctx, "gateways/g/b/items/provider-secrets.enc", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/b/gateways/g/b/items/provider-secrets.enc" || u.Query().Get("X-Amz-Expires") != "600" ||
		u.Query().Get("X-Amz-SignedHeaders") != "host" || u.Query().Get("X-Amz-Signature") == "" || strings.Contains(raw, "SK") {
		t.Fatalf("unexpected presigned URL %s", raw)
	}
	get, _ := s.PresignGet(ctx, "gateways/g/b/items/provider-secrets.enc", 10*time.Minute)
	if get == raw {
		t.Fatal("GET and PUT presigned URLs must differ")
	}
	if _, err := s.PresignGet(ctx, "k", 16*time.Minute); err == nil {
		t.Fatal("expected ttl above 15 minutes to be rejected")
	}
	if _, err := s.PresignGet(ctx, "k", 0); err == nil {
		t.Fatal("expected zero ttl to be rejected")
	}
}
