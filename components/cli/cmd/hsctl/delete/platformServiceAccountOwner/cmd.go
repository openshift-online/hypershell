package platformServiceAccountOwner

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
	Use:     "platformServiceAccountOwner [flags]",
	Aliases: []string{"platform-service-account-owner"},
	Short:   "Remove an owner from a platform service account",
	Args:    cobra.NoArgs,
	RunE:    run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.serviceAccountID, "service-account-id", "", "Platform service account ID.")
	flags.StringVar(&args.userID, "user-id", "", "User ID of the owner.")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
}

func run(cmd *cobra.Command, _ []string) error {
	if args.serviceAccountID == "" {
		return fmt.Errorf("--service-account-id is required")
	}
	if args.userID == "" {
		return fmt.Errorf("--user-id is required")
	}
	if err := psa.ValidateOutput(args.output); err != nil {
		return err
	}
	response, status, err := psa.Call(http.MethodDelete, psa.OwnerPath(args.serviceAccountID, args.userID), nil, nil, http.StatusNoContent)
	if err != nil {
		return fmt.Errorf("can't remove owner: %w", err)
	}
	if status == http.StatusNoContent {
		response = psa.Status("removed", args.userID)
	}
	return psa.Write(cmd.OutOrStdout(), response)
}
