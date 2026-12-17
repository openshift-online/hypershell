// Package regenerate holds the hand-written 'hsctl regenerate' commands.
package regenerate

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var args struct {
	output     string
	outputFile string
}

var Cmd = &cobra.Command{
	Use:   "regenerate RESOURCE ID",
	Short: "Replace a credential with a new one",
}

var secretCmd = &cobra.Command{
	Use:     "platformServiceAccountSecret ID [flags]",
	Aliases: []string{"platform-service-account-secret"},
	Short:   "Replace the client secret of a platform service account",
	Long: "Replace the client secret. The old secret stops working at once.\n\n" +
		"The new secret is returned once and is written only to the selected output.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, argv []string) error {
		if err := psa.ValidateOutput(args.output); err != nil {
			return err
		}
		if err := psa.CallWithSecret(cmd.OutOrStdout(), args.outputFile, http.MethodPost, psa.ActionPath(argv[0], "regenerate_secret"), nil, http.StatusOK); err != nil {
			return fmt.Errorf("can't regenerate the client secret: %w", err)
		}
		return nil
	},
}

func init() {
	flags := secretCmd.Flags()
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
	flags.StringVar(&args.outputFile, "output-file", "", "Create a new mode-0600 file instead of writing the credential bundle to stdout. Use - for stdout.")
	Cmd.AddCommand(secretCmd)
}
