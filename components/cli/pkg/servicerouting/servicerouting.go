// Package servicerouting is the CLI side of the explicit cutover of a legacy
// managed gateway from gateway-mediated service routing to direct routing
// through the application Gateway
// (specs/platform/sandbox-service-exposure.transitional.spec.md, OSG-SVXT-02,
// OSG-SVXT-04 and OSG-SVXT-06).
package servicerouting

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"text/tabwriter"
)

// Direct is the only --service-routing value: a cutover never turns legacy
// routing on (OSG-SVXT-03).
const Direct = "direct"

// Routing record values of gateway_service_routing (OSG-SVXT-01).
const (
	RecordLegacy   = "legacy"
	RecordDisabled = "disabled"
)

// maxPages bounds the inventory read so a misbehaving server cannot loop the
// CLI forever.
const maxPages = 1000

// Requester sends one API request and returns the body of a response whose
// status is one of accepted. serviceaccount.Request satisfies it.
type Requester func(method, path string, query url.Values, body io.Reader, accepted ...int) ([]byte, int, error)

// Review is the cutover review of GET /gateways/{id}/services.
type Review struct {
	Allowed          bool     `json:"allowed"`
	Reason           string   `json:"reason"`
	Version          string   `json:"version"`
	AffectedServices int      `json:"affected_services"`
	Phase            string   `json:"phase"`
	CutoverReason    string   `json:"cutover_reason"`
	RestartRequired  []string `json:"restart_required"`
	// RestartRequiredTotal is the full number when restart_required is cut at
	// 100 names (STD-API-01).
	RestartRequiredTotal int64 `json:"restart_required_total,omitempty"`
}

// Service is the part of a service row the review shows.
type Service struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	Sandbox   string `json:"sandbox"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	LegacyURL string `json:"legacy_url"`
}

// Inventory is a gateway's service inventory with its cutover review.
type Inventory struct {
	State   string    `json:"state"`
	Reason  string    `json:"reason"`
	Cutover *Review   `json:"cutover"`
	Total   int       `json:"total"`
	Items   []Service `json:"items"`
}

// ValidateFlag accepts only --service-routing=direct, before any API call
// (OSG-SVXT-06).
func ValidateFlag(value string) error {
	if value != Direct {
		return fmt.Errorf("--service-routing accepts only %q: a cutover moves a legacy gateway to direct routing and cannot turn legacy routing back on", Direct)
	}
	return nil
}

func inventoryPath(gatewayID string) string {
	return "/api/hypershell/v1/gateways/" + url.PathEscape(gatewayID) + "/services"
}

// ReadInventory reads every page of a gateway's service inventory. The review
// comes from the first page; the server computes it over the whole inventory.
func ReadInventory(request Requester, gatewayID string) (Inventory, error) {
	var inventory Inventory
	for page := 1; page <= maxPages; page++ {
		query := url.Values{"page": {fmt.Sprint(page)}, "size": {"100"}, "orderBy": {"name asc"}}
		data, _, err := request("GET", inventoryPath(gatewayID), query, nil, 200)
		if err != nil {
			return Inventory{}, fmt.Errorf("can't read the service inventory of gateway %s: %w", gatewayID, err)
		}
		var current Inventory
		if err := json.Unmarshal(data, &current); err != nil {
			return Inventory{}, fmt.Errorf("can't parse the service inventory of gateway %s: %w", gatewayID, err)
		}
		if page == 1 {
			inventory = current
		} else {
			inventory.Items = append(inventory.Items, current.Items...)
		}
		if len(current.Items) == 0 || len(inventory.Items) >= current.Total {
			break
		}
	}
	return inventory, nil
}

// Recovery returns the recovery step for a stable cutover reason code
// (OSG-SVXT-02). A digest mismatch or unverifiable image equivalence gets the
// unsupported guidance of OSG-SVCX-04: no recovery step upgrades the gateway or
// turns legacy routing back on.
func Recovery(reason string) string {
	switch reason {
	case "", "cutover_available":
		return ""
	case "service_routing_not_legacy":
		return "The gateway does not use legacy routing, so there is nothing to cut over."
	case "service_exposure_disabled":
		return "Service exposure is turned off for this gateway. Turn it on with --service-discovery-enabled=true, then review the cutover again."
	case "inventory_stale":
		return "The service inventory is stale or the cluster controller is disconnected. Retry when the gateway reports its services."
	case "cutover_review_stale":
		return "The services or the deployed gateway configuration changed after the review. Run the command again to review the cutover."
	case "cutover_in_progress", "cutover_requested", "cutover_switching":
		return "A cutover is already in progress. Follow it with hsctl get gateway."
	case "application_ingress_not_configured":
		return "Application ingress is not configured on this cluster. Ask a platform administrator to configure it, then review the cutover again."
	case "application_ingress_not_ready":
		return "Application ingress does not meet every readiness gate yet. Retry when it is ready, then review the cutover again."
	case "image_equivalence_unverified", "image_digest_changed":
		return "HyperShell cannot prove that the gateway image stays unchanged. Create a new compatible gateway with service exposure enabled and move the workloads there."
	case "release_unreadable", "service_routing_state_unknown":
		return "The cluster controller could not read the deployed gateway release. It retries automatically; review the cutover again later."
	case "release_changed", "chart_version_mismatch", "rendered_diff_not_routing_only":
		return "The deployed gateway configuration changed or the change is not limited to routing. Wait until the gateway settles, then review the cutover again."
	case "routing_not_confirmed_off":
		return "The cluster controller has not yet confirmed that legacy routing is off. It retries automatically."
	default:
		return "Resolve the reported reason, then review the cutover again."
	}
}

// reasonLine joins a reason code and its recovery step.
func reasonLine(reason string) string {
	if recovery := Recovery(reason); recovery != "" {
		return reason + ". " + recovery
	}
	return reason
}

// WriteReview prints the cutover review: the affected services with their
// current gateway URLs, the effect of the cutover and the sandboxes that need a
// restart after it (OSG-SVXT-02, OSG-SVXT-06).
func WriteReview(w io.Writer, gatewayID string, inventory Inventory) error {
	review := inventory.Cutover
	if review == nil {
		return fmt.Errorf("gateway %s has no cutover review", gatewayID)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "Cutover review for gateway %s\n", gatewayID)
	switch {
	case review.Phase != "" && review.CutoverReason != "":
		// A blocked or stalled cutover names the controller's reason (OSG-SVXT-06).
		fmt.Fprintf(&b, "Cutover phase: %s (%s)\n", review.Phase, reasonLine(review.CutoverReason))
	case review.Phase != "":
		fmt.Fprintf(&b, "Cutover phase: %s\n", review.Phase)
	case review.Allowed:
		b.WriteString("Cutover: allowed\n")
	}
	if !review.Allowed && review.Reason != "" {
		fmt.Fprintf(&b, "Cutover not available: %s\n", reasonLine(review.Reason))
	}
	fmt.Fprintf(&b, "\nAffected services: %d\n", review.AffectedServices)
	if len(inventory.Items) > 0 {
		tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "  SANDBOX\tSERVICE\tCURRENT GATEWAY URL")
		for _, s := range inventory.Items {
			current := s.LegacyURL
			if current == "" {
				current = "(none reported)"
			}
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", strings.Join([]string{s.Workspace, s.Sandbox}, "/"), s.Name, current)
		}
		_ = tw.Flush()
	}
	b.WriteString("\nEffect of the cutover:\n")
	b.WriteString("  - Every gateway URL of this gateway stops working permanently, including in-cluster *.openshell.localhost URLs.\n")
	b.WriteString("  - Services move to new hosts under the application domain, with sign-in required.\n")
	b.WriteString("  - The gateway workload restarts once. Running sandboxes are not restarted.\n")
	b.WriteString("  - The change cannot be undone.\n")
	if n := len(review.RestartRequired); n > 0 {
		total := int64(n)
		if review.RestartRequiredTotal > total {
			total = review.RestartRequiredTotal
		}
		fmt.Fprintf(&b, "\nSandboxes that need a restart (%d): %s\n", total, strings.Join(review.RestartRequired, ", "))
		if more := total - int64(n); more > 0 {
			fmt.Fprintf(&b, "  %d more not listed.\n", more)
		}
		b.WriteString("  Their services stay unreachable until each one is restarted after the cutover completes.\n")
	}
	_, err := w.Write(b.Bytes())
	return err
}

// ConfirmationRequired is the error for --service-routing=direct without
// --confirm-cutover (OSG-SVXT-06.01): nothing was requested.
func ConfirmationRequired(gatewayID string) error {
	return fmt.Errorf("no cutover requested for gateway %s. Review the effect above, then repeat with --confirm-cutover to turn its gateway URLs off permanently", gatewayID)
}

// Request sends the reviewed version with the confirmation and returns the
// cutover phase. A 400 or 409 becomes an error with the reason code and its
// recovery step.
func Request(request Requester, gatewayID, version string) (string, error) {
	body, err := json.Marshal(map[string]any{"version": version, "confirm": true})
	if err != nil {
		return "", err
	}
	data, status, err := request("POST", inventoryPath(gatewayID)+"/cutover", nil, bytes.NewReader(body), 202, 400, 409)
	if err != nil {
		return "", fmt.Errorf("can't request the cutover of gateway %s: %w", gatewayID, err)
	}
	if status != 202 {
		var problem struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(data, &problem)
		return "", Rejection(gatewayID, status, problem.Code, problem.Reason)
	}
	var result struct {
		Accepted bool   `json:"accepted"`
		Phase    string `json:"phase"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", fmt.Errorf("can't parse the cutover response: %w", err)
	}
	return result.Phase, nil
}

// Rejection reports a refused cutover with its reason code and recovery step.
func Rejection(gatewayID string, status int, code, message string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "cutover of gateway %s rejected (API returned %d", gatewayID, status)
	if code != "" {
		fmt.Fprintf(&b, " %s", code)
	}
	b.WriteString(")")
	if message != "" {
		fmt.Fprintf(&b, ": %s", strings.TrimSuffix(message, "."))
	}
	if recovery := Recovery(code); recovery != "" && status == 409 {
		fmt.Fprintf(&b, ". %s", strings.TrimSuffix(recovery, "."))
	}
	return fmt.Errorf("%s", b.String())
}

// Gateway is the part of a Gateway the CLI shows about service routing.
type Gateway struct {
	WorkspaceMode string  `json:"workspace_mode"`
	Routing       *string `json:"gateway_service_routing"`
	CutoverPhase  string  `json:"service_routing_cutover_phase"`
	CutoverReason string  `json:"service_routing_cutover_reason"`
}

// Legacy reports whether the gateway's routing record is legacy.
func (g Gateway) Legacy() bool {
	return g.Routing != nil && *g.Routing == RecordLegacy
}

// ParseGateway reads the routing fields of a Gateway response.
func ParseGateway(data []byte) (Gateway, error) {
	var g Gateway
	if err := json.Unmarshal(data, &g); err != nil {
		return Gateway{}, fmt.Errorf("can't parse gateway: %w", err)
	}
	return g, nil
}

// Summary describes the routing record and cutover phase of a gateway
// (OSG-SVXT-06).
func Summary(g Gateway) string {
	var b strings.Builder
	b.WriteString("Service routing: ")
	switch {
	case g.Routing != nil && *g.Routing == RecordLegacy:
		b.WriteString("legacy (services are served through the gateway URLs until a cutover)")
	case g.Routing != nil && *g.Routing == RecordDisabled:
		b.WriteString("direct (legacy routing is off permanently)")
	case g.WorkspaceMode != "" && g.WorkspaceMode != "managed":
		b.WriteString("not applicable (not a managed gateway)")
	default:
		b.WriteString("not recorded yet")
	}
	b.WriteString("\n")
	if g.CutoverPhase != "" {
		fmt.Fprintf(&b, "Service routing cutover: %s", g.CutoverPhase)
		if g.CutoverReason != "" {
			fmt.Fprintf(&b, " (%s)", reasonLine(g.CutoverReason))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// OptOutWarning is printed to standard error when exposure is turned off on a
// legacy gateway (OSG-SVXT-04, OSG-SVXT-06).
func OptOutWarning(gatewayID string) string {
	return fmt.Sprintf("Warning: gateway %s uses legacy routing. Turning service exposure off also ends it: the gateway's current gateway URLs stop working permanently. A later re-enable uses the application domain with sign-in required.\n", gatewayID)
}

// UnknownRoutingWarning is printed when the routing record could not be read
// before an opt-out.
func UnknownRoutingWarning(gatewayID string) string {
	return fmt.Sprintf("Warning: could not read the service routing of gateway %s. If it uses legacy routing, turning service exposure off makes its current gateway URLs stop working permanently.\n", gatewayID)
}
