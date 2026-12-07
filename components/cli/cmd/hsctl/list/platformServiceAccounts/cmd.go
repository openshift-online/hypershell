package platformServiceAccounts

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

var args struct {
	page       int
	size       int
	status     string
	search     string
	costCenter string
	sort       string
	order      string
	output     string
}

var Cmd = &cobra.Command{
	Use:     "platformServiceAccounts [flags]",
	Aliases: []string{"platformServiceAccount", "platform-service-accounts", "platform-service-account"},
	Short:   "List the platform service accounts you own",
	Long:    "List the platform service accounts you own. A platform administrator sees every account.",
	Args:    cobra.NoArgs,
	RunE:    run,
}

func init() {
	flags := Cmd.Flags()
	flags.IntVar(&args.page, "page", 1, "Page number.")
	flags.IntVar(&args.size, "size", 20, "Page size (1-100).")
	flags.StringVar(&args.status, "status", "", "Status filter.")
	flags.StringVar(&args.search, "search", "", "Case-insensitive literal search in name, client ID and subject.")
	flags.StringVar(&args.costCenter, "cost-center", "", "Show only accounts with this cost center.")
	flags.StringVar(&args.sort, "sort", "created_at", "Sort field: name, status or created_at.")
	flags.StringVar(&args.order, "order", "desc", "Sort order: asc or desc.")
	flags.StringVarP(&args.output, "output", "o", "json", "Structured output format (json).")
}

func run(cmd *cobra.Command, _ []string) error {
	if err := psa.ValidateOutput(args.output); err != nil {
		return err
	}
	query := url.Values{"page": {strconv.Itoa(args.page)}, "size": {strconv.Itoa(args.size)}, "sort": {args.sort}, "order": {args.order}}
	if args.status != "" {
		query.Set("status", args.status)
	}
	if args.search != "" {
		query.Set("search", args.search)
	}
	if args.costCenter != "" {
		query.Set("cost_center", args.costCenter)
	}
	response, _, err := psa.Call(http.MethodGet, psa.CollectionPath(), query, nil, http.StatusOK)
	if err != nil {
		return fmt.Errorf("can't list platform service accounts: %w", err)
	}
	return psa.Write(cmd.OutOrStdout(), response)
}
