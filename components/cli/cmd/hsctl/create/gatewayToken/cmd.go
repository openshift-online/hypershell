// Package gatewayToken holds the hand-written 'hsctl create gatewayToken'
// command (PLAT-PSA-17).
package gatewayToken

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/saauth"
)

var args struct {
	gatewayID  string
	outputFile string
}

var Cmd = &cobra.Command{
	Use:     "gatewayToken [flags]",
	Aliases: []string{"gateway-token"},
	Short:   "Get an access token for one gateway, as a platform service account",
	Long: "Get an access token that only the named gateway accepts. The current login must be a\n" +
		"platform service account with a role on that gateway.\n\n" +
		"The token is a credential. Prefer --output-file, which writes a file only you can read.",
	Args: cobra.NoArgs,
	RunE: run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.gatewayID, "gateway-id", "", "Gateway ID.")
	flags.StringVar(&args.outputFile, "output-file", "", "Write the token object to this file (mode 0600) and print nothing.")
}

func run(cmd *cobra.Command, _ []string) error {
	if args.gatewayID == "" {
		return fmt.Errorf("--gateway-id is required")
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
	defer stop()
	_, token, err := saauth.GatewayTokenFor(ctx, args.gatewayID)
	if errors.Is(err, saauth.ErrNotServiceAccount) {
		return fmt.Errorf("%w; a user logs in to a gateway with the openshell CLI, see 'hsctl get gateway %s --show-connection'", err, args.gatewayID)
	}
	if err != nil {
		return fmt.Errorf("can't get a gateway token: %w", err)
	}
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return err
	}
	if args.outputFile != "" {
		return saauth.WritePrivateFile(args.outputFile, data)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
	return err
}
