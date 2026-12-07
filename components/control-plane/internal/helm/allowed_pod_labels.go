package helm

import (
	"github.com/openshift-online/hypershell/components/api-server/pkg/allowedpodlabels"
)

// ParseAllowedPodLabels parses GATEWAY_ALLOWED_POD_LABELS: a comma-separated
// list of the Pod label keys, or `<prefix>/*` patterns, an administrator allows
// gateway clients to set on their sandbox Pods. Blank entries and duplicates are
// ignored, matching the deployment's other comma-separated settings. An empty
// result means the setting allows nothing, which is also the unset behavior, so
// the rendered gateway configuration carries no allowed Pod labels at all.
//
// The grammar lives in components/api-server/pkg/allowedpodlabels so the API
// server, which validates a Gateway's own allowed_pod_labels field, accepts
// exactly what this control-plane setting accepts (PLAT-DATA-37, OSG-CORE-21).
func ParseAllowedPodLabels(raw string) ([]string, error) {
	return allowedpodlabels.Parse(raw)
}

// validateAllowedPodLabels rejects a pattern that is neither a Kubernetes
// qualified label name nor a `<DNS-1123 subdomain>/*` prefix. The same rule
// validates the operator trust configuration (OSG-OPWS-08), the deployment-wide
// setting, and a Gateway's own allowed_pod_labels list, so an administrator sees
// one vocabulary.
func validateAllowedPodLabels(labels []string) error {
	return allowedpodlabels.Validate(labels)
}
