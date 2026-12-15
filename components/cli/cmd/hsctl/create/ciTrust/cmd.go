package ciTrust

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/repoverify"
	"github.com/openshift-online/hypershell/components/cli/pkg/requiredenvironment"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var args struct {
	ciProviderID string
	gatewayID    string
	role         string
	repository   string
	projectPath  string
	ref          string
	environment  string
	events       []string
	refProtected bool
	bodyFile     string
}

var Cmd = &cobra.Command{
	Use:   "ciTrust [flags]",
	Short: "Create a CI trust",
	Long: "Create a CI trust (enable CI federation on a gateway you own).\n\n" +
		"Examples:\n" +
		"  hsctl create ciTrust --ci-provider-id <id> --gateway-id <id> --role openshell-user --repository myorg/myrepo\n" +
		"  hsctl create ciTrust --ci-provider-id <id> --gateway-id <id> --role openshell-user --repository myorg/myrepo --events issues,push --environment prod\n" +
		"  hsctl create ciTrust --body request.json",
	Args: cobra.NoArgs,
	RunE: run,
}

func init() {
	fs := Cmd.Flags()
	fs.StringVar(&args.ciProviderID, "ci-provider-id", "", "CI provider ID to trust.")
	fs.StringVar(&args.gatewayID, "gateway-id", "", "Gateway ID to enable CI on (must be owned by caller).")
	fs.StringVar(&args.role, "role", "", "Gateway role granted to federated CI sessions.")
	fs.StringVar(&args.repository, "repository", "", "GitHub repository (owner/name) or Forgejo repository to match.")
	fs.StringVar(&args.projectPath, "project-path", "", "GitLab project path (group/project) to match.")
	fs.StringVar(&args.ref, "ref", "", "Optional ref constraint (e.g. refs/heads/main).")
	fs.StringVar(&args.environment, "environment", "", "Optional environment that the CI job must run in (GitHub Environment, GitLab environment).")
	fs.StringSliceVar(&args.events, "events", nil, "GitHub only: comma-separated event names whose runs the CI token broker accepts for this trust; may be repeated. "+
		"Without it the broker accepts push, schedule, workflow_dispatch. The direct Keycloak exchange does not check events. pull_request_target cannot be listed.")
	fs.BoolVar(&args.refProtected, "ref-protected", false, "Require protected ref (GitLab only).")
	fs.StringVar(&args.bodyFile, "body", "", "File containing the request body as JSON.")
}

func run(cmd *cobra.Command, argv []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	var body []byte

	if args.bodyFile != "" {
		body, err = os.ReadFile(args.bodyFile)
		if err != nil {
			return fmt.Errorf("can't read body file: %w", err)
		}
	} else {
		request := map[string]interface{}{}
		if args.ciProviderID != "" {
			request["ci_provider_id"] = args.ciProviderID
		}
		if args.gatewayID != "" {
			request["gateway_id"] = args.gatewayID
		}
		if args.role != "" {
			request["role"] = args.role
		}

		subject := map[string]interface{}{}
		if args.repository != "" {
			subject["repository"] = args.repository
		}
		if args.projectPath != "" {
			subject["project_path"] = args.projectPath
		}
		if args.ref != "" {
			subject["ref"] = args.ref
		}
		if args.environment != "" {
			subject["environment"] = args.environment
		}
		if cmd.Flags().Changed("events") {
			subject["events"] = eventNames(args.events)
		}
		if cmd.Flags().Changed("ref-protected") {
			subject["ref_protected"] = args.refProtected
		}
		if len(subject) > 0 {
			request["subject"] = subject
		}

		body, err = json.Marshal(request)
		if err != nil {
			return fmt.Errorf("can't marshal request: %w", err)
		}
	}

	resp, err := conn.Post(urls.CITrustsPath, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("can't create CI trust: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %w", err)
	}

	if resp.StatusCode != 201 && resp.StatusCode != 200 {
		// In the mode enforce a trust needs a Verified Repository registration
		// of its repository; say how to register and verify it (CLI-RVER-03).
		if explained := repoverify.ExplainCITrustWrite(resp.StatusCode, respBody, body); explained != nil {
			return explained
		}
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(respBody))
	}

	if err := dump.Pretty(cmd.OutOrStdout(), respBody); err != nil {
		return err
	}
	// The required-environment line goes to standard error and does not change
	// the exit status of a successful write (PLAT-CITR-26).
	if err := requiredenvironment.WriteCITrust(cmd.ErrOrStderr(), respBody); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "The required environment of the CI trust is not available: %v\n", err)
	}
	// In the mode observe the write succeeds; the advisory says what enforce
	// would block, and is not an error (CLI-RVER-03).
	// A failure to write the advisory does not change the exit status of a
	// successful write.
	if err := repoverify.WriteCITrustAdvisory(cmd.ErrOrStderr(), respBody, true, repoverify.ConnectionModeLookup(conn)); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "The CI trust advisory is not available: %v\n", err)
	}
	return nil
}

// eventNames trims each --events entry and drops empty entries, so
// `--events "issues, push"` sends ["issues","push"] and not " push". An empty
// result is sent as an empty list, which the API refuses with a clear reason.
func eventNames(raw []string) []string {
	names := make([]string, 0, len(raw))
	for _, name := range raw {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			names = append(names, trimmed)
		}
	}
	return names
}
