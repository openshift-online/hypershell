package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

// This command is hand-maintained (see HAND_MAINTAINED in
// scripts/generate-cli.sh): the CLI generator emits an array-valued PATCH field
// as a single string flag, but allowed_pod_labels is a list in the REST contract
// (data-model.spec.md PLAT-DATA-37), so the flag repeats and the body carries a
// JSON array.

var args struct {
	name             string
	targetBundle     string
	allowedPodLabels []string
	bodyFile         string
}

var Cmd = &cobra.Command{
	Use:     "gateway ID [flags]",
	Aliases: []string{"gateways"},
	Short:   "Update a gateway by ID",
	Long: "Update a gateway by ID using PATCH. Only the flags that are set are sent.\n\n" +
		"--target-bundle and --allowed-pod-labels are platform:admin only. Repeat\n" +
		"--allowed-pod-labels once per pattern, or pass it empty to clear the list and\n" +
		"inherit the deployment-wide setting.\n\n" +
		"Examples:\n" +
		"  hsctl update gateway ID --name <value>\n" +
		"  hsctl update gateway ID --target-bundle current#2026-12-07\n" +
		"  hsctl update gateway ID --allowed-pod-labels 'openclaw.dev/*' --allowed-pod-labels app.kubernetes.io/name\n" +
		"  hsctl update gateway ID --allowed-pod-labels ''\n" +
		"  hsctl update gateway ID --body request.json",
	Args: cobra.ExactArgs(1),
	RunE: run,
}

func init() {
	fs := Cmd.Flags()
	fs.StringVar(&args.name, "name", "", "name value.")
	fs.StringVar(&args.targetBundle, "target-bundle", "", "target_bundle value.")
	fs.StringArrayVar(&args.allowedPodLabels, "allowed-pod-labels", nil,
		"allowed_pod_labels entry (a Pod label key or '<prefix>/*' pattern). Repeat the flag for several entries; an empty value clears the list.")
	fs.StringVar(&args.bodyFile, "body", "", "File containing the request body as JSON.")
}

func run(cmd *cobra.Command, argv []string) error {
	id := argv[0]

	var body []byte
	var err error
	if args.bodyFile != "" {
		body, err = os.ReadFile(args.bodyFile)
		if err != nil {
			return fmt.Errorf("can't read body file: %v", err)
		}
	} else {
		request := map[string]interface{}{}
		if cmd.Flags().Changed("name") {
			request["name"] = args.name
		}
		if cmd.Flags().Changed("target-bundle") {
			request["target_bundle"] = args.targetBundle
		}
		if cmd.Flags().Changed("allowed-pod-labels") {
			// An explicit empty value is the documented clear; anything else is
			// sent as the array the REST contract takes.
			patterns := make([]string, 0, len(args.allowedPodLabels))
			for _, pattern := range args.allowedPodLabels {
				patterns = append(patterns, pattern)
			}
			request["allowed_pod_labels"] = patterns
		}
		if len(request) == 0 {
			return fmt.Errorf("nothing to update: set at least one field flag or pass --body")
		}
		body, err = json.Marshal(request)
		if err != nil {
			return fmt.Errorf("can't marshal request: %v", err)
		}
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

	resp, err := conn.Patch(urls.GatewayPath(id), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("can't update gateway: %v", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %v", err)
	}

	switch resp.StatusCode {
	case 200, 202:
	case 204:
		fmt.Fprintf(os.Stdout, "Gateway %s updated.\n", id)
		return nil
	default:
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(respBody))
	}

	return dump.Pretty(os.Stdout, respBody)
}
