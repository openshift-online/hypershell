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
	// LastDeployed is the newest revision whose status is deployed when the
	// newest revision itself failed or is pending; nil otherwise or when no
	// revision was ever deployed. After a failed or interrupted upgrade the
	// previous deployed revision stays what Helm considers released.
	LastDeployed *DeployedRelease
	// NeverDeployed is true when the newest revision failed or is pending
	// and no revision of the release ever reached deployed: no revision is
	// deployed or superseded. The interrupted or failed first install of a
	// new gateway looks like this (OSG-SVXT-01.08).
	NeverDeployed bool
	// AttemptedRouting is set only when NeverDeployed: the routing value
	// that every revision of the release attempted, or RoutingUnknown when
	// the revisions disagree, a value cannot be read, or the history is
	// longer than maxAttemptsRead. The newest revision may rely on its chart
	// default; an earlier revision counts only with an explicit value.
	AttemptedRouting RoutingSetting
}

// maxAttemptsRead bounds the revisions read for AttemptedRouting. A longer
// history of failed attempts leaves the value unknown.
const maxAttemptsRead = 10

// ReleaseStatusDeployed is the Helm status of a settled, released revision.
const ReleaseStatusDeployed = "deployed"

// releaseStatusFailed is the Helm status of a revision whose operation
// failed; the previous deployed revision, if any, stays released.
const releaseStatusFailed = "failed"

// releaseStatusSuperseded is the Helm status of a revision that was deployed
// and then replaced by a newer deployed revision.
const releaseStatusSuperseded = "superseded"

// releasePending reports whether status is pending-install, pending-upgrade
// or pending-rollback: an operation that has not finished, for example
// because the controller restarted during it.
func releasePending(status string) bool {
	return strings.HasPrefix(status, "pending-")
}

// releaseUnfinished reports whether rel's newest revision failed or is
// pending.
func releaseUnfinished(rel *DeployedRelease) bool {
	return rel != nil && (rel.Status == releaseStatusFailed || releasePending(rel.Status))
}

// ReleaseSettled reports whether rel is a settled, deployed revision. Only a
// settled revision's values confirm what the gateway runs: a failed or
// pending-install, pending-upgrade or pending-rollback revision may not
// be. An empty status is a release read without status and counts as
// settled; Helm always reports one.
func ReleaseSettled(rel *DeployedRelease) bool {
	return rel != nil && (rel.Status == "" || rel.Status == ReleaseStatusDeployed)
}

// DecisionGatewayServiceRouting returns the deployed routing value that the
// OSG-SVXT-01 rendering table decides from. It comes from the last deployed
// revision: the newest revision when it is settled, or the previous deployed
// revision when the newest failed. A pending upgrade or rollback, for example
// one interrupted by a controller restart, uses the previous deployed
// revision only when the pending revision attempted the same routing value,
// so the gateway runs that value whichever revision its workload has. Any
// other pending revision, and a failed one with no deployed revision before
// it, is unknown, so the change is deferred.
func DecisionGatewayServiceRouting(rel *DeployedRelease) RoutingSetting {
	switch {
	case rel == nil:
		return RoutingUnknown
	case ReleaseSettled(rel):
		return EffectiveGatewayServiceRouting(rel)
	case rel.LastDeployed == nil || rel.LastDeployed.Status != ReleaseStatusDeployed:
		return RoutingUnknown
	case rel.Status == releaseStatusFailed:
		return EffectiveGatewayServiceRouting(rel.LastDeployed)
	case releasePending(rel.Status):
		last := EffectiveGatewayServiceRouting(rel.LastDeployed)
		if last != RoutingUnknown && AttemptedGatewayServiceRouting(rel) == last {
			return last
		}
		return RoutingUnknown
	default:
		return RoutingUnknown
	}
}

// AttemptedGatewayServiceRouting returns the routing value that rel's
// revision rendered, whatever its status: the explicit value, otherwise the
// chart default of its chart version. It says what a failed or pending
// revision tried to apply, not what the gateway runs.
func AttemptedGatewayServiceRouting(rel *DeployedRelease) RoutingSetting {
	if rel == nil {
		return RoutingUnknown
	}
	return EffectiveGatewayServiceRouting(&DeployedRelease{ChartVersion: rel.ChartVersion, Values: rel.Values})
}

// explicitRouting returns the explicit routing value in values, or
// RoutingUnknown when values do not set a boolean.
func explicitRouting(values map[string]interface{}) RoutingSetting {
	raw, ok := lookupNested(values, GatewayServiceRoutingPath...)
	if !ok {
		return RoutingUnknown
	}
	v, ok := raw.(bool)
	switch {
	case !ok:
		return RoutingUnknown
	case v:
		return RoutingOn
	default:
		return RoutingOff
	}
}

// EffectiveGatewayServiceRouting returns the effective deployed routing value
// of rel (OSG-SVXT-01): the explicit value in the release's user-supplied
// values wins; otherwise the deployed chart version's default applies, on
// before OpenShell gateway chart 0.1.10 and off from 0.1.10. A missing
// release, a non-boolean explicit value, an unstamped (0.0.0) or unparsable
// chart version, and a prerelease of 0.1.10 are unknown: the controller never
// guesses a default.
//
// It is the confirmed value: a revision that is not settled (failed or
// pending) is unknown, so its values never confirm that routing is off or
// on (OSG-SVXT-02, OSG-SVXT-04).
func EffectiveGatewayServiceRouting(rel *DeployedRelease) RoutingSetting {
	if !ReleaseSettled(rel) {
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
// returns nil and no error when no release exists. When the newest revision
// failed or is pending, LastDeployed holds the newest revision whose status
// is deployed; when no revision ever reached deployed, NeverDeployed and
// AttemptedRouting describe the attempts instead.
func (c *ShellClient) GetDeployedRelease(ctx context.Context, namespace string) (*DeployedRelease, error) {
	rel, err := c.readRevision(ctx, namespace, 0)
	if err != nil || !releaseUnfinished(rel) {
		return rel, err
	}
	history, err := c.releaseHistory(ctx, namespace)
	if err != nil {
		return nil, err
	}
	revision, ever := 0, false
	var earlier []int
	for _, h := range history {
		if h.Revision >= rel.Revision {
			continue
		}
		switch h.Status {
		case ReleaseStatusDeployed:
			ever = true
			if h.Revision > revision {
				revision = h.Revision
			}
		case releaseStatusSuperseded:
			ever = true
		}
		earlier = append(earlier, h.Revision)
	}
	if !ever {
		rel.NeverDeployed = true
		rel.AttemptedRouting, err = c.attemptedRouting(ctx, namespace, rel, earlier)
		if err != nil {
			return nil, err
		}
		return rel, nil
	}
	if revision == 0 {
		return rel, nil
	}
	last, err := c.readRevision(ctx, namespace, revision)
	if err != nil {
		return nil, err
	}
	if last == nil {
		return nil, fmt.Errorf("helm release %s in %s disappeared while it was read", ReleaseName, namespace)
	}
	rel.LastDeployed = last
	return rel, nil
}

// attemptedRouting returns the routing value that newest and every earlier
// revision of a release that never reached deployed attempted. An earlier
// revision counts only with an explicit value; disagreement, an unreadable
// value or more than maxAttemptsRead earlier revisions is unknown.
func (c *ShellClient) attemptedRouting(ctx context.Context, namespace string, newest *DeployedRelease, earlier []int) (RoutingSetting, error) {
	value := AttemptedGatewayServiceRouting(newest)
	if value == RoutingUnknown || len(earlier) > maxAttemptsRead {
		return RoutingUnknown, nil
	}
	for _, revision := range earlier {
		values, err := c.releaseValues(ctx, namespace, false, []string{"--revision", strconv.Itoa(revision)})
		if err != nil {
			return RoutingUnknown, err
		}
		if explicitRouting(values) != value {
			return RoutingUnknown, nil
		}
	}
	return value, nil
}

type releaseRevision struct {
	Revision int    `json:"revision"`
	Status   string `json:"status"`
}

// releaseHistory returns the revisions of the release and their status.
func (c *ShellClient) releaseHistory(ctx context.Context, namespace string) ([]releaseRevision, error) {
	out, found, err := c.helmJSON(ctx, "history", ReleaseName, "--namespace", namespace, "--output", "json")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("helm release %s in %s disappeared while it was read", ReleaseName, namespace)
	}
	var history []releaseRevision
	if err := json.Unmarshal(bytes.TrimSpace(out), &history); err != nil {
		return nil, fmt.Errorf("parse helm history of %s in %s: %w", ReleaseName, namespace, err)
	}
	return history, nil
}

// readRevision reads one revision of the release; revision 0 is the newest.
func (c *ShellClient) readRevision(ctx context.Context, namespace string, revision int) (*DeployedRelease, error) {
	var at []string
	if revision > 0 {
		at = []string{"--revision", strconv.Itoa(revision)}
	}
	meta, found, err := c.helmJSON(ctx, append([]string{"get", "metadata", ReleaseName, "--namespace", namespace, "--output", "json"}, at...)...)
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
	// Read the values of exactly that revision, so a revision recorded
	// between the reads never pairs its values with this status.
	if md.Revision > 0 {
		at = []string{"--revision", strconv.Itoa(md.Revision)}
	}
	if rel.Values, err = c.releaseValues(ctx, namespace, false, at); err != nil {
		return nil, err
	}
	if rel.Computed, err = c.releaseValues(ctx, namespace, true, at); err != nil {
		return nil, err
	}
	return rel, nil
}

func (c *ShellClient) releaseValues(ctx context.Context, namespace string, all bool, at []string) (map[string]interface{}, error) {
	args := []string{"get", "values", ReleaseName, "--namespace", namespace, "--output", "json"}
	if all {
		args = append(args, "--all")
	}
	args = append(args, at...)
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
