package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/serviceaccount"
	"github.com/openshift-online/hypershell/components/cli/pkg/servicerouting"
)

// The generated update and get gateway commands know nothing about the
// transitional routing record, so the cutover flags, the opt-out warning and
// the routing summary are added here without touching the generated files
// (OSG-SVXT-06).

// otherUpdateFlags are the generated update gateway flags a cutover cannot be
// combined with: the cutover is its own request.
var otherUpdateFlags = []string{"name", "service-discovery-enabled", "target-bundle", "body"}

func apiConnection() (*connection.Connection, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	return connection.NewConnectionBuilder().Config(cfg).Build()
}

func requester(conn *connection.Connection) servicerouting.Requester {
	return func(method, path string, query url.Values, body io.Reader, accepted ...int) ([]byte, int, error) {
		return serviceaccount.Request(conn, method, path, query, body, accepted...)
	}
}

func gatewayPath(id string) string {
	return "/api/hypershell/v1/gateways/" + url.PathEscape(id)
}

// wireServiceRouting adds --service-routing and --confirm-cutover to update
// gateway, warns before an opt-out on a legacy gateway, and adds the routing
// summary to get gateway.
func wireServiceRouting(update, get *cobra.Command) {
	var routing string
	var confirm bool
	update.Flags().StringVar(&routing, "service-routing", "", "Request the cutover of a legacy gateway to direct routing. The only value is direct; requires --confirm-cutover.")
	update.Flags().BoolVar(&confirm, "confirm-cutover", false, "Confirm that the gateway's current gateway URLs stop working permanently")
	update.Example = "  hsctl update gateway ID --service-routing=direct                      # print the cutover review\n" +
		"  hsctl update gateway ID --service-routing=direct --confirm-cutover    # request the cutover"
	updateBase := update.RunE
	update.RunE = func(cmd *cobra.Command, argv []string) error {
		flags := cmd.Flags()
		if flags.Changed("service-routing") {
			return runCutover(cmd, argv[0], routing, confirm)
		}
		if flags.Changed("confirm-cutover") {
			return fmt.Errorf("--confirm-cutover applies only with --service-routing=%s", servicerouting.Direct)
		}
		if optOut(cmd) {
			warnLegacyOptOut(cmd, argv[0])
		}
		return updateBase(cmd, argv)
	}

	getBase := get.RunE
	get.RunE = func(cmd *cobra.Command, argv []string) error {
		if show, _ := cmd.Flags().GetBool("show-connection"); show {
			return getBase(cmd, argv)
		}
		return runGetGateway(cmd, argv[0])
	}
}

// runCutover prints the review and, only with --confirm-cutover, requests the
// cutover with the reviewed version (OSG-SVXT-06).
func runCutover(cmd *cobra.Command, id, routing string, confirm bool) error {
	if err := servicerouting.ValidateFlag(routing); err != nil {
		return err
	}
	for _, name := range otherUpdateFlags {
		if cmd.Flags().Changed(name) {
			return fmt.Errorf("--service-routing cannot be combined with --%s; run the cutover as its own command", name)
		}
	}
	conn, err := apiConnection()
	if err != nil {
		return err
	}
	defer conn.Close()
	request := requester(conn)
	inventory, err := servicerouting.ReadInventory(request, id)
	if err != nil {
		return err
	}
	if inventory.Cutover == nil {
		return fmt.Errorf("gateway %s does not use legacy routing, so there is nothing to cut over", id)
	}
	if err := servicerouting.WriteReview(cmd.OutOrStdout(), id, inventory); err != nil {
		return err
	}
	if !confirm {
		return servicerouting.ConfirmationRequired(id)
	}
	phase, err := servicerouting.Request(request, id, inventory.Cutover.Version)
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "\nCutover of gateway %s requested (phase: %s). Follow its progress with hsctl get gateway %s.\n", id, phase, id)
	return nil
}

// optOut reports whether this update turns service exposure off, through the
// flag or a --body file.
func optOut(cmd *cobra.Command) bool {
	flags := cmd.Flags()
	if flags.Changed("service-discovery-enabled") {
		enabled, err := flags.GetBool("service-discovery-enabled")
		return err == nil && !enabled
	}
	if !flags.Changed("body") {
		return false
	}
	path, err := flags.GetString("body")
	if err != nil {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		// The generated command reports the unreadable file.
		return false
	}
	var body struct {
		Enabled *bool `json:"service_discovery_enabled"`
	}
	return json.Unmarshal(data, &body) == nil && body.Enabled != nil && !*body.Enabled
}

// warnLegacyOptOut writes to standard error that an opt-out on a legacy
// gateway ends its gateway URLs permanently (OSG-SVXT-04, OSG-SVXT-06). The
// opt-out itself is not blocked: it is the owner's documented way out.
func warnLegacyOptOut(cmd *cobra.Command, id string) {
	gateway, err := readGateway(id)
	switch {
	case err != nil:
		fmt.Fprint(cmd.ErrOrStderr(), servicerouting.UnknownRoutingWarning(id))
	case gateway.Legacy():
		fmt.Fprint(cmd.ErrOrStderr(), servicerouting.OptOutWarning(id))
	}
}

func readGateway(id string) (servicerouting.Gateway, error) {
	conn, err := apiConnection()
	if err != nil {
		return servicerouting.Gateway{}, err
	}
	defer conn.Close()
	data, _, err := serviceaccount.Request(conn, "GET", gatewayPath(id), nil, nil, 200)
	if err != nil {
		return servicerouting.Gateway{}, err
	}
	return servicerouting.ParseGateway(data)
}

// runGetGateway prints the gateway as the generated command does, then its
// service routing and cutover phase on standard error so the JSON on standard
// output stays machine-readable (OSG-SVXT-06).
func runGetGateway(cmd *cobra.Command, id string) error {
	conn, err := apiConnection()
	if err != nil {
		return err
	}
	defer conn.Close()
	resp, err := conn.Get(gatewayPath(id), nil)
	if err != nil {
		return fmt.Errorf("can't retrieve gateway: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %v", err)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(body))
	}
	if err := dump.Pretty(cmd.OutOrStdout(), body); err != nil {
		return err
	}
	gateway, err := servicerouting.ParseGateway(body)
	if err != nil {
		return err
	}
	fmt.Fprint(cmd.ErrOrStderr(), servicerouting.Summary(gateway))
	return nil
}
