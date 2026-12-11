package gateways

import (
	"encoding/json"
	"strings"

	"github.com/openshift-online/hypershell/components/api-server/pkg/allowedpodlabels"
	"github.com/openshift-online/rh-trex-ai/components/api-server/pkg/errors"
)

// allowedPodLabelsField names the field in every rejection and log line.
const allowedPodLabelsField = "allowed_pod_labels"

// gatewayAllowedPodLabelsPatch applies a REST PATCH body's allowed_pod_labels
// list to the stored Gateway (data-model.spec.md, PLAT-DATA-45).
//
// The list is trimmed and de-duplicated (first wins) exactly as the
// deployment-wide GATEWAY_ALLOWED_POD_LABELS setting resolves, then validated
// against the same grammar when the caller may write it. An empty list clears
// the field, returning the Gateway to the deployment-wide setting: absent and
// empty mean "inherit", never "allow nothing".
//
// A caller that may not write the field is deliberately NOT validated: its value
// is stored as sent so the field policy rejects the change with 403 naming the
// field (SEC-RBAC-36), rather than handing a non-admin caller a validation
// verdict about a field it cannot write.
func gatewayAllowedPodLabelsPatch(patterns []string, mayWrite bool) (*string, *errors.ServiceError) {
	normalized := normalizeAllowedPodLabels(patterns)
	if mayWrite {
		if err := allowedpodlabels.ValidateList(normalized); err != nil {
			return nil, errors.Validation("%s: %s", allowedPodLabelsField, err.Error())
		}
	}
	return encodeAllowedPodLabels(normalized), nil
}

// normalizeAllowedPodLabels trims entries and drops blanks and duplicates,
// preserving the caller's order. A list that normalizes to nothing returns nil,
// which stores as NULL.
func normalizeAllowedPodLabels(patterns []string) []string {
	var normalized []string
	for _, entry := range patterns {
		pattern := strings.TrimSpace(entry)
		if pattern == "" {
			continue
		}
		if containsString(normalized, pattern) {
			continue
		}
		normalized = append(normalized, pattern)
	}
	return normalized
}

// encodeAllowedPodLabels stores the list as the JSON array the JSONB column
// holds, or nil for the absent field.
func encodeAllowedPodLabels(patterns []string) *string {
	if len(patterns) == 0 {
		return nil
	}
	data, err := json.Marshal(patterns)
	if err != nil {
		// A []string of pattern strings cannot fail to marshal; the guard keeps
		// the caller free of an error path that can never fire.
		return nil
	}
	encoded := string(data)
	return &encoded
}

// decodeAllowedPodLabels reads the stored JSON array. A malformed or absent
// value reads as no list, so a response never fails because of this field.
func decodeAllowedPodLabels(stored *string) []string {
	if stored == nil || *stored == "" {
		return nil
	}
	var patterns []string
	if err := json.Unmarshal([]byte(*stored), &patterns); err != nil {
		return nil
	}
	return patterns
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
