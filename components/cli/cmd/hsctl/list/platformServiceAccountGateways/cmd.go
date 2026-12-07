package platformServiceAccountGateways

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var args struct {
	serviceAccountID string
	soleOwner        bool
	page             int
	size             int
	output           string
}

// Cmd lists the gateways of a platform service account that the caller can
// access. The response counts the others in hidden_count (PLAT-PSA-19).
var Cmd = &cobra.Command{
	Use:     "platformServiceAccountGateways [flags]",
	Aliases: []string{"platformServiceAccountGateway", "platform-service-account-gateways"},
	Short:   "List the gateways of a platform service account",
	Args:    cobra.NoArgs,
	RunE:    run,
}

func init() {
	flags := Cmd.Flags()
	flags.StringVar(&args.serviceAccountID, "service-account-id", "", "Platform service account ID.")
	flags.BoolVar(&args.soleOwner, "sole-owner", false, "List only gateways that the account solely owns.")
	flags.IntVar(&args.page, "page", 1, "Page number.")
	flags.IntVar(&args.size, "size", 20, "Page size (1-100).")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
}

func run(cmd *cobra.Command, _ []string) error {
	if args.serviceAccountID == "" {
		return fmt.Errorf("--service-account-id is required")
	}
	if err := psa.ValidateOutput(args.output); err != nil {
		return err
	}
	query := url.Values{"page": {strconv.Itoa(args.page)}, "size": {strconv.Itoa(args.size)}}
	if args.soleOwner {
		query.Set("sole_owner", "true")
	}
	response, _, err := psa.Call(http.MethodGet, psa.GatewaysPath(args.serviceAccountID), query, nil, http.StatusOK)
	if err != nil {
		return fmt.Errorf("can't list gateways: %w", err)
	}
	return psa.Write(cmd.OutOrStdout(), response)
}
