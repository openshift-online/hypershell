package apply

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	"sigs.k8s.io/kustomize/kyaml/filesys"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/kustomize"
	"github.com/openshift-online/hypershell/components/cli/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/cli/pkg/requiredenvironment"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var args struct {
	filename  string
	kustomize string
	dryRun    bool
	outputFmt string
}

var Cmd = &cobra.Command{
	Use:   "apply",
	Short: "Apply resources from file or directory",
	Long: "Apply resources from YAML files or kustomize directories.\n\n" +
		"Examples:\n" +
		"  hsctl apply -f resource.yaml\n" +
		"  hsctl apply -f ./resources/\n" +
		"  hsctl apply -k ./overlays/prod/\n" +
		"  hsctl apply -f - < resource.yaml",
	Args: cobra.NoArgs,
	RunE: run,
}

func init() {
	fs := Cmd.Flags()
	fs.StringVarP(&args.filename, "filename", "f", "", "File or directory containing resources")
	fs.StringVarP(&args.kustomize, "kustomize", "k", "", "Kustomize directory")
	fs.BoolVar(&args.dryRun, "dry-run", false, "Print what would be applied without making changes")
	fs.StringVarP(&args.outputFmt, "output", "o", "", "Output format (json)")

	Cmd.MarkFlagsMutuallyExclusive("filename", "kustomize")
}

type Resource struct {
	APIVersion string                 `yaml:"apiVersion" json:"apiVersion"`
	Kind       string                 `yaml:"kind" json:"kind"`
	Metadata   map[string]interface{} `yaml:"metadata" json:"metadata"`
	Spec       map[string]interface{} `yaml:"spec" json:"spec,omitempty"`
}

func run(cmd *cobra.Command, argv []string) error {
	if args.filename == "" && args.kustomize == "" {
		return fmt.Errorf("must specify either -f or -k")
	}

	var resources []Resource
	var err error

	if args.filename != "" {
		resources, err = loadFromFile(args.filename)
		if err != nil {
			return err
		}
	} else if args.kustomize != "" {
		resources, err = loadFromKustomize(args.kustomize)
		if err != nil {
			return err
		}
	}

	// Check every loaded document before the first request, also with
	// --dry-run, so a refused input applies nothing (PLAT-PSA-26).
	if err := refusePlatformServiceAccounts(resources); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	conn, err := connection.NewConnectionBuilder().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	results := []map[string]interface{}{}
	// apply writes to the process's standard output and error, as before.
	var stdout, stderr io.Writer = os.Stdout, os.Stderr
	// The guidance of a Repository goes to standard output in the text output,
	// and to standard error with -o json so that standard output stays one JSON
	// document (CLI-RVER-01).
	guidanceOut := stdout
	if args.outputFmt == "json" {
		guidanceOut = stderr
	}
	username := repoverify.SignedInUsername(cfg)

	var hasError bool
	for _, resource := range resources {
		// Validate supported kind
		if !isSupportedKind(resource.Kind) {
			fmt.Fprintf(stderr, "Skipping unsupported kind: %s/%s\n", resource.Kind, getName(resource))
			continue
		}

		if args.dryRun {
			result := map[string]interface{}{
				"kind":   resource.Kind,
				"name":   getName(resource),
				"status": "dry-run",
			}
			results = append(results, result)
			if args.outputFmt != "json" {
				fmt.Fprintf(stdout, "%s/%s (dry run)\n", strings.ToLower(resource.Kind), getName(resource))
			}
			continue
		}

		result, written, err := applyResource(conn, resource)
		if err != nil {
			fmt.Fprintf(stderr, "Error applying %s/%s: %v\n", resource.Kind, getName(resource), err)
			hasError = true
			continue
		}
		results = append(results, result)

		if args.outputFmt != "json" {
			fmt.Fprintf(stdout, "%s/%s %s\n",
				strings.ToLower(resource.Kind),
				getName(resource),
				result["status"])
		}
		writeAfterResult(stderr, guidanceOut, resource.Kind, written, result["status"] == "created", username, repoverify.ConnectionModeLookup(conn))
	}

	if args.outputFmt == "json" {
		output, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(output))
	}

	if hasError {
		return fmt.Errorf("one or more resources failed to apply")
	}

	return nil
}

// platformServiceAccountKind is refused by apply: an account with federated
// credentials is declared only in the .hypershell root of a registered
// Repository, and an account with a client secret is created with
// 'hsctl create platformServiceAccount' (PLAT-PSA-26). This is a client-side
// guard; the API refusals remain the enforcement point for other clients.
const platformServiceAccountKind = "PlatformServiceAccount"

// refusePlatformServiceAccounts returns an error naming every
// PlatformServiceAccount document, whatever its content, or nil when there is
// none.
func refusePlatformServiceAccounts(resources []Resource) error {
	var refused []string
	for _, resource := range resources {
		if resource.Kind != platformServiceAccountKind {
			continue
		}
		name := getName(resource)
		if name == "" {
			name = "(no metadata.name)"
		}
		refused = append(refused, name)
	}
	if len(refused) == 0 {
		return nil
	}
	return fmt.Errorf("refusing to apply: the input contains %s document(s) %s, so no document was applied; "+
		"a PlatformServiceAccount with federated credentials is declared only in the .hypershell root of a registered Repository, "+
		"and 'hsctl create platformServiceAccount' creates an account with a client secret",
		platformServiceAccountKind, strings.Join(refused, ", "))
}

// EmptyStdinError, when not nil, is the error 'apply -f -' returns when its
// standard input holds no resource document, before any request. The browser
// module sets it, so an empty here-document is not reported as a success
// (CLI-WASM-04). The native hsctl leaves it nil and applies nothing.
var EmptyStdinError error

func loadFromFile(path string) ([]Resource, error) {
	if path == "-" {
		resources, err := parseYAMLStream(os.Stdin)
		if err == nil && len(resources) == 0 && EmptyStdinError != nil {
			return nil, EmptyStdinError
		}
		return resources, err
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}

	if info.IsDir() {
		return loadFromDirectory(path)
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	return parseYAMLStream(file)
}

func loadFromDirectory(dir string) ([]Resource, error) {
	var allResources []Resource

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml") {
			return nil
		}

		resources, err := loadFromFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to parse %s: %v\n", path, err)
			return nil
		}
		allResources = append(allResources, resources...)
		return nil
	})

	return allResources, err
}

func loadFromKustomize(dir string) ([]Resource, error) {
	// Verify directory exists
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("kustomize directory not found: %s", dir)
		}
		return nil, fmt.Errorf("stat kustomize directory %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("kustomize path is not a directory: %s", dir)
	}

	// Check for kustomization.yaml or kustomization.yml
	kustomizationPath := filepath.Join(dir, "kustomization.yaml")
	if _, err := os.Stat(kustomizationPath); os.IsNotExist(err) {
		kustomizationPath = filepath.Join(dir, "kustomization.yml")
		if _, err := os.Stat(kustomizationPath); os.IsNotExist(err) {
			return nil, fmt.Errorf("no kustomization.yaml or kustomization.yml found in %s", dir)
		}
	}

	// Render the kustomization in-process through the shared pkg/kustomize library,
	// the same implementation the control plane's RepositoryReconciler uses, so the
	// CLI and server render identically. No external `kustomize` binary is required.
	// The library disables plugins and restricts local file loading to the kustomize
	// root. Build errors are already wrapped with "kustomize build failed".
	rendered, err := kustomize.BuildYAML(filesys.MakeFsOnDisk(), dir)
	if err != nil {
		return nil, err
	}

	// Parse the rendered YAML stream into the apply command's resource model.
	resources, err := parseYAMLStream(bytes.NewReader(rendered))
	if err != nil {
		return nil, fmt.Errorf("failed to parse kustomize output: %w", err)
	}

	if len(resources) == 0 {
		return nil, fmt.Errorf("kustomize build produced no resources from %s", dir)
	}

	return resources, nil
}

func parseYAMLStream(reader io.Reader) ([]Resource, error) {
	var resources []Resource

	decoder := yaml.NewDecoder(reader)
	for {
		var resource Resource
		err := decoder.Decode(&resource)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		if resource.Kind == "" {
			continue
		}

		resources = append(resources, resource)
	}

	return resources, nil
}

func getName(resource Resource) string {
	if resource.Metadata == nil {
		return ""
	}
	name, ok := resource.Metadata["name"].(string)
	if !ok {
		return ""
	}
	return name
}

func isSupportedKind(kind string) bool {
	supportedKinds := map[string]bool{
		"Gateway":         true,
		"ManagedCluster":  true,
		"Role":            true,
		"RoleBinding":     true,
		"AgentRuntime":    true,
		"SandboxTemplate": true,
		"ProviderSpec":    true,
		"ProviderBinding": true,
		"InferenceRoute":  true,
		"SecretSource":    true,
		"Repository":      true,
		"CIProvider":      true,
		"CITrust":         true,
		// A new PlatformGatewayPolicy is always stored in audit mode; a
		// spec.enforcement_mode takes effect on the next apply (an update).
		"PlatformGatewayPolicy": true,
	}
	return supportedKinds[kind]
}

// writeAfterResult writes what follows the result line of a written resource:
// the registration guidance of a Repository (CLI-RVER-01), and the advisory of
// a CITrust that the mode enforce would block (CLI-RVER-03), and the
// required-environment line of a CITrust whose subject sets environment
// (PLAT-CITR-26). created is true
// when the write created the resource. Neither one changes the exit status.
func writeAfterResult(stderr, guidanceOut io.Writer, kind string, written []byte, created bool, username string, lookup repoverify.ModeLookup) {
	switch kind {
	case "Repository":
		if err := repoverify.WriteGuidance(guidanceOut, written, username); err != nil {
			fmt.Fprintf(stderr, "The registration guidance is not available: %v\n", err)
		}
	case "CITrust":
		// The required-environment line of PLAT-CITR-26 goes to standard error.
		if err := requiredenvironment.WriteCITrust(stderr, written); err != nil {
			fmt.Fprintf(stderr, "The required environment of the CI trust is not available: %v\n", err)
		}
		if err := repoverify.WriteCITrustAdvisory(stderr, written, created, lookup); err != nil {
			fmt.Fprintf(stderr, "The CI trust advisory is not available: %v\n", err)
		}
	}
}

// applyResource creates or updates resource. It returns the result line fields
// and the response body of the write.
func applyResource(conn *connection.Connection, resource Resource) (map[string]interface{}, []byte, error) {
	kind := resource.Kind
	name := getName(resource)

	if name == "" {
		return nil, nil, fmt.Errorf("resource missing metadata.name")
	}

	// Map kind to API path
	var basePath string
	switch kind {
	case "Gateway":
		basePath = urls.GatewaysPath
	case "ManagedCluster":
		basePath = urls.ManagedClustersPath
	case "Role":
		basePath = urls.RolesPath
	case "RoleBinding":
		basePath = urls.RoleBindingsPath
	case "AgentRuntime":
		basePath = urls.AgentRuntimesPath
	case "SandboxTemplate":
		basePath = urls.SandboxTemplatesPath
	case "ProviderSpec":
		basePath = urls.ProviderSpecsPath
	case "ProviderBinding":
		basePath = urls.ProviderBindingsPath
	case "InferenceRoute":
		basePath = urls.InferenceRoutesPath
	case "SecretSource":
		basePath = urls.SecretSourcesPath
	case "Repository":
		basePath = urls.RepositoriesPath
	case "CIProvider":
		basePath = urls.CIProvidersPath
	case "CITrust":
		basePath = urls.CITrustsPath
	case "PlatformGatewayPolicy":
		basePath = urls.PlatformGatewayPoliciesPath
	default:
		return nil, nil, fmt.Errorf("unsupported kind: %s", kind)
	}

	// Check if resource exists
	existing, err := getResourceByName(conn, basePath, name)
	if err != nil {
		return nil, nil, err
	}

	// Merge spec into resource body
	body := make(map[string]interface{})
	if resource.Spec != nil {
		for k, v := range resource.Spec {
			body[k] = v
		}
	}
	body["name"] = name

	// Add metadata fields if present
	if resource.Metadata != nil {
		if desc, ok := resource.Metadata["description"].(string); ok {
			body["description"] = desc
		}
	}

	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}

	var (
		resp   *http.Response
		status string
	)
	if existing == nil {
		resp, err = conn.Post(basePath, bytes.NewReader(bodyJSON))
		status = "created"
	} else {
		existingID, ok := existing["id"].(string)
		if !ok {
			return nil, nil, fmt.Errorf("existing resource has no id")
		}
		resp, err = conn.Patch(basePath+"/"+existingID, bytes.NewReader(bodyJSON))
		status = "configured"
	}
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("can't read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK && (existing != nil || resp.StatusCode != http.StatusCreated) {
		// A CITrust for a repository without a Verified registration is
		// refused in the mode enforce; say how to register it (CLI-RVER-03).
		if kind == "CITrust" {
			if explained := repoverify.ExplainCITrustWrite(resp.StatusCode, respBody, bodyJSON); explained != nil {
				return nil, nil, explained
			}
		}
		return nil, nil, fmt.Errorf("API returned %d: %s", resp.StatusCode, string(respBody))
	}

	return map[string]interface{}{
		"kind":   kind,
		"name":   name,
		"status": status,
	}, respBody, nil
}

func getResourceByName(conn *connection.Connection, basePath, name string) (map[string]interface{}, error) {
	// TSL (Tree Search Language) requires values containing hyphens or other
	// special characters to be single-quoted; double an embedded single quote.
	quotedName := "'" + strings.ReplaceAll(name, "'", "''") + "'"
	listResp, err := conn.List(basePath, 1, 100, "name = "+quotedName, "")
	if err != nil {
		return nil, err
	}

	for _, item := range listResp.Items {
		var resource map[string]interface{}
		if err := json.Unmarshal(item, &resource); err != nil {
			continue
		}
		if resourceName, ok := resource["name"].(string); ok && resourceName == name {
			return resource, nil
		}
	}

	return nil, nil
}
