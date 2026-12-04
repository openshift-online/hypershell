package get

import (
	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/gateway"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/gatewayBackup"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/gatewayRestore"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/managedCluster"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/platformServiceAccount"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/role"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/roleBinding"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/user"
)

var Cmd = &cobra.Command{
	Use:   "get RESOURCE ID",
	Short: "Get a specific resource by ID",
	Long:  "Get a specific resource by ID",
}

func init() {
	Cmd.AddCommand(gateway.Cmd)
	Cmd.AddCommand(gatewayBackup.Cmd)
	Cmd.AddCommand(gatewayRestore.Cmd)
	Cmd.AddCommand(managedCluster.Cmd)
	Cmd.AddCommand(platformServiceAccount.Cmd)
	Cmd.AddCommand(role.Cmd)
	Cmd.AddCommand(roleBinding.Cmd)
	Cmd.AddCommand(user.Cmd)
}
