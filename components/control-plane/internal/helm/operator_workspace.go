package helm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"
)

// OperatorSettingsHashAnnotation records, on the gateway pod template, the hash
// of the administrator-owned operator settings the rendered gateway
// configuration is built from. A settings change changes it, which rolls the
// pods; the control plane also compares it with the current settings to reopen
// the gateway generation gate for a converged gateway, which no desired-state
// change would otherwise do (OSG-OPWS-03.02).
const OperatorSettingsHashAnnotation = "hypershell.redhat.io/operator-settings-hash"

// OperatorWorkspaceConfig is deployment-owned: gateway users cannot grant access
// to external Kubernetes resources or choose trusted workload labels.
type OperatorWorkspaceConfig struct {
	NamespaceLabelKey        string   `json:"namespaceLabelKey"`
	AllowedPodLabels         []string `json:"allowedPodLabels"`
	AllowDriverConfig        bool     `json:"allowDriverConfig"`
	DisableResourceAdmission bool     `json:"disableResourceAdmission"`
	MTLSAuth                 bool     `json:"mtlsAuth"`
}

// OperatorSettings are the administrator-owned settings an operator-mode
// gateway's rendered configuration is built from. They are control-plane
// deployment configuration, not gateway desired state: no gateway write can set
// them, so changing one never advances a gateway's generation.
type OperatorSettings struct {
	// NamespaceLabelKey is the label key of the driver's operator namespace
	// selector; the rendered value is <key>=<gateway namespace> (OSG-OPWS-02).
	NamespaceLabelKey string
	// SandboxRuntimeClass is the sandbox RuntimeClass operator-mode gateways
	// get (OSG-OPWS-03).
	SandboxRuntimeClass string
	// Workspace is the validated operator workspace configuration.
	Workspace OperatorWorkspaceConfig
}

// OperatorSettingsFor returns the operator settings an operator-mode gateway is
// rendered from. A nil workspace (operator mode not configured on this control
// plane) yields nil: nothing administrator-owned then reaches the rendered
// configuration beyond the settings every gateway gets.
func OperatorSettingsFor(workspace *OperatorWorkspaceConfig, namespaceLabelKey, sandboxRuntimeClass string) *OperatorSettings {
	if workspace == nil {
		return nil
	}
	return &OperatorSettings{
		NamespaceLabelKey:   namespaceLabelKey,
		SandboxRuntimeClass: sandboxRuntimeClass,
		Workspace:           *workspace,
	}
}

// Hash is the stable hash of the settings, in the form the annotation carries.
// Every field that reaches the rendered gateway configuration is part of it, so
// a change to any of them changes the hash and an unchanged configuration never
// does. Workspace.NamespaceLabelKey is deliberately absent: it only validates
// the configuration, while the selector key is NamespaceLabelKey above (the
// control plane requires the two to match at startup).
func (s *OperatorSettings) Hash() string {
	sum := sha256.Sum256([]byte(fmt.Sprintf(
		"namespaceLabelKey=%s;sandboxRuntimeClass=%s;allowDriverConfig=%t;disableResourceAdmission=%t;mtlsAuth=%t;allowedPodLabels=%q",
		s.NamespaceLabelKey, s.SandboxRuntimeClass,
		s.Workspace.AllowDriverConfig, s.Workspace.DisableResourceAdmission, s.Workspace.MTLSAuth,
		s.Workspace.AllowedPodLabels)))
	return hex.EncodeToString(sum[:])[:16]
}

func ParseOperatorWorkspace(raw string) (*OperatorWorkspaceConfig, error) {
	var config OperatorWorkspaceConfig
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("expected one configuration object")
	}
	if len(validation.IsQualifiedName(config.NamespaceLabelKey)) != 0 {
		return nil, fmt.Errorf("namespaceLabelKey must be a Kubernetes label key")
	}
	if len(config.AllowedPodLabels) == 0 {
		return nil, fmt.Errorf("allowedPodLabels must not be empty")
	}
	if err := validateAllowedPodLabels(config.AllowedPodLabels); err != nil {
		return nil, err
	}
	return &config, nil
}
