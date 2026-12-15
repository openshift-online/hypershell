// Package commands is the one registration of the hsctl command tree. The native
// hsctl (cmd/hsctl) and the browser module (cmd/hsctl-wasm) both build their
// trees here, so a command added to hsctl reaches the browser with no second
// registration (specs/platform/hsctl-browser-build.spec.md, CLI-WASM-01).
//
// The commands are package-level singletons, so a process builds one tree: call
// NewRoot or NewBrowserRoot once.
package commands

import (
	"fmt"
	"sync"

	"github.com/spf13/cobra"

	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/apply"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/connect"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/create"
	creategatewayaccess "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/create/gatewayAccess"
	creategatewaytoken "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/create/gatewayToken"
	createplatformserviceaccountowner "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/create/platformServiceAccountOwner"
	createserviceaccount "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/create/serviceAccount"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/delete"
	deletegatewayaccess "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/delete/gatewayAccess"
	deleteplatformserviceaccountowner "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/delete/platformServiceAccountOwner"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/disable"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/enable"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/extgroup"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get"
	getgateway "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/gateway"
	getserviceaccount "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/get/serviceAccount"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/list"
	listgatewayaccess "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/list/gatewayAccess"
	listplatformserviceaccountgateways "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/list/platformServiceAccountGateways"
	listplatformserviceaccountowners "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/list/platformServiceAccountOwners"
	listserviceaccounts "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/list/serviceAccounts"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/regenerate"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/register"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/revoke"
	secretsource "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/secretSource"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/update"
	updategateway "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/update/gateway"
	updategatewayaccess "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/update/gatewayAccess"
	updateserviceaccount "github.com/openshift-online/hypershell/components/cli/cmd/hsctl/update/serviceAccount"
	"github.com/openshift-online/hypershell/components/cli/cmd/hsctl/verify"
	psa "github.com/openshift-online/hypershell/components/cli/pkg/platformserviceaccount"
)

// NewRoot builds the native hsctl command tree: the shared commands plus the
// commands only the native binary has (hsctl tui, CLI-TUI-01).
func NewRoot() *cobra.Command {
	root := newRootCommand()
	addSharedCommands(root)
	addNativeCommands(root)
	rejectUnknownSubcommands(root)
	return root
}

func newRootCommand() *cobra.Command {
	return &cobra.Command{
		Use:           "hsctl",
		Short:         "hsctl CLI",
		Long:          "Command line tool for the HyperShell API server.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
}

var wireOnce sync.Once

// wireSubcommands attaches the hand-maintained commands to the generated parents.
// The parents are singletons, so this runs once per process even if a test
// builds a second tree.
func wireSubcommands() {
	wireOnce.Do(func() {
		// Service account commands are hand-maintained; the generated parents do not know them.
		create.Cmd.AddCommand(createserviceaccount.Cmd)
		get.Cmd.AddCommand(getserviceaccount.Cmd)
		list.Cmd.AddCommand(listserviceaccounts.Cmd)
		update.Cmd.AddCommand(updateserviceaccount.Cmd)

		// Gateway access is a scoped sub-collection (/gateways/{id}/access), like
		// service accounts, so its commands are hand-maintained too.
		create.Cmd.AddCommand(creategatewayaccess.Cmd)
		list.Cmd.AddCommand(listgatewayaccess.Cmd)
		update.Cmd.AddCommand(updategatewayaccess.Cmd)
		delete.Cmd.AddCommand(deletegatewayaccess.Cmd)

		// Platform service account owners are a scoped sub-collection, so their
		// commands are hand-maintained. The account commands themselves are
		// registered by the generated parents.
		list.Cmd.AddCommand(listplatformserviceaccountowners.Cmd)
		list.Cmd.AddCommand(listplatformserviceaccountgateways.Cmd)
		create.Cmd.AddCommand(createplatformserviceaccountowner.Cmd)
		delete.Cmd.AddCommand(deleteplatformserviceaccountowner.Cmd)
		// The generated get, update and delete commands lack the dashed alias the
		// hand-written ones have (PLAT-PSA-15).
		for _, parent := range []*cobra.Command{get.Cmd, update.Cmd, delete.Cmd} {
			for _, c := range parent.Commands() {
				if c.Name() == "platformServiceAccount" {
					c.Aliases = append(c.Aliases, "platform-service-account")
					// They also report the API refusal of an imported account
					// as raw JSON; say that its Repository manages it.
					c.RunE = explainRefusal(c.RunE)
				}
			}
		}

		// A gateway token for a platform service account (PLAT-PSA-17).
		create.Cmd.AddCommand(creategatewaytoken.Cmd)

		wireServices(list.Cmd, get.Cmd, update.Cmd)
		updategateway.Cmd.MarkFlagsMutuallyExclusive("body", "service-discovery-enabled")
		// The cutover of a legacy gateway, the opt-out warning and the routing
		// summary (OSG-SVXT-06).
		wireServiceRouting(updategateway.Cmd, getgateway.Cmd)

		// Split the help of each parent into core and extension sections. Every
		// command, generated or hand-written, must be registered before this.
		extgroup.Apply(create.Cmd, delete.Cmd, get.Cmd, list.Cmd, update.Cmd)
	})
}

// explainRefusal wraps a generated PlatformServiceAccount command so a 409
// refusal for an imported account says that its Repository manages it
// (PLAT-PSA-15).
func explainRefusal(run func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, argv []string) error {
		return psa.Explain(run(cmd, argv))
	}
}

// addSharedCommands registers every command the native binary and the browser
// module have in common.
func addSharedCommands(root *cobra.Command) {
	wireSubcommands()

	// Generated commands: completion, config, create, delete, get, list, login, logout,
	// update, version and whoami.
	addGeneratedCommands(root)

	// Hand-written commands.
	root.AddCommand(apply.Cmd)
	root.AddCommand(revoke.Cmd)
	root.AddCommand(regenerate.Cmd)
	root.AddCommand(connect.Cmd)
	root.AddCommand(disable.Cmd)
	root.AddCommand(enable.Cmd)
	// Request a verification of a Repository registration now (CLI-RVER-02).
	root.AddCommand(verify.Cmd)
	// Register a public repository with one request (CLI-RVER-06).
	root.AddCommand(register.Cmd)
	root.AddCommand(secretsource.Cmd)
}

// rejectUnknownSubcommands makes every non-leaf command without its own Run
// reject a mistyped child command name, instead of silently falling through
// to the parent.
//
// Resource-dispatcher commands (get, list, create, delete, update) have no Run of
// their own, so a mistyped resource name (e.g. "get gatway ID") is left
// unconsumed instead of being rejected: cobra's built-in unknown-command check
// only fires at the root command. Left alone, the dispatcher either prints its
// own help with exit 0, or - if a flag meant for the mistyped subcommand was also
// passed - fails with a confusing "unknown flag" error instead of naming the real
// problem.
func rejectUnknownSubcommands(cmd *cobra.Command) {
	for _, c := range cmd.Commands() {
		rejectUnknownSubcommands(c)
	}
	if !cmd.HasSubCommands() || cmd.Runnable() || cmd.Args != nil {
		return
	}
	cmd.Args = cobra.NoArgs
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		if args := c.Flags().Args(); len(args) > 0 {
			return fmt.Errorf("unknown command %q for %q", args[0], c.CommandPath())
		}
		return err
	})
}
