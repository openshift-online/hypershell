// Package gateway: cmd.go is hand-maintained: it is listed in HAND_MAINTAINED in
// scripts/generate-cli.sh. Its standard output is the same as the generated get
// command's; after it, it writes the source lines of an imported gateway to
// standard error (hsctl-extension-commands.spec.md, CLI-EXT-07).
package gateway

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/dump"
	"github.com/openshift-online/hypershell/components/cli/pkg/sourcelink"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var Cmd = &cobra.Command{
	Use:     "gateway ID",
	Aliases: []string{"gateways"},
	Short:   "Get a gateway by ID",
	Long:    "Get a gateway by ID and display its details",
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

	resp, err := conn.Get(urls.GatewayPath(id), nil)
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

	if err := dump.Pretty(os.Stdout, body); err != nil {
		return err
	}
	// The source lines of an imported resource go to standard error and do not
	// change standard output or the exit status (CLI-EXT-07).
	sourcelink.WriteForConnection(cmd.ErrOrStderr(), conn, body)
	return nil
}
