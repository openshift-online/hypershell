package platformServiceAccountOwners

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var args struct {
	serviceAccountID string
	userID           string
	output           string
}

var Cmd = &cobra.Command{
	Use:     "platformServiceAccountOwners [flags]",
	Aliases: []string{"platformServiceAccountOwner", "platform-service-account-owners"},
	Short:   "List the owners of a platform service account",
	Args:    cobra.NoArgs,
	RunE:    run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.serviceAccountID, "service-account-id", "", "Platform service account ID.")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
}

func run(cmd *cobra.Command, _ []string) error {
	if args.serviceAccountID == "" {
		return fmt.Errorf("--service-account-id is required")
	}
	if err := psa.ValidateOutput(args.output); err != nil {
		return err
	}
	response, status, err := psa.Call(http.MethodGet, psa.OwnersPath(args.serviceAccountID), nil, nil, http.StatusOK)
	if err != nil {
		return fmt.Errorf("can't list owners: %w", err)
	}
	if status == http.StatusNoContent {
		response = psa.Status("removed", args.userID)
	}
	return psa.Write(cmd.OutOrStdout(), response)
}
