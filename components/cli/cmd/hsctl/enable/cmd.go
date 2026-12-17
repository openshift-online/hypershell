// Package enable holds the hand-written 'hsctl enable' commands.
package enable

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var output string

var Cmd = &cobra.Command{
	Use:   "enable RESOURCE ID",
	Short: "Allow a disabled resource to be used again",
}

var accountCmd = &cobra.Command{
	Use:     "platformServiceAccount ID [flags]",
	Aliases: []string{"platform-service-account"},
	Short:   "Let a disabled platform service account obtain tokens again",
	Long:    "Enable a disabled account. Its client secret is unchanged.",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, argv []string) error {
		if err := psa.ValidateOutput(output); err != nil {
			return err
		}
		response, _, err := psa.Call(http.MethodPost, psa.ActionPath(argv[0], "enable"), nil, nil, http.StatusOK, http.StatusAccepted)
		if err != nil {
			return fmt.Errorf("can't enable platform service account: %w", err)
		}
		return psa.Write(cmd.OutOrStdout(), response)
	},
}

func init() {
	accountCmd.Flags().StringVarP(&output, "output", "o", "json", "Structured output format (json).")
	Cmd.AddCommand(accountCmd)
}
