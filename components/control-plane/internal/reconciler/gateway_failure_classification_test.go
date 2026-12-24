package reconciler

import (
	"errors"
	"fmt"
	"testing"

	"github.com/openshift-online/hypershell/components/control-plane/internal/gateway"
)

// TestClassifyGatewayReconcileFailure guards the provisioning handler's
// failure classification (the convergence action after a failed
// gateway.ReconcileGateway pass): only an error carrying the in-flight
// dedicated-certificate issuance sentinel classifies as
// reconcileFailureCertificateIssuing, the one class the Handle path treats as
// retryable WITHOUT recording a failed phase - the gateway stays at
// Provisioning while cert-manager issues the certificate (OSG-ROUT-12.08).
// Handle's per-class mapping is:
//
//	reconcileFailureCertificateIssuing -> retryable outcome (dependency_not_ready), phase untouched
//	reconcileFailureInvalidConfig      -> failed outcome (invalid_config), phase Failed with the validation reason
//	reconcileFailureGeneric            -> failed outcome (unknown), phase Failed
func TestClassifyGatewayReconcileFailure(t *testing.T) {
	renderErr := &gateway.ConfigValidationError{Err: errors.New("invalid interceptor registration")}
	for name, tc := range map[string]struct {
		err  error
		want gatewayReconcileFailure
	}{
		"in-flight certificate issuance stays retryable": {
			// The real reconcile path returns the sentinel wrapped in the wait
			// context; classification must hold through wrapping.
			err:  fmt.Errorf("reconcile gateway gw: wait for external TLS secret in openshell-ns: %w", gateway.ErrExternalCertificateIssuing),
			want: reconcileFailureCertificateIssuing,
		},
		"a bounded-window issuance failure is NOT in flight": {
			err:  fmt.Errorf("reconcile gateway gw: wait for external TLS secret in openshell-ns: %w", gateway.ErrExternalCertificateNotIssued),
			want: reconcileFailureGeneric,
		},
		"invalid generated configuration": {
			err:  fmt.Errorf("reconcile gateway gw: %w", renderErr),
			want: reconcileFailureInvalidConfig,
		},
		"any other failure": {
			err:  errors.New("reconcile gateway gw: helm install failed"),
			want: reconcileFailureGeneric,
		},
		"nil": {
			err:  nil,
			want: reconcileFailureGeneric,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := classifyGatewayReconcileFailure(tc.err); got != tc.want {
				t.Errorf("classifyGatewayReconcileFailure(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
