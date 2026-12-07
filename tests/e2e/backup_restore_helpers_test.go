package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestParseServiceURL(t *testing.T) {
	cases := []struct {
		raw  string
		want serviceRef
	}{
		{"http://s3.backup-store.svc.cluster.local:9000", serviceRef{Namespace: "backup-store", Name: "s3", Port: 9000}},
		{"https://openshell-gateway-vault.openshell-vault.svc:8200", serviceRef{Namespace: "openshell-vault", Name: "openshell-gateway-vault", Port: 8200}},
		{"http://s3.backup-store.svc", serviceRef{Namespace: "backup-store", Name: "s3", Port: 80}},
		{"tcp://postgres.external-cloud-db.svc.cluster.local:5432", serviceRef{Namespace: "external-cloud-db", Name: "postgres", Port: 5432}},
	}
	for _, tc := range cases {
		got, err := parseServiceURL(tc.raw)
		if err != nil {
			t.Fatalf("parseServiceURL(%q): %v", tc.raw, err)
		}
		if got != tc.want {
			t.Errorf("parseServiceURL(%q) = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
	for _, raw := range []string{"https://s3.us-east.cloud-object-storage.appdomain.cloud", "http://10.0.0.1:9000", "not a url"} {
		if _, err := parseServiceURL(raw); err == nil {
			t.Errorf("parseServiceURL(%q) accepted a non-service URL", raw)
		}
	}
}

func TestCorruptCiphertextKeepsSizeAndChangesBytes(t *testing.T) {
	original := []byte("0123456789abcdef")
	keep := append([]byte(nil), original...)
	corrupted := corruptCiphertext(original)
	if len(corrupted) != len(original) {
		t.Fatalf("corrupted size %d, want %d", len(corrupted), len(original))
	}
	if bytes.Equal(corrupted, original) {
		t.Fatal("corrupted object equals the original")
	}
	if !bytes.Equal(original, keep) {
		t.Fatal("corruptCiphertext modified its input")
	}
	if got := corruptCiphertext(nil); len(got) != 0 {
		t.Fatalf("corrupting an empty object returned %d bytes", len(got))
	}
}

func TestS3EscapePath(t *testing.T) {
	got := s3EscapePath("/hypershell-backups/gateways/2a b/items/database.enc")
	want := "/hypershell-backups/gateways/2a%20b/items/database.enc"
	if got != want {
		t.Fatalf("s3EscapePath = %q, want %q", got, want)
	}
}

func TestSigV4AuthorizationShape(t *testing.T) {
	at := time.Date(2026, 12, 4, 7, 0, 0, 0, time.UTC)
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	date, auth := sigV4Authorization("GET", "/bucket/key", "127.0.0.1:9000", emptyHash, "us-east-1", "AKID", "secret", at)
	if date != "20261204T070000Z" {
		t.Fatalf("x-amz-date = %q", date)
	}
	prefix := "AWS4-HMAC-SHA256 Credential=AKID/20261204/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature="
	if !strings.HasPrefix(auth, prefix) {
		t.Fatalf("authorization = %q, want prefix %q", auth, prefix)
	}
	if sig := strings.TrimPrefix(auth, prefix); len(sig) != 64 {
		t.Fatalf("signature %q is not 32 hex bytes", sig)
	}
	_, other := sigV4Authorization("GET", "/bucket/key", "127.0.0.1:9000", emptyHash, "us-east-1", "AKID", "other", at)
	if other == auth {
		t.Fatal("the signature does not depend on the secret key")
	}
	_, put := sigV4Authorization("PUT", "/bucket/key", "127.0.0.1:9000", emptyHash, "us-east-1", "AKID", "secret", at)
	if put == auth {
		t.Fatal("the signature does not depend on the method")
	}
}

func TestGatewayDatabaseNameMatchesControlPlane(t *testing.T) {
	if got := gatewayDatabaseName("2AbC"); got != "gw_2abc" {
		t.Fatalf("gatewayDatabaseName = %q, want gw_2abc", got)
	}
}

func TestGatewayBackupRestoreStepIsLongOnly(t *testing.T) {
	s := &E2ESuite{mode: modeShort}
	found := false
	for _, step := range s.p2ParallelSteps() {
		if step.name != "P2.14-gateway-backup-restore" {
			continue
		}
		found = true
		if step.tag != tagLong {
			t.Fatalf("P2.14 tag = %q, want %q", step.tag, tagLong)
		}
	}
	if !found {
		t.Fatal("P2.14-gateway-backup-restore is not registered")
	}
	planned := false
	for _, step := range plannedReportSteps() {
		if step.StepID == "P2.14" && step.Name == "gateway-backup-restore" {
			planned = true
		}
	}
	if !planned {
		t.Fatal("P2.14 is missing from the planned report steps")
	}
}
