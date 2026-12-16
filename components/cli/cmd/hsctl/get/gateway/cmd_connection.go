// cmd_connection.go is hand-authored. cmd.go (basic get-by-ID, with the source
// lines of CLI-EXT-07) is hand-maintained with the generated command's standard
// output; this file extends Cmd with the --show-connection feature.
package gateway

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/pkg/config"
	"github.com/openshift-online/hypershell/components/cli/pkg/connection"
	"github.com/openshift-online/hypershell/components/cli/pkg/gatewayconnect"
	"github.com/openshift-online/hypershell/components/cli/pkg/saauth"
	"github.com/openshift-online/hypershell/components/cli/pkg/urls"
)

var showConnection bool

func init() {
	Cmd.Flags().BoolVar(&showConnection, "show-connection", false, "Print openshell connection instructions for the gateway")
	base := Cmd.RunE
	Cmd.RunE = func(cmd *cobra.Command, argv []string) error {
		if !showConnection {
			return base(cmd, argv)
		}
		id := argv[0]
		// A platform service account has no browser login (PLAT-PSA-17).
		if _, active := saauth.Active(); active {
			gatewayconnect.WriteServiceAccountInstructions(os.Stdout, id)
			return nil
		}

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
			return fmt.Errorf("can't retrieve gateway: %w", err)
		}
		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("can't read response: %w", err)
		}

		if resp.StatusCode != 200 {
			return fmt.Errorf("API returned %d: %s", resp.StatusCode, string(body))
		}

		return gatewayconnect.WriteInstructions(os.Stdout, body)
	}
}
