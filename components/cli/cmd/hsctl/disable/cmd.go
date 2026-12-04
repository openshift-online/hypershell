// Package disable holds the hand-written 'hsctl disable' commands.
package disable

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var output string

var Cmd = &cobra.Command{
	Use:   "disable RESOURCE ID",
	Short: "Stop a resource from being used, without deleting it",
}

var accountCmd = &cobra.Command{
	Use:     "platformServiceAccount ID [flags]",
	Aliases: []string{"platform-service-account"},
	Short:   "Stop a platform service account from obtaining tokens",
	Long:    "Disable the account. It keeps its gateways, its access and its client secret, and can be enabled again.",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, argv []string) error {
		if err := psa.ValidateOutput(output); err != nil {
			return err
		}
		response, _, err := psa.Call(http.MethodPost, psa.ActionPath(argv[0], "disable"), nil, nil, http.StatusOK, http.StatusAccepted)
		if err != nil {
			return fmt.Errorf("can't disable platform service account: %w", err)
		}
		return psa.Write(cmd.OutOrStdout(), response)
	},
}

func init() {
	accountCmd.Flags().StringVarP(&output, "output", "o", "json", "Structured output format (json).")
	Cmd.AddCommand(accountCmd)
}
