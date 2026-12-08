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
	user             string
	account          string
	role             string
	workspaceCreator bool
	output           string
}

var Cmd = &cobra.Command{
	Use:     "gatewayAccess [flags]",
	Aliases: []string{"gateway-access"},
	Short:   "Grant a user or a platform service account access to a gateway",
	Long: "Grant owner, admin, or user access to a gateway.\n\n" +
		"Name a user with --user. The user must exist in the identity directory.\n" +
		"Name a platform service account with --service-account-id.\n" +
		"--workspace-creator lets that account create workspaces on the gateway and own\n" +
		"the ones it created; it is accepted only with --role user and a platform\n" +
		"service account.",
	Args: cobra.NoArgs,
	RunE: run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.gatewayID, "gateway-id", "", "Gateway ID.")
	flags.StringVar(&args.user, "user", "", "Target username from the identity directory.")
	flags.StringVar(&args.account, "service-account-id", "", "Target platform service account ID, in place of --user.")
	flags.StringVar(&args.role, "role", "user", "Access role: owner, admin, or user.")
	flags.BoolVar(&args.workspaceCreator, "workspace-creator", false, "Let a user-role platform service account create and own workspaces on the gateway.")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
}

func run(cmd *cobra.Command, _ []string) error {
	if args.gatewayID == "" {
		return fmt.Errorf("--gateway-id is required")
	}
	if (args.user == "") == (args.account == "") {
		return fmt.Errorf("give exactly one of --user and --service-account-id")
	}
	if err := gatewayaccess.ValidateRole(args.role); err != nil {
		return err
	}
	if err := gatewayaccess.ValidateOutput(args.output); err != nil {
		return err
	}
	request := map[string]any{"role": args.role}
	if args.account != "" {
		request["service_account_id"] = args.account
	} else {
		request["username"] = args.user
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
	response, _, err := gatewayaccess.Request(conn, http.MethodPost, gatewayaccess.CollectionPath(args.gatewayID), nil, bytes.NewReader(body), http.StatusCreated)
	if err != nil {
		return fmt.Errorf("can't grant gateway access: %w", err)
	}
	return gatewayaccess.WriteJSON(cmd.OutOrStdout(), response)
}
