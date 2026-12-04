package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"regexp"
	"syscall"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Restore step retries (GTW-BKP-11). A step that fails with a transient error
// (a network error, an HTTP 5xx, a gRPC Unavailable, a Kubernetes server
// timeout) is retried with exponential backoff until the step deadline; an
// integrity or other permanent error fails the step at once.
const (
	defaultStepTimeout = 5 * time.Minute
	maxStepBackoff     = 30 * time.Second
)

// httpServerError matches the "status 503" and "returned 502" forms the
// HTTP adapters (backup store, Key Protect, Keycloak) put in their errors.
var httpServerError = regexp.MustCompile(`\b(status|returned) 5\d\d\b`)

// isTransient reports whether err may succeed when the step runs again.
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	var ve *verifyError
	if errors.Is(err, backup.ErrIntegrity) || errors.Is(err, backup.ErrKEKDenied) || errors.As(err, &ve) {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if st, ok := status.FromError(err); ok && st.Code() != codes.Unknown && st.Code() != codes.OK {
		switch st.Code() {
		case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Aborted:
			return true
		}
		return false
	}
	if apierrors.IsServerTimeout(err) || apierrors.IsTimeout(err) || apierrors.IsTooManyRequests(err) ||
		apierrors.IsServiceUnavailable(err) || apierrors.IsInternalError(err) || apierrors.IsUnexpectedServerError(err) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return httpServerError.MatchString(err.Error())
}

// retryStep runs step until it succeeds, fails with a permanent error, or the
// step deadline passes. When ctx ends it returns ctx's error, so the caller
// leaves the restore to resume after a restart instead of failing it.
func (e *RestoreEngine) retryStep(ctx context.Context, name string, step func() error) error {
	timeout := e.Settings.stepTimeout()
	deadline := e.Settings.now().Add(timeout)
	backoff := e.Settings.pollInterval()
	for attempt := 1; ; attempt++ {
		err := step()
		if err == nil {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !isTransient(err) {
			return err
		}
		if !e.Settings.now().Before(deadline) {
			return fmt.Errorf("%w (still failing after %d attempts in %s)", err, attempt, timeout)
		}
		slog.WarnContext(ctx, "Restore step failed with a transient error; retrying",
			"step", name, "attempt", attempt, "backoff", backoff, "error", err)
		if err := sleep(ctx, backoff); err != nil {
			return err
		}
		backoff = min(backoff*2, maxStepBackoff)
	}
}
