// Package platformServiceAccount is hand-maintained: it is listed in
// HAND_MAINTAINED in scripts/generate-cli.sh. Its standard output is the same
// as the generated get command's; after it, it writes the required-environment
// line of each federated credential that sets environment to standard error
// (platform-service-accounts.spec.md "Imported accounts.", ci-trust-ext-api.spec.md
// PLAT-CITR-26).
package platformServiceAccount

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/requiredenvironment"
	"github.com/openshift-online/hypershell/components/cli/pkg/sourcelink"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var Cmd = &cobra.Command{
	Use:     "platformServiceAccount ID",
	Aliases: []string{"platformServiceAccounts"},
	Short:   "Get a platformServiceAccount by ID",
	Long:    "Get a platformServiceAccount by ID and display its details",
	Args:    cobra.ExactArgs(1),
	RunE:    run,
}

func run(cmd *cobra.Command, argv []string) error {
	id := argv[0]

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	conn, err := connection.NewConnectionBuilder().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	resp, err := conn.Get(urls.PlatformServiceAccountPath(id), nil)
	if err != nil {
		return fmt.Errorf("can't retrieve platformServiceAccount: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %v", err)
	}

	if resp.StatusCode != 200 {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(body))
	}

	if err := dump.Pretty(os.Stdout, body); err != nil {
		return err
	}
	// The required-environment lines go to standard error and do not change
	// the exit status (PLAT-CITR-26).
	if err := requiredenvironment.WritePlatformServiceAccount(cmd.ErrOrStderr(), body); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "The required environments of the federated credentials are not available: %v\n", err)
	}
	// The source lines of an imported resource go to standard error and do not
	// change standard output or the exit status (CLI-EXT-07).
	sourcelink.WriteForConnection(cmd.ErrOrStderr(), conn, body)
	return nil
}
