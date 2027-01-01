// Package gatewayconnect renders the openshell commands that connect to a
// Gateway. It is shared by `hsctl get gateway --show-connection` and `hsctl ui`.
package gatewayconnect

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

type gatewayResponse struct {
	Name         string  `json:"name"`
	Phase        string  `json:"phase"`
	ExternalDNS  string  `json:"external_dns"`
	RouteAddress string  `json:"route_address"`
	Oidc         *string `json:"oidc"`
}

type oidcConfig struct {
	Issuer   string `json:"issuer"`
	ClientID string `json:"client_id"`
	Audience string `json:"audience"`
}

// Gateway is what a client needs to reach a gateway and to get a token for it.
type Gateway struct {
	Name     string
	Endpoint string
	Issuer   string
	ClientID string
	Audience string
}

// Describe reads a Gateway resource as returned by the API server. A field the
// gateway does not have yet is empty.
func Describe(body []byte) (Gateway, error) {
	var gw gatewayResponse
	if err := json.Unmarshal(body, &gw); err != nil {
		return Gateway{}, fmt.Errorf("can't parse gateway response: %w", err)
	}
	var oidc oidcConfig
	if gw.Oidc != nil {
		_ = json.Unmarshal([]byte(*gw.Oidc), &oidc)
	}
	return Gateway{Name: gw.Name, Endpoint: resolveEndpoint(gw), Issuer: oidc.Issuer, ClientID: oidc.ClientID, Audience: oidc.Audience}, nil
}

// WriteServiceAccountInstructions writes the steps a PlatformServiceAccount
// login uses in place of the browser login (PLAT-PSA-17).
func WriteServiceAccountInstructions(w io.Writer, gatewayID string) {
	id := shellArg(gatewayID)
	fmt.Fprintln(w, strings.Join([]string{
		"# Install openshell: https://docs.nvidia.com/openshell/about/installation",
		"",
		"# This login is a platform service account. The openshell CLI has no login",
		"# for it, so hsctl gets the gateway token.",
		"",
		"# 1. Register the gateway with the openshell CLI and get a gateway token",
		"hsctl connect gateway " + id,
		"",
		"# 2. Run an openshell command. hsctl renews the gateway token first.",
		"hsctl connect gateway " + id + " -- openshell sandbox list",
		"",
		"# A raw gateway token for another client:",
		"hsctl create gatewayToken --gateway-id " + id + " --output-file ./gateway-token.json",
	}, "\n"))
}

const pending = "<PENDING>"

// The sandbox create step below deliberately sets no CPU or memory
// resources, so the gateway applies the platform's fleet default resources
// (PLAT-PGP-08). Those defaults are checked against every enforced platform
// policy (PLAT-PGP-04), while a hardcoded value could be refused by one.
// Keep in sync with:
//
//	packages/gateway-management-ui/src/gateways/gateway-connections.ts
//		(buildSandboxCreateCommand)
//	specs/web-console/architecture.spec.md § Create a sandbox

// WriteInstructions writes the openshell commands that connect to the gateway
// described by body, a Gateway resource as returned by the API server.
func WriteInstructions(w io.Writer, body []byte) error {
	var gw gatewayResponse
	if err := json.Unmarshal(body, &gw); err != nil {
		return fmt.Errorf("can't parse gateway response: %w", err)
	}

	var oidc oidcConfig
	if gw.Oidc != nil {
		_ = json.Unmarshal([]byte(*gw.Oidc), &oidc)
	}

	endpoint := resolveEndpoint(gw)
	if endpoint == "" {
		endpoint = pending
	}
	if oidc.Issuer == "" {
		oidc.Issuer = pending
	}
	if oidc.ClientID == "" {
		oidc.ClientID = pending
	}
	if oidc.Audience == "" {
		oidc.Audience = pending
	}

	fmt.Fprintln(w, buildConnectionScript(gw.Name, endpoint, oidc))
	return nil
}

func resolveEndpoint(gw gatewayResponse) string {
	if dns := strings.TrimSpace(gw.ExternalDNS); dns != "" {
		if strings.HasPrefix(dns, "https://") || strings.HasPrefix(dns, "http://") {
			return dns
		}
		return "https://" + dns
	}
	if addr := strings.TrimSpace(gw.RouteAddress); addr != "" {
		addr = strings.TrimPrefix(addr, "grpcs://")
		addr = strings.TrimPrefix(addr, "grpc://")
		return addr
	}
	return ""
}

func buildConnectionScript(name, endpoint string, oidc oidcConfig) string {
	const (
		providerName = "my-gcp"
		// providerProfile: keep in sync with
		// packages/gateway-management-ui/src/gateways/gateway-connections.ts
		// (vertexProviderProfileFile).
		providerProfile = "google-vertex-ai.yaml"
		// providerProfileURL: keep in sync with
		// packages/gateway-management-ui/src/gateways/gateway-connections.ts
		// (vertexProviderProfileUrl).
		providerProfileURL = "https://raw.githubusercontent.com/NVIDIA/OpenShell/main/providers/google-vertex-ai.yaml"
		model              = "claude-haiku-4-5"
		sandboxName        = "mysand"
	)

	addParts := []string{
		"openshell gateway add",
		"  --name " + shellArg(name),
		"  --oidc-issuer " + shellArg(oidc.Issuer),
		"  --oidc-client-id " + shellArg(oidc.ClientID),
		"  --oidc-audience " + shellArg(oidc.Audience),
		"  " + shellArg(endpoint),
	}

	lines := []string{
		"# Install openshell: https://docs.nvidia.com/openshell/about/installation",
		"",
		"# 1. Log in to the gateway",
		strings.Join(addParts, " \\\n"),
		"",
		"# Steps 2-5 below show a GCP/Vertex AI example. Adjust provider type and config for your environment.",
		"",
		"# 2. Download and import the provider profile",
		"curl -LsSfO " + providerProfileURL,
		"openshell provider profile import -f " + providerProfile + " --global",
		"",
		"# NOTE: the profile import scope above (--global) must match the scope used",
		"# by `provider create` below (its default scope, or its --global-profile",
		`# flag). A scope mismatch reproduces a "provider profile not found" error`,
		"# even though the profile has already been imported.",
		"",
		"# 3. Add the Claude on Vertex AI provider",
		"openshell provider create \\",
		"  --name " + providerName + " \\",
		"  --type google-vertex-ai \\",
		"  --global-profile \\",
		"  --from-gcloud-adc \\",
		`  --config VERTEX_AI_PROJECT_ID="$ANTHROPIC_VERTEX_PROJECT_ID" \`,
		"  --config VERTEX_AI_REGION=global",
		"",
		"# 4. Select the model",
		"openshell inference set --provider " + providerName + " --model " + model,
		"",
		"# 5. Create a sandbox",
		"#",
		"# CPU and memory are left unset so the gateway applies the platform's",
		"# default sandbox resources. Add --cpu and --memory only to ask for more.",
		"",
		"openshell sandbox create \\",
		"  --name " + sandboxName + " \\",
		"  --env=ANTHROPIC_BASE_URL=https://inference.local \\",
		"  --env=ANTHROPIC_API_KEY=unused \\",
		"  --no-auto-providers \\",
		"  -- claude --bare --model " + model,
	}

	return strings.Join(lines, "\n")
}

var safeShellArg = regexp.MustCompile(`^[A-Za-z0-9_./:@%+=,-]+$`)

func shellArg(value string) string {
	if value == pending || safeShellArg.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}
