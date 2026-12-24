package gateways

import (
	"crypto/x509"
	"encoding/pem"
	"strings"

	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

const maxAdditionalCABundleBytes = 256 * 1024

const certificateBeginMarker = "-----BEGIN CERTIFICATE-----"

// validateAdditionalCABundle validates the user-supplied PEM bundle: only
// complete CERTIFICATE blocks that each hold a parseable X.509 certificate, and
// no key material. A block that does not parse would otherwise be stored and
// fail the gateway when its trust is reconciled. OpenShell accepts self-signed
// destination CAs, so this does not check validity dates, CA constraints or
// signatures. Errors never echo the bundle contents.
func validateAdditionalCABundle(bundle *string) *errors.ServiceError {
	if bundle == nil || *bundle == "" {
		return nil
	}
	if len(*bundle) > maxAdditionalCABundleBytes {
		return errors.Validation("additional_ca_bundle must not exceed 256 KiB")
	}
	if strings.TrimSpace(*bundle) == "" {
		return errors.Validation("additional_ca_bundle must contain at least one PEM certificate block")
	}
	if strings.Contains(*bundle, "PRIVATE KEY") {
		return errors.Validation("additional_ca_bundle must not contain private key material")
	}

	remaining := *bundle
	for {
		begin := strings.Index(remaining, "-----BEGIN")
		if begin == -1 {
			break
		}
		if !strings.HasPrefix(remaining[begin:], certificateBeginMarker) {
			return errors.Validation("additional_ca_bundle may contain only CERTIFICATE PEM blocks")
		}
		remaining = remaining[begin+len(certificateBeginMarker):]
	}

	// pem.Decode silently skips malformed blocks, so compare the decoded blocks
	// with the BEGIN markers to catch the ones it dropped.
	rest := []byte(*bundle)
	certificates := 0
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		certificates++
		// PEM headers are not part of a certificate block, and Go's certificate
		// pool ignores blocks that carry them.
		if len(block.Headers) != 0 {
			return errors.Validation("additional_ca_bundle certificate %d must not have PEM headers", certificates)
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return errors.Validation("additional_ca_bundle certificate %d is not a valid X.509 certificate", certificates)
		}
	}
	if certificates == 0 || certificates != strings.Count(*bundle, certificateBeginMarker) {
		return errors.Validation("additional_ca_bundle must contain complete PEM certificate blocks")
	}
	return nil
}
