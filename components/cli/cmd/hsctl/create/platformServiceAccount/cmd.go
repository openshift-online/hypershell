package platformServiceAccount

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var args struct {
	name        string
	description string
	costCenter  string
	output      string
	outputFile  string
}

var Cmd = &cobra.Command{
	Use:     "platformServiceAccount [flags]",
	Aliases: []string{"platform-service-account"},
	Short:   "Create a platform service account",
	Long: "Create a service account that is not tied to one gateway. It can create gateways and be given access to others.\n\n" +
		"The client secret is returned once and is written only to the selected output.\n\n" +
		"Examples:\n" +
		"  hsctl create platformServiceAccount --name fleet-bot --cost-center cc-1042 --output-file ./fleet-bot.json",
	Args: cobra.NoArgs,
	RunE: run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.name, "name", "", "Account name.")
	flags.StringVar(&args.description, "description", "", "Optional description.")
	flags.StringVar(&args.costCenter, "cost-center", "", "Optional cost center the account's gateway costs are reported under.")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
	flags.StringVar(&args.outputFile, "output-file", "", "Create a new mode-0600 file instead of writing the credential bundle to stdout. Use - for stdout.")
}

func run(cmd *cobra.Command, _ []string) error {
	if args.name == "" {
		return fmt.Errorf("--name is required")
	}
	if err := psa.ValidateOutput(args.output); err != nil {
		return err
	}
	request := map[string]any{"name": args.name}
	if cmd.Flags().Changed("description") {
		request["description"] = args.description
	}
	if cmd.Flags().Changed("cost-center") {
		if err := psa.ValidateCostCenter(args.costCenter); err != nil {
			return err
		}
		request["cost_center"] = args.costCenter
	}
	if err := psa.CallWithSecret(cmd.OutOrStdout(), args.outputFile, http.MethodPost, psa.CollectionPath(), request, http.StatusCreated); err != nil {
		return fmt.Errorf("can't create platform service account: %w", err)
	}
	return nil
}
