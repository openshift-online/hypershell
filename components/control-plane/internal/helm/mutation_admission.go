package helm

import (
	"fmt"
	"strconv"
	"strings"
)

// Bounds OpenShell accepts for [openshell.gateway].mutation_admission_limit_per_caller
// (openshell-core MUTATION_ADMISSION_LIMIT_PER_CALLER_RANGE, v0.1.9 and later).
const (
	MinMutationAdmissionLimitPerCaller = 1
	MaxMutationAdmissionLimitPerCaller = 1_000_000
)

// ParseMutationAdmissionLimitPerCaller parses the
// GATEWAY_MUTATION_ADMISSION_LIMIT_PER_CALLER value (OSG-CORE-20). Empty returns
// zero, which leaves the key out of the chart values. A value OpenShell would
// reject is an error, so the controller fails at startup instead of rendering a
// gateway.toml the gateway refuses to load.
func ParseMutationAdmissionLimitPerCaller(raw string) (uint32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%q is not a positive integer", raw)
	}
	if n < MinMutationAdmissionLimitPerCaller || n > MaxMutationAdmissionLimitPerCaller {
		return 0, fmt.Errorf("%d is outside %d through %d", n, MinMutationAdmissionLimitPerCaller, MaxMutationAdmissionLimitPerCaller)
	}
	return uint32(n), nil
}
