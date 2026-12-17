// Package platformGatewayPolicyGateways lists the per-gateway rollout entries
// of one platform gateway policy (CLI-EXT-06, PLAT-PGP-23), one page at a time.
package platformGatewayPolicyGateways

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/arguments"
	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/output"
	"github.com/openshift-online/hypershell/components/cli/pkg/platformpolicy"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var args struct {
	page      int
	size      int
	search    string
	orderBy   string
	noHeaders bool
	columns   string
	outputFmt string
}

var Cmd = &cobra.Command{
	Use:     "platformGatewayPolicyGateways POLICY_ID [flags]",
	Aliases: []string{"platform-gateway-policy-gateways"},
	Short:   "List the per-gateway rollout of a platform gateway policy",
	Long: "List one page of a platform gateway policy's per-gateway rollout entries:\n" +
		"condition, revisions, effective mode, non-compliant sandboxes, and 24-hour\n" +
		"would-reject counts. --page, --size, --search, and --order-by are passed to\n" +
		"the API unchanged; the API bounds --size to 1-100.\n\n" +
		"Examples:\n" +
		"  hsctl list platform-gateway-policy-gateways 2abc123\n" +
		"  hsctl list platform-gateway-policy-gateways 2abc123 --size 50 --page 2\n" +
		"  hsctl list platform-gateway-policy-gateways 2abc123 --search \"condition = 'Failed'\"",
	Args: cobra.ExactArgs(1),
	RunE: run,
}

func init() {
	fs := Cmd.Flags()
	fs.IntVar(&args.page, "page", 1, "Page number.")
	fs.IntVar(&args.size, "size", 20, "Page size (the API accepts 1-100).")
	fs.StringVar(&args.search, "search", "", "Search filter over gateway_id, gateway_name, and condition.")
	fs.StringVar(&args.orderBy, "order-by", "", "Order by gateway_name, gateway_id, condition, would_reject_24h, or updated_at (default gateway_name asc).")
	arguments.AddNoHeadersFlag(fs, &args.noHeaders)
	arguments.AddColumnsFlag(fs, &args.columns, "gateway_id, gateway_name, condition, revision, applied_revision, effective_mode, non_compliant_sandbox_count, would_reject_24h, observed_at")
	arguments.AddOutputFlag(fs, &args.outputFmt)
}

func run(cmd *cobra.Command, argv []string) error {
	ctx := context.Background()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	// Size is not validated here: the API owns the bound, and its 400 names the
	// offending parameter (CLI-EXT-06.03).
	query := url.Values{
		"page": {strconv.Itoa(args.page)},
		"size": {strconv.Itoa(args.size)},
	}
	if args.search != "" {
		query.Set("search", args.search)
	}
	if args.orderBy != "" {
		query.Set("orderBy", args.orderBy)
	}

	body, err := platformpolicy.Request(conn, http.MethodGet, urls.PlatformGatewayPolicyGatewaysPath(argv[0]), query, nil,
		"list platform gateway policy gateways", "", http.StatusOK)
	if err != nil {
		return err
	}

	if args.outputFmt == "json" {
		return dump.Pretty(cmd.OutOrStdout(), body)
	}

	var page struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return fmt.Errorf("can't parse platform gateway policy gateways: %w", err)
	}

	printer, err := output.NewPrinter().
		Writer(cmd.OutOrStdout()).
		Pager(cfg.Pager).
		Build(ctx)
	if err != nil {
		return err
	}
	defer printer.Close()

	table, err := printer.NewTable().
		Name("platformGatewayPolicyGateways").
		Columns(args.columns).
		Build(ctx)
	if err != nil {
		return err
	}
	defer table.Close()

	if !args.noHeaders {
		if err := table.WriteHeaders(); err != nil {
			return err
		}
	}
	for _, item := range page.Items {
		if err := table.WriteRawObject(item); err != nil {
			return err
		}
	}
	return nil
}
