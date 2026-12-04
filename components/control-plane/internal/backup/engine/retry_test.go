package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/openshift-online/hypershell/components/control-plane/internal/backup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestIsTransient(t *testing.T) {
	cases := map[string]struct {
		err  error
		want bool
	}{
		"grpc unavailable":       {fmt.Errorf("restore clients: %w", status.Error(codes.Unavailable, "down")), true},
		"grpc deadline":          {status.Error(codes.DeadlineExceeded, "slow"), true},
		"grpc failed precond":    {status.Error(codes.FailedPrecondition, "not restoring"), false},
		"grpc invalid argument":  {status.Error(codes.InvalidArgument, "bad"), false},
		"kube server timeout":    {apierrors.NewServerTimeout(schema.GroupResource{Resource: "secrets"}, "create", 1), true},
		"kube too many requests": {apierrors.NewTooManyRequests("slow down", 1), true},
		"kube forbidden":         {apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "x", errors.New("no")), false},
		"connection refused":     {fmt.Errorf("dial: %w", syscall.ECONNREFUSED), true},
		"http 503":               {errors.New("backup store GET k: status 503"), true},
		"keycloak 502":           {errors.New("create client returned 502: bad gateway"), true},
		"http 404":               {errors.New("create client returned 404: missing"), false},
		"integrity":              {fmt.Errorf("item database: %w", backup.ErrIntegrity), false},
		"kek denied":             {fmt.Errorf("unwrap: %w", backup.ErrKEKDenied), false},
		"verification":           {&verifyError{check: "decode", err: errors.New("x")}, false},
		"canceled":               {context.Canceled, false},
		"plain":                  {errors.New("the backup has no gateway client"), false},
	}
	for name, c := range cases {
		if got := isTransient(c.err); got != c.want {
			t.Errorf("%s: isTransient = %v, want %v", name, got, c.want)
		}
	}
}

// A transient failure of a restore step is retried with backoff and the
// restore still succeeds.
func TestRestoreStepRetriesTransientErrors(t *testing.T) {
	h := backedUpAndDeleted(t)
	h.db.loadErrs = []error{status.Error(codes.Unavailable, "database server restarting"), errors.New("status 503")}
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	if r := h.restores.last(); r.GetPhase() != RestorePhaseSucceeded {
		t.Fatalf("restore = %s %q, want Succeeded after retries", r.GetPhase(), r.GetMessage())
	}
	if h.db.loadCalls != 3 {
		t.Fatalf("Load calls = %d, want 3", h.db.loadCalls)
	}
}

// An integrity error fails the step at once, without retries.
func TestRestoreStepFailsAtOnceOnIntegrityError(t *testing.T) {
	h := backedUpAndDeleted(t)
	h.db.loadErr = fmt.Errorf("row count of table sandboxes: %w", backup.ErrIntegrity)
	e := h.restoreEngine(testClusterA)
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "restore failed at database") {
		t.Fatalf("restore = %s %q, want Failed at the database step", r.GetPhase(), r.GetMessage())
	}
	if h.db.loadCalls != 1 {
		t.Fatalf("Load calls = %d, want 1", h.db.loadCalls)
	}
}

// A transient failure that outlasts the step deadline fails the step.
func TestRestoreStepFailsWhenTransientErrorsOutlastTheDeadline(t *testing.T) {
	h := backedUpAndDeleted(t)
	h.db.loadErr = status.Error(codes.Unavailable, "database server down")
	e := h.restoreEngine(testClusterA)
	e.Settings.StepTimeout = 50 * time.Millisecond
	if err := e.Handle(t.Context(), restoreEvent()); err != nil {
		t.Fatal(err)
	}
	r := h.restores.last()
	if r.GetPhase() != RestorePhaseFailed || !strings.Contains(r.GetMessage(), "still failing after") {
		t.Fatalf("restore = %s %q, want Failed after the step deadline", r.GetPhase(), r.GetMessage())
	}
	if h.db.loadCalls < 2 {
		t.Fatalf("Load calls = %d, want retries", h.db.loadCalls)
	}
}

// A Key Protect network blip is retried: the sanitized error is still a
// net.Error (GTW-BKP-11 "Restart"). Nothing listens on port 1, so the token
// exchange is refused.
func TestIsTransientKeyProtectNetworkError(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("projected-sa-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	kek := backup.NewKeyProtectKEK(backup.KeyProtectConfig{
		URL: "http://127.0.0.1:1", InstanceID: "inst", KeyID: "k1", IAMTokenURL: "http://127.0.0.1:1/identity/token", ProfileID: "p", TokenFile: tokenFile,
	})
	_, err := kek.Unwrap(context.Background(), "wrapped", nil)
	if err == nil {
		t.Fatal("unwrap must fail")
	}
	if !isTransient(err) {
		t.Fatalf("a Key Protect network error must be transient: %v", err)
	}
	if strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("error leaks the endpoint: %v", err)
	}
}
