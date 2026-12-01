package helm

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// RenderedSettingsHashAnnotation records, on the gateway pod template, the hash
// of the deployment-owned settings the rendered gateway configuration is built
// from: the deployment-wide sandbox Pod label allowlist every workspace mode
// gets (OSG-CORE-21) and, for an operator gateway, its administrator operator
// trust configuration (OSG-OPWS-02/03/08). A settings change changes it, which
// rolls the pods; the control plane also compares it with the current settings
// to reopen the gateway generation gate for a converged gateway, which no
// desired-state change would otherwise do (OSG-OPWS-03.02).
const RenderedSettingsHashAnnotation = "hypershell.redhat.io/rendered-settings-hash"

// RenderedSettings are the deployment-owned settings a gateway's rendered
// configuration is built from, for that gateway's workspace mode. They are
// control-plane deployment configuration, not gateway desired state: no gateway
// write can set them, so changing one never advances a gateway's generation.
type RenderedSettings struct {
	// AllowedPodLabels is the effective sandbox Pod label allowlist rendered for
	// the gateway: the deployment-wide setting, unioned with an operator
	// gateway's own trust configuration. Empty renders nothing, which leaves the
	// driver default of no client-settable Pod labels.
	AllowedPodLabels []string
	// Operator is the administrator operator trust configuration rendered for an
	// operator gateway. Nil on a gateway that renders none.
	Operator *OperatorSettings
}

// RenderedSettingsFor returns the settings a gateway in the given workspace mode
// is rendered from. Fields that apply to other modes are left out, so a managed
// gateway's settings never change because an operator setting did, and vice
// versa (OSG-OPWS-03.01).
func RenderedSettingsFor(workspaceMode string, allowedPodLabels []string, operatorWorkspace *OperatorWorkspaceConfig, operatorNamespaceLabelKey, operatorSandboxRuntimeClass string) *RenderedSettings {
	settings := &RenderedSettings{
		AllowedPodLabels: mergeAllowedPodLabels(workspaceMode, allowedPodLabels, operatorWorkspace),
	}
	if workspaceMode == "operator" {
		settings.Operator = OperatorSettingsFor(operatorWorkspace, operatorNamespaceLabelKey, operatorSandboxRuntimeClass)
	}
	return settings
}

// Hash is the stable hash of the settings, in the form the annotation carries.
// Every field that reaches the rendered configuration is part of it, so a change
// to any of them changes the hash and an unchanged configuration never does.
func (s *RenderedSettings) Hash() string {
	canonical := fmt.Sprintf("allowedPodLabels=%q;", s.AllowedPodLabels)
	if s.Operator != nil {
		canonical += "operator=" + s.Operator.Hash()
	}
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])[:16]
}

// IsZero reports that the control plane configures nothing deployment-owned for
// this gateway, so any render is consistent with the current settings.
func (s *RenderedSettings) IsZero() bool {
	return len(s.AllowedPodLabels) == 0 && s.Operator == nil
}
