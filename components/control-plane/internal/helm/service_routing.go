package helm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

// Gateway service routing keys (OSG-ROUT-13, OSG-SVXT-01). The chart nests
// "openshell.gateway" as one key under gatewayConfig, so the routing value is
// gatewayConfig -> "openshell.gateway" -> enable_gateway_service_routing.
const (
	GatewayServiceRoutingKey    = "enable_gateway_service_routing"
	gatewayConfigKey            = "gatewayConfig"
	openshellGatewaySectionKey  = "openshell.gateway"
	routingDefaultOffMajor      = 0
	routingDefaultOffMinor      = 1
	routingDefaultOffPatch      = 10
	unstampedChartVersion       = "0.0.0"
	managedWorkspaceModeValue   = "managed"
	workspaceModeValueParentKey = "kubernetes"
)

// GatewayServiceRoutingPath is the values path of the routing setting.
var GatewayServiceRoutingPath = []string{gatewayConfigKey, openshellGatewaySectionKey, GatewayServiceRoutingKey}

// RoutingSetting is the effective deployed routing value of a gateway
// (OSG-SVXT-01 terminology).
type RoutingSetting int

const (
	// RoutingUnknown means the value cannot be established; callers defer.
	RoutingUnknown RoutingSetting = iota
	// RoutingOn means gateway-mediated service routing is on.
	RoutingOn
	// RoutingOff means gateway-mediated service routing is off.
	RoutingOff
)

func (s RoutingSetting) String() string {
	switch s {
	case RoutingOn:
		return "on"
	case RoutingOff:
		return "off"
	default:
		return "unknown"
	}
}

// DeployedRelease is what the controller reads of a gateway's deployed Helm
// release: identity, chart, the user-supplied values the release was
// installed with, and the computed values (chart defaults merged in).
type DeployedRelease struct {
	Name         string
	Namespace    string
	Chart        string
	ChartVersion string
	Revision     int
	Status       string
	// Values are the user-supplied release values (helm get values).
	Values map[string]interface{}
	// Computed are the values with chart defaults merged in
	// (helm get values --all); the effective image references come from here.
	Computed map[string]interface{}
}

// EffectiveGatewayServiceRouting returns the effective deployed routing value
// of rel (OSG-SVXT-01): the explicit value in the release's user-supplied
// values wins; otherwise the deployed chart version's default applies, on
// before OpenShell gateway chart 0.1.10 and off from 0.1.10. A missing
// release, a non-boolean explicit value, an unstamped (0.0.0) or unparsable
// chart version, and a prerelease of 0.1.10 are unknown: the controller never
// guesses a default.
func EffectiveGatewayServiceRouting(rel *DeployedRelease) RoutingSetting {
	if rel == nil {
		return RoutingUnknown
	}
	if raw, ok := lookupNested(rel.Values, GatewayServiceRoutingPath...); ok {
		switch v := raw.(type) {
		case bool:
			if v {
				return RoutingOn
			}
			return RoutingOff
		default:
			return RoutingUnknown
		}
	}
	return chartDefaultRouting(rel.ChartVersion)
}

// chartDefaultRouting is the chart's routing default for Kubernetes when the
// release does not set the value: on before 0.1.10 (upstream PR 5672), off
// from 0.1.10.
func chartDefaultRouting(version string) RoutingSetting {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" || v == unstampedChartVersion {
		return RoutingUnknown
	}
	core, pre, _ := strings.Cut(strings.SplitN(v, "+", 2)[0], "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return RoutingUnknown
	}
	nums := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return RoutingUnknown
		}
		nums[i] = n
	}
	threshold := []int{routingDefaultOffMajor, routingDefaultOffMinor, routingDefaultOffPatch}
	cmp := 0
	for i := range nums {
		if nums[i] != threshold[i] {
			if nums[i] < threshold[i] {
				cmp = -1
			} else {
				cmp = 1
			}
			break
		}
	}
	switch {
	case cmp < 0:
		return RoutingOn
	case cmp > 0:
		return RoutingOff
	case pre != "":
		// A 0.1.10 prerelease may predate the default change.
		return RoutingUnknown
	default:
		return RoutingOff
	}
}

// lookupNested returns the value at path, and whether every element exists.
func lookupNested(m map[string]interface{}, path ...string) (interface{}, bool) {
	var current interface{} = m
	for _, key := range path {
		section, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		current, ok = section[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

// LookupValue returns the value at path in values, and whether it exists.
func LookupValue(values map[string]interface{}, path ...string) (interface{}, bool) {
	return lookupNested(values, path...)
}

// SetValue sets the value at path in values, creating intermediate maps.
func SetValue(values map[string]interface{}, value interface{}, path ...string) {
	setNestedValue(values, value, path...)
}

// isManagedValues reports whether rendered values select managed workspaces.
func isManagedValues(values map[string]interface{}) bool {
	mode, _ := lookupNested(values, "server", "drivers", workspaceModeValueParentKey, "workspaceMode")
	return mode == managedWorkspaceModeValue
}

// SetServiceRoutingDecision records the routing value the reconciler decided
// for the managed gateway in namespace (OSG-SVXT-01 rendering table). Every
// Install or Upgrade of that namespace renders it, so the decision reaches
// the chart whatever the values builder's default is.
func (c *ShellClient) SetServiceRoutingDecision(namespace string, render bool) {
	c.routingMu.Lock()
	defer c.routingMu.Unlock()
	if c.routingDecisions == nil {
		c.routingDecisions = map[string]bool{}
	}
	c.routingDecisions[namespace] = render
}

// ClearServiceRoutingDecision forgets the decision for namespace once the
// pass that made it ends, so a later pass must decide again.
func (c *ShellClient) ClearServiceRoutingDecision(namespace string) {
	c.routingMu.Lock()
	defer c.routingMu.Unlock()
	delete(c.routingDecisions, namespace)
}

// RequireServiceRoutingDecisions makes Install and Upgrade refuse managed
// values whose namespace has no routing decision, so no path renders a
// managed gateway's routing from a default (OSG-SVXT-01, OSG-SVXT-03).
func (c *ShellClient) RequireServiceRoutingDecisions() {
	c.routingMu.Lock()
	defer c.routingMu.Unlock()
	c.requireRoutingDecision = true
}

// applyServiceRoutingDecision writes the namespace's routing decision into
// managed values. Non-managed values keep the builder's value (OSG-ROUT-13).
func (c *ShellClient) applyServiceRoutingDecision(namespace string, values map[string]interface{}) error {
	if !isManagedValues(values) {
		return nil
	}
	c.routingMu.Lock()
	render, ok := c.routingDecisions[namespace]
	require := c.requireRoutingDecision
	c.routingMu.Unlock()
	if !ok {
		if require {
			return fmt.Errorf("gateway service routing for managed gateway in namespace %s is not established; refusing to render it", namespace)
		}
		return nil
	}
	setNestedValue(values, render, GatewayServiceRoutingPath...)
	return nil
}

// GetDeployedRelease reads the deployed gateway release in namespace. It
// returns nil and no error when no release exists.
func (c *ShellClient) GetDeployedRelease(ctx context.Context, namespace string) (*DeployedRelease, error) {
	meta, found, err := c.helmJSON(ctx, "get", "metadata", ReleaseName, "--namespace", namespace, "--output", "json")
	if err != nil || !found {
		return nil, err
	}
	var md struct {
		Name      string `json:"name"`
		Chart     string `json:"chart"`
		Version   string `json:"version"`
		Namespace string `json:"namespace"`
		Revision  int    `json:"revision"`
		Status    string `json:"status"`
	}
	if err := json.Unmarshal(meta, &md); err != nil {
		return nil, fmt.Errorf("parse helm metadata of %s in %s: %w", ReleaseName, namespace, err)
	}
	rel := &DeployedRelease{Name: md.Name, Namespace: md.Namespace, Chart: md.Chart, ChartVersion: md.Version, Revision: md.Revision, Status: md.Status}
	if rel.Values, err = c.releaseValues(ctx, namespace, false); err != nil {
		return nil, err
	}
	if rel.Computed, err = c.releaseValues(ctx, namespace, true); err != nil {
		return nil, err
	}
	return rel, nil
}

func (c *ShellClient) releaseValues(ctx context.Context, namespace string, all bool) (map[string]interface{}, error) {
	args := []string{"get", "values", ReleaseName, "--namespace", namespace, "--output", "json"}
	if all {
		args = append(args, "--all")
	}
	out, found, err := c.helmJSON(ctx, args...)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("helm release %s in %s disappeared while it was read", ReleaseName, namespace)
	}
	values := map[string]interface{}{}
	trimmed := bytes.TrimSpace(out)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return values, nil
	}
	if err := json.Unmarshal(trimmed, &values); err != nil {
		return nil, fmt.Errorf("parse helm values of %s in %s: %w", ReleaseName, namespace, err)
	}
	return values, nil
}

// ChartMetadata returns the name and version of the controller's chart.
func (c *ShellClient) ChartMetadata(ctx context.Context) (string, string, error) {
	cmd := exec.CommandContext(ctx, c.helmBinary(), "show", "chart", c.ChartPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("helm show chart %s: %w\nStderr: %s", c.ChartPath, err, stderr.String())
	}
	var chart struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := yaml.Unmarshal(stdout.Bytes(), &chart); err != nil {
		return "", "", fmt.Errorf("parse chart metadata of %s: %w", c.ChartPath, err)
	}
	return chart.Name, chart.Version, nil
}

// helmJSON runs helm and returns stdout; found is false when the release
// does not exist.
func (c *ShellClient) helmJSON(ctx context.Context, args ...string) ([]byte, bool, error) {
	cmd := exec.CommandContext(ctx, c.helmBinary(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.HasSuffix(strings.TrimSpace(stderr.String()), "release: not found") {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("helm %s: %w\nStderr: %s", strings.Join(args[:2], " "), err, stderr.String())
	}
	return stdout.Bytes(), true, nil
}
