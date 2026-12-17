package helm

import (
	"fmt"
	"strconv"
	"strings"
)

// DefaultEnableSandboxUpdates is HyperShell's fleet default when
// GATEWAY_ENABLE_SANDBOX_UPDATES is unset: OpenShell's stopped-sandbox updates
// are on (OSG-CORE-23).
const DefaultEnableSandboxUpdates = true

// ParseEnableSandboxUpdates parses GATEWAY_ENABLE_SANDBOX_UPDATES (OSG-CORE-23).
// Empty returns DefaultEnableSandboxUpdates. Anything strconv.ParseBool does not
// accept is an error, so a typo fails controller startup instead of silently
// flipping the setting.
func ParseEnableSandboxUpdates(raw string) (bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultEnableSandboxUpdates, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%q is not a boolean", raw)
	}
	return v, nil
}
