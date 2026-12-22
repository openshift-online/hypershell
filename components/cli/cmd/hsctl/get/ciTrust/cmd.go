package ciTrust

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
	Use:     "ciTrust ID",
	Aliases: []string{"ciTrusts"},
	Short:   "Get a CI trust by ID",
	Long:    "Get a CI trust by ID and display its details",
	Args:    cobra.ExactArgs(1),
	RunE:    run,
}

func run(cmd *cobra.Command, argv []string) error {
	id := argv[0]

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	conn, err := connection.NewConnection().Config(cfg).Build()
	if err != nil {
		return err
	}
	defer conn.Close()

	resp, err := conn.Get(urls.CITrustPath(id), nil)
	if err != nil {
		return fmt.Errorf("can't retrieve CI trust: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("can't read response: %w", err)
	}

	if resp.StatusCode != 200 {
		return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(body))
	}

	if err := dump.Pretty(os.Stdout, body); err != nil {
		return err
	}
	// The required-environment line goes to standard error and does not change
	// the exit status (PLAT-CITR-26).
	if err := requiredenvironment.WriteCITrust(cmd.ErrOrStderr(), body); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "The required environment of the CI trust is not available: %v\n", err)
	}
	// The source lines of an imported resource go to standard error and do not
	// change standard output or the exit status (CLI-EXT-07).
	sourcelink.WriteForConnection(cmd.ErrOrStderr(), conn, body)
	return nil
}
