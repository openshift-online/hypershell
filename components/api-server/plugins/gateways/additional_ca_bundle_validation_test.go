package gateways

import (
	"encoding/json"
	"strings"
	"testing"
)

// testAdditionalCACertificate is a real self-signed CA; its key was discarded.
const testAdditionalCACertificate = `-----BEGIN CERTIFICATE-----
MIIBKjCB0gIJAJtBqmEfPb1DMAoGCCqGSM49BAMCMB0xGzAZBgNVBAMMEmh5cGVy
c2hlbGwtdGVzdC1jYTAgFw0yNjEyMjQwODEyMTZaGA8yMTI2MTEzMDA4MTIxNlow
HTEbMBkGA1UEAwwSaHlwZXJzaGVsbC10ZXN0LWNhMFkwEwYHKoZIzj0CAQYIKoZI
zj0DAQcDQgAEMqqObpd68I0v+jVeCmR6FOjzVOvQD+olLHdusApdUMyKsJQw9d+9
ye0YRy4aPCmzOmXXzevH604CTHqQmKynajAKBggqhkjOPQQDAgNHADBEAiAQDeAd
8nIkCdako95TFX5Jh/P6PooKtA/g1msuY9UesQIgWqsH2sCR+aN3t3saYTjda0lQ
nMPDjNFQ3UCT4vmOylM=
-----END CERTIFICATE-----`

func TestGatewayPatchRequestAdditionalCABundleNullClearsBundle(t *testing.T) {
	var patch gatewayPatchRequest
	if err := json.Unmarshal([]byte(`{"additional_ca_bundle":null}`), &patch); err != nil {
		t.Fatalf("unmarshal patch: %v", err)
	}
	if !patch.additionalCABundleSet {
		t.Fatal("additional_ca_bundle should be marked set when JSON null is supplied")
	}
	if patch.AdditionalCABundle == nil || *patch.AdditionalCABundle != "" {
		t.Fatalf("AdditionalCaBundle = %v, want pointer to empty string", patch.AdditionalCABundle)
	}

	if err := json.Unmarshal([]byte(`{"name":"renamed"}`), &patch); err != nil {
		t.Fatalf("unmarshal patch without bundle: %v", err)
	}
	if patch.additionalCABundleSet {
		t.Fatal("additional_ca_bundle should not be marked set when omitted")
	}
}

func TestValidateAdditionalCABundle(t *testing.T) {
	tooLarge := testAdditionalCACertificate + strings.Repeat("x", maxAdditionalCABundleBytes)
	notACertificate := certificateBeginMarker + "\nbm90LWEtY2VydA==\n-----END CERTIFICATE-----"
	privateKey := "-----BEGIN PRIVATE KEY-----\nnot-a-key\n-----END PRIVATE KEY-----"

	tests := []struct {
		name       string
		bundle     string
		wantReason string
	}{
		{name: "valid single certificate", bundle: testAdditionalCACertificate},
		{name: "valid multiple certificates", bundle: testAdditionalCACertificate + "\n" + testAdditionalCACertificate},
		{name: "empty removes bundle", bundle: ""},
		{name: "whitespace only", bundle: " \n\t ", wantReason: "must contain at least one PEM certificate block"},
		{name: "DER without PEM", bundle: "0\x82\x03\x010\x82", wantReason: "must contain complete PEM certificate blocks"},
		{name: "private key", bundle: testAdditionalCACertificate + "\n" + privateKey, wantReason: "must not contain private key material"},
		{name: "mixed PEM blocks", bundle: testAdditionalCACertificate + "\n-----BEGIN PUBLIC KEY-----\ndata\n-----END PUBLIC KEY-----", wantReason: "may contain only CERTIFICATE PEM blocks"},
		{name: "Windows line endings", bundle: strings.ReplaceAll(testAdditionalCACertificate, "\n", "\r\n")},
		{name: "comments around certificates", bundle: "# corporate root\n" + testAdditionalCACertificate + "\n# end\n"},
		{name: "base64 that is not a certificate", bundle: notACertificate, wantReason: "certificate 1 is not a valid X.509 certificate"},
		{name: "valid certificate then invalid one", bundle: testAdditionalCACertificate + "\n" + notACertificate, wantReason: "certificate 2 is not a valid X.509 certificate"},
		{name: "block that is not base64", bundle: testAdditionalCACertificate + "\n" + certificateBeginMarker + "\n!!!!\n-----END CERTIFICATE-----\n", wantReason: "must contain complete PEM certificate blocks"},
		{name: "certificate without end marker", bundle: testAdditionalCACertificate + "\n" + certificateBeginMarker + "\nbm90LWEtY2VydA==\n", wantReason: "must contain complete PEM certificate blocks"},
		{name: "PEM headers", bundle: strings.Replace(testAdditionalCACertificate, certificateBeginMarker+"\n", certificateBeginMarker+"\nComment: x\n\n", 1), wantReason: "certificate 1 must not have PEM headers"},
		{name: "too large", bundle: tooLarge, wantReason: "must not exceed 256 KiB"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bundle := tc.bundle
			err := validateAdditionalCABundle(&bundle)
			if tc.wantReason == "" {
				if err != nil {
					t.Fatalf("validateAdditionalCABundle() error = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("validateAdditionalCABundle() error = nil")
			}
			if !strings.Contains(err.Error(), "additional_ca_bundle") || !strings.Contains(err.Error(), tc.wantReason) {
				t.Errorf("validation error = %q, want field and reason %q", err.Error(), tc.wantReason)
			}
			if strings.Contains(err.Error(), tc.bundle) || strings.Contains(err.Error(), "not-a-key") || strings.Contains(err.Error(), "bm90LWEtY2VydA") {
				t.Errorf("validation error must not echo bundle contents: %q", err.Error())
			}
		})
	}
}
