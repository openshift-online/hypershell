package helm

import (
	"fmt"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// ParseAllowedPodLabels parses GATEWAY_ALLOWED_POD_LABELS: a comma-separated
// list of the Pod label keys, or `<prefix>/*` patterns, an administrator allows
// gateway clients to set on their sandbox Pods. Blank entries and duplicates are
// ignored, matching the deployment's other comma-separated settings. An empty
// result means the setting allows nothing, which is also the unset behavior, so
// the rendered gateway configuration carries no allowed Pod labels at all.
func ParseAllowedPodLabels(raw string) ([]string, error) {
	var labels []string
	for _, entry := range strings.Split(raw, ",") {
		label := strings.TrimSpace(entry)
		if label == "" || slices.Contains(labels, label) {
			continue
		}
		labels = append(labels, label)
	}
	if err := validateAllowedPodLabels(labels); err != nil {
		return nil, err
	}
	return labels, nil
}

// mergeAllowedPodLabels is the effective sandbox Pod label allowlist for a
// gateway: the deployment-wide setting for every workspace mode, plus an
// operator gateway's own trust configuration (OSG-CORE-21, OSG-OPWS-08). Both
// are administrator-owned, so neither narrows the other.
func mergeAllowedPodLabels(workspaceMode string, deploymentWide []string, operatorWorkspace *OperatorWorkspaceConfig) []string {
	allowed := slices.Clone(deploymentWide)
	if workspaceMode != "operator" || operatorWorkspace == nil {
		return allowed
	}
	for _, label := range operatorWorkspace.AllowedPodLabels {
		if !slices.Contains(allowed, label) {
			allowed = append(allowed, label)
		}
	}
	return allowed
}

// validateAllowedPodLabels rejects a pattern that is neither a Kubernetes
// qualified label name nor a `<DNS-1123 subdomain>/*` prefix. The same rule
// validates the operator trust configuration (OSG-OPWS-08) and the
// deployment-wide setting, so an administrator sees one vocabulary.
func validateAllowedPodLabels(labels []string) error {
	for _, label := range labels {
		name := strings.TrimSuffix(label, "/*")
		if strings.HasSuffix(label, "/*") {
			if len(validation.IsDNS1123Subdomain(name)) != 0 {
				return fmt.Errorf("invalid Pod label prefix %q", label)
			}
		} else if len(validation.IsQualifiedName(label)) != 0 {
			return fmt.Errorf("invalid Pod label %q", label)
		}
	}
	return nil
}
