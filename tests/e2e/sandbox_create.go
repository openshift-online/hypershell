package e2e

import (
	"strings"
	"testing"
	"time"
)

// sandboxAlreadyExists reports whether `sandbox create` output says the
// sandbox is already there, so a retried create counts as done instead of as a
// failure.
func sandboxAlreadyExists(output string) bool {
	lower := strings.ToLower(stripANSI(output))
	for _, marker := range []string{"already exists", "alreadyexists"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// memberAddAlreadyDone reports whether `workspace member add` output says the
// subject is already a member, which counts as success.
func memberAddAlreadyDone(output string) bool {
	lower := strings.ToLower(stripANSI(output))
	return strings.Contains(lower, "already") || strings.Contains(lower, "exists")
}

// sandboxListed reports whether `sandbox list --names` output names name.
func sandboxListed(output, name string) bool {
	for _, line := range strings.Split(stripANSI(output), "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

// createSandboxUntilAccepted runs `sandbox create` as local until the gateway
// accepts it, reports that the sandbox already exists, or lists it. A newly
// created gateway can drop or refuse the first call, and a grant or workspace
// membership can take effect on the gateway a little after HyperShell answers.
// A single failed create would leave the caller waiting for a pod that never
// comes, so the create is retried within timeout. It returns the last CLI
// output; when no attempt is accepted it logs that output and returns, so the
// caller's pod wait reports the failure with it.
func (s *E2ESuite) createSandboxUntilAccepted(t *testing.T, local, name string, timeout time.Duration) string {
	t.Helper()
	var last string
	err := pollNoCtx(timeout, 5*time.Second, func() bool {
		out, err := s.cli(t, local, sandboxCLISteps("create", name, s.sandboxImage)[0]...)
		last = out
		if err == nil || sandboxAlreadyExists(out) {
			return true
		}
		// The create can reach the gateway and still return an error, for
		// example when the route times out while the sandbox starts.
		if listed, listErr := s.cli(t, local, "sandbox", "list", "--names"); listErr == nil && sandboxListed(listed, name) {
			return true
		}
		s.Logf("sandbox create %s as %s was not accepted (retrying): %v\n%s", name, local, err, out)
		return false
	})
	if err != nil {
		s.Logf("sandbox create %s as %s was not accepted within %s (the pod wait decides): %s", name, local, timeout, last)
	}
	return last
}

// addWorkspaceMemberUntilAccepted adds subject to workspace with role as the
// gateway admin local, and retries until the gateway accepts the add or
// reports the member already exists. A newly created gateway answers its first
// AddMember calls slowly, so a single attempt can time out at the route.
func (s *E2ESuite) addWorkspaceMemberUntilAccepted(t *testing.T, local, workspace, subject, role string, timeout time.Duration) {
	t.Helper()
	var last string
	var lastErr error
	err := pollNoCtx(timeout, 5*time.Second, func() bool {
		out, err := s.cli(t, local, "workspace", "member", "add", "--workspace", workspace, "--subject", subject, "--role", role)
		last, lastErr = out, err
		if err == nil || memberAddAlreadyDone(out) {
			return true
		}
		s.Logf("workspace member add to %s was not accepted (retrying): %v\n%s", workspace, err, out)
		return false
	})
	s.Require().NoErrorf(err, "add member to workspace %s within %s (last error: %v, output: %s)", workspace, timeout, lastErr, last)
}
