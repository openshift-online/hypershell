package gatewayAccess

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/gatewayaccess"
)

var args struct {
	gatewayID        string
	role             string
	workspaceCreator bool
	output           string
}

var Cmd = &cobra.Command{
	Use:     "gatewayAccess USER_ID [flags]",
	Aliases: []string{"gateway-access"},
	Short:   "Change a user's access role on a gateway",
	Long: "Change a user's access to owner, admin, or user. Only owners may assign, change, or revoke the owner role.\n\n" +
		"--workspace-creator sets the automation workspace creation grant on a user-role\n" +
		"platform service account. With neither --role nor --workspace-creator the\n" +
		"command changes nothing and fails.",
	Args: cobra.ExactArgs(1),
	RunE: run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.gatewayID, "gateway-id", "", "Gateway ID.")
	flags.StringVar(&args.role, "role", "", "New access role: owner, admin, or user.")
	flags.BoolVar(&args.workspaceCreator, "workspace-creator", false, "Set the workspace creation grant on a user-role platform service account.")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
}

func run(cmd *cobra.Command, argv []string) error {
	if args.gatewayID == "" {
		return fmt.Errorf("--gateway-id is required")
	}
	if args.role == "" && !args.workspaceCreator {
		return fmt.Errorf("give --role, --workspace-creator, or both")
	}
	if args.role != "" {
		if err := gatewayaccess.ValidateRole(args.role); err != nil {
			return err
		}
	}
	if err := gatewayaccess.ValidateOutput(args.output); err != nil {
		return err
	}
	request := map[string]any{}
	if args.role != "" {
		request["role"] = args.role
	}
	if args.workspaceCreator {
		request["workspace_creator"] = true
	}
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("can't encode request: %w", err)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()
	response, _, err := gatewayaccess.Request(conn, http.MethodPatch, gatewayaccess.ItemPath(args.gatewayID, argv[0]), nil, bytes.NewReader(body), http.StatusOK)
	if err != nil {
		return fmt.Errorf("can't change gateway access: %w", err)
	}
	return gatewayaccess.WriteJSON(cmd.OutOrStdout(), response)
}
