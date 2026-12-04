// Package rebuild holds the hand-written hsctl rebuild command
// (gateway-backup-restore.spec.md GTW-BKP-17). It sits beside the generated
// verbs, like apply and revoke.
package rebuild

import (
	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/rebuild/gatewayRestore"
)

var Cmd = &cobra.Command{
	Use:   "rebuild RESOURCE ID",
	Short: "Rebuild what a resource restored",
}

func init() {
	Cmd.AddCommand(gatewayRestore.Cmd)
}
