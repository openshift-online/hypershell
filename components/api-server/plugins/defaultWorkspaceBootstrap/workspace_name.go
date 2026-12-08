package defaultWorkspaceBootstrap

import (
	"fmt"
	"regexp"
	"strings"
)

// ReservedWorkspaceName is the gateway's reserved default workspace. An
// automation identity never creates or claims it through the workspace creator
// grant (GTW-ACC-17); the one-shot bootstrap owns it (GTW-BOOT-03).
const ReservedWorkspaceName = "default"

// WorkspaceNameMaxLength is OpenShell's routable-name limit. It is also the
// operator-mode namespace limit, so it bounds a workspace name in every
// workspace mode the gateway supports.
const WorkspaceNameMaxLength = 19

// workspaceNamePattern is the DNS-1123 label grammar OpenShell applies to a
// workspace name.
var workspaceNamePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// ValidateWorkspaceName enforces the workspace name grammar an automation
// identity may create (GTW-ACC-17). It runs in the API server before any gateway
// call, so a name the gateway would reject is a 400 rather than a gateway
// failure.
func ValidateWorkspaceName(name string) error {
	if name == "" {
		return fmt.Errorf("workspace name is required")
	}
	if len(name) > WorkspaceNameMaxLength {
		return fmt.Errorf("workspace name must be at most %d characters", WorkspaceNameMaxLength)
	}
	if !workspaceNamePattern.MatchString(name) {
		return fmt.Errorf("workspace name must be a lowercase DNS-1123 label (letters, digits, and hyphens, starting and ending alphanumeric)")
	}
	if strings.EqualFold(name, ReservedWorkspaceName) {
		return fmt.Errorf("workspace name %q is reserved", ReservedWorkspaceName)
	}
	return nil
}
